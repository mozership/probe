package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/mutation"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/report"
)

// buildReport assembles a Report from the results of a run. Jobs are listed
// in the given order, which is the order they are declared in the workflow.
// The message of each failure is told as outcome.Failure.ReportMessage
// tells it with m, which hides the secrets m knows in what a false condition
// compared before the values are cut; m may be nil. The report is still to
// be masked with m as a whole.
func buildReport(name, description string, rs *outcome.Run, order []string, startedAt, finishedAt time.Time, m *mask.Masker) *report.Report {
	r := report.New(name, description, startedAt, finishedAt)
	if rs == nil {
		return r
	}

	for _, id := range order {
		jr, ok := rs.Jobs[id]
		if !ok {
			continue
		}
		r.AddJob(buildJobReport(jr, m))
	}

	return r
}

func buildJobReport(jr *outcome.Job, m *mask.Masker) report.Job {
	jr.Mu.Lock()
	defer jr.Mu.Unlock()

	status := report.Passed
	switch jr.Status {
	case outcome.StatusSkipped:
		status = report.Skipped
	case outcome.StatusError:
		status = report.Failed
	}

	job := report.Job{
		ID:         jr.JobID,
		Name:       jr.JobName,
		Status:     status,
		StartedAt:  jr.StartTime,
		DurationMs: jr.EndTime.Sub(jr.StartTime).Milliseconds(),
		Steps:      make([]report.Step, 0, len(jr.StepResults)),
	}
	for _, sr := range jr.StepResults {
		job.Steps = append(job.Steps, buildStepReport(sr, m))
	}
	job.RepeatTest = buildRepeatTestReport(jr.RepeatTest, m)
	job.BaselineTest = buildRepeatTestReport(jr.BaselineTest, m)

	return job
}

func buildRepeatTestReport(rt *outcome.RepeatTest, m *mask.Masker) *report.RepeatTest {
	if rt == nil {
		return nil
	}
	out := &report.RepeatTest{Test: rt.Test, Status: report.Passed}
	switch {
	case rt.Failure != nil:
		out.Status = report.Failed
		out.Failure = &report.Failure{Kind: rt.Failure.Kind, Message: rt.Failure.ReportMessage(m)}
	case rt.Skipped != "":
		out.Status = report.Skipped
		out.Reason = rt.Skipped
	}
	return out
}

func buildStepReport(sr outcome.Step, m *mask.Masker) report.Step {
	step := report.Step{
		Index:      sr.Index,
		ID:         sr.ID,
		Name:       sr.Name,
		Test:       sr.Test,
		DurationMs: sr.Elapsed.Milliseconds(),
	}

	step.Status = reportStatus(sr)

	if sr.RetryAttempt > 0 {
		step.Retry = &report.Retry{Attempts: sr.RetryAttempt, Max: sr.RetryMax}
	}

	if c := sr.RepeatCounter; c != nil {
		step.Name = c.Name
		step.Repeat = &report.Repeat{
			Total:   c.SuccessCount + c.FailureCount + c.SkippedCount,
			Success: c.SuccessCount,
			Failure: c.FailureCount,
			Skipped: c.SkippedCount,
			Warmup:  c.Warmup,
			Latency: report.NewLatency(c.RTs),
		}
	} else {
		// The report files hold the echo without the white space around it.
		step.Echo = strings.TrimSpace(sr.Echo)
	}

	step.Contract = sr.Contract
	step.Mutation = buildMutationReport(sr.Mutation, m)
	step.Response = responseForm(sr.Response)
	for _, v := range sr.Volatile {
		step.Volatile = append(step.Volatile, m.String(v))
	}
	if sr.Compared {
		step.Baseline = &report.ResponseComparison{}
		for _, d := range sr.Differences {
			step.Baseline.Differences = append(step.Baseline.Differences, report.Difference{Path: m.String(d.Path), Change: m.String(d.Change)})
		}
	}

	if f := sr.Failure; f != nil && step.Status == report.Failed {
		step.Failure = &report.Failure{
			Kind:       f.Kind,
			Message:    f.ReportMessage(m),
			Request:    jsonSafeMap(f.Request),
			Response:   jsonSafeMap(f.Response),
			Violations: f.Violations,
		}
	}

	return step
}

// reportStatus is the status of the step sr is the result of, as the
// report files and the notes tell it: passed, failed, skipped or untested.
func reportStatus(sr outcome.Step) string {
	if c := sr.RepeatCounter; c != nil {
		// The terminal report marks a mix of passing and failing iterations
		// as a warning. Any failing iteration fails the job, so it fails the
		// step, unless the job has a test over its runs, which counts them
		// instead.
		switch {
		case c.FailureCount > 0 && !c.Tested:
			return report.Failed
		case c.SuccessCount == 0 && c.FailureCount == 0 && c.SkippedCount > 0:
			return report.Skipped
		case sr.HasTest:
			return report.Passed
		default:
			return report.Untested
		}
	}
	switch sr.Status {
	case outcome.StatusSuccess:
		return report.Passed
	case outcome.StatusError:
		return report.Failed
	case outcome.StatusSkipped:
		return report.Skipped
	default:
		return report.Untested
	}
}

// jsonSafeMap returns m unchanged when it encodes as JSON, and otherwise a
// copy in which every value that does not encode is replaced by its %v form.
// Action results are plain data, so the fallback only guards against a
// report that cannot be written at all.
func jsonSafeMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	if _, err := json.Marshal(m); err == nil {
		return m
	}
	return jsonSafe(m).(map[string]any)
}

// jsonSafe returns v with each value under it that cannot be encoded as
// JSON, such as NaN, replaced by its text, and the rest as it is.
func jsonSafe(v any) any {
	if _, err := json.Marshal(v); err == nil {
		return v
	}
	switch val := v.(type) {
	case map[string]any:
		safe := make(map[string]any, len(val))
		for k, e := range val {
			safe[k] = jsonSafe(e)
		}
		return safe
	case []any:
		safe := make([]any, len(val))
		for i, e := range val {
			safe[i] = jsonSafe(e)
		}
		return safe
	}
	// A map or a list of a type of its own, such as []map[string]any, keeps
	// its shape, so that only the values JSON cannot hold are made text,
	// and a secret beside them is hidden as a whole value still. What it
	// holds is put in the types JSON reads back, for a masker to reach.
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() == reflect.String {
			safe := make(map[string]any, rv.Len())
			for it := rv.MapRange(); it.Next(); {
				safe[it.Key().String()] = normalJSON(jsonSafe(it.Value().Interface()))
			}
			return safe
		}
	case reflect.Slice, reflect.Array:
		safe := make([]any, rv.Len())
		for i := range rv.Len() {
			safe[i] = normalJSON(jsonSafe(rv.Index(i).Interface()))
		}
		return safe
	}
	return fmt.Sprintf("%v", v)
}

// buildMutationReport is what the report files hold of what a step's test
// let through, masked, as the keys of a response may be secrets. The
// changes are told without the values they changed, and masked all the
// same.
func buildMutationReport(mr *mutation.Result, m *mask.Masker) *report.Mutation {
	if mr == nil {
		return nil
	}
	out := &report.Mutation{Mutants: mr.Mutants, Read: mr.Read, Killed: mr.Killed, Untried: mr.Untried}
	for _, s := range mr.Survivors {
		out.Survivors = append(out.Survivors, report.Survivor{Path: m.String(s.Path), Change: m.String(s.Change)})
	}
	for _, u := range mr.Unread {
		out.Unread = append(out.Unread, m.String(u))
	}
	return out
}

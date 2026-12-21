package display

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/mutation"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/textwidth"
)

// Renderer renders the report of a run as text: a block for each job,
// in the order the workflow writes them, and a footer, and the lines of the
// progress of a run. What it renders is shown as it is, so the secrets the
// masker knows are hidden in it. It writes nothing itself: a Reporter tells
// when what it renders is printed, and where.
//
// Its methods named write* write their part of the report to the builder
// they are given, and those named *Text return theirs.
type Renderer struct {
	// order are the IDs of the jobs, in the order their blocks come in.
	order []string
	// baseline is the report of an earlier run, which the times of the
	// repeated steps are shown against. Nil shows none.
	baseline *report.Report
	masker   *mask.Masker
}

// NewRenderer returns a renderer of the jobs of order, which shows
// the times of the repeated steps against baseline, when it is not nil.
func NewRenderer(order []string, baseline *report.Report, masker *mask.Masker) *Renderer {
	return &Renderer{order: order, baseline: baseline, masker: masker}
}

// fprintf writes to w, with the secrets hidden.
func (r *Renderer) fprintf(w io.Writer, format string, a ...any) {
	_, _ = io.WriteString(w, r.masker.String(fmt.Sprintf(format, a...)))
}

// writeStepRepeatStart writes the line that starts a repeated step: its
// number, its name and how many times it was repeated.
func (r *Renderer) writeStepRepeatStart(b *strings.Builder, stepIdx int, stepName string, repeatCount, warmup int) {
	num := ColorDim().Sprintf("%2d.", stepIdx)
	if warmup > 0 {
		r.fprintf(b, "%s %s (repeating %d times, after %d to warm up)\n", num, stepName, repeatCount, warmup)
		return
	}
	r.fprintf(b, "%s %s (repeating %d times)\n", num, stepName, repeatCount)
}

// writeStepRepeatResult writes how the runs of a repeated step went, and
// the summary of their times when it took any.
func (r *Renderer) writeStepRepeatResult(b *strings.Builder, counter *outcome.RepeatCounter, hasTest bool) {
	totalCount := counter.RepeatTotal

	// The runs in which the step was not run, after one that failed, are
	// told beside the count, of which they are no part.
	skipped := ""
	if counter.SkippedCount > 0 {
		skipped = fmt.Sprintf(", %d skipped", counter.SkippedCount)
	}
	if counter.SuccessCount == 0 && counter.FailureCount == 0 && counter.SkippedCount > 0 {
		r.fprintf(b, "    %s skipped in %d/%d runs\n",
			colorInfo().Sprintf(IconSkip),
			counter.SkippedCount,
			totalCount)
		return
	}

	if hasTest {
		successRate := float64(counter.SuccessCount) / float64(totalCount) * 100
		statusIcon := colorSuccess().Sprintf(IconSuccess)
		if counter.FailureCount > 0 {
			if counter.SuccessCount == 0 {
				statusIcon = colorError().Sprintf(IconError)
			} else {
				statusIcon = colorNoTest().Sprintf(IconTriangle)
			}
		}

		r.fprintf(b, "    %s %d/%d success (%.1f%%)%s\n",
			statusIcon,
			counter.SuccessCount,
			totalCount,
			successRate,
			skipped)
	} else {
		// For no test cases, show success count (completed without errors)
		statusIcon := colorNoTest().Sprintf(IconTriangle)
		if counter.FailureCount > 0 {
			statusIcon = colorError().Sprintf(IconError)
		}
		r.fprintf(b, "    %s %d/%d completed (no test)%s\n",
			statusIcon,
			counter.SuccessCount,
			totalCount,
			skipped)
	}

	if l := report.NewLatency(counter.RTs); l != nil {
		r.fprintf(b, "      %s\n", ColorDim().Sprint(l.Summary()))
	}
}

// writeStepRepeatError writes under the result of a repeated step why the
// first of its runs that failed before its test could be evaluated did: the
// error of its action, a template that could not be evaluated, the guard's
// refusal, or a check of the action that did not hold. The count alone would not tell it, and the error is told
// nowhere else unless the run is verbose.
func (r *Renderer) writeStepRepeatError(b *strings.Builder, counter *outcome.RepeatCounter) {
	f := counter.Failure
	if f == nil || f.Message == "" {
		return
	}
	switch f.Kind {
	case outcome.FailureAction, outcome.FailureTemplate, outcome.FailureRefused, outcome.FailureCheck:
		b.WriteString(r.FailureText(f, ""))
	}
}

// writeStepBaseline writes under the times of a repeated step those of the
// step in the baseline, bl, and how much they changed; nothing when there
// is no baseline to show them against, or the step took no times.
func (r *Renderer) writeStepBaseline(b *strings.Builder, counter *outcome.RepeatCounter, bl *report.RepeatBaseline) {
	if r.baseline == nil {
		return
	}
	if l := report.NewLatency(counter.RTs); l != nil {
		r.fprintf(b, "      %s\n", ColorDim().Sprint(bl.Summary(l)))
	}
}

// repeatTestText returns the outcome of a test of a repeated job, the
// test over its runs or the one against the run compared to, named by label,
// under its steps, and why it failed or was skipped under it. It is laid out
// as a step is without its number, so that its icon and text line up with
// theirs, and why it failed with the text.
func (r *Renderer) repeatTestText(label string, rt *outcome.RepeatTest) string {
	switch {
	case rt == nil:
		return ""
	case rt.Skipped != "":
		return fmt.Sprintf("    %s %s: %s\n       %s %s\n", colorInfo().Sprintf(IconSkip), label, rt.Test, colorInfo().Sprintf("skipped:"), rt.Skipped)
	case rt.Passed:
		return fmt.Sprintf("    %s %s: %s\n", colorSuccess().Sprintf(IconSuccess), label, rt.Test)
	}
	return fmt.Sprintf("    %s %s: %s\n%s", colorError().Sprintf(IconError), label, rt.Test, r.FailureText(rt.Failure, rt.Test))
}

// FailureText returns why a step, or a test of a repeated job, failed, as
// it is shown under it: f is its failure and test its test. A test that is
// false is told by the condition of it that is false and what that
// compared, then the request and the response; one that could not be
// evaluated, or did not come to a boolean, by that; a contract that is
// broken by where, then the request and the response; and an error by its
// message. It is empty when f is nil.
func (r *Renderer) FailureText(f *outcome.Failure, test string) string {
	if f == nil {
		return ""
	}
	switch f.Kind {
	case outcome.FailureAssertion:
		var b strings.Builder
		if f.Clause != nil {
			b.WriteString(falseClauseDetail(outcome.MaskClause(r.masker, *f.Clause)))
		}
		b.WriteString(exchangeDetail(r.masker, f.Request, f.Response))
		return b.String()
	case outcome.FailureTestError:
		return TestErrorDetail(f.Message)
	case outcome.FailureTestType:
		return TypeMismatchDetail(test, f.Got)
	case outcome.FailureContractResponse, outcome.FailureContractRequest:
		return contractDetail(r.masker, f)
	default:
		return indentDetail(f.Message)
	}
}

// writeUnderJob writes text as the body of the block of a job: its first
// line after ⎿, the others indented to it and the blank ones left out,
// then a blank line that ends the block. In the report the body comes under
// the status line of the job; what a job run on its own reports is the body
// alone.
func (r *Renderer) writeUnderJob(b *strings.Builder, text string) {
	text = strings.TrimSpace(text)
	if text != "" {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			if strings.TrimSpace(line) != "" {
				if i == 0 {
					r.fprintf(b, "  ⎿ %s\n", line)
				} else {
					r.fprintf(b, "    %s\n", line)
				}
			}
		}
	}

	b.WriteString("\n")
}

// reportTotals are what the footer of a report tells of the jobs whose
// blocks it ends: how many of them succeeded, and the time from the
// earliest start of one to the latest end, which is the time of the
// workflow, as jobs run at once. The buffered and the streamed report
// both add their jobs to one, so that their footers are the same.
type reportTotals struct {
	succeeded  int
	start, end time.Time
}

// add counts jr in the totals. Callers hold jr.Mu.
func (t *reportTotals) add(jr *outcome.Job) {
	if jr.Succeeded() {
		t.succeeded++
	}
	if t.start.IsZero() || jr.StartTime.Before(t.start) {
		t.start = jr.StartTime
	}
	if t.end.IsZero() || jr.EndTime.After(t.end) {
		t.end = jr.EndTime
	}
}

// seconds is the time of the workflow in seconds, 0 before a job is added.
func (t reportTotals) seconds() float64 {
	if t.start.IsZero() || t.end.IsZero() {
		return 0
	}
	return t.end.Sub(t.start).Seconds()
}

// writeFooter writes the line that ends the report: the time of the
// workflow and how many of its totalJobs jobs failed, of the totals t.
func (r *Renderer) writeFooter(b *strings.Builder, t reportTotals, totalJobs int) {
	if t.succeeded == totalJobs {
		r.fprintf(b, "Total workflow time: %.2fs %s\n",
			t.seconds(),
			colorSuccess().Sprintf(IconSuccess+"All jobs succeeded"))
	} else {
		failedCount := totalJobs - t.succeeded
		r.fprintf(b, "Total workflow time: %.2fs %s\n",
			t.seconds(),
			colorError().Sprintf(IconError+"%d job(s) failed", failedCount))
	}
}

// writeJobStatus writes the status line of a job, in the color of its
// status.
func (r *Renderer) writeJobStatus(b *strings.Builder, jobName string, status outcome.Status, duration float64) {
	var icon string
	var statusText string
	var colorFunc func() *color.Color

	switch status {
	case outcome.StatusSuccess:
		icon = IconCircle
		statusText = fmt.Sprintf("Completed in %.2fs", duration)
		colorFunc = colorSuccess
	case outcome.StatusError:
		icon = IconCircle
		statusText = fmt.Sprintf("Failed in %.2fs", duration)
		colorFunc = colorError
	case outcome.StatusSkipped:
		icon = IconCircle
		statusText = "(SKIPPED)"
		colorFunc = colorSkipped
	default:
		icon = IconCircle
		statusText = fmt.Sprintf("Unknown status in %.2fs", duration)
		colorFunc = ColorWarning
	}

	// For skipped jobs, make the entire line gray
	if status == outcome.StatusSkipped {
		r.fprintf(b, "%s %s %s\n",
			colorFunc().Sprint(icon),
			colorFunc().Sprint(jobName),
			colorFunc().Sprint(statusText))
	} else {
		r.fprintf(b, "%s %s (%s)\n",
			colorFunc().Sprint(icon),
			jobName,
			statusText)
	}
}

// jobText returns the block of a job: the status line followed by its step
// results. It adds the job to totals, as it was when its block was
// rendered, for the footer.
func (r *Renderer) jobText(jr *outcome.Job, totals *reportTotals) string {
	jr.Mu.Lock()
	defer jr.Mu.Unlock()

	var output strings.Builder

	duration := jr.EndTime.Sub(jr.StartTime)
	r.writeJobStatus(&output, jr.JobName, jr.Status, duration.Seconds())
	r.writeUnderJob(&output, r.stepResultsText(jr.JobID, jr.StepResults)+r.repeatTestText("repeat test", jr.RepeatTest)+r.repeatTestText("baseline test", jr.BaselineTest))
	totals.add(jr)

	return output.String()
}

// reportText returns the report of rs: the block of each job, in order,
// and the footer.
func (r *Renderer) reportText(rs *outcome.Run) string {
	if rs == nil {
		return ""
	}

	var output strings.Builder
	var totals reportTotals
	for _, jobID := range r.order {
		if jr, exists := rs.Jobs[jobID]; exists {
			output.WriteString(r.jobText(jr, &totals))
		}
	}
	r.writeComparison(&output, rs)
	r.writeFooter(&output, totals, len(rs.Jobs))

	return output.String()
}

// StepsText returns the steps of the jobs of rs, in order, without their
// status lines or the footer: what a job run on its own reports.
func (r *Renderer) StepsText(rs *outcome.Run) string {
	if rs == nil {
		return ""
	}

	var output strings.Builder

	for _, jobID := range r.order {
		if jr, exists := rs.Jobs[jobID]; exists {
			jr.Mu.Lock()
			stepOutput := r.stepResultsText(jr.JobID, jr.StepResults)
			r.writeUnderJob(&output, stepOutput)
			jr.Mu.Unlock()
		}
	}

	return output.String()
}

// stepResultsText returns the lines of stepResults, the steps of the job
// of jobID, by which they are found in the baseline.
func (r *Renderer) stepResultsText(jobID string, stepResults []outcome.Step) string {
	if len(stepResults) == 0 {
		return ""
	}

	var output strings.Builder
	baseline := r.baseline.BaselineSteps(jobID)

	for _, stepResult := range stepResults {
		// Handle repeat steps
		if stepResult.RepeatCounter != nil {
			r.writeStepRepeatStart(&output, stepResult.Index, stepResult.RepeatCounter.Name, stepResult.RepeatCounter.SuccessCount+stepResult.RepeatCounter.FailureCount+stepResult.RepeatCounter.SkippedCount, stepResult.RepeatCounter.Warmup)
			r.writeStepRepeatResult(&output, stepResult.RepeatCounter, stepResult.HasTest)
			r.writeStepRepeatError(&output, stepResult.RepeatCounter)
			r.writeStepBaseline(&output, stepResult.RepeatCounter, baseline.Next(stepResult.ID))
			for _, echo := range stepResult.RepeatCounter.Echoes {
				// A run that echoed nothing but white space is left out.
				if strings.TrimSpace(echo) == "" {
					continue
				}
				writeEcho(&output, echo)
			}
			r.writeMutation(&output, stepResult.Mutation)
		} else {
			num := ColorDim().Sprintf("%2d.", stepResult.Index)

			// Add wait time indicator if present
			waitPrefix := ""
			if stepResult.WaitTime != "" {
				waitPrefix = ColorDim().Sprintf("%s%s → ", IconWait, stepResult.WaitTime)
			}

			// Add suffix: retry info then timing (start time + response time)
			ps := ""
			if stepResult.RetryAttempt > 0 {
				retryColor := ColorDim()
				if stepResult.RetryAttempt > 1 {
					retryColor = ColorWarning()
				}
				ps += retryColor.Sprintf(" %s %d/%d", IconRetry, stepResult.RetryAttempt, stepResult.RetryMax)
			}
			if !stepResult.StartedAt.IsZero() || stepResult.RT != "" {
				timing := ""
				if !stepResult.StartedAt.IsZero() {
					timing = fmt.Sprintf("@%d", stepResult.StartedAt.Unix())
				}
				if stepResult.RT != "" {
					if timing != "" {
						timing += " " + stepResult.RT
					} else {
						timing = stepResult.RT
					}
				}
				ps += ColorDim().Sprintf(" (%s)", timing)
			}

			icon, c := statusIcon(stepResult.Status)
			mark := c.Sprint(icon)
			switch stepResult.Status {
			case outcome.StatusSuccess, outcome.StatusWarning:
				r.fprintf(&output, "%s %s %s%s%s\n", num, mark, waitPrefix, stepResult.Name, ps)
			case outcome.StatusError:
				if why := r.FailureText(stepResult.Failure, stepResult.Test); why != "" {
					r.fprintf(&output, "%s %s %s%s%s\n%s\n", num, mark, waitPrefix, stepResult.Name, ps, why)
				} else {
					r.fprintf(&output, "%s %s %s%s%s\n", num, mark, waitPrefix, stepResult.Name, ps)
				}
			case outcome.StatusSkipped:
				r.fprintf(&output, "%s %s %s%s%s\n", num, mark, waitPrefix, ColorDim().Sprintf("%s", stepTitle(stepResult)), ps)
			}

			if stepResult.Report != "" {
				a5space := "     "
				re := strings.ReplaceAll(stepResult.Report, "\n", "\n"+a5space)
				re = strings.TrimRight(re, " \n\t\r")
				output.WriteString(a5space + re + "\n")
			}

			if stepResult.HasEcho {
				writeEcho(&output, stepResult.Echo)
			}
			r.writeMutation(&output, stepResult.Mutation)
		}
	}

	return output.String()
}

// writeMutation writes under a step what its test let through of the
// changes to its response, in a run with --mutate: the changes of each
// field it reads that it held for, and the fields it does not read.
func (r *Renderer) writeMutation(b *strings.Builder, m *mutation.Result) {
	if m == nil {
		return
	}
	var text strings.Builder
	switch {
	case len(m.Survivors) == 0 && m.Untried > 0:
		text.WriteString(ColorDim().Sprintf("%sThe test notices each of the %d changes tried of the fields it reads", IconSuccess, m.Read))
	case len(m.Survivors) == 0:
		text.WriteString(ColorDim().Sprintf("%sThe test notices each of %d changes of the fields it reads", IconSuccess, m.Read))
	default:
		fmt.Fprint(&text, ColorWarning().Sprintf("%sThe test lets through %d of %d changes of the fields it reads:", IconTriangle, len(m.Survivors), m.Read))
		for _, g := range byPath(m.Survivors) {
			text.WriteString("\n" + ColorWarning().Sprintf("  %s %s", g.path, strings.Join(g.changes, ", ")))
		}
	}
	if len(m.Unread) > 0 {
		text.WriteString("\n" + ColorDim().Sprintf("  It does not read %s", strings.Join(m.Unread, ", ")))
	}
	if m.Untried > 0 {
		text.WriteString("\n" + ColorDim().Sprintf("  %d more changes were not tried", m.Untried))
	}
	r.fprintf(b, "%s", indentDetail(text.String()))
}

// writeComparison writes, after the blocks of the jobs, how the response of
// each step compared with the baseline's. It is written once the run is
// over, as the responses are compared then: a credential a later job
// learns is masked in the response of an earlier one only then.
func (r *Renderer) writeComparison(b *strings.Builder, rs *outcome.Run) {
	var text strings.Builder
	for _, id := range r.order {
		jr, ok := rs.Jobs[id]
		if !ok {
			continue
		}
		jr.Mu.Lock()
		for _, st := range jr.StepResults {
			if st.Compared {
				r.fprintf(&text, "  %s %s %s\n", jr.JobName, ColorDim().Sprint("›"), st.Name)
				r.writeDifferences(&text, st)
			}
		}
		jr.Mu.Unlock()
	}
	if text.Len() == 0 {
		return
	}
	r.fprintf(b, "%s\n", color.New(color.Bold).Sprint("Compared with the baseline"))
	b.WriteString(text.String())
	b.WriteString("\n")
}

// writeDifferences writes under a step where its response differs from the
// one the baseline recorded for it, when it was compared.
func (r *Renderer) writeDifferences(b *strings.Builder, st outcome.Step) {
	if !st.Compared {
		return
	}
	var text strings.Builder
	if len(st.Differences) == 0 {
		text.WriteString(ColorDim().Sprintf("%sThe response is as the baseline's", IconSuccess))
	} else {
		places := "places"
		if len(st.Differences) == 1 {
			places = "place"
		}
		fmt.Fprint(&text, ColorWarning().Sprintf("%sThe response differs from the baseline's in %d %s:", IconTriangle, len(st.Differences), places))
		for _, d := range st.Differences {
			text.WriteString("\n" + ColorWarning().Sprintf("  %s %s", d.Path, d.Change))
		}
	}
	r.fprintf(b, "%s", indentDetail(text.String()))
}

type pathChanges struct {
	path    string
	changes []string
}

// byPath groups the survivors by the field they changed, the fields in the
// order they first come in: an object emptied comes before the changes of
// its fields, and removed after them, and both are told on its line.
func byPath(survivors []mutation.Survivor) []pathChanges {
	var out []pathChanges
	at := map[string]int{}
	for _, s := range survivors {
		if i, ok := at[s.Path]; ok {
			out[i].changes = append(out[i].changes, s.Change)
			continue
		}
		at[s.Path] = len(out)
		out = append(out, pathChanges{path: s.Path, changes: []string{s.Change}})
	}
	return out
}

// writeEcho writes what a step echoed under it, each line indented to the
// column of its name, in the color of info.
func writeEcho(b *strings.Builder, echo string) {
	// An ANSI reset code after a line break would keep the Trim methods
	// from seeing it, so the trailing white space is removed before the
	// color is put on, and the line break is added after.
	echo = strings.TrimRight(indentDetail(echo), " \n\t\r")
	b.WriteString(colorInfo().Sprint(echo) + "\n")
}

// stepTitle returns how a step is named in the report and in the progress
// of a run: by its name, marked as skipped when it was. A repeated step is
// not marked, as its counts tell how many of its runs were skipped.
func stepTitle(sr outcome.Step) string {
	if sr.Status == outcome.StatusSkipped && sr.RepeatCounter == nil {
		return sr.Name + " (SKIPPED)"
	}
	return sr.Name
}

// headerText returns the name and description of the workflow that head
// the report, or nothing when it has no name.
func (r *Renderer) headerText(name, description string) string {
	if name == "" {
		return ""
	}

	var output strings.Builder
	bold := color.New(color.Bold)
	output.WriteString(bold.Sprintf("%s\n", name))
	if description != "" {
		output.WriteString(ColorDim().Sprintf("%s\n", description))
	}
	output.WriteString("\n")
	return output.String()
}

// progressLine is where a line of the progress of a run is: when it is
// written, and the job it is of, by its label and the width the labels of
// the jobs are padded to.
type progressLine struct {
	at    time.Time
	label string
	width int
}

// stepStartText returns the line of the progress of a run that tells a
// step, named stepName, started.
func (r *Renderer) stepStartText(p progressLine, stepName string) string {
	return r.progressText(p, ColorDim().Sprint(IconStepStart), stepName, "")
}

// stepDoneText returns the line of the progress of a run that tells sr
// is done: its status, and how many of its runs succeeded when it was
// repeated, or the time it took.
func (r *Renderer) stepDoneText(p progressLine, sr outcome.Step) string {
	icon, c := statusIcon(sr.Status)
	suffix := ""
	if sr.RepeatCounter != nil {
		suffix = ColorDim().Sprintf(" (%d/%d success)",
			sr.RepeatCounter.SuccessCount, sr.RepeatCounter.RepeatTotal)
	} else if sr.RT != "" {
		suffix = ColorDim().Sprintf(" (%s)", sr.RT)
	}
	return r.progressText(p, c.Sprint(strings.TrimSpace(icon)), stepTitle(sr), suffix)
}

// progressText returns a line of the progress of a run: the time, the
// label of its job, the icon, the text and the suffix. Jobs run at once,
// so a line is labelled by its job, and the labels are padded to one width,
// so that the steps line up in a log.
func (r *Renderer) progressText(p progressLine, icon, text, suffix string) string {
	ts := ColorDim().Sprint(p.at.Format("15:04:05.000"))
	job := ColorDim().Sprintf("[%s]", p.label)
	if pad := p.width - textwidth.Width(p.label); pad > 0 {
		job += strings.Repeat(" ", pad)
	}
	return fmt.Sprintf("%s %s %s %s%s\n", ts, job, icon, text, suffix)
}

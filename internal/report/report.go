// Package report renders the result of a workflow run as files for machines
// and for people: JSON, JUnit XML, Markdown and the GitHub Actions job summary.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/safefile"
)

// Format names a report file format.
type Format string

const (
	JSON     Format = "json"
	JUnit    Format = "junit"
	Markdown Format = "markdown"
	// GitHubSummary appends the Markdown page to the GitHub Actions job
	// summary, the file GITHUB_STEP_SUMMARY names.
	GitHubSummary Format = "github-summary"
)

// writer writes a report to the file at path.
type writer interface {
	write(r *Report, path string) error
}

// format is how a report format is written, and where to when no path is
// given.
type format struct {
	defaultPath string
	writer      writer
}

var formats = map[Format]format{
	JSON:     {"probe-report.json", fileWriter{JSON, (*Report).WriteJSON}},
	JUnit:    {"probe-junit.xml", fileWriter{JUnit, (*Report).WriteJUnit}},
	Markdown: {"probe-report.md", fileWriter{Markdown, (*Report).WriteMarkdown}},
	// The path is resolved when the report is written, from
	// GITHUB_STEP_SUMMARY.
	GitHubSummary: {"", stepSummaryWriter{}},
}

// fileWriter writes a format that is a file of its own, replacing whatever
// was at the path.
type fileWriter struct {
	format Format
	render func(r *Report, w io.Writer) error
}

func (fw fileWriter) write(r *Report, path string) error {
	// safefile.Replace keeps a symlink in the current directory, at the file or
	// any directory on the way, from redirecting the report elsewhere.
	err := safefile.Replace(path, func(w io.Writer) error { return fw.render(r, w) })
	if err != nil {
		return fmt.Errorf("failed to create %s report: %w", fw.format, err)
	}
	return nil
}

// Target is one report file to write after a run.
type Target struct {
	Format Format
	Path   string
}

// ParseTargets parses a comma separated list of format[=path] entries,
// such as "junit=out/junit.xml,json". A format without a path is written to
// its default file name in the current directory.
func ParseTargets(s string) ([]Target, error) {
	var targets []Target
	seen := make(map[Format]bool)

	for entry := range strings.SplitSeq(s, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		name, path, _ := strings.Cut(entry, "=")
		format := Format(strings.ToLower(strings.TrimSpace(name)))
		path = strings.TrimSpace(path)

		f, ok := formats[format]
		if !ok {
			return nil, fmt.Errorf("unknown report format: %s (expected json, junit, markdown or github-summary)", name)
		}
		if seen[format] {
			return nil, fmt.Errorf("report format given more than once: %s", format)
		}
		seen[format] = true

		if path == "" {
			path = f.defaultPath
		}
		targets = append(targets, Target{Format: format, Path: path})
	}

	return targets, nil
}

// Report statuses for the workflow, jobs and steps.
const (
	Passed   = "passed"
	Failed   = "failed"
	Skipped  = "skipped"
	Untested = "untested" // A step that ran but has no test expression
)

// Failure kinds, the reasons a step fails.
const (
	FailureAssertion = "assertion"  // The test expression evaluated to false
	FailureTestError = "test_error" // The test expression could not be evaluated
	FailureTestType  = "test_type"  // The test expression did not evaluate to a boolean
	FailureAction    = "action"     // The action itself returned an error
	FailureTemplate  = "template"   // A template in the step's with, vars or name could not be evaluated
	// The response broke the contract the action checked it against, such
	// as an OpenAPI document.
	FailureContractResponse = "contract_response"
	// The request broke the contract the action checked it against: the
	// workflow sent what the contract does not allow.
	FailureContractRequest = "contract_request"
	// The guard of the run, such as --read-only, refused what the step was
	// to do.
	FailureRefused = "refused"
	// What the action checked did not hold, such as a history the
	// consistency action found could not have happened.
	FailureCheck = "check"
)

// Report is the result of a workflow run in a form meant for machines: the
// JSON file is this structure as is, and the other formats are rendered from it.
type Report struct {
	Name string `json:"name"`
	// RunID names the run, as actions are told it, such as in the trace
	// header of the http action.
	RunID       string    `json:"run_id,omitempty"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at"`
	DurationMs  int64     `json:"duration_ms"`
	Summary     Summary   `json:"summary"`
	Jobs        []Job     `json:"jobs"`
	// Baseline is the run the response times were compared to; nil when
	// they were compared to none. See Compare.
	Baseline *BaselineRun `json:"baseline,omitempty"`
	// Selection is the jobs the run was narrowed to with --job; nil when
	// every job of the workflow ran.
	Selection *Selection `json:"selection,omitempty"`
	// Outputs are what the run gives whoever ran it, as the outputs of the
	// workflow name them; nil when it gives nothing.
	Outputs map[string]any `json:"outputs,omitempty"`
}

// Selection is the jobs a run was narrowed to. The jobs that ran are those
// of the report: the selected ones, the jobs they need, and the jobs that
// always run after those.
type Selection struct {
	// Jobs are the ids of the jobs selected.
	Jobs []string `json:"jobs"`
	// Total is how many jobs the workflow has.
	Total int `json:"total"`
}

// Partial says, when the report is of a run narrowed to some of the jobs
// of its workflow, how many of them ran and which were selected; it is
// empty for a run of every job.
func (r *Report) Partial() string {
	if r.Selection == nil {
		return ""
	}
	return fmt.Sprintf("%d of the %d jobs of the workflow ran, selected with --job: %s",
		len(r.Jobs), r.Selection.Total, strings.Join(r.Selection.Jobs, ", "))
}

// Summary counts jobs and steps by status.
type Summary struct {
	Jobs  Count `json:"jobs"`
	Steps Count `json:"steps"`
}

// Count is a tally by status.
type Count struct {
	Total    int `json:"total"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
	Skipped  int `json:"skipped"`
	Untested int `json:"untested,omitempty"`
}

// Job is one job of a Report.
type Job struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
	DurationMs int64     `json:"duration_ms"`
	Steps      []Step    `json:"steps"`
	// RepeatTest is the outcome of the test of a repeated job over its
	// runs, which decides whether the job passed; nil when it has none.
	RepeatTest *RepeatTest `json:"repeat_test,omitempty"`
	// BaselineTest is the outcome of the test of a repeated job against the
	// run compared to, which the job passes only when it holds or is not
	// checked; nil when the job has none.
	BaselineTest *RepeatTest `json:"baseline_test,omitempty"`
}

// RepeatTest is the outcome of the test of a repeated job over its runs.
type RepeatTest struct {
	Test    string   `json:"test"`
	Status  string   `json:"status"` // Passed, Failed or Skipped
	Failure *Failure `json:"failure,omitempty"`
	// Reason is why the test was skipped, which a test against the run
	// compared to is when there is nothing to compare to.
	Reason string `json:"reason,omitempty"`
}

// Step is one step of a Job.
type Step struct {
	Index int `json:"index"`
	// ID is the id of the step, or step_ and where it is written in the job
	// when it has none, by which a later run's report finds it.
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	Test       string   `json:"test,omitempty"`
	DurationMs int64    `json:"duration_ms"`
	Retry      *Retry   `json:"retry,omitempty"`
	Repeat     *Repeat  `json:"repeat,omitempty"`
	Echo       string   `json:"echo,omitempty"`
	Failure    *Failure `json:"failure,omitempty"`
	// Contract is what the action matched the response to in the contract
	// it checked it against, such as an operation of an OpenAPI document.
	Contract *Contract `json:"contract,omitempty"`
	// Mutation is what the test let through of changes to the response it
	// held for, in a run with --mutate.
	Mutation *Mutation `json:"mutation,omitempty"`
	// Response is what the step's action returned, recorded with --record
	// for a later run to compare with, masked; for a repeated step, that
	// of its first run that returned one.
	// An empty one is kept, as a response that has nothing is recorded.
	Response map[string]any `json:"response,omitzero"`
	// Volatile are the places of Response that differed from a run made
	// just before, which a later run does not compare.
	Volatile []string `json:"volatile,omitempty"`
	// Baseline is how the response compared with the one the baseline
	// recorded for the step; nil when it was not compared.
	Baseline *ResponseComparison `json:"baseline,omitempty"`
}

// ResponseComparison is how a step's response compared with the one the
// baseline recorded for it.
type ResponseComparison struct {
	// Differences are the places where it differs, and how; none when it
	// is as the baseline's.
	Differences []Difference `json:"differences,omitempty"`
}

// Difference is a place where a response differs from the one recorded.
type Difference struct {
	Path   string `json:"path"`   // Such as res.body.admin
	Change string `json:"change"` // Such as changed from false to true
}

// Mutation is what came of changing the response a step's test held for,
// one place at a time, and evaluating the test again on each change.
type Mutation struct {
	// Mutants is how many changes were made, Read how many of them were of
	// the fields the test reads, and Killed how many the test did not hold
	// for.
	Mutants int `json:"mutants"`
	Read    int `json:"read"`
	Killed  int `json:"killed"`
	// Survivors are the changes of the fields the test reads that it held
	// for: those it lets through.
	Survivors []Survivor `json:"survivors,omitempty"`
	// Unread are the fields of the response the test does not read.
	Unread []string `json:"unread,omitempty"`
	// Untried is how many changes were not made, past the most made of one
	// response.
	Untried int `json:"untried,omitempty"`
}

// Survivor is a change of a field that a test let through.
type Survivor struct {
	Path   string `json:"path"`   // Such as res.body.email
	Change string `json:"change"` // Such as removed, or changed to 404
}

// Contract is what a response was matched to in a contract, which a report
// of the coverage of the contract counts.
type Contract struct {
	Spec      string `json:"spec"`               // The contract, such as the path of an OpenAPI document
	Operation string `json:"operation"`          // Such as GET /users/{id}
	Response  string `json:"response,omitempty"` // Such as 200, 2XX or default; empty when none is declared
}

// Retry records how many attempts a retried step took.
type Retry struct {
	Attempts int `json:"attempts"`
	Max      int `json:"max"`
}

// Repeat records the outcome of every iteration of a repeated job.
type Repeat struct {
	Total   int `json:"total"`
	Success int `json:"success"`
	Failure int `json:"failure"`
	// Skipped is the iterations in which the step was not run: after a
	// step that failed in a job with fail_fast, or for an iteration that
	// came to no entry.
	Skipped int `json:"skipped,omitempty"`
	// Warmup is the runs before those counted here, which are counted in
	// nothing.
	Warmup int `json:"warmup,omitempty"`
	// Latency is the distribution of the times the step's action took, nil
	// when it returned none, as an action that failed to run does.
	Latency *Latency `json:"latency,omitempty"`
	// Baseline is the outcome of the step in the run compared to; nil when
	// none was compared, or the run had no step of the id.
	Baseline *RepeatBaseline `json:"baseline,omitempty"`
}

// Failure says why a step failed.
type Failure struct {
	Kind     string         `json:"kind"`
	Message  string         `json:"message"`
	Request  map[string]any `json:"request,omitempty"`
	Response map[string]any `json:"response,omitempty"`
	// Violations are what broke the contract, when Kind is a contract's.
	Violations []Violation `json:"violations,omitempty"`
}

// Violation is one thing a contract does not allow.
type Violation struct {
	In      string `json:"in"`              // Where it was found: request or response
	Field   string `json:"field,omitempty"` // The field, such as /items/0/id
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

// String is the violation on one line: the field, what is wrong with it and
// why.
func (v Violation) String() string {
	s := v.Message
	if v.Reason != "" {
		s += ": " + v.Reason
	}
	if v.Field != "" {
		s = v.Field + ": " + s
	}
	return v.In + ": " + s
}

// New returns a report of a run with no jobs yet; AddJob adds them.
func New(name, description string, startedAt, finishedAt time.Time) *Report {
	return &Report{
		Name:        name,
		Description: description,
		Status:      Passed,
		StartedAt:   startedAt,
		FinishedAt:  finishedAt,
		DurationMs:  finishedAt.Sub(startedAt).Milliseconds(),
		Jobs:        []Job{},
	}
}

// AddJob appends a job, counts it and its steps in the summary, and fails
// the report when the job failed.
func (r *Report) AddJob(job Job) {
	r.Jobs = append(r.Jobs, job)
	r.Summary.Jobs.add(job.Status)
	for _, st := range job.Steps {
		r.Summary.Steps.add(st.Status)
	}
	if job.Status == Failed {
		r.Status = Failed
	}
}

func (c *Count) add(status string) {
	c.Total++
	switch status {
	case Passed:
		c.Passed++
	case Failed:
		c.Failed++
	case Skipped:
		c.Skipped++
	case Untested:
		c.Untested++
	}
}

// Mask hides secrets in every text the report carries, and credential
// headers in failed steps' requests and responses. It masks the data before
// it is rendered, because JSON and XML escape quotes, backslashes and
// ampersands, and a secret containing one would no longer match in the
// rendered file.
func (r *Report) Mask(m *mask.Masker) {
	r.Name = m.String(r.Name)
	r.Description = m.String(r.Description)
	if r.Outputs != nil {
		r.Outputs = m.Data(r.Outputs).(map[string]any)
	}
	for i := range r.Jobs {
		job := &r.Jobs[i]
		job.Name = m.String(job.Name)
		job.RepeatTest.mask(m)
		job.BaselineTest.mask(m)
		for j := range job.Steps {
			job.Steps[j].mask(m)
		}
	}
}

// The mask methods hide secrets in their part of the report, for Mask. One
// of a part that is nil does nothing.

func (rt *RepeatTest) mask(m *mask.Masker) {
	if rt == nil {
		return
	}
	rt.Test = m.String(rt.Test)
	if rt.Failure != nil {
		rt.Failure.Message = m.String(rt.Failure.Message)
	}
}

func (st *Step) mask(m *mask.Masker) {
	st.Name = m.String(st.Name)
	st.Test = m.String(st.Test)
	st.Echo = m.String(st.Echo)
	st.Failure.mask(m)
	if st.Response != nil {
		st.Response = m.Response(st.Response)
	}
	maskStrings(m, st.Volatile)
	st.Baseline.mask(m)
	st.Mutation.mask(m)
}

func (f *Failure) mask(m *mask.Masker) {
	if f == nil {
		return
	}
	f.Message = m.String(f.Message)
	f.Request = m.Map(f.Request)
	f.Response = m.Map(f.Response)
	for i := range f.Violations {
		v := &f.Violations[i]
		v.Field = m.String(v.Field)
		v.Reason = m.String(v.Reason)
		v.Message = m.String(v.Message)
	}
}

func (c *ResponseComparison) mask(m *mask.Masker) {
	if c == nil {
		return
	}
	for i := range c.Differences {
		d := &c.Differences[i]
		d.Path = m.String(d.Path)
		d.Change = m.String(d.Change)
	}
}

func (mu *Mutation) mask(m *mask.Masker) {
	if mu == nil {
		return
	}
	for i := range mu.Survivors {
		s := &mu.Survivors[i]
		s.Path = m.String(s.Path)
		s.Change = m.String(s.Change)
	}
	maskStrings(m, mu.Unread)
}

// maskStrings hides secrets in each of list, in place.
func maskStrings(m *mask.Masker, list []string) {
	for i := range list {
		list[i] = m.String(list[i])
	}
}

// DropResponses leaves out the responses of the steps, and their places
// that differed from run to run: they are written only when a run records
// them.
func (r *Report) DropResponses() {
	for i := range r.Jobs {
		for j := range r.Jobs[i].Steps {
			r.Jobs[i].Steps[j].Response = nil
			r.Jobs[i].Steps[j].Volatile = nil
		}
	}
}

// WriteJSON writes the report as indented JSON.
func (r *Report) WriteJSON(w io.Writer) error {
	// Responses are full of HTML and comparisons; the report is not embedded
	// in a page, so keep <, > and & readable.
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// Write renders the report in the target's format and writes it to the
// target's path, creating parent directories as needed.
func (r *Report) Write(t Target) error {
	f, ok := formats[t.Format]
	if !ok {
		return fmt.Errorf("unknown report format: %s", t.Format)
	}
	return f.writer.write(r, t.Path)
}

// failureDetail renders a failure as plain text for formats that embed it in
// a text block: the test, the message, then the request and response.
func failureDetail(st Step) string {
	var b strings.Builder
	if st.Test != "" {
		fmt.Fprintf(&b, "test: %s\n", st.Test)
	}
	if st.Repeat != nil {
		fmt.Fprintf(&b, "repeat: %d/%d succeeded\n", st.Repeat.Success, st.Repeat.Total)
	}
	if st.Failure == nil {
		return b.String()
	}
	fmt.Fprintf(&b, "%s: %s\n", st.Failure.Kind, st.Failure.Message)
	for _, v := range st.Failure.Violations {
		fmt.Fprintf(&b, "- %s\n", v)
	}
	if st.Failure.Request != nil {
		fmt.Fprintf(&b, "\nrequest:\n%s\n", indentJSON(st.Failure.Request))
	}
	if st.Failure.Response != nil {
		fmt.Fprintf(&b, "\nresponse:\n%s\n", indentJSON(st.Failure.Response))
	}
	return b.String()
}

func indentJSON(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("%v", v)
	}
	return strings.TrimRight(b.String(), "\n")
}

func msToSec(ms int64) float64 {
	return float64(ms) / 1000
}

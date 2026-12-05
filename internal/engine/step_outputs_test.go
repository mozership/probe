package engine

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/outcome"
)

func TestSaveOutputsWarnsAboutTakenName(t *testing.T) {
	// A later step without an id publishing a name already taken gets a
	// warning, not an error-labelled message, as its value cannot be read.
	errOut := new(bytes.Buffer)
	printer := NewPrinter(false)
	printer.SetErr(errOut)
	jCtx := &JobContext{
		runEnv: &runEnv{
			Printer: printer,
		},
		Outputs: NewOutputs(),
	}
	_ = jCtx.Outputs.Set("first", map[string]any{"token": "one"})

	st := &stepRun{Step: &Step{Outputs: map[string]string{"token": "res.v"}}, expr: &expr.Expr{}}
	st.ctx = StepContext{Res: map[string]any{"v": "two"}}
	st.saveOutputs(jCtx)

	out := errOut.String()
	if !strings.Contains(out, "[WARN]") || strings.Contains(out, "Error:") {
		t.Errorf("output = %q, want a warning and no error", out)
	}

	// One with an id is read through it, and is not warned of.
	errOut.Reset()
	st = &stepRun{Step: &Step{ID: "third", Outputs: map[string]string{"token": "res.v"}}, expr: &expr.Expr{}}
	st.ctx = StepContext{Res: map[string]any{"v": "three"}}
	st.saveOutputs(jCtx)
	if out := errOut.String(); out != "" {
		t.Errorf("output = %q, want none for a step read through its id", out)
	}
}

// An output that cannot be evaluated is told of and left out, and the
// others of the step are saved.
func TestSaveOutputs_SkipsOneThatCannotBeEvaluated(t *testing.T) {
	printer := newBufferPrinter()
	jCtx := &JobContext{runEnv: &runEnv{Printer: printer}, Outputs: NewOutputs()}
	st := &stepRun{Step: &Step{ID: "login", Outputs: map[string]string{"bad": "nosuch(1)", "token": "res.v"}}, expr: &expr.Expr{}}
	st.ctx = StepContext{Res: map[string]any{"v": "abc"}}

	st.saveOutputs(jCtx)

	if out := printer.Err().(*bytes.Buffer).String(); !strings.Contains(out, "output 'bad' evaluation error: ") {
		t.Errorf("output = %q, want the error of the output", out)
	}
	got, ok := jCtx.Outputs.GetAll()["login"].(map[string]any)
	if !ok {
		t.Fatalf("outputs = %v, want the step's", jCtx.Outputs.GetAll())
	}
	if got["token"] != "abc" {
		t.Errorf("token = %v, want abc", got["token"])
	}
	if _, ok := got["bad"]; ok {
		t.Errorf("outputs = %v, want bad left out", got)
	}
}

// The test and echo of a step read its outputs as the steps after it do,
// through its id or, for a step without one, by their names.
func TestWorkflow_TestAndEchoReadOutputsOfTheirStep(t *testing.T) {
	runner := newMockRunner()
	runner.SetResult("login", map[string]any{"res": map[string]any{"token": "abc"}, "status": 0})
	runner.SetResult("start", map[string]any{"res": map[string]any{"pid": 42}, "status": 0})
	printer := newBufferPrinter()
	w := &Workflow{
		Name: "outputs",
		Jobs: []Job{
			{ID: "j", Name: "J", Steps: []*Step{
				{ID: "login", Name: "Login", Uses: "login", Outputs: map[string]string{"token": "res.token"},
					Test: "outputs.login.token == 'abc'", Echo: "token={{outputs.login.token}}"},
				{Name: "Start", Uses: "start", Outputs: map[string]string{"pid": "res.pid"},
					Test: "outputs.pid == 42"},
			}},
		},
		printer: printer,
	}
	if err := w.Start(Config{ActionRunner: runner}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if w.exitStatus != ExitOK {
		t.Errorf("exit status = %d, want %d: the test did not read the step's outputs", w.exitStatus, ExitOK)
	}
	if out := printer.Out().(*bytes.Buffer).String(); !strings.Contains(out, "token=abc") {
		t.Errorf("output = %q, want the echo of the step's output", out)
	}
}

// The test of each attempt of a retried step reads the outputs of that
// attempt, and the step goes on to the next attempt only when it fails.
func TestWorkflow_RetriedTestReadsOutputsOfItsAttempt(t *testing.T) {
	calls := 0
	runner := &callCountingRunner{
		callCount: &calls,
		resultFunc: func(count int) map[string]any {
			return map[string]any{"res": map[string]any{"n": count}, "status": 0}
		},
	}
	w := &Workflow{
		Name: "outputs",
		Jobs: []Job{
			{ID: "j", Name: "J", Steps: []*Step{
				{ID: "poll", Name: "Poll", Uses: "poll", Outputs: map[string]string{"n": "res.n"},
					Test:  "outputs.poll.n == 2",
					Retry: &StepRetry{MaxAttempts: 3, Interval: Interval{Duration: time.Millisecond}}},
				{Name: "Read", Uses: "poll", Test: "outputs.poll.n == 2"},
			}},
		},
		printer: newBufferPrinter(),
	}
	if err := w.Start(Config{ActionRunner: runner}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if w.exitStatus != ExitOK {
		t.Errorf("exit status = %d, want %d", w.exitStatus, ExitOK)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 2 attempts of Poll and 1 of Read", calls)
	}
}

// The outputs of each attempt are evaluated against what the step read
// before it ran, not against the outputs an earlier attempt's test read.
func TestWorkflow_RetriedOutputsDoNotReadAnEarlierAttempt(t *testing.T) {
	calls := 0
	runner := &callCountingRunner{
		callCount: &calls,
		resultFunc: func(count int) map[string]any {
			return map[string]any{"res": map[string]any{"n": count}, "status": 0}
		},
	}
	w := &Workflow{
		Name: "outputs",
		Jobs: []Job{
			{ID: "j", Name: "J", Steps: []*Step{
				{ID: "poll", Name: "Poll", Uses: "poll", Outputs: map[string]string{"seen": "len(outputs)"},
					Test:  "res.n == 2 && outputs.poll.seen == 0",
					Retry: &StepRetry{MaxAttempts: 3, Interval: Interval{Duration: time.Millisecond}}},
			}},
		},
		printer: newBufferPrinter(),
	}
	if err := w.Start(Config{ActionRunner: runner}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if w.exitStatus != ExitOK || calls != 2 {
		t.Errorf("exit status = %d after %d calls, want %d after 2", w.exitStatus, calls, ExitOK)
	}
}

// The outputs an attempt's test read are the ones published, not evaluated
// again, so that a value that changes on each evaluation is the one tested.
func TestSaveOutputs_PublishesTheOutputsTheTestRead(t *testing.T) {
	jCtx := &JobContext{runEnv: &runEnv{Printer: newBufferPrinter()}, Outputs: NewOutputs()}
	st := &stepRun{Step: &Step{ID: "s", Outputs: map[string]string{"r": "random_str(32)", "bad": "nosuch(1)"}}, expr: &expr.Expr{}}

	restore := st.previewOutputs(jCtx)
	tested := st.ctx.Outputs["s"].(map[string]any)["r"]
	restore()
	st.saveOutputs(jCtx)

	got, _ := stepOutputs(jCtx.Outputs, "s")
	if got["r"] != tested {
		t.Errorf("published r = %v, want %v, the value the test read", got["r"], tested)
	}
	errs := jCtx.Printer.Err().(*bytes.Buffer).String()
	if n := strings.Count(errs, "output 'bad' evaluation error"); n != 1 {
		t.Errorf("errors = %q, want the error of bad told once", errs)
	}
}

// A retried step that runs to its end publishes the outputs its last
// attempt's test read, though the step takes in that attempt's result
// again once the retries are over.
func TestStepRun_PublishesTheOutputsItsLastAttemptRead(t *testing.T) {
	calls := 0
	runner := &callCountingRunner{result: map[string]any{"res": map[string]any{"code": 200}}, callCount: &calls}
	rs := outcome.New()
	rs.Jobs["j"] = &outcome.Job{JobName: "j", JobID: "j"}
	jCtx := &JobContext{
		runEnv:       &runEnv{Config: Config{ActionRunner: runner}, Printer: newBufferPrinter(), Outcome: rs},
		CurrentJobID: "j",
		Outputs:      NewOutputs(),
	}
	st := newStepRun(&Step{ID: "s", Name: "S", Uses: "a", Outputs: map[string]string{"r": "random_str(32)"},
		Test: "res.code == 200", Retry: &StepRetry{MaxAttempts: 2, Interval: Interval{Duration: time.Millisecond}}}, nil)

	st.bindContext(*jCtx, nil)
	st.run(jCtx)

	if st.evaluated == nil {
		t.Fatal("the outputs the last attempt's test read were dropped")
	}
	got, _ := stepOutputs(jCtx.Outputs, "s")
	if got["r"] != st.evaluated.values["r"] {
		t.Errorf("published r = %v, want %v, the value the test read", got["r"], st.evaluated.values["r"])
	}
}

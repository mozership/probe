package engine

import (
	"errors"
	"fmt"
	"testing"

	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/outcome"
)

func TestStep_createSkippedStepResult(t *testing.T) {
	step := &stepRun{
		Step: &Step{
			Wait: "2s",
		},
		idx: 1,
	}
	jCtx := &JobContext{
		runEnv: &runEnv{},
	}
	name := "Test Step"

	result := step.createSkippedStepResult(name, jCtx)

	if result.Index != 1 {
		t.Errorf("Index = %v, want %v", result.Index, 1)
	}
	// The result holds the name alone; the report marks it as skipped.
	if result.Name != "Test Step" {
		t.Errorf("Name = %v, want %v", result.Name, "Test Step")
	}
	if result.Status != outcome.StatusSkipped {
		t.Errorf("Status = %v, want %v", result.Status, outcome.StatusSkipped)
	}
	if result.WaitTime != "2s" {
		t.Errorf("WaitTime = %v, want %v", result.WaitTime, "2s")
	}
	if result.HasTest != false {
		t.Errorf("HasTest = %v, want %v", result.HasTest, false)
	}
	if result.RepeatCounter != nil {
		t.Errorf("RepeatCounter should be nil for non-repeat step, got %v", result.RepeatCounter)
	}
}

func TestStep_createStepResult_Timing(t *testing.T) {
	step := &stepRun{
		Step: &Step{
			Test: "res.status == 200",
			Echo: "Hello World",
			Wait: "1s",
		},
		idx:  1,
		expr: &expr.Expr{},
		ctx: StepContext{
			Res: map[string]any{"status": 200},
			RT: ResponseTime{
				Duration: "250ms",
				Sec:      0.25,
			},
		},
	}
	jCtx := &JobContext{
		runEnv: &runEnv{
			Config:  Config{Timing: true},
			Printer: newBufferPrinter(),
		},
	}

	result := step.createStepResult("Test Step", jCtx, step.verdict(jCtx))

	if result.RT != "250ms" {
		t.Errorf("RT = %v, want %v", result.RT, "250ms")
	}
	if result.RTSec != 0.25 {
		t.Errorf("RTSec = %v, want %v", result.RTSec, 0.25)
	}
	if result.Echo != "Hello World" || !result.HasEcho {
		t.Errorf("Echo = %q (HasEcho %v), want the echo as it is", result.Echo, result.HasEcho)
	}
	if result.RepeatCounter != nil {
		t.Errorf("RepeatCounter = %v, want nil", result.RepeatCounter)
	}
}

func TestStep_createFailedStepResult(t *testing.T) {
	testErr := fmt.Errorf("test error message")
	step := &stepRun{
		Step: &Step{
			Test: "res.code == 200",
			Wait: "3s",
		},
		idx: 2,
		err: testErr,
		ctx: StepContext{
			RT: ResponseTime{
				Duration: "500ms",
				Sec:      0.5,
			},
			Res: map[string]any{"report": "HTTP error occurred"},
		},
	}
	jCtx := &JobContext{
		runEnv: &runEnv{
			Config: Config{Timing: true},
		},
	}
	name := "Failed Step"

	result := step.createFailedStepResult(name, jCtx)

	if result.Index != 2 {
		t.Errorf("Index = %v, want %v", result.Index, 2)
	}
	if result.Name != "Failed Step" {
		t.Errorf("Name = %v, want %v", result.Name, "Failed Step")
	}
	if result.Status != outcome.StatusError {
		t.Errorf("Status = %v, want %v", result.Status, outcome.StatusError)
	}
	if result.WaitTime != "3s" {
		t.Errorf("WaitTime = %v, want %v", result.WaitTime, "3s")
	}
	if result.HasTest != true {
		t.Errorf("HasTest = %v, want %v", result.HasTest, true)
	}
	if result.RT != "500ms" {
		t.Errorf("RT = %v, want %v", result.RT, "500ms")
	}
	if result.RTSec != 0.5 {
		t.Errorf("RTSec = %v, want %v", result.RTSec, 0.5)
	}
	if result.Report != "HTTP error occurred" {
		t.Errorf("Report = %v, want %v", result.Report, "HTTP error occurred")
	}
	if result.Failure == nil || result.Failure.Message != "test error message" {
		t.Errorf("Failure = %+v, want the error", result.Failure)
	}
	if out := failureTextOf(result.Failure, result.Test); out != "       test error message\n" {
		t.Errorf("failure text = %q, want %q", out, "       test error message\n")
	}
	if result.RepeatCounter != nil {
		t.Errorf("RepeatCounter should be nil for non-repeat step, got %v", result.RepeatCounter)
	}
}

// Creating the result of a failed step only reads what the check left: it
// neither fails the job nor records the failure, which verdict has done.
func TestStep_createStepResult_ChangesNothing(t *testing.T) {
	failure := &outcome.Failure{Kind: outcome.FailureAssertion, Message: "test evaluated to false"}
	st := &stepRun{Step: &Step{Test: "res.code == 1"}, expr: &expr.Expr{}, ctx: StepContext{Res: map[string]any{"code": 0}}, failure: failure}
	jCtx := &JobContext{
		runEnv: &runEnv{
			Printer: newBufferPrinter(),
			Outcome: outcome.New(),
		},
	}

	result := st.createStepResult("Check", jCtx, outcome.StatusError)
	if result.Status != outcome.StatusError || result.Failure != failure {
		t.Errorf("result = %+v, want the status it was given and the failure the check left", result)
	}
	if jCtx.Failed {
		t.Error("Failed = true, want the job left as it was")
	}
	for _, kind := range []string{
		outcome.FailureAssertion, outcome.FailureTestError, outcome.FailureTestType,
		outcome.FailureAction, outcome.FailureTemplate, outcome.FailureContractResponse,
		outcome.FailureContractRequest, outcome.FailureRefused, failureConfig,
	} {
		if jCtx.Outcome.HasFailure(kind) {
			t.Errorf("a failure of kind %q is recorded, want none", kind)
		}
	}

	passed := st.createStepResult("Check", jCtx, outcome.StatusSuccess)
	if passed.Failure != nil {
		t.Errorf("result = %+v, want no failure on a step that passed", passed)
	}
}

// A step that failed before its test could run is told to have a test as
// one that ran is: by what checks it, an action that needs no check among
// them.
func TestStep_createFailedStepResult_HasTestAsARunStepHas(t *testing.T) {
	tests := []struct {
		name string
		st   *Step
		want bool
	}{
		{name: "with a test", st: &Step{Uses: "http", Test: "true"}, want: true},
		{name: "of an action that needs no check", st: &Step{Uses: "hello"}, want: true},
		{name: "unchecked", st: &Step{Uses: "http"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &stepRun{Step: tt.st, expr: &expr.Expr{}, err: errors.New("boom")}
			jCtx := &JobContext{runEnv: &runEnv{Config: Config{NeedsNoCheck: []string{"hello"}}}}

			failed := st.createFailedStepResult("Step", jCtx)
			ran := st.createStepResult("Step", jCtx, outcome.StatusSuccess)
			if failed.HasTest != tt.want || ran.HasTest != tt.want {
				t.Errorf("HasTest = %v failed and %v run, want %v", failed.HasTest, ran.HasTest, tt.want)
			}
		})
	}
}

func TestStep_createFailedStepResult_NoTest(t *testing.T) {
	step := &stepRun{
		Step: &Step{
			// No Test field
		},
		idx: 1,
		ctx: StepContext{},
	}
	jCtx := &JobContext{
		runEnv: &runEnv{},
	}
	name := "No Test Step"

	result := step.createFailedStepResult(name, jCtx)

	if result.HasTest != false {
		t.Errorf("HasTest = %v, want %v", result.HasTest, false)
	}
	if result.Failure != nil {
		t.Errorf("Failure = %+v, want none without an error", result.Failure)
	}
}

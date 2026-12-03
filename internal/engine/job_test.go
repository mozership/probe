package engine

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/display"
	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/sdk"
)

func TestJob_validateSteps(t *testing.T) {
	tests := []struct {
		name      string
		steps     []*Step
		expectErr bool
		errMsg    string
	}{
		{
			name: "valid steps without outputs",
			steps: []*Step{
				{Name: "Step 1", Uses: "echo"},
				{Name: "Step 2", Uses: "echo"},
			},
			expectErr: false,
		},
		{
			name: "valid steps with results and id",
			steps: []*Step{
				{ID: "auth_step", Name: "Auth", Uses: "http", Outputs: map[string]string{"token": "{{ res.body.token }}"}},
				{Name: "Simple step", Uses: "echo"},
			},
			expectErr: false,
		},
		{
			// Its outputs are read by their names alone.
			name: "valid: outputs without id",
			steps: []*Step{
				{Name: "Step with outputs but no id", Uses: "http", Outputs: map[string]string{"data": "res.body"}},
			},
			expectErr: false,
		},
		{
			name: "invalid step id format - uppercase",
			steps: []*Step{
				{ID: "Auth_Step", Name: "Auth", Uses: "http", Outputs: map[string]string{"token": "{{ res.body.token }}"}},
			},
			expectErr: true,
			errMsg:    "invalid step ID 'Auth_Step' - only [a-z0-9_-] characters are allowed",
		},
		{
			name: "invalid step id format - special chars",
			steps: []*Step{
				{ID: "auth@step", Name: "Auth", Uses: "http", Outputs: map[string]string{"token": "{{ res.body.token }}"}},
			},
			expectErr: true,
			errMsg:    "invalid step ID 'auth@step' - only [a-z0-9_-] characters are allowed",
		},
		{
			name: "duplicate step ids",
			steps: []*Step{
				{ID: "auth_step", Name: "Auth 1", Uses: "http", Outputs: map[string]string{"token": "{{ res.body.token }}"}},
				{ID: "auth_step", Name: "Auth 2", Uses: "http", Outputs: map[string]string{"data": "{{ res.body.data }}"}},
			},
			expectErr: true,
			errMsg:    "duplicate step ID 'auth_step'",
		},
		{
			name: "valid step ids with allowed characters",
			steps: []*Step{
				{ID: "step_1", Name: "Step 1", Uses: "http", Outputs: map[string]string{"data": "{{ res.body }}"}},
				{ID: "step-2", Name: "Step 2", Uses: "http", Outputs: map[string]string{"result": "{{ res.status }}"}},
				{ID: "step3", Name: "Step 3", Uses: "http", Outputs: map[string]string{"count": "{{ res.body.count }}"}},
			},
			expectErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := &Job{
				Name:  "Test Job",
				Steps: tt.steps,
			}

			err := job.validateSteps()

			if tt.expectErr {
				if err == nil {
					t.Errorf("validateSteps() expected error but got none")
				} else if tt.errMsg != "" && err.Error() != "" {
					// Check if error message contains expected substring
					if len(tt.errMsg) > 0 {
						errorStr := err.Error()
						found := false
						// Simple substring check
						for i := 0; i <= len(errorStr)-len(tt.errMsg); i++ {
							if errorStr[i:i+len(tt.errMsg)] == tt.errMsg {
								found = true
								break
							}
						}
						if !found {
							t.Errorf("validateSteps() error = %v, want error containing %v", err, tt.errMsg)
						}
					}
				}
			} else {
				if err != nil {
					t.Errorf("validateSteps() unexpected error: %v", err)
				}
			}
		})
	}
}

func TestIsValidStepID(t *testing.T) {
	tests := []struct {
		name     string
		id       string
		expected bool
	}{
		{
			name:     "valid lowercase letters",
			id:       "auth",
			expected: true,
		},
		{
			name:     "valid with numbers",
			id:       "step1",
			expected: true,
		},
		{
			name:     "valid with underscores",
			id:       "auth_step",
			expected: true,
		},
		{
			name:     "valid with hyphens",
			id:       "auth-step",
			expected: true,
		},
		{
			name:     "valid mixed",
			id:       "auth_step-1",
			expected: true,
		},
		{
			name:     "invalid uppercase",
			id:       "Auth",
			expected: false,
		},
		{
			name:     "invalid special chars",
			id:       "auth@step",
			expected: false,
		},
		{
			name:     "invalid spaces",
			id:       "auth step",
			expected: false,
		},
		{
			name:     "invalid dots",
			id:       "auth.step",
			expected: false,
		},
		{
			name:     "empty string",
			id:       "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isValidStepID(tt.id)
			if result != tt.expected {
				t.Errorf("isValidStepID(%q) = %v, want %v", tt.id, result, tt.expected)
			}
		})
	}
}

func TestJob_shouldSkip(t *testing.T) {
	tests := []struct {
		name     string
		skipIf   string
		vars     map[string]any
		expected bool
	}{
		{
			name:     "empty skipif",
			skipIf:   "",
			expected: false,
		},
		{
			name:     "skipif true",
			skipIf:   "true",
			expected: true,
		},
		{
			name:     "skipif false",
			skipIf:   "false",
			expected: false,
		},
		{
			name:     "skipif with variable true",
			skipIf:   "vars.skip_job",
			vars:     map[string]any{"skip_job": true},
			expected: true,
		},
		{
			name:     "skipif with variable false",
			skipIf:   "vars.skip_job",
			vars:     map[string]any{"skip_job": false},
			expected: false,
		},
		{
			name:     "skipif with expression",
			skipIf:   `vars.env == "test"`,
			vars:     map[string]any{"env": "test"},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := &Job{
				Name:   "Test Job",
				SkipIf: tt.skipIf,
			}

			ctx := JobContext{
				runEnv: &runEnv{
					Printer: newBufferPrinter(),
				},
				Vars:    tt.vars,
				Outputs: NewOutputs(),
			}

			ev := &expr.Expr{}
			result := job.shouldSkip(ev, ctx)

			if result != tt.expected {
				t.Errorf("shouldSkip() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// A list in the defaults is given to each step as a copy, so that a step
// that changes its own, or a map in it, leaves the others' as they were.
func TestMergeDefaults_ListsAreNotShared(t *testing.T) {
	defaults := map[string]any{"args": []any{"-v", map[string]any{"name": "a"}, []any{1}}}
	first, second := map[string]any{}, map[string]any{}
	mergeDefaults(first, defaults)
	mergeDefaults(second, defaults)

	args := first["args"].([]any)
	args[0] = "-q"
	args[1].(map[string]any)["name"] = "b"
	args[2].([]any)[0] = 2

	want := []any{"-v", map[string]any{"name": "a"}, []any{1}}
	if !reflect.DeepEqual(second["args"], want) {
		t.Errorf("second args = %v, want %v", second["args"], want)
	}
	if !reflect.DeepEqual(defaults["args"], want) {
		t.Errorf("defaults = %v, want %v", defaults["args"], want)
	}
}

func TestJob_shouldSkip_errorHandling(t *testing.T) {
	tests := []struct {
		name     string
		skipIf   string
		expected bool
	}{
		{
			name:     "invalid expression",
			skipIf:   "invalid syntax ===",
			expected: false, // Should not skip on error
		},
		{
			name:     "non-boolean result",
			skipIf:   `"string_value"`,
			expected: false, // Should not skip on type error
		},
		{
			name:     "undefined variable",
			skipIf:   "vars.undefined_var",
			expected: false, // Should not skip on evaluation error
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := &Job{
				Name:   "Test Job",
				SkipIf: tt.skipIf,
			}

			ctx := JobContext{
				runEnv: &runEnv{
					Printer: newBufferPrinter(),
				},
				Vars:    map[string]any{},
				Outputs: NewOutputs(),
			}

			ev := &expr.Expr{}
			result := job.shouldSkip(ev, ctx)

			if result != tt.expected {
				t.Errorf("shouldSkip() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestJob_handleSkip(t *testing.T) {
	job := &Job{
		ID:   "test-job",
		Name: "Test Job",
	}

	// Create a result with the job entry
	result := outcome.New()
	jobResult := &outcome.Job{
		JobID:   "test-job",
		JobName: "Test Job",
		Status:  outcome.StatusSuccess,
	}
	result.Jobs["test-job"] = jobResult

	ctx := JobContext{
		runEnv: &runEnv{
			Outcome: result,
			Printer: newBufferPrinter(),
			Config:  Config{Verbose: false},
		},
	}

	// Call handleSkip
	job.handleSkip(ctx)

	// Verify the job was marked as skipped
	if jobResult.Status != outcome.StatusSkipped {
		t.Errorf("Expected job status to be StatusSkipped, got %v", jobResult.Status)
	}

	if !jobResult.Succeeded() {
		t.Errorf("Expected skipped job to be marked as successful")
	}
}

func TestJob_RunStandalone_Success(t *testing.T) {
	// Test with empty steps - should succeed but with no actual work
	job := &Job{
		Name:  "Empty Test Job",
		Steps: []*Step{},
	}

	vars := map[string]any{"test_var": "test_value"}
	printer := newBufferPrinter()
	run := job.RunStandalone(vars, printer, "test-job", "")

	// Empty job should succeed
	if !run.Success {
		t.Errorf("Expected empty job to succeed, but it failed with error: %v", run.Err)
	}

	if run.Outputs == nil {
		t.Errorf("Expected outputs to be non-nil")
	}

	// Report may be empty for jobs with no steps
	if run.Report == "" && len(job.Steps) > 0 {
		t.Errorf("Expected non-empty report for job with steps")
	}

	if run.Duration <= 0 {
		t.Errorf("Expected positive duration, got: %v", run.Duration)
	}
}

func TestJob_RunStandalone_Failure(t *testing.T) {
	// Test with step that returns error via the mock runner
	mock := newMockRunner()
	testErr := fmt.Errorf("mock action execution failed")
	mock.SetError("failing-action", testErr)

	job := &Job{
		Name: "Failed Test Job",
		Steps: []*Step{
			{
				Name: "Failing Step",
				Uses: "failing-action",
				With: map[string]any{},
			},
		},
	}

	vars := map[string]any{"test_var": "test_value"}
	printer := newBufferPrinter()
	run := job.RunStandalone(vars, printer, "test-job", "", WithActionRunner(mock))

	// Job with a failing action should fail
	if run.Success {
		t.Errorf("Expected job with failing action to fail, but it succeeded")
	}

	// A step that fails is no error of the job, which ran as written.
	if run.Err != nil {
		t.Errorf("Expected no error for a job whose step failed, got: %v", run.Err)
	}

	if run.Outputs == nil {
		t.Errorf("Expected outputs to be non-nil even for failed job")
	}

	if run.Duration <= 0 {
		t.Errorf("Expected positive duration, got: %v", run.Duration)
	}

	// The step's result tells the action's error, as it is.
	if !strings.Contains(run.Report, "mock action execution failed") {
		t.Errorf("Expected the report to contain the action's error, but got: %s", run.Report)
	}

	// Outside a verbose run the error is not also told as it happens.
	if errBuffer, ok := printer.Err().(*bytes.Buffer); ok {
		if errBuffer.Len() != 0 {
			t.Errorf("Expected no error output while the job ran, but got: %s", errBuffer.String())
		}
	} else {
		t.Errorf("Expected printer.Err() to be *bytes.Buffer, but got %T", printer.Err())
	}
}

func TestJob_RunStandalone_Parameters(t *testing.T) {
	// Test that the function accepts and handles parameters correctly
	job := &Job{
		Name:  "Parameter Test Job",
		Steps: []*Step{}, // Empty steps to avoid plugin issues
	}

	tests := []struct {
		name    string
		vars    map[string]any
		verbose bool
		jobID   string
	}{
		{
			name:    "with variables",
			vars:    map[string]any{"key1": "value1", "key2": 123},
			verbose: true,
			jobID:   "test-job-1",
		},
		{
			name:    "empty variables",
			vars:    map[string]any{},
			verbose: false,
			jobID:   "test-job-2",
		},
		{
			name:    "nil variables",
			vars:    nil,
			verbose: true,
			jobID:   "test-job-3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			printer := newBufferPrinter()
			printer.SetVerbose(tt.verbose)
			run := job.RunStandalone(tt.vars, printer, tt.jobID, "")

			// Empty job should succeed regardless of parameters
			if !run.Success {
				t.Errorf("Expected job to succeed with parameters %v, but failed: %v", tt.vars, run.Err)
			}

			if run.Outputs == nil {
				t.Errorf("Expected non-nil outputs")
			}

			if run.Duration <= 0 {
				t.Errorf("Expected positive duration")
			}

			// Basic type checks - Report may be empty for jobs with no steps
			if run.Report == "" && len(job.Steps) > 0 {
				t.Errorf("Expected non-empty report for job with steps")
			}

			if run.Err != nil {
				t.Errorf("Expected no error for successful job, got: %v", run.Err)
			}
		})
	}
}

// A job run outside a workflow, as an embedded one is, hides the credentials
// its steps pass to actions, as a workflow does.
func TestJob_RunStandalone_HidesCredentials(t *testing.T) {
	step := &Step{
		Name: "login",
		Uses: "hello",
		With: map[string]any{"password": "inner-only-pass"},
		Test: "true",
	}
	job := &Job{Name: "embedded", Steps: []*Step{step}}

	printer := newBufferPrinter()
	if printer.Masker() != nil {
		t.Fatal("the printer already has a masker; the test needs one without")
	}
	job.RunStandalone(map[string]any{}, printer, "embedded", "", WithActionRunner(newMockRunner()))

	if got := printer.Masker().String("sent inner-only-pass"); got != "sent <redacted>" {
		t.Errorf("Masker().String() = %q, want the step's password hidden", got)
	}
}

func TestJob_ApplyDefaults(t *testing.T) {
	withHeaders := &Step{Uses: "http", With: map[string]any{
		"url":     "http://step",
		"headers": map[string]any{"accept": "text/plain"},
	}}
	// A step that sets no with of its own still gets the defaults.
	bare := &Step{Uses: "http"}
	other := &Step{Uses: "shell", With: map[string]any{"cmd": "true"}}

	job := &Job{
		Steps: []*Step{withHeaders, bare, other},
		Defaults: map[string]any{
			"http": map[string]any{
				"url":     "http://default",
				"timeout": "5s",
				"headers": map[string]any{"accept": "application/json", "user-agent": "probe"},
			},
		},
	}
	job.ApplyDefaults()

	want := map[string]any{
		"url":     "http://step",
		"timeout": "5s",
		"headers": map[string]any{"accept": "text/plain", "user-agent": "probe"},
	}
	if !reflect.DeepEqual(withHeaders.With, want) {
		t.Errorf("step with its own values: With = %v, want %v", withHeaders.With, want)
	}
	if bare.With["url"] != "http://default" || bare.With["timeout"] != "5s" {
		t.Errorf("step without with: With = %v, want the defaults", bare.With)
	}
	if !reflect.DeepEqual(other.With, map[string]any{"cmd": "true"}) {
		t.Errorf("step of another action: With = %v, want it untouched", other.With)
	}

	// Defaults that are not a map of objects are ignored.
	(&Job{Steps: []*Step{{Uses: "http"}}, Defaults: "nope"}).ApplyDefaults()
}

func TestJob_RunStandalone(t *testing.T) {
	passing := func() *Step {
		return &Step{Name: "ok", Uses: "hello", Test: "true"}
	}
	failing := func() *Step {
		return &Step{Name: "ng", Uses: "hello", Test: "false"}
	}

	tests := []struct {
		name        string
		steps       []*Step
		wantSuccess bool
		wantErr     string
	}{
		{name: "steps pass", steps: []*Step{passing()}, wantSuccess: true},
		{name: "a step fails", steps: []*Step{passing(), failing()}, wantSuccess: false},
		{name: "an invalid step", steps: []*Step{{ID: "Bad ID", Uses: "hello"}}, wantErr: "step validation failed"},
		{name: "an action that cannot be resolved", steps: []*Step{{Uses: "./no-such-action"}}, wantErr: "failed to resolve an external action"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := &Job{Name: "standalone", Steps: tt.steps}
			run := job.RunStandalone(map[string]any{}, newBufferPrinter(), "standalone", t.TempDir(), WithActionRunner(newMockRunner()))

			if tt.wantErr != "" {
				if run.Err == nil || !strings.Contains(run.Err.Error(), tt.wantErr) {
					t.Fatalf("Err = %v, want one containing %q", run.Err, tt.wantErr)
				}
				if run.Success {
					t.Error("Success = true for a job that could not run")
				}
				return
			}
			if run.Err != nil {
				t.Fatalf("Err = %v, want none: a failing step is not an error", run.Err)
			}
			if run.Success != tt.wantSuccess {
				t.Errorf("Success = %v, want %v", run.Success, tt.wantSuccess)
			}
		})
	}
}

// TestRunStandaloneTellsTheRun checks that a job run on its own is told the
// run WithRunID names, such as the run of the step that embeds it, or else a
// run of its own.
func TestRunStandaloneTellsTheRun(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts []StandaloneOption
	}{
		{name: "the run given", opts: []StandaloneOption{WithRunID("parent-run")}},
		{name: "a run of its own"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := newMockRunner()
			runner.SetResult("hello", map[string]any{"status": 0})
			job := &Job{Name: "embedded", Steps: []*Step{{Name: "s", Uses: "hello"}}}
			job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", "", append(tt.opts, WithActionRunner(runner))...)

			calls := runner.Calls["hello"]
			if len(calls) != 1 {
				t.Fatalf("calls = %v", calls)
			}
			got := calls[0].Step.RunID
			if len(tt.opts) > 0 && got != "parent-run" {
				t.Errorf("RunID = %q, want the run given", got)
			}
			if len(tt.opts) == 0 && len(got) != 16 {
				t.Errorf("RunID = %q, want a run of its own", got)
			}
		})
	}
}

// TestRunStandaloneAsksWithThePrompterGiven checks that the steps of a job
// run on its own ask with the Prompter WithPrompter gives, that of the step
// that embeds it, and with none without it.
func TestRunStandaloneAsksWithThePrompterGiven(t *testing.T) {
	given := &terminalPrompter{printer: newBufferPrinter(), terminal: lineTerminal{line: "123456"}}
	for _, tt := range []struct {
		name string
		opts []StandaloneOption
		want sdk.Prompter
	}{
		{name: "the prompter given", opts: []StandaloneOption{WithPrompter(given)}, want: given},
		{name: "none"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := newMockRunner()
			runner.SetResult("ssh", map[string]any{"status": 0})
			job := &Job{Name: "embedded", Steps: []*Step{{Name: "s", Uses: "ssh"}}}
			job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", "", append(tt.opts, WithActionRunner(runner))...)

			calls := runner.Calls["ssh"]
			if len(calls) != 1 {
				t.Fatalf("calls = %v", calls)
			}
			if calls[0].Prompter != tt.want {
				t.Errorf("Prompter = %v, want %v", calls[0].Prompter, tt.want)
			}
		})
	}
}

// TestRunStandaloneUnderAGuard checks that a job run on its own, as one the
// embedded action runs, keeps to the guard WithGuard gives it, so that a
// workflow cannot get round its guard by embedding a job.
func TestRunStandaloneUnderAGuard(t *testing.T) {
	guard := sdk.Guard{ReadOnly: true, Keeps: map[string][]string{"hello": {sdk.KindReadOnly, sdk.KindAllowHost}}}
	dir := t.TempDir()
	// Two local actions: one whose action.yml says it keeps to read-only,
	// and one that says nothing. Neither executable exists, so fetching one
	// would fail the job.
	for name, guardLine := range map[string]string{"declared": "guard: [read-only]\n", "silent": ""} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := "name: " + name + "\n" + guardLine + "runs:\n  using: binary\n  path: missing\n"
		if err := os.WriteFile(filepath.Join(dir, name, "action.yml"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runner := newMockRunner()
	job := &Job{Name: "embedded", Steps: []*Step{
		{Name: "keeps", Uses: "hello", Test: "true"},
		{Name: "does not", Uses: "ssh", Test: "true"},
		// An external action that declares no guard is refused without its
		// executable being fetched.
		{Name: "silent", Uses: "./silent", Test: "true"},
	}}
	run := job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", dir, WithGuard(guard), WithActionRunner(runner))

	if run.Err != nil {
		t.Fatalf("Err = %v, want none", run.Err)
	}
	if run.Success {
		t.Error("Success = true, want the refused steps to fail the job")
	}
	// The guard the steps run under holds what each external action of the
	// job declares, nothing for ./silent.
	calls := runner.Calls["hello"]
	if want := guard.WithKeeps("./silent", nil); len(calls) != 1 || !reflect.DeepEqual(calls[0].Guard, want) {
		t.Errorf("hello was called %v, want once under %+v", calls, want)
	}
	if n := len(runner.Calls["ssh"]) + len(runner.Calls["./silent"]); n != 0 {
		t.Errorf("the refused actions were run %d times, want none", n)
	}
	// The first refusal is told, so that the step that embeds the job is
	// refused as well.
	if run.Refused == nil || !strings.Contains(run.Refused.Reason, `step 1 "does not" of the embedded job: the action ssh does not keep to --read-only`) {
		t.Errorf("Refused = %+v, want the refusal of the ssh step", run.Refused)
	}
}

// TestRunStandaloneTakesTheActionAtItsWord checks that an external action
// whose action.yml declares the kinds of guard the run is under runs under
// it, and is told the guard with what it declared.
func TestRunStandaloneTakesTheActionAtItsWord(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "declared"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "declared", "probe-declared")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "name: declared\nguard: [read-only]\nruns:\n  using: binary\n  path: probe-declared\n"
	if err := os.WriteFile(filepath.Join(dir, "declared", "action.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	guard := sdk.Guard{ReadOnly: true}
	runner := newMockRunner()
	job := &Job{Name: "embedded", Steps: []*Step{{Name: "declared", Uses: "./declared", Test: "true"}}}
	run := job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", dir, WithGuard(guard), WithActionRunner(runner))

	if run.Err != nil || !run.Success {
		t.Fatalf("Err = %v, Success = %v; want the declared action to run", run.Err, run.Success)
	}
	calls := runner.Calls["./declared"]
	want := guard.WithKeeps("./declared", []string{sdk.KindReadOnly})
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Guard, want) {
		t.Errorf("./declared was called %v, want once under %+v", calls, want)
	}
}

// TestRunStandaloneReplacesAnInheritedDeclaration checks that a job run on
// its own does not take a declaration the guard it was given holds for the
// same uses: its ./silent is read from its own directory, and declares
// nothing, whatever ./silent declared where the guard came from.
func TestRunStandaloneReplacesAnInheritedDeclaration(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "silent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "silent", "action.yml"), []byte("name: silent\nruns:\n  using: binary\n  path: missing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	guard := sdk.Guard{ReadOnly: true, Keeps: map[string][]string{"./silent": {sdk.KindReadOnly}}}
	runner := newMockRunner()
	job := &Job{Name: "embedded", Steps: []*Step{{Name: "silent", Uses: "./silent", Test: "true"}}}
	run := job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", dir, WithGuard(guard), WithActionRunner(runner))

	if run.Err != nil {
		t.Fatalf("Err = %v, want none", run.Err)
	}
	if n := len(runner.Calls["./silent"]); n != 0 {
		t.Errorf("./silent was run %d times, want it refused", n)
	}
	if run.Refused == nil || !strings.Contains(run.Refused.Reason, "the action ./silent does not keep to --read-only") {
		t.Errorf("Refused = %+v, want the refusal of ./silent", run.Refused)
	}
}

// TestRunStandaloneNeedsNoCheck checks that a job run on its own passes a
// step without a test of an action WithNeedsNoCheck names, as a workflow
// does one Config.NeedsNoCheck names, and counts it as untested without.
func TestRunStandaloneNeedsNoCheck(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts []StandaloneOption
		want string
	}{
		{name: "told hello needs none", opts: []StandaloneOption{WithNeedsNoCheck([]string{"hello"})}, want: display.IconSuccess},
		{name: "told nothing", want: display.IconTriangle},
		{name: "told of another action", opts: []StandaloneOption{WithNeedsNoCheck([]string{"http"})}, want: display.IconTriangle},
	} {
		t.Run(tt.name, func(t *testing.T) {
			job := &Job{Name: "embedded", Steps: []*Step{{Name: "Greets", Uses: "hello"}}}
			run := job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", t.TempDir(), append(tt.opts, WithActionRunner(newMockRunner()))...)
			if !run.Success {
				t.Fatalf("Success = false, want a step without a test to fail nothing: %v", run.Err)
			}
			if !strings.Contains(run.Report, strings.TrimSpace(tt.want)+"  Greets") {
				t.Errorf("Report = %q, want the step marked %q", run.Report, strings.TrimSpace(tt.want))
			}
		})
	}
}

func TestRunStandaloneWithoutARefusal(t *testing.T) {
	runner := newMockRunner()
	job := &Job{Name: "embedded", Steps: []*Step{{Name: "fails", Uses: "hello", Test: "false"}}}
	run := job.RunStandalone(map[string]any{}, newBufferPrinter(), "embedded", t.TempDir(), WithActionRunner(runner))
	if run.Success || run.Refused != nil {
		t.Errorf("Success = %v, Refused = %+v; want a failure that is not a refusal", run.Success, run.Refused)
	}
}

// Running a job leaves it as written: each run evaluates the job's name and
// its steps anew, and what a run finds out is the run's alone.
func TestJob_RunLeavesTheJobAsWritten(t *testing.T) {
	runner := newMockRunner()
	runner.SetResult("hello", map[string]any{"status": 0, "res": map[string]any{"code": 200}, "rt": "10ms"})
	job := &Job{ID: "work", Name: "Work {{vars.n}}", Steps: []*Step{
		{Name: "Greet {{vars.n}}", Uses: "hello", Test: "res.code == 200"},
		{Uses: "hello", Iteration: Iteration{Entries: []map[string]any{{"x": 1}, {"x": 2}}}},
	}}
	written := &Job{Name: job.Name, Steps: []*Step{{}, {}}}
	for i, st := range job.Steps {
		*written.Steps[i] = *st
	}

	for _, n := range []int{1, 2} {
		printer := newBufferPrinter()
		printer.SetMasker(mask.New(nil, nil))
		result := outcome.New()
		result.Jobs[job.ID] = &outcome.Job{JobID: job.ID}
		failed, err := job.run(JobContext{
			runEnv: &runEnv{
				Config:  Config{ActionRunner: runner},
				Printer: printer,
				Outcome: result,
			},
			Vars:    map[string]any{"n": n},
			Outputs: NewOutputs(),
		})
		if err != nil || failed {
			t.Fatalf("run %d: failed = %v, err = %v", n, failed, err)
		}
		jr := result.Jobs[job.ID]
		if want := fmt.Sprintf("Work %d", n); jr.JobName != want {
			t.Errorf("run %d: job name = %q, want %q", n, jr.JobName, want)
		}
		if want := fmt.Sprintf("Greet %d", n); jr.StepResults[0].Name != want {
			t.Errorf("run %d: step name = %q, want %q", n, jr.StepResults[0].Name, want)
		}
		if jr.StepResults[1].Name != "Unknown Step" {
			t.Errorf("run %d: the name of a step without one = %q, want Unknown Step", n, jr.StepResults[1].Name)
		}
	}

	if job.Name != written.Name {
		t.Errorf("job name = %q, want it as written, %q", job.Name, written.Name)
	}
	for i, st := range job.Steps {
		if !reflect.DeepEqual(*st, *written.Steps[i]) {
			t.Errorf("step %d = %+v, want it as written, %+v", i, *st, *written.Steps[i])
		}
	}
}

// The refusal is read from the failure the step was refused with, not from
// a message that looks like one, and is found when it is wrapped.
func TestFirstRefusal(t *testing.T) {
	failure := func(err error) *outcome.Failure {
		return (&stepRun{Step: &Step{}, err: err}).errorFailure()
	}
	tests := []struct {
		name string
		jr   *outcome.Job
		want string
	}{
		{
			// The kind and the message of a refusal, without the refusal
			// itself, which reading the message would have taken for one.
			name: "none refused",
			jr:   &outcome.Job{StepResults: []outcome.Step{{Index: 0, Name: "a", Failure: &outcome.Failure{Kind: outcome.FailureRefused, Message: "refused: x"}}}},
		},
		{
			name: "the first of those refused",
			jr: &outcome.Job{StepResults: []outcome.Step{
				{Index: 0, Name: "a"},
				{Index: 1, Name: "b", Failure: failure(sdk.Refuse("the action ssh does not keep to --read-only"))},
				{Index: 2, Name: "c", Failure: failure(sdk.Refuse("the second"))},
			}},
			want: `step 1 "b" of the embedded job: the action ssh does not keep to --read-only`,
		},
		{
			name: "a refusal wrapped in another error",
			jr:   &outcome.Job{StepResults: []outcome.Step{{Index: 0, Name: "a", Failure: failure(fmt.Errorf("embedded: %w", sdk.Refuse("no network")))}}},
			want: `step 0 "a" of the embedded job: no network`,
		},
		{
			name: "a repeated step",
			jr:   &outcome.Job{StepResults: []outcome.Step{{Index: 0, Name: "a", RepeatCounter: &outcome.RepeatCounter{Failure: failure(sdk.Refuse("no network"))}}}},
			want: `step 0 "a" of the embedded job: no network`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := firstRefusal(tt.jr)
			if tt.want == "" {
				if got != nil {
					t.Errorf("firstRefusal() = %+v, want nil", got)
				}
				return
			}
			if got == nil || got.Reason != tt.want {
				t.Errorf("firstRefusal() = %+v, want %q", got, tt.want)
			}
		})
	}
}

// Each run of a repeated job with fail_fast starts over: a failure in one
// run does not skip the steps of the next.
func TestJob_FailFastStartsOverEachRun(t *testing.T) {
	failing := newMockRunner()
	failing.SetError("hello", errors.New("boom"))
	after := newMockRunner()
	job := &Job{ID: "work", Name: "Work", FailFast: true, Steps: []*Step{
		{Name: "Fails", Uses: "hello", SkipIf: "repeat_index == 1"},
		{Name: "After", Uses: "hello"},
	}}
	runner := stepRunners{byName: map[string]ActionRunner{"Fails": failing, "After": after}}

	for i := range 2 {
		printer := newBufferPrinter()
		printer.SetMasker(mask.New(nil, nil))
		result := outcome.New()
		result.Jobs[job.ID] = &outcome.Job{JobID: job.ID}
		failed, err := job.run(JobContext{
			runEnv: &runEnv{
				Config:  Config{ActionRunner: runner},
				Printer: printer,
				Outcome: result,
			},
			Outputs:       NewOutputs(),
			RepeatCurrent: i,
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := i == 0; failed != want {
			t.Errorf("run %d: failed = %v, want %v", i, failed, want)
		}
	}
	if got := len(after.Calls["hello"]); got != 1 {
		t.Errorf("the step after ran %d times, want once: in the run whose first step was skipped", got)
	}
}

// A step reads as job.failed whether a step before it in the run failed:
// one that shows a log only then is skipped when none did. A step does not
// see its own failure.
func TestJob_StepReadsWhetherAnEarlierStepFailed(t *testing.T) {
	tests := []struct {
		name     string
		test     string
		wantShow outcome.Status
	}{
		{name: "none failed", test: "true", wantShow: outcome.StatusSkipped},
		{name: "one failed", test: "!job.failed && false", wantShow: outcome.StatusSuccess},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := newMockRunner()
			job := &Job{ID: "work", Name: "Work", Steps: []*Step{
				{Name: "Check", Uses: "hello", Test: tt.test},
				{Name: "Show log", Uses: "hello", SkipIf: "!job.failed", Test: "job.failed"},
			}}
			printer := newBufferPrinter()
			printer.SetMasker(mask.New(nil, nil))
			result := outcome.New()
			result.Jobs[job.ID] = &outcome.Job{JobID: job.ID}
			if _, err := job.run(JobContext{
				runEnv: &runEnv{
					Config:  Config{ActionRunner: runner},
					Printer: printer,
					Outcome: result,
				},
				Outputs: NewOutputs(),
			}); err != nil {
				t.Fatal(err)
			}
			srs := result.Jobs[job.ID].StepResults
			if len(srs) != 2 {
				t.Fatalf("step results = %+v, want 2", srs)
			}
			if srs[1].Status != tt.wantShow {
				t.Errorf("Show log = %v, want %v", srs[1].Status, tt.wantShow)
			}
		})
	}
}

// An entry of an iteration that failed counts for the entries after it, and
// a step's own vars read job.failed too. Each run of a repeated job starts
// over, as a run is given a context of its own.
func TestJob_JobFailedAcrossEntriesAndRuns(t *testing.T) {
	job := &Job{ID: "work", Name: "Work", Steps: []*Step{
		{Name: "Entry {{vars.n}}", Uses: "hello", Test: "!job.failed && (vars.n != 1 || repeat_index != 0)",
			Iteration: Iteration{Entries: []map[string]any{{"n": 0}, {"n": 1}, {"n": 2}}}},
		{Name: "Show log", Uses: "hello", Vars: map[string]any{"seen": "{{ job.failed }}"}, SkipIf: "!job.failed", Test: `vars.seen == "true"`},
	}}
	for run, want := range [][]outcome.Status{
		// Entry 1 fails in the first run: entry 2 reads it, and fails.
		{outcome.StatusSuccess, outcome.StatusError, outcome.StatusError, outcome.StatusSuccess},
		{outcome.StatusSuccess, outcome.StatusSuccess, outcome.StatusSuccess, outcome.StatusSkipped},
	} {
		printer := newBufferPrinter()
		printer.SetMasker(mask.New(nil, nil))
		result := outcome.New()
		result.Jobs[job.ID] = &outcome.Job{JobID: job.ID}
		if _, err := job.run(JobContext{
			runEnv: &runEnv{
				Config:  Config{ActionRunner: newMockRunner()},
				Printer: printer,
				Outcome: result,
			},
			Outputs:       NewOutputs(),
			RepeatCurrent: run,
		}); err != nil {
			t.Fatal(err)
		}
		srs := result.Jobs[job.ID].StepResults
		if len(srs) != len(want) {
			t.Fatalf("run %d: step results = %+v, want %d", run, srs, len(want))
		}
		for i, w := range want {
			if srs[i].Status != w {
				t.Errorf("run %d: step %d %q = %v, want %v (%+v)", run, i, srs[i].Name, srs[i].Status, w, srs[i].Failure)
			}
		}
	}
}

func TestMergeDefaults(t *testing.T) {

	tests := []struct {
		name     string
		data     map[string]any
		defaults map[string]any
		expected map[string]any
	}{
		{
			name: "simple defaults",
			data: map[string]any{
				"existing": "value",
			},
			defaults: map[string]any{
				"new_key": "default_value",
			},
			expected: map[string]any{
				"existing": "value",
				"new_key":  "default_value",
			},
		},
		{
			name: "nested defaults",
			data: map[string]any{
				"nested": map[string]any{
					"existing": "value",
				},
			},
			defaults: map[string]any{
				"nested": map[string]any{
					"new_key": "default_value",
				},
			},
			expected: map[string]any{
				"nested": map[string]any{
					"existing": "value",
					"new_key":  "default_value",
				},
			},
		},
		{
			name: "overwrite protection",
			data: map[string]any{
				"key": "original",
			},
			defaults: map[string]any{
				"key": "default",
			},
			expected: map[string]any{
				"key": "original",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mergeDefaults(tt.data, tt.defaults)
			if !reflect.DeepEqual(tt.data, tt.expected) {
				t.Errorf("mergeDefaults() = %v, want %v", tt.data, tt.expected)
			}
		})
	}
}

// TestJob_expandJobName_env checks that a job's name reads vars and the
// outputs published so far, and nothing else of the run.
func TestJob_expandJobName_env(t *testing.T) {
	outputs := NewOutputs()
	if err := outputs.Set("login", map[string]any{"user": "alice"}); err != nil {
		t.Fatal(err)
	}
	newCtx := func() *JobContext {
		return &JobContext{
			runEnv:       &runEnv{Printer: newBufferPrinter(), Outcome: outcome.New()},
			Vars:         map[string]any{"env": "staging"},
			Outputs:      outputs,
			CurrentJobID: "job_0",
		}
	}

	tests := []struct {
		name    string
		tmpl    string
		want    string
		wantErr string
	}{
		{name: "vars", tmpl: "Setup {{vars.env}}", want: "Setup staging"},
		{name: "outputs by step", tmpl: "As {{outputs.login.user}}", want: "As alice"},
		{name: "outputs by name", tmpl: "As {{outputs.user}}", want: "As alice"},
		{name: "a field of the context", tmpl: "{{CurrentJobID}}", wantErr: "CurrentJobID"},
		{name: "the result of the run", tmpl: "{{Outcome}}", wantErr: "Outcome"},
		{name: "the config", tmpl: "{{Verbose}}", wantErr: "Verbose"},
		{name: "a method of the context", tmpl: "{{SetFailed()}}", wantErr: "SetFailed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := newCtx()
			j := &Job{ID: "job_0", Name: tt.tmpl}
			err := j.expandJobName(&expr.Expr{}, ctx)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expandJobName(%q) error = %v, want one naming %s", tt.tmpl, err, tt.wantErr)
				}
				if ctx.Failed {
					t.Errorf("expandJobName(%q) marked the job failed", tt.tmpl)
				}
				return
			}
			if err != nil {
				t.Fatalf("expandJobName(%q): %v", tt.tmpl, err)
			}
			if ctx.jobName != tt.want {
				t.Errorf("expandJobName(%q) = %q, want %q", tt.tmpl, ctx.jobName, tt.want)
			}
		})
	}
}

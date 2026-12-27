package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/mozership/probe/internal/display"
	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/fielderr"
	"github.com/mozership/probe/internal/mutation"
	"github.com/mozership/probe/internal/notes"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/vareval"
	"github.com/mozership/probe/sdk"
)

const (
	// DefaultStepTimeout is the default timeout for action execution
	DefaultStepTimeout = 5 * time.Minute
)

type Step struct {
	Name      string            `yaml:"name"`
	ID        string            `yaml:"id,omitempty"`
	Uses      string            `yaml:"uses" validate:"required"`
	With      map[string]any    `yaml:"with"`
	Test      string            `yaml:"test"`
	Echo      string            `yaml:"echo"`
	Vars      map[string]any    `yaml:"vars"`
	Iteration Iteration         `yaml:"iteration"`
	Wait      string            `yaml:"wait,omitempty"`
	SkipIf    string            `yaml:"skipif,omitempty"`
	Outputs   map[string]string `yaml:"outputs,omitempty"`
	Retry     *StepRetry        `yaml:"retry,omitempty"`
	Timeout   Interval          `yaml:"timeout,omitempty"`
	History   *StepHistory      `yaml:"history,omitempty"`
}

// stepRun is one run of a step: with one entry of its iteration, in one run
// of its job. What the run finds out and leaves is kept here, and the step is
// left as it is written, so that the runs of a job repeated at once share it
// and a run starts with nothing an earlier one left.
type stepRun struct {
	*Step
	expr         *expr.Expr
	err          error
	ctx          StepContext
	retryAttempt int
	// attempt is the attempt of the action running now, from 1, which the
	// action is told about.
	attempt int
	// expandedName is the name with its templates evaluated.
	expandedName string
	startedAt    time.Time
	failure      *outcome.Failure
	// mutation is what the test let through of changes to the response it
	// held for, in a run with --mutate.
	mutation *mutation.Result
	// idx is where the run is among the steps the job ran, counting each
	// entry of an iteration.
	idx int
	// pos is where the step is among the steps the job is written with,
	// and ordinal which entry of its iteration it is running with. placed
	// is whether the job set them, as it does before it runs a step.
	pos, ordinal int
	placed       bool
	// templateErr holds the templates of the step's name and vars that
	// could not be evaluated, so that the step fails rather than run with
	// them.
	templateErr error
	// contract is the check the action made of the last attempt against a
	// contract, or nil when it checked it against none.
	contract *sdk.ContractCheck
	// given is the step's with, its templates evaluated, as the action was
	// given it; nil until they are.
	given map[string]any
	// evaluated is the outputs of the last attempt, as its test read them,
	// or nil when no test of an attempt has read them.
	evaluated *evaluatedOutputs
}

// newStepRun begins a run of st whose templates ev evaluates, or a new
// evaluator when ev is nil.
func newStepRun(st *Step, ev *expr.Expr) *stepRun {
	if ev == nil {
		ev = &expr.Expr{}
	}
	return &stepRun{Step: st, expr: ev}
}

// writtenName is the name the step is written with, or a stand-in when it
// has none.
func (st *stepRun) writtenName() string {
	if st.Name == "" {
		return "Unknown Step"
	}
	return st.Name
}

// run runs the step in the job jCtx is of: it waits for it or skips it,
// runs its action, checks what the action returned and adds the step's
// result to the job's, or counts the run in a repeated job.
func (st *stepRun) run(jCtx *JobContext) {
	// 1. Preparation phase: validation, wait, skip check
	name, shouldContinue := st.prepare(jCtx)
	if !shouldContinue {
		return
	}

	if st.templateErr != nil {
		st.handleActionError(st.templateErr, name, jCtx)
		return
	}

	// 2. Action execution phase
	st.startedAt = time.Now()
	result, err := st.executeAction(name, jCtx)
	if err != nil {
		st.handleActionError(err, name, jCtx)
		return
	}

	// 3. Result processing phase
	st.processActionResult(result, jCtx)

	// 4. Finalization phase: test, echo, output save, result creation
	st.finalize(name, jCtx)
}

// prepare handles step preparation: validation, skip check, and wait
// Returns (stepName, shouldContinue)
func (st *stepRun) prepare(jCtx *JobContext) (string, bool) {
	// Evaluate step name. A name that cannot be evaluated is shown as
	// written, and fails the step unless it is skipped.
	name, err := st.expr.EvalTemplate(st.writtenName(), st.ctx)
	if err != nil {
		name = st.writtenName()
		st.templateErr = errors.Join(&expr.FieldError{Path: "name", Err: err}, st.templateErr)
	}

	st.expandedName = name
	jCtx.Outcome.NotifyStepStart(jCtx.CurrentJobID, st.progress(jCtx))

	// Check if step should be skipped BEFORE waiting
	if st.shouldSkip(jCtx) {
		st.handleSkip(name, "Skip condition: "+st.SkipIf, false, jCtx)
		return name, false
	}

	// Handle wait only if step is not skipped
	st.handleWait(jCtx)

	return name, true
}

// progress is where the step is at as it starts, for the reporter.
func (st *stepRun) progress(jCtx *JobContext) outcome.Progress {
	p := outcome.Progress{Name: st.expandedName}
	if r := jCtx.repeat; r != nil {
		p.Run, p.Runs = jCtx.RepeatCurrent+1, r.warmup+r.total
	}
	return p
}

// executeAction executes the step action and returns the result
// If retry is configured, it will retry until status == 0 or max attempts reached
func (st *stepRun) executeAction(name string, jCtx *JobContext) (ActionResult, error) {
	st.given = nil
	expW, err := st.expr.EvalTemplateMap(st.With, st.ctx)
	if err != nil {
		// The credentials that could be evaluated are learned, so that an
		// error about another value cannot show them, and the details of a
		// credential's own error are left out.
		jCtx.Printer.Masker().Learn(expW)
		return ActionResult{}, fielderr.RedactCredentials(fielderr.Prefix(err, "with."), st.With)
	}

	st.given = expW

	runner := jCtx.runner()
	st.attempt = 1

	// An action that does not keep to every kind of guard the run is under
	// is not run under it, unless the person running probe allowed it.
	if !jCtx.Guard.Runs(st.Uses) {
		flags := make([]string, 0, 2)
		for _, kind := range jCtx.Guard.Missing(st.Uses) {
			flags = append(flags, "--"+kind)
		}
		return ActionResult{}, sdk.Refuse("the action %s does not keep to %s, which the run is under; let it run with --allow-action %s", st.Uses, strings.Join(flags, " and "), st.Uses)
	}

	// If no retry configuration, execute once
	if st.Retry == nil {
		return st.executeSingleAction(runner, expW, jCtx, false)
	}

	// Execute with retry logic
	return st.executeActionWithRetry(runner, expW, jCtx, name)
}

// executeSingleAction executes action once without retry
// quiet marks an attempt whose failure will be retried, so that the action's
// own error records stay out of the log.
func (st *stepRun) executeSingleAction(runner ActionRunner, expW map[string]any, jCtx *JobContext, quiet bool) (ActionResult, error) {
	// Determine timeout duration
	timeout := DefaultStepTimeout
	if st.Timeout.Duration > 0 {
		timeout = st.Timeout.Duration
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Execute action in goroutine
	type result struct {
		ret      map[string]any
		state    map[string]any
		contract *sdk.ContractCheck
		err      error
	}
	resultCh := make(chan result, 1)

	// Learn the credentials the action is about to send before it runs, so
	// that its own log records already have them hidden.
	masker := jCtx.Printer.Masker()
	masker.Learn(expW)

	// A process the action leaves running in the background is tracked here
	// rather than after the select, so that one started after the step timed
	// out is still stopped with the others. Any action can leave one, as it
	// says in what it returns.
	done := jCtx.background.Begin()
	// The call is made up here: an attempt that timed out is stopped, which
	// takes a while, in the background while the next one changes the step.
	// The action is given ctx, so that it is stopped once the step times out
	// rather than run on unseen.
	opts := RunOptions{Verbose: jCtx.Verbose, Trace: jCtx.Trace, Quiet: quiet, Masker: masker, BaseDir: jCtx.baseDir, cleanups: jCtx.cleanups, ctx: ctx}
	if jCtx.Printer != nil {
		opts.logs = jCtx.Printer.LogWriter()
	}
	call := sdk.Call{With: expW, State: jCtx.states.Get(st.Uses), Step: st.stepInfo(jCtx), Guard: jCtx.Guard, Actions: jCtx.actions, Processes: &sdk.Processes{}, Contract: &sdk.Contract{}, Prompter: jCtx.stepPrompter()}
	// The attempt is recorded in the step's history, when it has one, from
	// just before the action runs to when its result comes back.
	hist := st.beginHistory()
	if hist != nil {
		hist.start = time.Now()
	}
	go func() {
		defer done()
		ret, state, err := runner.Run(st.Uses, call, opts)
		// One left running is stopped once the run is over, whether or not
		// the action failed after it started it.
		for _, p := range call.Processes.List() {
			jCtx.background.Track(p.PID, p.Log)
		}
		resultCh <- result{ret: ret, state: state, contract: call.Contract.Check(), err: err}
	}()

	// Wait for either completion or timeout. The state of an action that
	// timed out is not kept, as its result is not.
	timedOut := errors.New("action execution timed out after " + timeout.String())
	st.contract = nil
	select {
	case res := <-resultCh:
		end := time.Now()
		// An action stopped for the timeout can return before the timeout
		// is seen here, with an error that says less, even before ctx's own
		// timer has gone off.
		if d, _ := ctx.Deadline(); res.err != nil && !end.Before(d) {
			st.endHistory(jCtx, hist, end, false, ActionResult{})
			return ActionResult{}, timedOut
		}
		if res.err != nil {
			// What a guard refused may have been sent all the same, as a
			// request whose redirect it refused was, so a refusal is
			// recorded as an operation that did not end, as any other
			// error is. A refusal fails the run whatever the check finds.
			st.endHistory(jCtx, hist, end, false, ActionResult{})
			return ActionResult{}, res.err
		}
		r := ReadActionResult(res.ret)
		// A credential the response hands out is learned before the
		// history, which other jobs can read and print, holds it.
		jCtx.Printer.Masker().Learn(r.Res)
		st.endHistory(jCtx, hist, end, true, r)
		if err := jCtx.states.Set(st.Uses, res.state); err != nil {
			return ActionResult{}, err
		}
		st.contract = res.contract
		return r, nil
	case <-ctx.Done():
		st.endHistory(jCtx, hist, time.Now(), false, ActionResult{})
		return ActionResult{}, timedOut
	}
}

// stepInfo tells an action about the step it runs for.
func (st *stepRun) stepInfo(jCtx *JobContext) sdk.Step {
	attempt := max(st.attempt, 1)
	return sdk.Step{
		RunID:   jCtx.runID,
		JobID:   jCtx.CurrentJobID,
		JobName: jCtx.jobName,
		Index:   st.idx,
		ID:      st.repeatID(),
		Name:    st.expandedName,
		Repeat:  jCtx.RepeatCurrent,
		Attempt: attempt,
	}
}

// executeActionWithRetry executes action with retry logic based on test assertion results.
// If no test is configured, retry is not performed and the action is executed once.
func (st *stepRun) executeActionWithRetry(runner ActionRunner, expW map[string]any, jCtx *JobContext, name string) (ActionResult, error) {
	retry := st.Retry
	st.retryAttempt = 0

	// Initial delay if specified
	if retry.InitialDelay.Duration > 0 {
		if jCtx.Verbose {
			jCtx.Printer.LogDebug("Initial delay before first attempt: %v", retry.InitialDelay.Duration)
		}
		st.sleepTold(jCtx, st.progress(jCtx), retry.InitialDelay.Duration)
	}

	var lastResult ActionResult
	var lastErr error

	// Retry loop
	for attempt := 1; attempt <= retry.MaxAttempts; attempt++ {
		if jCtx.Verbose {
			jCtx.Printer.LogDebug("Executing action with retry: attempt %d/%d", attempt, retry.MaxAttempts)
		}

		// Only the final attempt reports a failure as such; before that the
		// step still has a chance to succeed. Whether a step without a test
		// is checked at all, by a contract, is known only from its first
		// result, so its first attempt reports a failure as a final one.
		st.attempt = attempt
		st.evaluated = nil
		// An attempt that ends in an error returns nothing, and is not to be
		// told with what the attempt before it returned.
		st.ctx.Req, st.ctx.Res, st.ctx.Status, st.ctx.RT = nil, nil, 0, ResponseTime{}
		p := st.progress(jCtx)
		p.Attempt, p.Attempts = attempt, retry.MaxAttempts
		jCtx.Outcome.NotifyStepUpdate(jCtx.CurrentJobID, p)
		quiet := attempt < retry.MaxAttempts && (st.Test != "" || attempt > 1)
		result, err := st.executeSingleAction(runner, expW, jCtx, quiet)
		lastResult = result
		lastErr = err

		if err != nil {
			// A step without a test is retried only once a contract has
			// shown that something checks it, or the action has, by
			// failing it as a check. What the guard refused is refused
			// again, so it is not retried.
			if (st.Test == "" && attempt == 1 && !sdk.IsCheckFailed(err)) || sdk.IsRefused(err) {
				return result, err
			}
			st.waitToRetry(jCtx, p, "Action execution failed")
			continue
		}

		// Process action result to set context for test evaluation
		st.processActionResult(result, jCtx)

		// A step that nothing checks runs once, as there is nothing a
		// retry could wait for. One whose action failed it as a check
		// before has been retried, which is told of as a test's retry is.
		if !st.checked() {
			if attempt > 1 {
				st.retryAttempt = attempt
			}
			return result, nil
		}

		if st.attemptPassed(jCtx) {
			if jCtx.Verbose {
				jCtx.Printer.LogDebug("Action succeeded on attempt %d", attempt)
			}
			st.retryAttempt = attempt
			return result, nil
		}

		st.waitToRetry(jCtx, p, "Test failed")
	}

	st.retryAttempt = retry.MaxAttempts

	// All attempts failed
	if jCtx.Verbose {
		jCtx.Printer.LogDebug("All retry attempts failed (%d attempts)", retry.MaxAttempts)
	}
	return lastResult, lastErr
}

// attemptPassed reports whether the result of an attempt passes what checks
// the step. A response that breaks its contract fails as a test does, and
// the test is not evaluated, as check does not evaluate it.
func (st *stepRun) attemptPassed(jCtx *JobContext) bool {
	if st.contractFailure() != nil {
		return false
	}
	if st.Test == "" {
		return true
	}
	restore := st.previewOutputs(jCtx)
	exprOut, err := st.evalTest()
	restore()
	return err == nil && exprOut == true
}

// waitToRetry waits for the next attempt after the one p tells of, which
// ended as why says. After the last one it does not wait.
func (st *stepRun) waitToRetry(jCtx *JobContext, p outcome.Progress, why string) {
	if p.Attempt >= p.Attempts {
		return
	}
	interval := st.Retry.Interval.Duration
	if jCtx.Verbose {
		jCtx.Printer.LogDebug("%s (attempt %d), retrying after %v", why, p.Attempt, interval)
	}
	st.sleepTold(jCtx, p, interval)
}

// handleActionError handles a step that failed before its test could run:
// the action returned an error, or a template the action needed could not be
// evaluated, in which case the action did not run.
func (st *stepRun) handleActionError(err error, name string, jCtx *JobContext) {
	kind := failureKindOf(err)
	// The error is kept as it is: what the action, the template or the
	// guard said is what tells a person why the step failed.
	st.err = err
	// The step's result shows the error, so it is told as it happens only
	// in a verbose run, where it reads in the run's order beside the
	// exchange. Otherwise it would show twice, and once for each run of a
	// repeated step, and break into the spinner's line.
	if jCtx.Verbose {
		switch kind {
		case outcome.FailureTemplate:
			jCtx.Printer.PrintError("Template evaluation failed: %v", err)
		case outcome.FailureRefused, outcome.FailureCheck:
			jCtx.Printer.PrintError("%v", err)
		default:
			jCtx.Printer.PrintError("Action execution failed: %v", err)
		}
	}
	jCtx.failStep(kind)

	// Create and add step result for failed action execution. An action
	// that failed returned no request, and what the step gave it is shown
	// in its place, so that the run still tells what the step asked for.
	if jCtx.Verbose {
		if len(st.ctx.Req) == 0 && len(st.given) > 0 {
			jCtx.Printer.PrintGivenRequest(st.idx, name, st.given)
		} else {
			jCtx.Printer.PrintRequestResponse(st.idx, name, st.ctx.Req, st.ctx.Res, st.ctx.RT.Duration)
		}
	}

	// Handle repeat execution
	if jCtx.repeating() {
		st.handleRepeatExecution(jCtx, name, true) // true = hasError
		return
	}

	// Standard execution: create result for failed step
	stepResult := st.createFailedStepResult(name, jCtx)

	// Add step result to workflow buffer
	jCtx.addStepResult(stepResult)

	if jCtx.Verbose {
		jCtx.Printer.PrintSeparator()
	}
}

// processActionResult sets the context the step's test and echo are
// evaluated in from what the action returned.
func (st *stepRun) processActionResult(r ActionResult, jCtx *JobContext) {
	// A response can hand out a credential too, such as a session cookie.
	jCtx.Printer.Masker().Learn(r.Res)

	st.ctx.Req = r.Req
	st.ctx.Res = r.Res
	st.ctx.Status = r.Status
	st.ctx.RT = r.RT
}

// finalize handles the final phase: test, echo, output save, and result creation
func (st *stepRun) finalize(name string, jCtx *JobContext) {
	if jCtx.Verbose {
		jCtx.Printer.PrintRequestResponse(st.idx, name, st.ctx.Req, st.ctx.Res, st.ctx.RT.Duration)
	}

	// Outputs are saved before the test and echo, as always; a repeated job
	// used to skip this, so its later steps could not read its earlier ones.
	st.saveOutputs(jCtx)

	// Handle repeat execution
	if jCtx.repeating() {
		st.handleRepeatExecution(jCtx, name, false) // false = no error
		return
	}

	// Standard execution: check the step, then create its result
	stepResult := st.createStepResult(name, jCtx, st.verdict(jCtx))

	// Add step result to workflow buffer
	jCtx.addStepResult(stepResult)

	if jCtx.Verbose {
		jCtx.Printer.PrintSeparator()
	}
}

// verdict checks the step, when anything checks it, and tells its status.
// When it failed, the check leaves why as the step's failure, which is
// recorded on the job as any other failure of a step is.
func (st *stepRun) verdict(jCtx *JobContext) outcome.Status {
	switch {
	case st.checked():
		if st.check(jCtx.Printer) {
			if jCtx.Mutate {
				st.mutation = st.mutate()
			}
			return outcome.StatusSuccess
		}
		jCtx.failStep(st.failure.Kind)
		return outcome.StatusError
	case st.needsNoCheck(jCtx):
		return outcome.StatusSuccess
	default:
		return outcome.StatusWarning
	}
}

// warnNotes warns of the notes of the step at idx, called name, that errs
// say were left out of what it left for people.
func warnNotes(p *Printer, idx int, name string, errs []error) {
	for _, err := range errs {
		p.LogWarn("step %d %q: %v; it is left out of the notes", idx, name, err)
	}
}

// evalEcho returns what the step's echo comes to; see echoText.
func (st *stepRun) evalEcho() string {
	exprOut, err := st.expr.EvalTemplate(st.Echo, st.ctx)
	return echoText(exprOut, err)
}

// echoText is what an echo came to: the text its template was evaluated
// to, or why it could not be, when err is not nil.
func echoText(content string, err error) string {
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	return content
}

// repeatedRun is what one run of a repeated step came to.
type repeatedRun struct {
	// hasError tells that the action ended in an error, hasTest that
	// something checks the step, and passed that neither failed it.
	hasError, hasTest, passed bool
	failure                   *outcome.Failure
	notes                     []notes.Note
	notesErrs                 []error
	// echo is what the step's echo was evaluated to, and echoErr why it
	// could not be.
	echo    string
	echoErr error
}

func (st *stepRun) handleRepeatExecution(jCtx *JobContext, name string, hasError bool) {
	// Execute test first (outside of lock)
	run := repeatedRun{hasError: hasError, hasTest: st.checked(), passed: !hasError}

	// If there was an error, always count as failure
	if run.hasTest && !hasError {
		run.passed = st.check(jCtx.Printer)
		if !run.passed {
			jCtx.failStep(st.failure.Kind)
		}
	}
	// The test of a warmup run is checked all the same, since a failure
	// skips the steps after it in a fail_fast job, but the run is counted in
	// nothing.
	if jCtx.warmingUp() {
		return
	}

	switch {
	case hasError && st.err != nil:
		run.failure = st.errorFailure()
	case run.hasTest && !run.passed:
		run.failure = st.failure
	}

	// An action that ended in an error returned no notes; see
	// createStepResult.
	if !hasError {
		run.notes, run.notesErrs = notes.Parse(st.ctx.Res["notes"])
	}

	// Evaluate echo before taking the lock so we can store what it came to
	// on the counter alongside the success/failure increment.
	if st.Echo != "" {
		run.echo, run.echoErr = st.expr.EvalTemplate(st.Echo, st.ctx)
	}

	var warnOfNotes, mutate bool
	st.updateCounter(jCtx, name, func(counter *outcome.RepeatCounter) {
		st.count(jCtx, counter, run)
		warnOfNotes = claim(&counter.NotesWarned, len(run.notesErrs) > 0)
		// The run that changes the response is chosen here, and the
		// response changed once the lock is let go: the test is evaluated
		// hundreds of times, which the other runs are not to wait on.
		mutate = claim(&counter.MutationClaimed, jCtx.Mutate && run.hasTest && run.passed)
	})

	if mutate {
		m := st.mutate()
		st.updateCounter(jCtx, name, func(counter *outcome.RepeatCounter) {
			counter.Mutation = m
		})
	}

	if warnOfNotes {
		warnNotes(jCtx.Printer, st.idx, name, run.notesErrs)
	}

	if st.Echo != "" {
		if run.echoErr != nil {
			jCtx.Printer.LogError("Echo evaluation failed: %#v (input: %s)", run.echoErr, st.Echo)
		} else {
			jCtx.Printer.PrintEchoContent(run.echo)
		}
	}
}

// count adds run to counter, which is locked.
func (st *stepRun) count(jCtx *JobContext, counter *outcome.RepeatCounter, run repeatedRun) {
	if run.passed {
		counter.SuccessCount++
	} else {
		counter.FailureCount++
	}
	counter.LastResult = run.passed
	// A run whose action ended in an error returned no time. What the
	// context holds then is that of an earlier attempt of a retry, if any.
	if !run.hasError && st.ctx.RT.Duration != "" {
		counter.RTs = append(counter.RTs, st.ctx.RT.Sec)
	}
	if st.contractChecked() || st.needsNoCheck(jCtx) {
		counter.Checked = true
	}
	if counter.Contract == nil {
		counter.Contract = st.contractMatched()
	}
	if counter.Response == nil && !run.hasError {
		counter.Response = st.keptResponse(jCtx)
	}
	if counter.Failure == nil {
		counter.KeepNotes(run.notes, jCtx.RepeatCurrent-jCtx.repeat.warmup+1, run.failure != nil)
		counter.Failure = run.failure
	}
	if st.Echo != "" {
		counter.Echoes = append(counter.Echoes, echoText(run.echo, run.echoErr))
	}
}

// claim reports whether what is done once in all the runs of a step, when
// wanted, is for this run to do, and marks it claimed then.
func claim(claimed *bool, wanted bool) bool {
	if !wanted || *claimed {
		return false
	}
	*claimed = true
	return true
}

// contractChecked reports whether the action checked the step against a
// contract, such as an OpenAPI document.
func (st *stepRun) contractChecked() bool {
	return st.contract != nil
}

// contractMatched returns what the action matched the step to in the
// contract it checked it against, or nil when it checked none or the
// contract has nothing the step matches.
func (st *stepRun) contractMatched() *report.Contract {
	if st.contract == nil || st.contract.Matched == nil {
		return nil
	}
	m := st.contract.Matched
	return &report.Contract{Spec: m.Spec, Operation: m.Operation, Response: m.Response}
}

// checked reports whether anything checks the step: its test, or a contract
// the action checked the response against.
func (st *stepRun) checked() bool {
	return st.Test != "" || st.contractChecked()
}

// needsNoCheck reports whether the step passes without being checked: a step
// of an action Config.NeedsNoCheck names, which does nothing that could
// fail, so that one there for its echo, or to publish what it is given, is
// not counted as untested. probe check does not warn of it either.
func (st *stepRun) needsNoCheck(jCtx *JobContext) bool {
	return slices.Contains(jCtx.NeedsNoCheck, st.Uses)
}

// contractFailure returns why the request or the response breaks its
// contract, or nil when both keep to it or the action checked them against
// none.
func (st *stepRun) contractFailure() *outcome.Failure {
	if st.contract == nil || len(st.contract.Violations) == 0 {
		return nil
	}
	vs := make([]report.Violation, 0, len(st.contract.Violations))
	for _, v := range st.contract.Violations {
		vs = append(vs, report.Violation{In: v.In, Field: v.Field, Reason: v.Reason, Message: v.Message})
	}
	// A request that breaks the contract is the workflow's to fix, and the
	// response to it may break the contract only because of it, so the
	// request decides the kind.
	var inRequest, inResponse int
	for _, v := range vs {
		if v.In == "request" {
			inRequest++
		} else {
			inResponse++
		}
	}
	var kind, msg string
	switch {
	case inRequest == 0:
		kind, msg = outcome.FailureContractResponse, "the response breaks its contract in "+places(inResponse)
	case inResponse == 0:
		kind, msg = outcome.FailureContractRequest, "the request breaks its contract in "+places(inRequest)
	default:
		kind = outcome.FailureContractRequest
		msg = fmt.Sprintf("the request breaks its contract in %s, and the response in %s", places(inRequest), places(inResponse))
	}
	f := st.newFailure(kind, msg)
	f.Violations = vs
	return f
}

// places is n places in words, as in "in 1 place" or "in 2 places".
func places(n int) string {
	if n == 1 {
		return "1 place"
	}
	return fmt.Sprintf("%d places", n)
}

// check checks the step: the request and the response against their
// contract, then the test, which is not evaluated when either breaks it.
// It reports whether the step passed, and leaves why it did not as the
// step's failure.
func (st *stepRun) check(printer *Printer) bool {
	if f := st.contractFailure(); f != nil {
		st.failure = f
		return false
	}
	if st.Test == "" {
		st.failure = nil
		return true
	}
	return st.runTest(printer)
}

// keptResponse returns what the step's action returned, when the run keeps
// the responses, to record them or to compare them with a baseline; nil
// when it does not, or when the action keeps its response out of the
// output with dump: false.
func (st *stepRun) keptResponse(jCtx *JobContext) map[string]any {
	if !jCtx.Record && jCtx.Baseline == nil {
		return nil
	}
	if dump, ok := st.ctx.Res["dump"].(bool); ok && !dump {
		return nil
	}
	return st.ctx.Res
}

// mutate changes what the action returned, one place at a time, and
// evaluates the step's test again on each change, in the context the test
// held in. It is called only once the test held; a step without a test, or
// whose test reads nothing of res, gives nil, and so does one whose action
// keeps its response out of the output with res.dump: false, as the paths
// changed would tell its keys.
func (st *stepRun) mutate() *mutation.Result {
	if st.Test == "" {
		return nil
	}
	if dump, ok := st.ctx.Res["dump"].(bool); ok && !dump {
		return nil
	}
	return mutation.Check(st.Test, st.ctx.Res, func(res map[string]any) (bool, error) {
		ctx := st.ctx
		ctx.Res = res
		out, err := st.expr.Eval(st.Test, ctx)
		if err != nil {
			return false, err
		}
		held, _ := out.(bool)
		return held, nil
	})
}

// evalTest evaluates the test expression and returns the raw result
// without generating any formatted output.
func (st *stepRun) evalTest() (any, error) {
	return st.expr.Eval(st.Test, st.ctx)
}

// runTest evaluates the step's test against what its action returned,
// leaves why it failed as the step's failure, or none when it held, and
// reports whether it held.
func (st *stepRun) runTest(printer *Printer) bool {
	// Which condition of the test is false is told with what it compared,
	// unless the action keeps its response out of the report.
	dump, isBool := st.ctx.Res["dump"].(bool)
	passed, failure := evaluateTest(st.expr, st.Test, st.ctx, printer, isBool && !dump)
	st.failure = failure
	// A verbose run shows what a test came to when it came to a boolean.
	if printer.Verbose() && (failure == nil || failure.Kind == outcome.FailureAssertion) {
		printer.PrintTestResult(passed, st.Test, st.ctx.testEnv())
	}
	if passed {
		return true
	}
	if failure.Kind == outcome.FailureAssertion {
		// The request and the response are kept with what was false of
		// them, unless the action keeps them out of the report.
		st.failure = st.newFailure(failure.Kind, failure.Message)
		st.failure.Clause = failure.Clause
		st.failure.Head = failure.Head
	}
	return false
}

// evaluateTest evaluates test against env, as the test of a step and the
// test of a repeated job are, and tells whether it held. When it did not,
// failure says why: the test could not be evaluated, did not come to a
// boolean, or came to false, which is told with the condition of it that is
// false and what that compared, the values masked, or without them when
// hideOperands is set.
func evaluateTest(ev *expr.Expr, test string, env any, printer *Printer, hideOperands bool) (passed bool, failure *outcome.Failure) {
	out, err := ev.Eval(test, env)
	if err != nil {
		printer.LogTestError(test, err)
		return false, &outcome.Failure{Kind: outcome.FailureTestError, Message: err.Error()}
	}

	held, ok := out.(bool)
	if !ok {
		printer.LogDebug("%s", display.TypeMismatchText(test, out))
		failure := &outcome.Failure{
			Kind:    outcome.FailureTestType,
			Message: fmt.Sprintf("test evaluated to %v (%T), not a boolean", out, out),
			Got:     out,
		}
		return false, failure
	}
	if held {
		return true, nil
	}

	failure = &outcome.Failure{Kind: outcome.FailureAssertion, Message: "test evaluated to false"}
	if clause, ok := ev.FalseClause(test, env); ok {
		if hideOperands {
			clause.Operands = nil
		}
		// The message is cut as it is made, so the secrets are hidden here,
		// in the values themselves. The clause is kept as it is: the report
		// and the report files mask it as they tell it, with the secrets
		// known by then, some of which a later step may have taught the
		// masker.
		failure.Head = failure.Message + ": "
		failure.Message = failure.Head + outcome.ClauseSummary(outcome.MaskClause(printer.Masker(), clause))
		failure.Clause = &clause
	}
	return false, failure
}

// errorFailure is the failure of a step that failed with its error before
// its test could run. A refusal of the guard is kept on it as it is.
func (st *stepRun) errorFailure() *outcome.Failure {
	f := st.newFailure(failureKindOf(st.err), st.err.Error())
	var refused *sdk.Refused
	if errors.As(st.err, &refused) {
		f.Refused = refused
	}
	return f
}

// newFailure builds an outcome.Failure carrying the request and response, unless
// the action opted out of dumping them with res.dump: false.
func (st *stepRun) newFailure(kind, message string) *outcome.Failure {
	f := &outcome.Failure{Kind: kind, Message: message}
	if dump, ok := st.ctx.Res["dump"].(bool); ok && !dump {
		return f
	}
	f.Request = st.ctx.Req
	f.Response = st.ctx.Res
	return f
}

// elapsed is the time since the action started, or zero if it never did.
func (st *stepRun) elapsed() time.Duration {
	if st.startedAt.IsZero() {
		return 0
	}
	return time.Since(st.startedAt)
}

// bindContext gives the step the context its templates and test are
// evaluated in for the run j is of: the vars of the job, with the step's
// own evaluated against the outputs so far and override, an entry of its
// iteration, over them. A var of the step that cannot be evaluated is left
// out and kept in templateErr, which it sets anew, so that the step fails
// when it runs.
func (st *stepRun) bindContext(j JobContext, override map[string]any) {
	// Use outputs from the unified Outputs structure
	var outputs map[string]any
	if j.Outputs != nil {
		outputs = j.Outputs.GetAll()
	}

	// The notes are those final when the step is reached, the same for its
	// vars and for the rest of it, and so are the histories.
	noteList := j.noteSnapshot()
	histories := j.historySnapshot()

	// Create context for step vars evaluation
	evalCtx := StepContext{
		Vars:        j.Vars,
		Outputs:     outputs,
		RepeatIndex: j.RepeatCurrent,
		Notes:       noteList,
		Histories:   histories,
		Job:         JobState{Failed: j.Failed},
	}

	// Evaluate step-level vars with access to outputs. A var that cannot be
	// evaluated is left out, and fails the step when it runs.
	st.templateErr = nil
	evaluatedStepVars := make(map[string]any)
	if len(st.Vars) > 0 {
		ev := &expr.Expr{}
		var errs []error
		// Sorted so that the errors come in the same order on every run.
		for _, k := range slices.Sorted(maps.Keys(st.Vars)) {
			out, err := vareval.EvalValue(ev, k, st.Vars[k], evalCtx)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			evaluatedStepVars[k] = out
		}
		st.templateErr = errors.Join(errs...)
	}

	// Merge workflow vars with evaluated step vars
	vers := mergeMapsShared(j.Vars, evaluatedStepVars)
	if override != nil {
		vers = mergeMapsShared(vers, override)
	}

	st.ctx = StepContext{
		Vars:        vers,
		Outputs:     outputs,
		RepeatIndex: j.RepeatCurrent,
		Notes:       noteList,
		Histories:   histories,
		Job:         evalCtx.Job,
	}
}

// shouldSkip evaluates the skipif expression and returns true if step should be skipped
func (st *stepRun) shouldSkip(jCtx *JobContext) bool {
	if st.SkipIf == "" {
		return false
	}

	result, err := st.expr.Eval(st.SkipIf, st.ctx)
	if err != nil {
		jCtx.Printer.PrintError("skipif evaluation error: %v", err)
		return false // Don't skip on evaluation error
	}

	boolResult, ok := result.(bool)
	if !ok {
		jCtx.Printer.PrintError("skipif expression must return boolean, got: %T", result)
		return false // Don't skip on type error
	}

	return boolResult
}

// counterEntries is how many entries of an iteration the counters of a step
// in a repeated job have keys for. An iteration takes no more entries than
// that (maxIterationEntries), so each entry has a key of its own.
const counterEntries = maxIterationEntries

// counterKey is what the counter of the step is kept by in a repeated job:
// where the step is written in the job, and which entry of its iteration it
// runs with. The index it runs with would not do: an iteration that comes to
// another number of entries in each run gives the steps after it another
// index in each, and their counters would then count one another's runs.
// A step run without a job, as a test runs one, is kept by its index.
func (st *stepRun) counterKey() int {
	if !st.placed {
		return st.idx
	}
	return st.pos*counterEntries + st.ordinal
}

// repeatID is the id the test of a repeated job reads the step's runs by,
// and a later run's report finds the step by: its id, or step_ and where it
// is written in the job when it has none, as a loaded workflow gives it.
// Every entry of an iteration has the same.
func (st *stepRun) repeatID() string {
	pos := st.idx
	if st.placed {
		pos = st.pos
	}
	return st.IDAt(pos)
}

// IDAt is the id the step, written at pos in its job, is read by: its own,
// or the one a loaded workflow gives a step without one.
func (st *Step) IDAt(pos int) string {
	if st.ID != "" {
		return st.ID
	}
	return defaultStepID(pos)
}

// defaultStepID is the id of a step without one, by where it is written in
// its job, as a loaded workflow gives it.
func defaultStepID(pos int) string {
	return fmt.Sprintf("step_%d", pos)
}

// skipAfterFailure reports the step as skipped without running it, as a job
// with fail_fast does each step after one that failed.
func (st *stepRun) skipAfterFailure(jCtx *JobContext) {
	st.skipWithoutRun("An earlier step of the job failed, and the job has fail_fast", jCtx)
}

// skipWithoutRun reports the step as skipped for reason without running any
// of it: for a step that failed before it, or for an iteration that came to
// no entry. Its name is the only thing of it that is evaluated. Neither is
// the step's own doing, as a skipif is, so in a repeated job the run counts
// as neither a success nor a failure of it.
func (st *stepRun) skipWithoutRun(reason string, jCtx *JobContext) {
	st.handleSkip(st.nameWithoutRun(), reason, true, jCtx)
}

// failBeforeRun reports the step as failed with err before any of it ran,
// as when what it would run with cannot be worked out.
func (st *stepRun) failBeforeRun(err error, jCtx *JobContext) {
	name := st.nameWithoutRun()
	jCtx.Outcome.NotifyStepStart(jCtx.CurrentJobID, st.progress(jCtx))
	st.handleActionError(err, name, jCtx)
}

// nameWithoutRun evaluates and returns the name of a step that is reported
// without being run. A name that cannot be evaluated is shown as written.
func (st *stepRun) nameWithoutRun() string {
	name, err := st.expr.EvalTemplate(st.writtenName(), st.ctx)
	if err != nil {
		name = st.writtenName()
	}
	st.expandedName = name
	return name
}

// handleSkip handles the skipped step logic. reason says why it is skipped,
// for the verbose log, and notRun whether it is for something other than
// its own skipif: a step that failed before it, or an iteration without an
// entry.
func (st *stepRun) handleSkip(name, reason string, notRun bool, jCtx *JobContext) {
	// The step is logged and then recorded: a verbose run reports the
	// steps it skipped as any other run does.
	if jCtx.Verbose {
		jCtx.Printer.LogDebug("%s", display.ColorWarning().Sprintf("--- Step %d: %s (SKIPPED)", st.idx, name))
		jCtx.Printer.LogDebug("%s", reason)
		jCtx.Printer.PrintSeparator()
	}

	// Handle repeat execution for skipped steps
	if jCtx.repeating() {
		st.handleSkipRepeatExecution(jCtx, name, notRun)
		return
	}

	// Create step result for skipped step
	stepResult := st.createSkippedStepResult(name, jCtx)

	// Add step result to workflow buffer
	jCtx.addStepResult(stepResult)
}

// handleSkipRepeatExecution handles skipped step in repeat mode. A step
// skipped by its own skipif did what it was written to do, and the run
// counts as a success of it. One skipped after a failure, or for an
// iteration without an entry, was given nothing to do, and the run counts
// as neither a success nor a failure of it.
func (st *stepRun) handleSkipRepeatExecution(jCtx *JobContext, name string, notRun bool) {
	if jCtx.warmingUp() {
		return
	}
	st.updateCounter(jCtx, name, func(counter *outcome.RepeatCounter) {
		if notRun {
			counter.SkippedCount++
		} else {
			counter.SuccessCount++
			counter.LastResult = true
		}
	})
}

// updateCounter applies update to the counter of the step, under the lock of
// the job's counts, starting the counter on the step's first counted run.
// The step's result is made from the counter once every run is done
// (Executor.appendRepeatStepResults).
func (st *stepRun) updateCounter(jCtx *JobContext, name string, update func(*outcome.RepeatCounter)) {
	r := jCtx.repeat
	r.mu.Lock()
	defer r.mu.Unlock()
	key := st.counterKey()
	counter, ok := r.counters[key]
	if !ok {
		counter = outcome.RepeatCounter{
			ID:          st.repeatID(),
			Name:        name,
			Test:        st.Test,
			RepeatTotal: r.total,
		}
	}
	update(&counter)
	r.counters[key] = counter
}

// failureKindOf tells a template that could not be evaluated, and what the
// guard of the run refused, from an error of the action itself.
func failureKindOf(err error) string {
	if sdk.IsRefused(err) {
		return outcome.FailureRefused
	}
	if sdk.IsCheckFailed(err) {
		return outcome.FailureCheck
	}
	var tErr *expr.TemplateError
	var fErr *expr.FieldError
	if errors.As(err, &tErr) || errors.As(err, &fErr) {
		return outcome.FailureTemplate
	}
	return outcome.FailureAction
}

// unwrapJoined returns the errors joined into err, or err alone.
func unwrapJoined(err error) []error {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		return joined.Unwrap()
	}
	return []error{err}
}

// saveOutputs evaluates and saves step outputs to JobContext, and lets the
// test and echo of the step read them as later steps will. The outputs an
// attempt's test read are saved as they were, not evaluated again.
func (st *stepRun) saveOutputs(jCtx *JobContext) {
	if len(st.Outputs) == 0 {
		return
	}

	evaluated := st.evaluated
	if evaluated == nil {
		evaluated = st.evalOutputs()
	}
	for _, name := range slices.Sorted(maps.Keys(evaluated.errs)) {
		jCtx.Printer.PrintError("output '%s' evaluation error: %v", name, evaluated.errs[name])
	}
	outputs := evaluated.values

	// Save outputs to the unified Outputs structure
	if jCtx.Outputs != nil {
		// A name taken before is a warning; the step's value is still kept.
		// A step id taken by an output name is an error: the step's outputs
		// cannot be read through it.
		if err := st.publishOutputs(jCtx.Outputs, jCtx, outputs); err != nil {
			for _, e := range unwrapJoined(err) {
				var taken *NameTakenError
				if errors.As(e, &taken) {
					jCtx.Printer.LogWarn("%v", taken)
				} else {
					jCtx.Printer.PrintError("Output conflict: %v", e)
				}
			}
		}
		st.ctx.Outputs = jCtx.Outputs.GetAll()
	}

	if jCtx.Verbose {
		jCtx.Printer.LogDebug("Step '%s' outputs saved: %v", st.repeatID(), outputs)
	}
}

// previewOutputs lets the test of an attempt read the step's outputs as
// they would be published, without publishing them: only the attempt that
// ends the step publishes, and saveOutputs tells of what is wrong with them.
// The returned func sets back the outputs the step read before, which its
// outputs are evaluated against.
func (st *stepRun) previewOutputs(jCtx *JobContext) func() {
	if len(st.Outputs) == 0 || jCtx.Outputs == nil {
		return func() {}
	}
	before := st.ctx.Outputs
	st.evaluated = st.evalOutputs()
	preview := newRunOutputs(jCtx.Outputs)
	_ = st.publishOutputs(preview, jCtx, st.evaluated.values)
	st.ctx.Outputs = preview.GetAll()
	return func() { st.ctx.Outputs = before }
}

// evaluatedOutputs holds the step's outputs evaluated once: the values of
// those that could be, and why each other could not.
type evaluatedOutputs struct {
	values map[string]any
	errs   map[string]error
}

func (st *stepRun) evalOutputs() *evaluatedOutputs {
	e := &evaluatedOutputs{values: map[string]any{}, errs: map[string]error{}}
	for name, outputExpr := range st.Outputs {
		result, err := st.expr.Eval(outputExpr, st.ctx)
		if err != nil {
			e.errs[name] = err
			continue
		}
		e.values[name] = result
	}
	return e
}

// publishOutputs publishes outputs into store by their names, and under the
// step's id when it has one. A step without one is named in what is
// reported by its job and where it is written, which is the same each time
// it publishes.
func (st *stepRun) publishOutputs(store *Outputs, jCtx *JobContext, outputs map[string]any) error {
	if st.ID != "" {
		return store.Set(st.ID, outputs)
	}
	return store.SetFlat(jCtx.CurrentJobID+"."+st.repeatID(), outputs)
}

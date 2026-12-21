package engine

import (
	"github.com/mozership/probe/internal/notes"
	"github.com/mozership/probe/internal/outcome"
)

// createStepResult creates the result of a step whose action ran, with the
// status verdict came to. It changes nothing: the step's failure, if any,
// is the one the check left.
func (st *stepRun) createStepResult(name string, jCtx *JobContext, status outcome.Status) outcome.Step {
	result := st.baseResult(name, jCtx)
	result.Status = status
	if status == outcome.StatusError {
		result.Failure = st.failure
	}
	result.Mutation = st.mutation
	result.Response = st.keptResponse(jCtx)
	// The notes are read only of an action that returned: what the context
	// holds after an error is what an earlier attempt of a retry returned.
	var errs []error
	result.Notes, errs = notes.Parse(st.ctx.Res["notes"])
	warnNotes(jCtx.Printer, st.idx, name, errs)

	if st.Echo != "" {
		result.Echo = st.evalEcho()
		result.HasEcho = true
	}

	return result
}

// baseResult is what the result of a step that was not skipped shows,
// whether it passed or failed: where it is, its test, the attempts of its
// retry, its timing, its report and its contract.
func (st *stepRun) baseResult(name string, jCtx *JobContext) outcome.Step {
	result := outcome.Step{
		Index:    st.idx,
		ID:       st.repeatID(),
		Name:     name,
		HasTest:  st.checked() || st.needsNoCheck(jCtx),
		RT:       "",
		WaitTime: st.getWaitTimeForDisplay(),
		Test:     st.Test,
		Elapsed:  st.elapsed(),
	}

	if st.Retry != nil && st.retryAttempt > 0 {
		result.RetryAttempt = st.retryAttempt
		result.RetryMax = st.Retry.MaxAttempts
	}

	if jCtx.Timing {
		if !st.startedAt.IsZero() {
			result.StartedAt = st.startedAt
		}
		if st.ctx.RT.Duration != "" {
			result.RT = st.ctx.RT.Duration
			result.RTSec = st.ctx.RT.Sec
		}
	}
	if v, ok := st.ctx.Res["report"]; ok {
		if report, sok := v.(string); sok {
			result.Report = report
		}
	}

	result.Contract = st.contractMatched()
	return result
}

// createSkippedStepResult creates the outcome.Step of a skipped step
func (st *stepRun) createSkippedStepResult(name string, jCtx *JobContext) outcome.Step {
	return outcome.Step{
		Index:    st.idx,
		ID:       st.repeatID(),
		Name:     name,
		Status:   outcome.StatusSkipped,
		RT:       "",
		WaitTime: st.getWaitTimeForDisplay(),
		HasTest:  false,
	}
}

// createFailedStepResult creates the result of a step that failed before
// its test could run, with the error it failed with.
func (st *stepRun) createFailedStepResult(name string, jCtx *JobContext) outcome.Step {
	result := st.baseResult(name, jCtx)
	result.Status = outcome.StatusError

	// Include error information if available
	if st.err != nil {
		result.Failure = st.errorFailure()
	}

	return result
}

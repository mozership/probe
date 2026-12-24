package engine

import (
	"fmt"
	"time"

	"github.com/mozership/probe/internal/duration"
	"github.com/mozership/probe/internal/outcome"
)

// handleWait processes the wait field and sleeps if necessary
func (st *stepRun) handleWait(jCtx *JobContext) {
	if st.Wait == "" {
		return
	}

	// Evaluate wait expression template first
	waitExpr, err := st.expr.EvalTemplate(st.Wait, st.ctx)
	if err != nil {
		jCtx.Printer.PrintError("wait expression evaluation error: %v", err)
		return
	}

	duration, err := parseWaitDuration(waitExpr)
	if err != nil {
		jCtx.Printer.PrintError("wait duration parsing error: %v", err)
		return
	}

	if duration > 0 {
		st.sleepTold(jCtx, st.progress(jCtx), duration)
	}
}

// sleepTold waits for d, and tells the reporter that the step, which is at p,
// is in a wait and then past it.
func (st *stepRun) sleepTold(jCtx *JobContext, p outcome.Progress, d time.Duration) {
	if d <= 0 {
		return
	}
	waiting := p
	waiting.Wait = st.formatWaitTime(d)
	jCtx.Outcome.NotifyStepUpdate(jCtx.CurrentJobID, waiting)
	time.Sleep(d)
	jCtx.Outcome.NotifyStepUpdate(jCtx.CurrentJobID, p)
}

// parseWaitDuration reads the wait of a step, once its templates are
// evaluated, as duration.Parse reads a duration. Zero waits for nothing.
func parseWaitDuration(wait string) (time.Duration, error) {
	d, err := duration.Parse(wait)
	if err != nil {
		return 0, fmt.Errorf("invalid wait %s: %w", wait, err)
	}
	return d, nil
}

// formatWaitTime formats duration for display
func (st *stepRun) formatWaitTime(duration time.Duration) string {
	if duration < time.Second {
		return duration.String()
	}
	if duration%time.Second == 0 {
		return fmt.Sprintf("%ds", int(duration/time.Second))
	}
	return duration.String()
}

// getWaitTimeForDisplay returns formatted wait time for display
func (st *stepRun) getWaitTimeForDisplay() string {
	if st.Wait == "" {
		return ""
	}

	// Note: st.ctx might not be fully initialized when this is called during result creation
	// So we need to handle template evaluation carefully
	waitExpr := st.Wait
	if st.expr != nil {
		if evaluated, err := st.expr.EvalTemplate(st.Wait, st.ctx); err == nil {
			waitExpr = evaluated
		}
	}

	// A wait that is not a time, or whose templates could not be evaluated
	// yet, shows nothing rather than an error in the result.
	duration, err := parseWaitDuration(waitExpr)
	if err != nil {
		return ""
	}

	return st.formatWaitTime(duration)
}

package engine

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/history"
)

// StepHistory records each attempt of a step in a history of the run, as an
// operation of a model: a read, a write, an add or a remove. The consistency
// action checks the history for an order in which the operations give every
// result that was seen.
type StepHistory struct {
	// Name is the history, which steps of any job may record in.
	Name string `yaml:"name" validate:"required"`
	// Op is the operation, one of history.Ops.
	Op string `yaml:"op" validate:"required,oneof=read write add remove"`
	// Value is the value written, added or removed, evaluated before the
	// attempt, or the value read, evaluated from res after it.
	Value any `yaml:"value"`
	// Key is the key of the operation, evaluated before the attempt, for
	// a service that keeps a value for each key.
	Key any `yaml:"key,omitempty"`
	// OK tells, from res, whether the attempt was done: one that was not,
	// such as a write the service answered with an error, may or may not
	// have taken effect, and a read that was not gave no value. An
	// attempt whose action ended is done when there is no OK.
	OK string `yaml:"ok,omitempty"`
}

// historyAttempt is what an attempt of a step records, from before it ran.
type historyAttempt struct {
	start      time.Time
	value, key any
	hasKey     bool
	err        error
}

// beginHistory evaluates what an attempt of the step records before it runs:
// its key, and the value of an operation other than a read. It returns nil
// for a step that records no history.
func (st *stepRun) beginHistory() *historyAttempt {
	h := st.History
	if h == nil {
		return nil
	}
	a := &historyAttempt{}
	var keyErr, valueErr error
	if h.Key != nil {
		a.key, keyErr = evalHistoryValue(st.expr, "key", h.Key, st.ctx)
		a.hasKey = true
	}
	if h.Op != history.Read {
		a.value, valueErr = evalHistoryValue(st.expr, "value", h.Value, st.ctx)
	}
	a.err = errors.Join(keyErr, valueErr)
	return a
}

// endHistory records the attempt a was begun for in the history of the run.
// ended is whether the action came to a result, which r is; one that did
// not may still have taken effect.
func (st *stepRun) endHistory(jCtx *JobContext, a *historyAttempt, end time.Time, ended bool, r ActionResult) {
	if a == nil || jCtx.runEnv == nil {
		return
	}
	h := st.History
	book := jCtx.histories
	e := history.Entry{
		Op: h.Op, Value: a.value, Key: a.key, HasKey: a.hasKey,
		Start: book.Since(a.start),
		Job:   jCtx.jobName, JobID: jCtx.CurrentJobID, Step: st.expandedName,
		Index: st.idx, Attempt: max(st.attempt, 1),
	}
	if jCtx.repeating() {
		e.Run = jCtx.RepeatCurrent + 1
	}
	err := a.err
	if ended {
		after := st.ctx
		after.Req, after.Res, after.Status, after.RT = r.Req, r.Res, r.Status, r.RT
		done := true
		if h.OK != "" {
			out, okErr := st.expr.Eval(h.OK, after)
			b, isBool := out.(bool)
			switch {
			case okErr != nil:
				err = errors.Join(err, &expr.FieldError{Path: "ok", Err: okErr})
			case !isBool:
				err = errors.Join(err, &expr.FieldError{Path: "ok", Err: fmt.Errorf("must come to true or false, got %T", out)})
			default:
				done = b
			}
		}
		if done && h.Op == history.Read {
			var valErr error
			e.Value, valErr = evalHistoryValue(st.expr, "value", h.Value, after)
			err = errors.Join(err, valErr)
		}
		if done {
			e.End, e.Ended = book.Since(end), true
		}
	}
	// A read that was not done gave no value, and shows nothing.
	if h.Op == history.Read && !e.Ended && err == nil {
		return
	}
	if err != nil {
		e.Err = err.Error()
	}
	book.Record(h.Name, e)
}

// evalHistoryValue evaluates v, the value or the key of a step's history,
// against env, keeping the type of a single template.
func evalHistoryValue(ev *expr.Expr, field string, v any, env any) (any, error) {
	out, err := ev.EvalTemplateMap(map[string]any{field: v}, env)
	if err != nil {
		return nil, err
	}
	return out[field], nil
}

// historyNames returns the names of the histories the steps of w record
// in.
func (w *Workflow) historyNames() []string {
	var names []string
	for _, job := range w.Jobs {
		for _, st := range job.Steps {
			if st != nil && st.History != nil && !slices.Contains(names, st.History.Name) {
				names = append(names, st.History.Name)
			}
		}
	}
	return names
}

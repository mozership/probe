package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mozership/probe/internal/consistency"
	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/suggest"
)

// recorder is a step that records its attempts in a history.
type recorder struct {
	job, step int
	op        string
}

// checkHistories reports a history read by histories.<name> that no step
// records, and one recorded that no step reads; a step that reads a history
// before every step that records it has run, so that what it reads is not
// whole; and a consistency step that checks a history against a model that
// has no operation a step records in it.
func (c *checker) checkHistories() {
	recorders := c.historyRecorders()
	names := slices.Sorted(maps.Keys(recorders))
	needs := c.ancestors()
	read := map[string]bool{}
	// readAny is whether a step reads histories in a way whose name is
	// known only when it runs, as histories[vars.name], or as a whole, so
	// that it may read any.
	readAny := false

	c.eachExpr(func(e exprAt) {
		keys, dynamic := expr.ExprRefs(e.input, "histories")
		if dynamic {
			// It may read any history, which may not be whole either.
			readAny = true
			for _, name := range names {
				c.checkHistoryWhole(e, name, recorders[name], needs)
			}
		}
		for _, name := range keys {
			read[name] = true
			if _, ok := recorders[name]; !ok {
				msg := fmt.Sprintf("%s: histories.%s is recorded by no step; a step records it with history: {name: %s, op: ...}", e.field, name, name)
				if s := suggest.Within(name, names, 2); s != "" {
					msg += fmt.Sprintf("; did you mean %q?", s)
				}
				c.addOnce(SeverityError, e.path, e.where, "%s", msg)
				continue
			}
			c.checkHistoryWhole(e, name, recorders[name], needs)
		}
	})
	for _, name := range names {
		if read[name] || readAny {
			continue
		}
		r := recorders[name][0]
		path := fmt.Sprintf("jobs[%d].steps[%d].history.name", r.job, r.step)
		c.add(SeverityWarning, c.line(path), c.stepWhere(r.job, r.step), "history: %s is recorded but no step reads histories.%s, as a step of the consistency action does to check it", name, name)
	}
	c.checkConsistencyModels(recorders, needs)
}

// historyRecorders returns the steps that record each history, by its name.
func (c *checker) historyRecorders() map[string][]recorder {
	recorders := map[string][]recorder{}
	for i, job := range c.wf.Jobs {
		for j, st := range job.Steps {
			if st == nil || st.History == nil || st.History.Name == "" {
				continue
			}
			name := st.History.Name
			recorders[name] = append(recorders[name], recorder{job: i, step: j, op: st.History.Op})
		}
	}
	return recorders
}

// checkHistoryWhole reports e when the history called name, which recorders
// record, may not hold every operation by the time e reads it. needs are
// the jobs each job needs; see ancestors.
func (c *checker) checkHistoryWhole(e exprAt, name string, recorders []recorder, needs []map[int]bool) {
	// The runs of a job that repeats with async overlap, so a step of
	// one run may read before an earlier step of another has recorded.
	repeat := c.wf.Jobs[e.job].Repeat
	overlaps := repeat != nil && repeat.Async
	for _, r := range recorders {
		// A job's skipif is read before its steps, at step -1.
		if r.job == e.job && r.step < e.step && !overlaps {
			continue
		}
		if r.job != e.job && needs[e.job][r.job] {
			continue
		}
		var why string
		switch {
		case r.job == e.job && overlaps:
			why = fmt.Sprintf("%s records it in runs of this job that overlap, as it repeats with async; read it in a job that needs this one", c.stepWhere(r.job, r.step))
		case r.job == e.job:
			why = fmt.Sprintf("%s records it after this step", c.stepWhere(r.job, r.step))
		default:
			why = fmt.Sprintf("%s records it, in a job this one does not need; %s", c.stepWhere(r.job, r.step), c.needIt(r.job))
		}
		c.addOnce(SeverityWarning, e.path, e.where, "%s: histories.%s may not hold every operation, as %s", e.field, name, why)
		return
	}
}

// recordsAfter reports whether r records only once the step at index j of
// the job at index i has read the histories, so that what r records is not
// in what the step reads: r is a later step of the same job, which does not
// repeat, or the step itself, which records once its action has returned,
// when no earlier entry of its iteration recorded, as the step's with is
// evaluated once for all its attempts; or a step of a job that needs that
// job.
func (c *checker) recordsAfter(r recorder, i, j int, needs []map[int]bool) bool {
	if r.job == i {
		if c.wf.Jobs[i].Repeat != nil {
			return false
		}
		st := c.wf.Jobs[i].Steps[j]
		return r.step > j || r.step == j && len(st.Iteration.Entries) <= 1 && st.Iteration.Expr == ""
	}
	return needs[r.job][i]
}

// needIt tells how a job comes to need the job at i: by its id.
func (c *checker) needIt(i int) string {
	if id := c.wf.Jobs[i].ID; id != "" {
		return fmt.Sprintf("add %s to its needs", id)
	}
	return "give that job an id and add it to the needs of this one"
}

// checkConsistencyModels reports a step of the consistency action whose
// model has no operation a step records in the history it checks, which
// the check would refuse once every step had run.
func (c *checker) checkConsistencyModels(recorders map[string][]recorder, needs []map[int]bool) {
	for i, job := range c.wf.Jobs {
		for j, st := range job.Steps {
			if st == nil || st.Uses != "consistency" {
				continue
			}
			model, ok := st.With["model"].(string)
			ops := consistency.ModelOps(model)
			if !ok || ops == nil {
				continue
			}
			// Only a history given as a single template, as
			// "{{ histories.settings }}", is known by its name.
			h, ok := st.With["history"].(string)
			if !ok || strings.TrimSpace(expr.ReplaceTemplates(h, "")) != "" {
				continue
			}
			inputs := expr.TemplateExprs(h)
			if len(inputs) != 1 {
				continue
			}
			// Only the history itself, not one an expression makes of it,
			// as filter(histories.stock, .op == "read"), holds every
			// operation a step records in it.
			name, ok := expr.Member(inputs[0], "histories")
			if !ok {
				continue
			}
			for _, r := range recorders[name] {
				if slices.Contains(ops, r.op) || c.recordsAfter(r, i, j, needs) {
					continue
				}
				path := fmt.Sprintf("jobs[%d].steps[%d].with.model", i, j)
				c.addOnce(SeverityError, path, c.stepWhere(i, j), "with.model: a %s has no %s, which %s records in histories.%s; a %s has %s", model, r.op, c.stepWhere(r.job, r.step), name, model, strings.Join(ops, ", "))
				break
			}
		}
	}
}

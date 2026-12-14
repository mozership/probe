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
	names := slices.Sorted(maps.Keys(recorders))
	needs := c.ancestors()
	read := map[string]bool{}

	c.eachExpr(func(e exprAt) {
		for _, chain := range expr.Reads(e.input, "histories") {
			name := chain[0]
			read[name] = true
			recs, ok := recorders[name]
			if !ok {
				msg := fmt.Sprintf("%s: histories.%s is recorded by no step; a step records it with history: {name: %s, op: ...}", e.field, name, name)
				if s := suggest.Within(name, names, 2); s != "" {
					msg += fmt.Sprintf("; did you mean %q?", s)
				}
				c.addOnce(SeverityError, e.path, e.where, "%s", msg)
				continue
			}
			if e.step < 0 {
				continue
			}
			for _, r := range recs {
				if r.job == e.job && r.step < e.step {
					continue
				}
				if r.job != e.job && needs[e.job][r.job] {
					continue
				}
				var why string
				if r.job == e.job {
					why = fmt.Sprintf("%s records it after this step", c.stepWhere(r.job, r.step))
				} else {
					why = fmt.Sprintf("%s records it, in a job this one does not need; %s", c.stepWhere(r.job, r.step), c.needIt(r.job))
				}
				c.addOnce(SeverityWarning, e.path, e.where, "%s: histories.%s may not hold every operation, as %s", e.field, name, why)
				break
			}
		}
	})
	for _, name := range names {
		if read[name] {
			continue
		}
		r := recorders[name][0]
		path := fmt.Sprintf("jobs[%d].steps[%d].history.name", r.job, r.step)
		c.add(SeverityWarning, c.line(path), c.stepWhere(r.job, r.step), "history: %s is recorded but no step reads histories.%s, as a step of the consistency action does to check it", name, name)
	}
	c.checkConsistencyModels(recorders)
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
func (c *checker) checkConsistencyModels(recorders map[string][]recorder) {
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
			chains := expr.Reads(inputs[0], "histories")
			if len(chains) != 1 {
				continue
			}
			name := chains[0][0]
			for _, r := range recorders[name] {
				if slices.Contains(ops, r.op) {
					continue
				}
				path := fmt.Sprintf("jobs[%d].steps[%d].with.model", i, j)
				c.addOnce(SeverityError, path, c.stepWhere(i, j), "with.model: a %s has no %s, which %s records in histories.%s; a %s has %s", model, r.op, c.stepWhere(r.job, r.step), name, model, strings.Join(ops, ", "))
				break
			}
		}
	}
}

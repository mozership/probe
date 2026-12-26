package check

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mozership/probe/internal/engine"
	"github.com/mozership/probe/internal/expr"
)

// checkRepeatTests checks that the tests of a repeated job read steps of the
// job by their ids, and fields that they have; that only the test against
// the run compared to reads it, under baseline.steps; and that this test
// reads it.
func (c *checker) checkRepeatTests() {
	for i, job := range c.wf.Jobs {
		if job.Repeat == nil {
			continue
		}
		ids := make([]string, 0, len(job.Steps))
		for j, st := range job.Steps {
			if st == nil {
				continue
			}
			ids = append(ids, st.IDAt(j))
		}
		for _, t := range job.Repeat.Tests() {
			c.checkRepeatTest(i, t, ids)
		}
	}
}

// checkRepeatTest checks t, a test of the repeated job at i, whose steps
// have ids.
func (c *checker) checkRepeatTest(i int, t engine.RepeatTest, ids []string) {
	if strings.TrimSpace(t.Test) == "" || expr.Parse(t.Test) != nil {
		return
	}
	key := "repeat." + t.Key
	path := fmt.Sprintf("jobs[%d].%s", i, key)
	add := func(severity, msg string) {
		if msg != "" {
			c.addOnce(severity, path, c.jobWhere(i), "%s: %s", key, msg)
		}
	}
	for _, chain := range expr.Reads(t.Test, "steps") {
		add(SeverityError, repeatChainProblem("steps", chain, ids, engine.RepeatRunFields))
	}
	baseline := expr.Reads(t.Test, "baseline")
	// A test against the run compared to that reads it by a key known only
	// when it runs is refused as the workflow is loaded; see
	// Repeat.Validate.
	readsBaseline := len(baseline) > 0 || len(expr.ReadsByVariableKey(t.Test, "baseline")) > 0
	if t.Key == "test" {
		if readsBaseline {
			add(SeverityError, "baseline is read only by repeat.baseline_test")
		}
		return
	}
	if !readsBaseline {
		add(SeverityWarning, "it reads nothing under baseline, so it can go in repeat.test")
	}
	for _, chain := range baseline {
		add(SeverityError, baselineChainProblem(chain, ids))
	}
}

// baselineChainProblem returns what is wrong with chain, read under
// baseline, given the ids of the steps of the job; empty when nothing is.
func baselineChainProblem(chain, ids []string) string {
	if chain[0] != "steps" {
		return fmt.Sprintf("baseline has no %s; it has steps", chain[0])
	}
	if len(chain) == 1 {
		return ""
	}
	return repeatChainProblem("baseline.steps", chain[1:], ids, engine.BaselineRunFields)
}

// repeatChainProblem returns what is wrong with chain, read by a test of a
// repeated job under prefix, given the ids of the steps of the job and the
// fields that a step has there; empty when nothing is.
func repeatChainProblem(prefix string, chain, ids, fields []string) string {
	switch {
	case !slices.Contains(ids, chain[0]):
		return fmt.Sprintf("%s.%s is not a step of the job; its steps are %s",
			prefix, chain[0], strings.Join(ids, ", "))
	case len(chain) > 1 && !slices.Contains(fields, chain[1]):
		return fmt.Sprintf("%s.%s has no %s; it has %s",
			prefix, chain[0], chain[1], strings.Join(fields, ", "))
	case len(chain) > 2 && chain[1] != engine.RunFieldRT:
		return fmt.Sprintf("%s.%s.%s is a number, which has no %s",
			prefix, chain[0], chain[1], chain[2])
	case len(chain) > 2 && !slices.Contains(engine.RepeatRTFields, chain[2]):
		return fmt.Sprintf("%s.%s.rt has no %s; it has %s",
			prefix, chain[0], chain[2], strings.Join(engine.RepeatRTFields, ", "))
	case len(chain) > 3:
		return fmt.Sprintf("%s.%s.rt.%s is a number, which has no %s",
			prefix, chain[0], chain[2], chain[3])
	}
	return ""
}

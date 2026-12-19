package check

import (
	"fmt"
	"strings"

	"github.com/mozership/probe/internal/engine"
	"github.com/mozership/probe/internal/loosen"
	"github.com/mozership/probe/internal/workflowfile"
)

// Base is an earlier version of a workflow, which Check compares the
// workflow with to tell where it checks less than that version did.
type Base struct {
	// Path is the files of the earlier version, as Check takes path.
	Path string
	// Name is what the version is called in what Check tells, such as
	// origin/main.
	Name string
}

// checkBase warns of where the workflow checks less than base, the earlier
// version of it, did: a test removed or eased, a skipif added, and more
// retries or time given, each on the line of the workflow it is on. A
// workflow that checks something else, as a test whose conditions were
// replaced does, is warned of too, for a person to tell whether it checks
// what it did. It is called once the workflow is loaded and the action.yml
// of its external actions read, for the keys of with that ask for a
// contract.
func (c *checker) checkBase(base *Base) {
	if base == nil {
		return
	}
	prior, err := loadBase(base.Path, c.opts.Actions)
	if err != nil {
		c.add(SeverityWarning, 0, "", "%s: the workflow there could not be read, so it is not compared with: %s", base.Name, engine.FirstLine(err.Error()))
		return
	}
	for _, ch := range loosen.Compare(c.loosenWorkflow(prior), c.loosenWorkflow(c.wf)) {
		msg := fmt.Sprintf("since %s, %s", base.Name, ch.Message)
		switch {
		case ch.Job < 0:
			c.add(SeverityWarning, 0, "", "%s", msg)
		case ch.Step < 0:
			path := fmt.Sprintf("jobs[%d]", ch.Job)
			c.add(SeverityWarning, c.line(join(path, ch.Key)), c.jobWhere(ch.Job), "%s", msg)
		default:
			path := fmt.Sprintf("jobs[%d].steps[%d]", ch.Job, ch.Step)
			c.add(SeverityWarning, c.line(join(path, ch.Key)), c.stepWhere(ch.Job, ch.Step), "%s", msg)
		}
	}
}

// loadBase loads the workflow at path as a run loads it.
func loadBase(path string, actions []string) (*engine.Workflow, error) {
	files, err := workflowfile.Paths(path)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no YAML file", path)
	}
	data, contents, err := workflowfile.Read(files, engine.ReadFile)
	if err != nil {
		return nil, err
	}
	src, err := engine.NewSource(files, contents, data)
	if err != nil {
		return nil, err
	}
	wf, _, _, err := engine.LoadSource(path, actions, src)
	return wf, err
}

// loosenWorkflow returns what wf checks, as loosen compares it.
func (c *checker) loosenWorkflow(wf *engine.Workflow) loosen.Workflow {
	var out loosen.Workflow
	for _, job := range wf.Jobs {
		j := loosen.Job{Name: job.Name, ID: job.ID, SkipIf: strings.TrimSpace(job.SkipIf)}
		if job.Repeat != nil {
			j.Repeat = &loosen.Repeat{Count: job.Repeat.Count, Test: job.Repeat.Test, BaselineTest: job.Repeat.BaselineTest}
		}
		for _, st := range job.Steps {
			if st == nil {
				// A step that is not written holds no place to compare,
				// and is told of by the rest of the check.
				continue
			}
			j.Steps = append(j.Steps, c.loosenStep(st))
		}
		out.Jobs = append(out.Jobs, j)
	}
	return out
}

func (c *checker) loosenStep(st *engine.Step) loosen.Step {
	s := loosen.Step{
		Name:    st.Name,
		ID:      st.ID,
		Uses:    st.Uses,
		Test:    st.Test,
		SkipIf:  strings.TrimSpace(st.SkipIf),
		Timeout: st.Timeout.Duration,
		Wait:    strings.TrimSpace(st.Wait),
	}
	if s.Timeout <= 0 {
		s.Timeout = engine.DefaultStepTimeout
	}
	if st.Retry != nil {
		s.Retry = &loosen.Retry{MaxAttempts: st.Retry.MaxAttempts, Interval: st.Retry.Interval.Duration}
	}
	switch {
	case st.Iteration.Expr != "":
		s.Iteration = &loosen.Iteration{Expr: st.Iteration.Expr}
	case st.Iteration.Entries != nil:
		s.Iteration = &loosen.Iteration{Entries: len(st.Iteration.Entries)}
	}
	if st.History != nil {
		s.History = st.History.Name
	}
	for _, key := range c.contracts[st.Uses] {
		if _, ok := st.With[key].(map[string]any); ok {
			s.Contracts = append(s.Contracts, key)
		}
	}
	return s
}

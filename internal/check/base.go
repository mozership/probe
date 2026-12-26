package check

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/engine"
	"github.com/mozership/probe/internal/loosening"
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
	// Tree is the directory the files of the earlier version were written
	// to, and Repository the top of the work tree they were taken from. A
	// file of the work tree that the earlier version reads, as an include
	// by an absolute path does, is read as it is now rather than as it was,
	// so the versions are not compared. When either is empty, nothing is
	// looked for.
	Tree, Repository string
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
	prior, err := loadBase(base, c.opts.Actions)
	if err != nil {
		c.add(SeverityWarning, 0, "", "%s: the workflow there could not be read, so it is not compared with: %s", base.Name, engine.FirstLine(err.Error()))
		return
	}
	was, _ := checksOfWorkflow(prior, c.baseContracts(prior))
	now, places := checksOfWorkflow(c.wf, c.contracts)
	for _, ch := range loosening.Compare(was, now) {
		msg := fmt.Sprintf("since %s, %s", base.Name, ch.Message)
		switch {
		case ch.Job < 0:
			c.add(SeverityWarning, 0, "", "%s", msg)
		case ch.Step < 0:
			path := fmt.Sprintf("jobs[%d]", ch.Job)
			c.add(SeverityWarning, c.line(join(path, ch.Key)), c.jobWhere(ch.Job), "%s", msg)
		default:
			j := places[ch.Job][ch.Step]
			path := fmt.Sprintf("jobs[%d].steps[%d]", ch.Job, j)
			c.add(SeverityWarning, c.line(join(path, ch.Key)), c.stepWhere(ch.Job, j), "%s", msg)
		}
	}
}

// loadBase loads the workflow at path as a run loads it.
func loadBase(base *Base, actions []string) (*engine.Workflow, error) {
	path := base.Path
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
	// A file that could not be included leaves out what it holds, which
	// would be told as removed.
	if len(src.Problems) > 0 {
		return nil, errors.New(src.Problems[0].Msg)
	}
	if base.Tree != "" && base.Repository != "" {
		for _, f := range src.Files {
			if inWorkTree(f.Name, base.Tree, base.Repository) {
				return nil, fmt.Errorf("it includes %s, which is read as it is now, not as it was", f.Name)
			}
		}
	}
	wf, _, _, err := engine.LoadSource(path, actions, src)
	if err != nil {
		return nil, err
	}
	if base.Tree != "" && base.Repository != "" {
		if err := actionsInWorkTree(wf, base); err != nil {
			return nil, err
		}
	}
	return wf, nil
}

// actionsInWorkTree returns an error for a local action wf uses that is in
// the work tree. The action.yml of one named by an absolute path is read
// from there too, and with it the contracts the action asks for.
func actionsInWorkTree(wf *engine.Workflow, base *Base) error {
	for _, job := range wf.Jobs {
		for _, st := range job.Steps {
			if st == nil {
				continue
			}
			dir := localActionDir(wf, st.Uses)
			if dir == "" {
				continue
			}
			// Its action.yml may be a link of its own.
			if inWorkTree(dir, base.Tree, base.Repository) || inWorkTree(filepath.Join(dir, "action.yml"), base.Tree, base.Repository) {
				return fmt.Errorf("it uses the action %s, whose action.yml is read as it is now, not as it was", st.Uses)
			}
		}
	}
	return nil
}

// localActionDir returns the directory of the local action that uses names
// in a step of wf, cleaned as the action is read from it, or "" when it
// names none.
func localActionDir(wf *engine.Workflow, uses string) string {
	if !actionref.IsExternal(uses) {
		return ""
	}
	ref, err := actionref.Parse(uses)
	if err != nil || ref.Local == "" {
		return ""
	}
	dir := ref.Local
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(wf.BaseDir(), dir)
	}
	return filepath.Clean(dir)
}

// baseContracts returns the keys of with that ask each action of wf, the
// earlier version, to check a step against a contract: those of the
// built-in actions, and those the action.yml of each external action
// declares as that version reads it, relative to its own files. An
// action.yml that cannot be read declares none.
func (c *checker) baseContracts(wf *engine.Workflow) map[string][]string {
	contracts := maps.Clone(c.opts.Contracts)
	if contracts == nil {
		contracts = map[string][]string{}
	}
	if c.opts.Manifest == nil {
		return contracts
	}
	read := map[string]bool{}
	for _, job := range wf.Jobs {
		for _, st := range job.Steps {
			if st == nil || !actionref.IsExternal(st.Uses) || read[st.Uses] {
				continue
			}
			read[st.Uses] = true
			if m, err := c.opts.Manifest(st.Uses, wf.BaseDir()); err == nil && len(m.Contracts) > 0 {
				contracts[st.Uses] = m.Contracts
			}
		}
	}
	return contracts
}

// checksOfWorkflow returns what wf checks, as loosening compares it, with the
// keys of with that ask each action for a contract. places holds, for each
// job, the index in wf of each step compared, as a step that is not
// written is left out.
func checksOfWorkflow(wf *engine.Workflow, contracts map[string][]string) (out loosening.Workflow, places [][]int) {
	for _, job := range wf.Jobs {
		// The ID loading gives a job by its place is not matched by, as a
		// job moved or removed before it would take another's.
		j := loosening.Job{Name: job.Name, ID: job.GivenID(), SkipIf: strings.TrimSpace(job.SkipIf)}
		if job.Repeat != nil {
			j.Repeat = &loosening.Repeat{Count: job.Repeat.Count, Test: job.Repeat.Test, BaselineTest: job.Repeat.BaselineTest}
		}
		var place []int
		for k, st := range job.Steps {
			if st == nil {
				// A step that is not written holds no place to compare,
				// and is told of by the rest of the check.
				continue
			}
			j.Steps = append(j.Steps, checksOfStep(st, contracts))
			place = append(place, k)
		}
		out.Jobs = append(out.Jobs, j)
		places = append(places, place)
	}
	return out, places
}

func checksOfStep(st *engine.Step, contracts map[string][]string) loosening.Step {
	s := loosening.Step{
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
		s.Retry = &loosening.Retry{MaxAttempts: st.Retry.MaxAttempts, Interval: st.Retry.Interval.Duration}
	}
	switch {
	case st.Iteration.Expr != "":
		s.Iteration = &loosening.Iteration{Expr: st.Iteration.Expr}
	case len(st.Iteration.Entries) > 0:
		// A written list with no entry runs the step once, as no
		// iteration does.
		s.Iteration = &loosening.Iteration{Entries: len(st.Iteration.Entries)}
	}
	if st.History != nil {
		s.History = st.History.Name
	}
	for _, key := range contracts[st.Uses] {
		if _, ok := st.With[key].(map[string]any); ok {
			s.Contracts = append(s.Contracts, key)
		}
	}
	return s
}

// inWorkTree reports whether name, a file read, is one of the work tree at
// repository rather than one of tree, where the earlier version was written.
// Both the path as it is written and the one its links lead to are looked
// at for the repository, so that a file of the repository that is a link to
// one outside it is one of the work tree too; only the one its links lead
// to for tree.
func inWorkTree(name, tree, repository string) bool {
	paths := resolvedToo(name)
	if len(paths) == 0 {
		return false
	}
	within := func(dir string, paths []string) bool {
		for _, d := range resolvedToo(dir) {
			for _, p := range paths {
				if rel, err := filepath.Rel(d, p); err == nil && filepath.IsLocal(rel) {
					return true
				}
			}
		}
		return false
	}
	// A file is of tree by where it is read from, the path its links lead
	// to, which is the last: written, it may name tree but lead elsewhere.
	return !within(tree, paths[len(paths)-1:]) && within(repository, paths)
}

// resolvedToo returns p as an absolute path, and as the one its links lead
// to when that is another. The links are resolved in p as it is written,
// before its .. are taken away, as a link followed by .. leads out of
// where the link is.
func resolvedToo(p string) []string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil
	}
	out := []string{abs}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		if r, err = filepath.Abs(r); err == nil && r != abs {
			out = append(out, r)
		}
	}
	return out
}

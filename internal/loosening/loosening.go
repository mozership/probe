// Package loosening finds where a workflow checks less than an earlier
// version of it did: a job, a step or a test removed, a condition of a test
// taken out or eased, a skipif added, and more retries or more time given.
// A pull request that makes a test pass by checking less is then told
// apart from one that changes only what is tested.
//
// It compares the workflows as Probe loads them, the defaults set, and
// reads nothing but what it is given.
package loosening

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Workflow is what a workflow checks, as Compare reads it.
type Workflow struct {
	Jobs []Job
}

// Job is a job of a workflow.
type Job struct {
	Name string
	// ID is the id the job is given, empty when it has none.
	ID     string
	SkipIf string
	Repeat *Repeat
	Steps  []Step
}

// Repeat is how a job is repeated.
type Repeat struct {
	Count        int
	Test         string
	BaselineTest string
}

// Step is a step of a job.
type Step struct {
	Name string
	// ID is the id the step is given, empty when it has none.
	ID     string
	Uses   string
	Test   string
	SkipIf string
	Retry  *Retry
	// Timeout is how long an attempt of the step may take, the default
	// when the workflow sets none.
	Timeout time.Duration
	// Wait is the step's wait, as it is written.
	Wait      string
	Iteration *Iteration
	// History is the history the step records in, empty when none.
	History string
	// Contracts are the keys of with that ask the action to check the
	// step against a contract, such as an OpenAPI document.
	Contracts []string
}

// Retry is how a step is retried.
type Retry struct {
	MaxAttempts int
	Interval    time.Duration
}

// Iteration is what a step is run for each of.
type Iteration struct {
	// Entries is how many entries the list written in the workflow has,
	// one at least: a step whose list has none runs once, as one without
	// iteration does, and is given no Iteration.
	Entries int
	// Expr is the template the list is read from, empty for a list
	// written in the workflow.
	Expr string
}

// Change is where the workflow checks less than the earlier one did, or
// checks something else that a person is to look at.
type Change struct {
	// Job is the index of the job in the workflow; -1 for a job that the
	// earlier one has and it does not.
	Job int
	// Step is the index of the step in its job; -1 for what is of the job,
	// a step removed from it included.
	Step int
	// Key is the key of the job or the step that changed, such as test or
	// repeat.count; empty for a step or a job removed.
	Key string
	// Message tells what changed, with what it was.
	Message string
}

// Compare returns where head checks less than base, or checks something
// else, in the order of head's jobs and steps, with what base has and head
// does not after those of each job, and the jobs removed last.
func Compare(base, head Workflow) []Change {
	var out []Change
	pairs, removed := match(base.Jobs, head.Jobs, jobKey)
	for i, b := range pairs {
		if b < 0 {
			continue
		}
		out = append(out, compareJob(i, base.Jobs[b], head.Jobs[i])...)
	}
	for _, b := range removed {
		job := base.Jobs[b]
		out = append(out, Change{
			Job:     -1,
			Step:    -1,
			Message: fmt.Sprintf("job %q removed, with %s", job.Name, stepsAndTests(job.Steps)),
		})
	}
	return out
}

func compareJob(i int, base, head Job) []Change {
	var out []Change
	add := func(step int, key, format string, args ...any) {
		out = append(out, Change{Job: i, Step: step, Key: key, Message: fmt.Sprintf(format, args...)})
	}

	for _, c := range compareSkipIf(base.SkipIf, head.SkipIf, "job") {
		add(-1, "skipif", "%s", c)
	}
	switch {
	case base.Repeat == nil && head.Repeat == nil:
	case head.Repeat == nil:
		add(-1, "repeat", "repeat removed, which ran the job %s", times(base.Repeat.Count))
	default:
		// A job without repeat runs once.
		was := Repeat{Count: 1}
		if base.Repeat != nil {
			was = *base.Repeat
		}
		now := *head.Repeat
		if now.Count < was.Count {
			add(-1, "repeat.count", "repeat.count lowered to %d, from %d", now.Count, was.Count)
		}
		// With repeat.test, the job passes by it, whatever the tests of
		// its steps say.
		if strings.TrimSpace(was.Test) == "" && strings.TrimSpace(now.Test) != "" {
			add(-1, "repeat.test", "repeat.test added, which decides whether the job passes in place of the tests of its steps: %s", now.Test)
		}
		for _, c := range compareTest("repeat.test", was.Test, now.Test) {
			add(-1, "repeat.test", "%s", c)
		}
		for _, c := range compareTest("repeat.baseline_test", was.BaselineTest, now.BaselineTest) {
			add(-1, "repeat.baseline_test", "%s", c)
		}
	}

	pairs, removed := match(base.Steps, head.Steps, stepKey)
	for j, b := range pairs {
		if b < 0 {
			continue
		}
		for _, c := range compareStep(base.Steps[b], head.Steps[j]) {
			add(j, c.key, "%s", c.msg)
		}
	}
	for _, b := range removed {
		st := base.Steps[b]
		msg := fmt.Sprintf("step %s removed", stepName(st, b))
		if st.Test != "" {
			msg += ", which tested " + st.Test
		}
		add(-1, "", "%s", msg)
	}
	return out
}

// keyed is a change of a step, by the key it is on.
type keyed struct {
	key, msg string
}

func compareStep(base, head Step) []keyed {
	var out []keyed
	add := func(key, format string, args ...any) {
		out = append(out, keyed{key, fmt.Sprintf(format, args...)})
	}

	for _, c := range compareTest("test", base.Test, head.Test) {
		add("test", "%s", c)
	}
	for _, c := range compareSkipIf(base.SkipIf, head.SkipIf, "step") {
		add("skipif", "%s", c)
	}

	// A step without retry is tried once.
	baseAttempts, headAttempts := 1, 1
	if base.Retry != nil {
		baseAttempts = base.Retry.MaxAttempts
	}
	if head.Retry != nil {
		headAttempts = head.Retry.MaxAttempts
	}
	switch {
	case headAttempts > 1 && baseAttempts <= 1:
		add("retry", "retry added, with %s", attempts(headAttempts))
	case headAttempts > baseAttempts:
		add("retry.max_attempts", "retry.max_attempts raised to %d, from %d", headAttempts, baseAttempts)
	}
	if baseAttempts > 1 && headAttempts > 1 && head.Retry.Interval > base.Retry.Interval {
		add("retry.interval", "retry.interval raised to %s, from %s", head.Retry.Interval, base.Retry.Interval)
	}

	if head.Timeout > base.Timeout {
		add("timeout", "timeout raised to %s, from %s", head.Timeout, base.Timeout)
	}
	if c, ok := compareWait(base.Wait, head.Wait); ok {
		add("wait", "%s", c)
	}
	if c, ok := compareIteration(base.Iteration, head.Iteration); ok {
		add("iteration", "%s", c)
	}

	if base.History != "" && head.History == "" {
		add("history", "history removed, which recorded the step in %s", base.History)
	}
	for _, key := range base.Contracts {
		if !slices.Contains(head.Contracts, key) {
			add("with."+key, "with.%s no longer checks the step against a contract", key)
		}
	}
	return out
}

// compareSkipIf tells of a skipif added or changed; one removed runs what
// it skipped, which checks more.
func compareSkipIf(base, head, what string) []string {
	switch {
	case head == "" || head == base:
		return nil
	case base == "":
		return []string{fmt.Sprintf("skipif added, so the %s may not run: %s", what, head)}
	}
	if same(base, head) {
		return nil
	}
	return []string{fmt.Sprintf("skipif changed to %s, from %s", head, base)}
}

// same reports whether a and b, expressions, are written apart only in
// spacing or parentheses.
func same(a, b string) bool {
	ca, okA := conditions(a)
	cb, okB := conditions(b)
	return okA && okB && slices.Equal(ca, cb)
}

func compareWait(base, head string) (string, bool) {
	if head == "" || head == base {
		return "", false
	}
	h, okH := parseDuration(head)
	if base == "" {
		if okH && h <= 0 {
			return "", false
		}
		return "wait added: " + head, true
	}
	b, okB := parseDuration(base)
	switch {
	case okB && okH && h > b:
		return fmt.Sprintf("wait raised to %s, from %s", h, b), true
	case okB && okH:
		return "", false
	}
	return fmt.Sprintf("wait changed to %s, from %s", head, base), true
}

func compareIteration(base, head *Iteration) (string, bool) {
	switch {
	case base == nil && head == nil:
		return "", false
	case base == nil:
		// A step without iteration runs once, and one whose template gives
		// no entry does not run.
		if head.Expr != "" {
			return fmt.Sprintf("iteration added: %s, so the step runs once for each entry it gives, and not at all for none", head.Expr), true
		}
		return "", false
	case head == nil:
		if base.Expr != "" {
			return "iteration removed, which was " + base.Expr, true
		}
		return fmt.Sprintf("iteration removed, which had %s", entries(base.Entries)), true
	case base.Expr == "" && head.Expr == "":
		if head.Entries < base.Entries {
			return fmt.Sprintf("iteration has %s, from %d", entries(head.Entries), base.Entries), true
		}
		return "", false
	case base.Expr != "" && head.Expr == base.Expr:
		return "", false
	case base.Expr != "" && head.Expr != "":
		return fmt.Sprintf("iteration changed to %s, from %s", head.Expr, base.Expr), true
	case base.Expr != "":
		return fmt.Sprintf("iteration changed to %s, from %s", entries(head.Entries), base.Expr), true
	}
	return fmt.Sprintf("iteration changed to %s, from %s", head.Expr, entries(base.Entries)), true
}

// jobKey and stepKey are what a job and a step are known by when the
// versions are matched.
func jobKey(j Job) itemKey {
	return itemKey{id: j.ID, name: j.Name}
}

func stepKey(s Step) itemKey {
	return itemKey{id: s.ID, name: s.Name, uses: s.Uses}
}

func stepName(st Step, i int) string {
	switch {
	case st.Name != "":
		return fmt.Sprintf("%q", st.Name)
	case st.ID != "":
		return fmt.Sprintf("%q", st.ID)
	}
	return fmt.Sprintf("%d", i)
}

func stepsAndTests(steps []Step) string {
	tests := 0
	for _, st := range steps {
		if st.Test != "" {
			tests++
		}
	}
	return plural(len(steps), "step") + " and " + plural(tests, "test")
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", n)
}

func attempts(n int) string { return plural(n, "attempt") }

func entries(n int) string { return plural(n, "entry") }

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if word == "entry" {
		return fmt.Sprintf("%d entries", n)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

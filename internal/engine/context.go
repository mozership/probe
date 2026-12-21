package engine

import (
	"fmt"
	"sync"

	"github.com/mozership/probe/internal/actionstate"
	"github.com/mozership/probe/internal/history"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/procgroup"
	"github.com/mozership/probe/internal/schedule"
	"github.com/mozership/probe/sdk"
)

// newBackground returns the tracker of the processes a run's steps leave in
// the background. Its Stop waits for a step that timed out as long as its
// action can take to return, so that a process the action reports late is
// stopped with the others.
func newBackground() *procgroup.Tracker {
	return procgroup.NewTracker(sdk.ExitWait)
}

// ResponseTime provides response time information for expressions
type ResponseTime struct {
	Duration string  `expr:"duration"`
	Sec      float64 `expr:"sec"`
}

// StepContext provides context data for step expression evaluation
type StepContext struct {
	Vars        map[string]any `expr:"vars"`
	Res         map[string]any `expr:"res"`
	Req         map[string]any `expr:"req"`
	RT          ResponseTime   `expr:"rt"`
	Report      string         `expr:"report"`
	Outputs     map[string]any `expr:"outputs"`
	Status      int            `expr:"status"`
	RepeatIndex int            `expr:"repeat_index"`
	// Notes are those the steps whose results are final left for people;
	// see noteBook.snapshot.
	Notes []any `expr:"notes"`
	// Histories are the histories the steps recorded in so far, by their
	// names; see history.Book.Snapshot.
	Histories map[string]any `expr:"histories"`
	// Job is what the step reads of the run of its job so far.
	Job JobState `expr:"job"`
}

// JobState is what a step reads, as job, of the run of its job before it.
type JobState struct {
	// Failed is whether a step before it in the run failed, so that a step
	// that shows what helps to find why, such as a log, can be skipped when
	// none did. The skipif of a job reads it as false, as no step has run.
	Failed bool `expr:"failed"`
}

// testEnv is what a verbose run shows of the context of a step whose test
// it evaluated in, by the names the test reads it by. The request and the
// response are left out, as the step has just shown them, under Request
// and Response, and so are the notes when there are none, and job when no
// step before failed, so that a run whose actions leave none, and whose
// steps pass, shows what it did before there were either. The histories,
// which can hold thousands of operations, are shown by the number each
// holds, and left out when there are none.
func (c StepContext) testEnv() map[string]any {
	env := map[string]any{
		"vars":         c.Vars,
		"outputs":      c.Outputs,
		"status":       c.Status,
		"rt":           map[string]any{"duration": c.RT.Duration, "sec": c.RT.Sec},
		"report":       c.Report,
		"repeat_index": c.RepeatIndex,
	}
	if len(c.Notes) > 0 {
		env["notes"] = c.Notes
	}
	if len(c.Histories) > 0 {
		counts := make(map[string]any, len(c.Histories))
		for name, list := range c.Histories {
			n := 0
			if l, ok := list.([]any); ok {
				n = len(l)
			}
			counts[name] = fmt.Sprintf("%d operations", n)
		}
		env["histories"] = counts
	}
	if c.Job.Failed {
		env["job"] = map[string]any{"failed": true}
	}
	return env
}

// JobContext is what a run of a job runs with. It is copied for each run,
// and holds by value only what is the run's own; what the jobs of the
// workflow share is in runEnv, and what the runs of a repeated job share in
// jobRepeat, which a copy points to as the context it was copied from does.
type JobContext struct {
	*runEnv
	// repeat is what the runs of the job share when they are counted, as
	// they are for a repeated job, or nil when the job is run once as it is.
	repeat *jobRepeat

	Vars map[string]any `expr:"vars"`
	// Outputs are those the run reads and writes (accessible via expressions
	// as "outputs"): the workflow's, or a store of the run's own in front of
	// them for a run that overlaps others.
	Outputs *Outputs `expr:"outputs"`

	Failed bool
	// Current job ID for this context
	CurrentJobID string
	// RepeatCurrent is the index of the run, from 0, warmup runs included.
	RepeatCurrent int
	// The state each action keeps in this run of the job
	states *actionstate.Store
	// The name of the job, with its templates evaluated
	jobName string
}

// runEnv is what every job of a workflow, and every run of each, runs with.
// It is set up once, before any job starts.
type runEnv struct {
	Config
	// Print writer
	Printer *Printer
	// Outcome is what the run comes to, which every job records its steps in
	Outcome *outcome.Run
	// prior is what the run made before this one, unseen, came to, in a
	// run that records its responses; nil in any other.
	prior *outcome.Run
	// scheduler tells which jobs can start, and is told when each is over
	scheduler *schedule.Scheduler
	// Processes that steps left running in the background, stopped once the
	// workflow is over
	background *procgroup.Tracker
	// Actions to call once the workflow is over, for each to remove what
	// its steps left behind
	cleanups *cleanups
	// Directory of the workflow file, which local actions are relative to
	baseDir string
	// The run of probe, which actions are told about
	runID string
	// The names the workflow gives its external actions, which an action
	// that runs steps of its own is told
	actions map[string]string
	// The notes the steps of the run left for people, which the steps
	// after them read
	notes *noteBook
	// The histories the steps of the run record their attempts in, by the
	// names their history gives
	histories *history.Book
	// What the steps ask the person running the run with, when the run was
	// given one, as an embedded job is by the step that embeds it
	prompter sdk.Prompter
}

// stepPrompter returns what the steps of the run ask the person running it
// with: the one the run was given, one at Config.Terminal, or nil when no
// one is there to answer.
func (e *runEnv) stepPrompter() sdk.Prompter {
	if e.prompter != nil {
		return e.prompter
	}
	if e.Terminal != nil {
		return &terminalPrompter{printer: e.Printer, terminal: e.Terminal}
	}
	return nil
}

// runner returns the ActionRunner the steps of the run run their actions
// with: the one the run was given, or a PluginActionRunner.
func (e *runEnv) runner() ActionRunner {
	if e.ActionRunner == nil {
		return &PluginActionRunner{}
	}
	return e.ActionRunner
}

// jobRepeat is what the runs of a repeated job share: how they are counted,
// and the counts of each step over them.
type jobRepeat struct {
	// total is the number of runs counted; warmup runs are not.
	total int
	// warmup is the number of runs before those counted; see Repeat.Warmup.
	warmup int
	// tested is whether the job has a test over its runs; see Repeat.Test.
	tested bool
	// baselineTested is whether the job has a test against the run compared
	// to; see Repeat.BaselineTest.
	baselineTested bool
	// baselineSkipped is why that test is skipped, or empty when it is
	// checked; see baselineSkip.
	baselineSkipped string
	// reads are the ids of the steps the tests over the runs read, which
	// they check as a step's own test does. Those that only a skipped test
	// reads are left out, as nothing checks them.
	reads map[string]bool

	mu sync.Mutex
	// counters are the counts of each step, by Step.counterKey.
	counters map[int]outcome.RepeatCounter
}

// newJobRepeat returns the counts for total runs of a job, warmup runs
// among them.
func newJobRepeat(total, warmup int) *jobRepeat {
	return &jobRepeat{total: total - warmup, warmup: warmup, counters: make(map[int]outcome.RepeatCounter)}
}

// SetFailed marks the job context as failed
func (j *JobContext) SetFailed() {
	j.Failed = true
}

// repeating reports whether the runs of the job are counted, rather than
// each step's result reported as it is.
func (j *JobContext) repeating() bool {
	return j.repeat != nil
}

// warmingUp reports whether the run is one of the warmup runs of a repeated
// job, which the job's result leaves out.
func (j *JobContext) warmingUp() bool {
	return j.repeat != nil && j.RepeatCurrent < j.repeat.warmup
}

// countedOnly reports whether a failure in the run is counted and fails
// nothing by itself: in a warmup run, or in a run of a job whose test over
// its runs decides whether it passed.
func (j *JobContext) countedOnly() bool {
	return j.warmingUp() || (j.repeat != nil && j.repeat.tested)
}

// failStep marks the job failed by a step that failed with a failure of
// kind, and records the kind for the exit code of the run as recordFailure
// does. Every failure of a step goes through it.
func (j *JobContext) failStep(kind string) {
	j.SetFailed()
	j.recordFailure(kind)
}

// recordFailure notes the kind of a failure of a step for the exit code of
// the run, unless the failure is only counted.
func (j *JobContext) recordFailure(kind string) {
	if j.countedOnly() {
		return
	}
	j.Outcome.RecordFailure(kind)
}

// addStepResult records sr, the final result of a step of the job, in the
// result of the run, and keeps its notes for the steps after it.
func (j *JobContext) addStepResult(sr outcome.Step) {
	name := j.jobName
	if j.Outcome != nil {
		j.Outcome.AddStepResult(j.CurrentJobID, sr)
		// The name of the job is that of its result, which a repeated job,
		// whose steps' results are added after its runs, has as each run
		// left it.
		if jr, ok := j.Outcome.Jobs[j.CurrentJobID]; ok {
			jr.Mu.Lock()
			name = jr.JobName
			jr.Mu.Unlock()
		}
	}
	if j.runEnv != nil {
		j.notes.record(j.CurrentJobID, name, sr)
	}
}

// historySnapshot returns the histories a step reads when it is reached;
// see history.Book.Snapshot.
func (j *JobContext) historySnapshot() map[string]any {
	if j.runEnv == nil {
		return map[string]any{}
	}
	return j.histories.Snapshot()
}

// noteSnapshot returns the notes a step reads when it is reached; see
// noteBook.snapshot.
func (j *JobContext) noteSnapshot() []any {
	if j.runEnv == nil {
		return []any{}
	}
	return j.notes.snapshot()
}

package engine

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mozership/probe/internal/outcome"
)

// progressRecorder is a Reporter that keeps what it is told of the steps.
type progressRecorder struct {
	mu   sync.Mutex
	seen []outcome.Progress
}

func (r *progressRecorder) Start(name, description string)              {}
func (r *progressRecorder) StepDone(jobID string, sr outcome.Step)      {}
func (r *progressRecorder) JobDone(jobID string, jr *outcome.Job)       {}
func (r *progressRecorder) Finish(rs *outcome.Run)                      {}
func (r *progressRecorder) StepStart(jobID string, p outcome.Progress)  { r.add(p) }
func (r *progressRecorder) StepUpdate(jobID string, p outcome.Progress) { r.add(p) }

func (r *progressRecorder) add(p outcome.Progress) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, p)
}

func runRecorded(t *testing.T, job *Job, runner ActionRunner) []outcome.Progress {
	t.Helper()
	rec := &progressRecorder{}
	w := &Workflow{Name: "w", Jobs: []Job{*job}, printer: newBufferPrinter()}
	r, err := w.prepare(Config{ActionRunner: runner})
	if err != nil {
		t.Fatal(err)
	}
	ctx := r.newJobContext(map[string]any{"n": 3}, rec)
	if err := r.runJobs(ctx); err != nil {
		t.Fatal(err)
	}
	return rec.seen
}

func TestProgress(t *testing.T) {
	ms := Interval{Duration: time.Millisecond}
	for _, tt := range []struct {
		name string
		job  Job
		want []outcome.Progress
	}{
		{
			name: "a wait is told with the name evaluated, and its end",
			job:  Job{Steps: []*Step{{Name: "Poll {{ vars.n }}", Uses: "hello", Wait: "5ms"}}},
			want: []outcome.Progress{{Name: "Poll 3"}, {Name: "Poll 3", Wait: "5ms"}, {Name: "Poll 3"}},
		},
		{
			name: "each attempt is told",
			job: Job{Steps: []*Step{{Name: "Try", Uses: "hello", Test: "false",
				Retry: &StepRetry{MaxAttempts: 3, Interval: ms}}}},
			want: []outcome.Progress{{Name: "Try"},
				{Name: "Try", Attempt: 1, Attempts: 3}, {Name: "Try", Attempt: 2, Attempts: 3}, {Name: "Try", Attempt: 3, Attempts: 3}},
		},
		{
			name: "each run of a repeated job is told, warmup runs included",
			job: Job{Repeat: &Repeat{Count: 2, Warmup: 1, Interval: ms},
				Steps: []*Step{{Name: "Ping", Uses: "hello"}}},
			want: []outcome.Progress{{Name: "Ping", Run: 1, Runs: 3}, {Name: "Ping", Run: 2, Runs: 3}, {Name: "Ping", Run: 3, Runs: 3}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.job.ID, tt.job.Name = "j", "J"
			if got := runRecorded(t, &tt.job, newMockRunner()); !slices.Equal(got, tt.want) {
				t.Errorf("told %+v, want %+v", got, tt.want)
			}
		})
	}
}

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mozership/probe/internal/display"
	"github.com/mozership/probe/internal/history"
	"github.com/mozership/probe/sdk"
)

// registerRunner runs the actions of the tests of histories: store keeps a
// value, which with.write replaces and every call returns, slow takes as
// long as with.sleep says, refuse is refused by its guard, flaky fails its
// first call, and check keeps the history it is given.
type registerRunner struct {
	mu      sync.Mutex
	value   any
	calls   int
	checked []any
}

func (r *registerRunner) Run(name string, call sdk.Call, _ RunOptions) (map[string]any, map[string]any, error) {
	switch name {
	case "store":
		r.mu.Lock()
		defer r.mu.Unlock()
		if v, ok := call.With["write"]; ok {
			r.value = v
		}
		return map[string]any{"res": map[string]any{"code": 200, "body": map[string]any{"name": r.value}}}, nil, nil
	case "slow":
		d, _ := time.ParseDuration(call.With["sleep"].(string))
		time.Sleep(d)
		return map[string]any{"res": map[string]any{"code": 200}}, nil, nil
	case "refuse":
		return nil, nil, sdk.Refuse("the run is read-only")
	case "flaky":
		r.mu.Lock()
		defer r.mu.Unlock()
		r.calls++
		if r.calls == 1 {
			return nil, nil, errors.New("connection reset")
		}
		return map[string]any{"res": map[string]any{"code": 200}}, nil, nil
	case "check":
		r.mu.Lock()
		defer r.mu.Unlock()
		r.checked = append(r.checked, call.With["history"])
		return map[string]any{"res": map[string]any{"code": 200}}, nil, nil
	}
	return nil, nil, errors.New("no such action: " + name)
}

// runHistories runs jobs, then a job that needs them all and gives check
// the history called name, and returns the entries check was given. That
// job runs whether or not they failed, as a history is worth checking most
// when an operation timed out.
func runHistories(t *testing.T, name string, jobs ...Job) []history.Entry {
	t.Helper()
	runner := &registerRunner{}
	var needs []string
	for _, j := range jobs {
		needs = append(needs, j.ID)
	}
	jobs = append(jobs, Job{ID: "verify", Name: "Verify", Needs: needs, Always: true, Steps: []*Step{{
		Name: "Check", Uses: "check", With: map[string]any{"history": "{{ histories." + name + " }}"},
	}}})
	w := &Workflow{Name: "Histories", Jobs: jobs}
	w.printer = display.NewPrinterTo(false, new(strings.Builder), new(strings.Builder))
	if err := w.Start(Config{ActionRunner: runner}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(runner.checked) != 1 {
		t.Fatalf("check ran %d times, want once", len(runner.checked))
	}
	entries, err := history.Parse(runner.checked[0])
	if err != nil {
		t.Fatalf("Parse(%v): %v", runner.checked[0], err)
	}
	return entries
}

func TestHistory_RecordsTheAttemptsOfStepsOfEveryJob(t *testing.T) {
	write := &Step{
		Name: "Write {{ vars.name }}", Uses: "store",
		With:    map[string]any{"write": "{{ vars.name }}"},
		Vars:    map[string]any{"name": "x"},
		History: &StepHistory{Name: "settings", Op: history.Write, Value: "{{ vars.name }}"},
	}
	read := &Step{
		Name: "Read", Uses: "store",
		History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.body.name }}"},
	}
	other := &Step{
		Name: "Other", Uses: "store",
		History: &StepHistory{Name: "other", Op: history.Read, Value: "{{ res.body.name }}"},
	}
	entries := runHistories(t, "settings",
		Job{ID: "writer", Name: "Writer", Steps: []*Step{write}},
		Job{ID: "reader", Name: "Reader", Needs: []string{"writer"}, Steps: []*Step{read, other}},
	)
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want the write and the read", entries)
	}
	w, r := entries[0], entries[1]
	if w.Op != history.Write || w.Value != "x" || w.Job != "Writer" || w.JobID != "writer" || w.Step != "Write x" || w.Attempt != 1 {
		t.Errorf("write = %+v, want the write of x by Writer's step", w)
	}
	if r.Op != history.Read || r.Value != "x" || r.Job != "Reader" || r.Index != 0 {
		t.Errorf("read = %+v, want the read of x by Reader's first step", r)
	}
	for _, e := range entries {
		if !e.Ended || e.End < e.Start || e.Start < 0 || e.Err != "" || e.HasKey || e.Run != 0 {
			t.Errorf("entry = %+v, want one that ended with no key, run or error", e)
		}
	}
	if r.Start < w.End {
		t.Errorf("the read started at %d, before the write it needs ended at %d", r.Start, w.End)
	}
}

func TestHistory_ValuesKeepTheirTypeAndKeysAreRecorded(t *testing.T) {
	st := &Step{
		Name: "Add", Uses: "store",
		Vars:    map[string]any{"n": 3, "user": map[string]any{"id": "u1"}},
		History: &StepHistory{Name: "stock", Op: history.Add, Value: "{{ vars.n }}", Key: "{{ vars.user.id }}"},
	}
	entries := runHistories(t, "stock", Job{ID: "add", Name: "Add", Steps: []*Step{st}})
	if len(entries) != 1 {
		t.Fatalf("entries = %+v, want one", entries)
	}
	if e := entries[0]; e.Value != 3 || !e.HasKey || e.Key != "u1" {
		t.Errorf("entry = %+v, want the add of 3 for u1", e)
	}
}

func TestHistory_AnAttemptThatDidNotEnd(t *testing.T) {
	timeout := Interval{Duration: 20 * time.Millisecond}
	steps := []*Step{
		{Name: "Write", Uses: "slow", With: map[string]any{"sleep": "200ms"}, Timeout: timeout,
			History: &StepHistory{Name: "settings", Op: history.Write, Value: "x"}},
		{Name: "Read", Uses: "slow", With: map[string]any{"sleep": "200ms"}, Timeout: timeout,
			History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.body.name }}"}},
		{Name: "Failed write", Uses: "flaky",
			History: &StepHistory{Name: "settings", Op: history.Write, Value: "y"}},
		{Name: "Refused write", Uses: "refuse",
			History: &StepHistory{Name: "settings", Op: history.Write, Value: "z"}},
	}
	entries := runHistories(t, "settings", Job{ID: "j", Name: "J", Steps: steps})
	// The write that timed out, the one that failed and the one the guard
	// refused, which may have been refused a redirect once it was sent,
	// may have taken effect; the read that timed out shows nothing.
	if len(entries) != 3 {
		t.Fatalf("entries = %+v, want the writes that timed out, failed and were refused", entries)
	}
	for i, want := range []string{"x", "y", "z"} {
		e := entries[i]
		if e.Value != want || e.Ended || e.Err != "" {
			t.Errorf("entry %d = %+v, want the write of %s, not ended", i, e, want)
		}
	}
}

func TestHistory_OKTellsWhetherTheAttemptWasDone(t *testing.T) {
	steps := []*Step{
		{Name: "Rejected write", Uses: "store", With: map[string]any{"write": "x"},
			History: &StepHistory{Name: "settings", Op: history.Write, Value: "x", OK: "res.code == 201"}},
		{Name: "Rejected read", Uses: "store",
			History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.body.name }}", OK: "res.code == 201"}},
		{Name: "Done read", Uses: "store",
			History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.body.name }}", OK: "res.code == 200"}},
		{Name: "Bad ok", Uses: "store",
			History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.body.name }}", OK: "res.code"}},
	}
	entries := runHistories(t, "settings", Job{ID: "j", Name: "J", Steps: steps})
	if len(entries) != 3 {
		t.Fatalf("entries = %+v, want the rejected write, the read done and the bad ok", entries)
	}
	if e := entries[0]; e.Step != "Rejected write" || e.Ended {
		t.Errorf("entry 0 = %+v, want the rejected write, not ended", e)
	}
	if e := entries[1]; e.Step != "Done read" || !e.Ended || e.Value != "x" {
		t.Errorf("entry 1 = %+v, want the read of x, ended", e)
	}
	if e := entries[2]; e.Step != "Bad ok" || !strings.Contains(e.Err, "ok: must come to true or false") {
		t.Errorf("entry 2 = %+v, want the error of its ok", e)
	}
}

func TestHistory_AValueThatCannotBeEvaluatedIsRecordedWithTheError(t *testing.T) {
	steps := []*Step{
		{Name: "Read", Uses: "store",
			History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.nothing.name }}"}},
		{Name: "Write", Uses: "store",
			History: &StepHistory{Name: "settings", Op: history.Write, Value: "{{ vars.missing.name }}"}},
	}
	entries := runHistories(t, "settings", Job{ID: "j", Name: "J", Steps: steps})
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want both", entries)
	}
	for _, e := range entries {
		if !strings.Contains(e.Err, "value") {
			t.Errorf("entry = %+v, want the error of its value", e)
		}
	}
}

func TestHistory_EachAttemptOfARetryIsAnOperation(t *testing.T) {
	st := &Step{
		Name: "Write", Uses: "flaky", Test: "res.code == 200",
		Retry:   &StepRetry{MaxAttempts: 3},
		History: &StepHistory{Name: "settings", Op: history.Write, Value: "x"},
	}
	entries := runHistories(t, "settings", Job{ID: "j", Name: "J", Steps: []*Step{st}})
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want the attempt that failed and the one that passed", entries)
	}
	if e := entries[0]; e.Attempt != 1 || e.Ended {
		t.Errorf("entry 0 = %+v, want attempt 1, not ended", e)
	}
	if e := entries[1]; e.Attempt != 2 || !e.Ended {
		t.Errorf("entry 1 = %+v, want attempt 2, ended", e)
	}
}

func TestHistory_EachRunOfARepeatedJob(t *testing.T) {
	st := &Step{Name: "Write", Uses: "store", With: map[string]any{"write": "x"},
		History: &StepHistory{Name: "settings", Op: history.Write, Value: "x"}}
	entries := runHistories(t, "settings", Job{ID: "j", Name: "J", Repeat: &Repeat{Count: 3}, Steps: []*Step{st}})
	if len(entries) != 3 {
		t.Fatalf("entries = %+v, want one for each run", entries)
	}
	for i, e := range entries {
		if e.Run != i+1 {
			t.Errorf("entry %d is of run %d, want %d", i, e.Run, i+1)
		}
	}
}

func TestHistory_NoneRecordedIsAnEmptyMap(t *testing.T) {
	runner := &registerRunner{}
	w := &Workflow{Name: "Histories", Jobs: []Job{{ID: "j", Name: "J", Steps: []*Step{{
		Name: "Check", Uses: "check", With: map[string]any{"history": "{{ len(histories) }}"},
	}}}}}
	w.printer = display.NewPrinterTo(false, new(strings.Builder), new(strings.Builder))
	if err := w.Start(Config{ActionRunner: runner}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(runner.checked) != 1 || runner.checked[0] != 0 {
		t.Errorf("len(histories) = %v, want 0", runner.checked)
	}
}

// TestHistory_NoneRecordedInIsEmpty reads a history whose steps recorded
// nothing, as its read was not done, as an empty list rather than nil.
func TestHistory_NoneRecordedInIsEmpty(t *testing.T) {
	steps := []*Step{{Name: "Rejected read", Uses: "store",
		History: &StepHistory{Name: "settings", Op: history.Read, Value: "{{ res.body.name }}", OK: "res.code == 201"}}}
	if entries := runHistories(t, "settings", Job{ID: "j", Name: "J", Steps: steps}); len(entries) != 0 {
		t.Errorf("entries = %+v, want none", entries)
	}
}

func TestReadJobFile_RefusesAHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "job.yml")
	content := "name: Embedded\nsteps:\n- name: Write\n  uses: http\n  history:\n    name: settings\n    op: write\n    value: x\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ReadJobFile(path, nil)
	if err == nil || !strings.Contains(err.Error(), "history is not kept for an embedded job") {
		t.Errorf("ReadJobFile error = %v, want one that refuses the history", err)
	}
}

func TestStepHistory_IsValidatedAsItIsRead(t *testing.T) {
	tests := []struct {
		name, history, want string
	}{
		{"an op that is none", "name: settings\n    op: cas", "oneof"},
		{"no name", "op: read", "required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "job.yml")
			content := "name: Job\nsteps:\n- name: Step\n  uses: http\n  history:\n    " + tt.history + "\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ReadJobFile(path, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ReadJobFile error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

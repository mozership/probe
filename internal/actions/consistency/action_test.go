package consistency

import (
	"strings"
	"testing"

	"github.com/hashicorp/go-hclog"
	"github.com/mozership/probe/internal/actiontest"
	"github.com/mozership/probe/internal/history"
	"github.com/mozership/probe/sdk"
)

// sent returns entries as a step is sent them, through protobuf, in which
// every number is a float64.
func sent(t *testing.T, entries ...history.Entry) []any {
	t.Helper()
	list := make([]any, len(entries))
	for i, e := range entries {
		list[i] = e.Map()
	}
	m, err := sdk.Sendable(map[string]any{"history": list})
	if err != nil {
		t.Fatal(err)
	}
	return m["history"].([]any)
}

func entry(op string, value any, start, end int64, step string) history.Entry {
	return history.Entry{Op: op, Value: value, Start: start * 1e6, End: end * 1e6, Ended: true, Job: "J", Step: step, Attempt: 1}
}

func TestRun_AHistoryThatCouldHaveHappened(t *testing.T) {
	with := map[string]any{
		"model": "register",
		"history": sent(t,
			entry(history.Write, "x", 0, 10, "Write"),
			entry(history.Read, "x", 20, 30, "Read"),
		),
	}
	ret, err := (&Action{log: hclog.NewNullLogger()}).Run(with)
	if err != nil {
		t.Fatal(err)
	}
	res := ret["res"].(map[string]any)
	if res["result"] != "ok" || res["operations"] != 2 || res["keys"] != 1 {
		t.Errorf("res = %v, want ok for 2 operations of 1 key", res)
	}
	actiontest.CheckFields(t, Spec().ReqFields, Spec().ResFields, with, ret)
	kinds := actiontest.NewKinds(t, Spec().ReqTypes, Spec().ResTypes)
	kinds.Check(ret)
	kinds.Covered()
}

func TestRun_AHistoryThatCouldNotHaveHappenedTellsWhy(t *testing.T) {
	stale := entry(history.Read, "x", 60, 70, "Stale read")
	stale.Run = 2
	_, err := Run(map[string]any{
		"model": "register",
		"history": sent(t,
			entry(history.Write, "x", 0, 10, "Write x"),
			entry(history.Write, "y", 20, 30, "Write y"),
			entry(history.Read, "y", 40, 50, "Read"),
			stale,
		),
	})
	if err == nil {
		t.Fatal("Run passed a history in which a read gives an older value")
	}
	if !sdk.IsCheckFailed(err) {
		t.Errorf("err = %T, want a failed check, which fails the step as a false test does", err)
	}
	for _, want := range []string{
		"cannot be put in an order in which a single register gives every result seen",
		"the longest order found ends with",
		`write "y" (job "J", step "Write y", attempt 1) from 20.0ms to 30.0ms`,
		"and cannot go on with",
		`read "x" (job "J", step "Stale read", run 2, attempt 1) from 60.0ms to 70.0ms`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v\nwant it to contain %q", err, want)
		}
	}
}

func TestRun_TheKeyOfTheConflictAndAnOperationThatDidNotEnd(t *testing.T) {
	w := entry(history.Write, "x", 0, 0, "Write")
	w.Ended, w.End = false, 0
	r1 := entry(history.Read, "x", 10, 20, "Read x")
	r2 := entry(history.Read, nil, 30, 40, "Read null")
	for _, e := range []*history.Entry{&w, &r1, &r2} {
		e.Key, e.HasKey = "u1", true
	}
	_, err := Run(map[string]any{"model": "register", "history": sent(t, w, r1, r2)})
	if err == nil {
		t.Fatal("Run passed a write taking effect and then not")
	}
	for _, want := range []string{`for the key "u1"`, "from 0.0ms, which did not end"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v\nwant it to contain %q", err, want)
		}
	}
}

func TestRun_Initial(t *testing.T) {
	res, err := Run(map[string]any{
		"model":   "counter",
		"initial": 100,
		"history": sent(t, entry(history.Add, -1, 0, 10, "Take"), entry(history.Read, 99, 20, 30, "Read")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res["result"] != "ok" {
		t.Errorf("res = %v, want ok", res)
	}
}

func TestRun_Errors(t *testing.T) {
	bad := entry(history.Read, nil, 0, 10, "Read")
	bad.Err = "value: res.body.name: no such field"
	tests := []struct {
		name string
		with map[string]any
		want string
	}{
		{"no model", map[string]any{"history": []any{}}, "model is required: one of register, counter, set"},
		{"unknown model", map[string]any{"model": "queue", "history": []any{}}, `model "queue" is not one of register, counter, set`},
		{"no history", map[string]any{"model": "register"}, `history is required, as histories gives it, such as history: "{{ histories.settings }}"`},
		{"history not a list", map[string]any{"model": "register", "history": "settings"}, "history must be a list of operations"},
		{"time_limit not a duration", map[string]any{"model": "register", "history": []any{}, "time_limit": "soon"}, "time_limit:"},
		{"time_limit zero", map[string]any{"model": "register", "history": []any{}, "time_limit": "0s"}, "time_limit must be above zero"},
		{"value not evaluated", map[string]any{"model": "register", "history": sent(t, bad)}, "history cannot be checked: operation 0"},
		{"op of another model", map[string]any{"model": "counter", "history": sent(t, entry(history.Write, 1, 0, 10, "W"))}, `op "write" is not one of the model's`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Run(tt.with)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Run error = %v, want one containing %q", err, tt.want)
			}
			// A history that cannot be checked is not one shown wrong.
			if sdk.IsCheckFailed(err) {
				t.Errorf("err = %v is a failed check, want an error of the action", err)
			}
		})
	}
}

func TestRun_TimeLimit(t *testing.T) {
	_, err := Run(map[string]any{
		"model":      "register",
		"time_limit": "1ns",
		"history":    sent(t, entry(history.Write, "x", 0, 10, "W")),
	})
	if err == nil || !strings.Contains(err.Error(), "could not tell whether the history, of 1 operation, could have happened in some order: the check did not come to an answer in 1ns") {
		t.Errorf("Run error = %v, want one that the check could not tell in time", err)
	}
	if !sdk.IsCheckFailed(err) {
		t.Errorf("err = %T, want a failed check", err)
	}
}

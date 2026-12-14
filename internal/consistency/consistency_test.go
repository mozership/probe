package consistency

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/anishathalye/porcupine"
	"github.com/mozership/probe/internal/history"
)

// op returns an operation that started at start and ended at end; an end
// below zero is one that did not end.
func op(kind string, value any, start, end int64) history.Entry {
	e := history.Entry{Op: kind, Value: value, Start: start, Job: "job", Step: kind, Attempt: 1}
	if end >= 0 {
		e.End, e.Ended = end, true
	}
	return e
}

func keyed(e history.Entry, key any) history.Entry {
	e.Key, e.HasKey = key, true
	return e
}

func check(t *testing.T, model string, entries ...history.Entry) Result {
	t.Helper()
	res, err := Check(entries, Options{Model: model})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return res
}

func TestCheck_Register(t *testing.T) {
	tests := []struct {
		name    string
		entries []history.Entry
		want    string
	}{
		{
			name: "a read gives what was written before it",
			entries: []history.Entry{
				op(history.Write, "x", 0, 10),
				op(history.Read, "x", 20, 30),
			},
			want: OK,
		},
		{
			name: "a read before any write gives null",
			entries: []history.Entry{
				op(history.Read, nil, 0, 10),
				op(history.Write, "x", 20, 30),
			},
			want: OK,
		},
		{
			name: "a read gives an older value after a newer one was read",
			entries: []history.Entry{
				op(history.Write, "x", 0, 10),
				op(history.Write, "y", 20, 30),
				op(history.Read, "x", 40, 50),
			},
			want: Illegal,
		},
		{
			name: "overlapping writes may take effect in either order",
			entries: []history.Entry{
				op(history.Write, "x", 0, 10),
				op(history.Write, "y", 5, 20),
				op(history.Read, "x", 25, 30),
			},
			want: OK,
		},
		{
			name: "two reads after the writes cannot see them in both orders",
			entries: []history.Entry{
				op(history.Write, "x", 0, 10),
				op(history.Write, "y", 5, 20),
				op(history.Read, "x", 25, 30),
				op(history.Read, "y", 35, 40),
			},
			want: Illegal,
		},
		{
			name: "a read overlapping a write may give either value",
			entries: []history.Entry{
				op(history.Write, "x", 0, 10),
				op(history.Write, "y", 20, 40),
				op(history.Read, "x", 25, 30),
				op(history.Read, "y", 35, 50),
			},
			want: OK,
		},
		{
			name: "a write that did not end may have taken effect",
			entries: []history.Entry{
				op(history.Write, "x", 0, -1),
				op(history.Read, "x", 20, 30),
			},
			want: OK,
		},
		{
			name: "a write that did not end may never have taken effect",
			entries: []history.Entry{
				op(history.Write, "x", 0, -1),
				op(history.Read, nil, 20, 30),
				op(history.Read, nil, 40, 50),
			},
			want: OK,
		},
		{
			name: "a write that did not end takes effect once",
			entries: []history.Entry{
				op(history.Write, "x", 0, -1),
				op(history.Read, "x", 20, 30),
				op(history.Read, nil, 40, 50),
			},
			want: Illegal,
		},
		{
			name: "numbers are the same however they were decoded",
			entries: []history.Entry{
				op(history.Write, 1, 0, 10),
				op(history.Read, 1.0, 20, 30),
			},
			want: OK,
		},
		{
			name: "zero is the same as negative zero",
			entries: []history.Entry{
				op(history.Write, 0.0, 0, 10),
				op(history.Read, math.Copysign(0, -1), 20, 30),
			},
			want: OK,
		},
		{
			name: "a number is the same however it is written",
			entries: []history.Entry{
				op(history.Write, json.Number("1.0"), 0, 10),
				op(history.Read, 1, 20, 30),
			},
			want: OK,
		},
		{
			name: "numbers inside objects and lists are the same however they were decoded",
			entries: []history.Entry{
				op(history.Write, map[string]any{"a": []any{int64(1), json.Number("2.0")}}, 0, 10),
				op(history.Read, map[string]any{"a": []any{1.0, 2}}, 20, 30),
			},
			want: OK,
		},
		{
			name: "objects are the same whatever the order of their keys",
			entries: []history.Entry{
				op(history.Write, map[string]any{"a": 1, "b": 2}, 0, 10),
				op(history.Read, map[string]any{"b": 2.0, "a": 1.0}, 20, 30),
			},
			want: OK,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := check(t, Register, tt.entries...)
			if res.Verdict != tt.want {
				t.Errorf("Verdict = %s, want %s", res.Verdict, tt.want)
			}
			if res.Operations != len(tt.entries) || res.Keys != 1 {
				t.Errorf("Operations, Keys = %d, %d, want %d, 1", res.Operations, res.Keys, len(tt.entries))
			}
			if (res.Conflict != nil) != (tt.want == Illegal) {
				t.Errorf("Conflict = %+v, want one only for an illegal history", res.Conflict)
			}
		})
	}
}

func TestCheck_ConflictTellsTheOperationThatCannotComeNext(t *testing.T) {
	entries := []history.Entry{
		op(history.Write, "x", 0, 10),
		op(history.Write, "y", 20, 30),
		op(history.Read, "y", 40, 50),
		op(history.Read, "x", 60, 70),
	}
	entries[3].Step = "stale read"
	res := check(t, Register, entries...)
	if res.Verdict != Illegal {
		t.Fatalf("Verdict = %s, want %s", res.Verdict, Illegal)
	}
	c := res.Conflict
	if c.Blocked.Step != "stale read" {
		t.Errorf("Blocked = %+v, want the stale read", c.Blocked)
	}
	if len(c.Placed) != 3 || c.Placed[2].Op != history.Read || c.Placed[2].Value != "y" {
		t.Errorf("Placed = %+v, want the writes and the read of y", c.Placed)
	}
	if c.Key != "" {
		t.Errorf("Key = %q, want none", c.Key)
	}
}

func TestCheck_KeysAreCheckedApart(t *testing.T) {
	res := check(t, Register,
		keyed(op(history.Write, "x", 0, 10), "a"),
		keyed(op(history.Read, nil, 20, 30), "b"),
		keyed(op(history.Read, "x", 20, 30), "a"),
	)
	if res.Verdict != OK || res.Keys != 2 {
		t.Errorf("Verdict, Keys = %s, %d, want %s, 2", res.Verdict, res.Keys, OK)
	}

	res = check(t, Register,
		keyed(op(history.Write, "x", 0, 10), "a"),
		keyed(op(history.Write, "y", 0, 10), "b"),
		keyed(op(history.Read, "y", 20, 30), "a"),
	)
	if res.Verdict != Illegal {
		t.Fatalf("Verdict = %s, want %s", res.Verdict, Illegal)
	}
	if res.Conflict.Key != `"a"` {
		t.Errorf("Conflict.Key = %q, want %q", res.Conflict.Key, `"a"`)
	}
}

func TestCheck_Counter(t *testing.T) {
	tests := []struct {
		name    string
		entries []history.Entry
		want    string
	}{
		{
			name: "overlapping adds both count",
			entries: []history.Entry{
				op(history.Add, 1, 0, 10),
				op(history.Add, 2, 5, 15),
				op(history.Read, 3, 20, 30),
			},
			want: OK,
		},
		{
			name: "an add a float64 would round away is lost all the same",
			entries: []history.Entry{
				op(history.Add, 1e16, 0, 10),
				op(history.Add, 1, 20, 30),
				op(history.Add, -1e16, 40, 50),
				op(history.Read, 0, 60, 70),
			},
			want: Illegal,
		},
		{
			name: "the sum is kept whole past what a float64 holds",
			entries: []history.Entry{
				op(history.Add, 1e308, 0, 10),
				op(history.Add, 1e308, 20, 30),
				op(history.Add, -1e308, 40, 50),
				op(history.Read, 1e308, 60, 70),
			},
			want: OK,
		},
		{
			name: "numbers are summed as the decimals they are written as",
			entries: []history.Entry{
				op(history.Add, 0.1, 0, 10),
				op(history.Add, 0.2, 20, 30),
				op(history.Read, 0.3, 40, 50),
			},
			want: OK,
		},
		{
			name: "a sum a float64 rounds is not the sum",
			entries: []history.Entry{
				op(history.Add, 0.1, 0, 10),
				op(history.Add, 0.2, 20, 30),
				op(history.Read, 0.30000000000000004, 40, 50),
			},
			want: Illegal,
		},
		{
			name: "an add that is lost",
			entries: []history.Entry{
				op(history.Add, 1, 0, 10),
				op(history.Add, 2, 5, 15),
				op(history.Read, 2, 20, 30),
			},
			want: Illegal,
		},
		{
			name: "a read overlapping an add may see it or not",
			entries: []history.Entry{
				op(history.Add, 1, 0, 20),
				op(history.Read, 0, 5, 10),
				op(history.Read, 1, 25, 30),
			},
			want: OK,
		},
		{
			name: "an add that did not end may count or not",
			entries: []history.Entry{
				op(history.Add, 5, 0, -1),
				op(history.Read, 0, 10, 20),
				op(history.Read, 5, 30, 40),
			},
			want: OK,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if res := check(t, Counter, tt.entries...); res.Verdict != tt.want {
				t.Errorf("Verdict = %s, want %s", res.Verdict, tt.want)
			}
		})
	}
}

func TestCheck_Set(t *testing.T) {
	tests := []struct {
		name    string
		entries []history.Entry
		want    string
	}{
		{
			name: "a read gives the values in any order",
			entries: []history.Entry{
				op(history.Add, "a", 0, 10),
				op(history.Add, "b", 0, 10),
				op(history.Read, []any{"b", "a"}, 20, 30),
			},
			want: OK,
		},
		{
			name: "a value removed is seen again",
			entries: []history.Entry{
				op(history.Add, "a", 0, 10),
				op(history.Remove, "a", 20, 30),
				op(history.Read, []any{"a"}, 40, 50),
			},
			want: Illegal,
		},
		{
			name: "adding a value twice keeps one",
			entries: []history.Entry{
				op(history.Add, "a", 0, 10),
				op(history.Add, "a", 20, 30),
				op(history.Remove, "a", 40, 50),
				op(history.Read, []any{}, 60, 70),
			},
			want: OK,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if res := check(t, Set, tt.entries...); res.Verdict != tt.want {
				t.Errorf("Verdict = %s, want %s", res.Verdict, tt.want)
			}
		})
	}
}

func TestCheck_Initial(t *testing.T) {
	tests := []struct {
		model   string
		initial any
		read    any
	}{
		{Register, "x", "x"},
		{Counter, 10, 10.0},
		{Set, []any{"a"}, []any{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			res, err := Check([]history.Entry{op(history.Read, tt.read, 0, 10)}, Options{Model: tt.model, Initial: tt.initial})
			if err != nil {
				t.Fatal(err)
			}
			if res.Verdict != OK {
				t.Errorf("Verdict = %s, want %s", res.Verdict, OK)
			}
		})
	}
}

func TestCheck_Errors(t *testing.T) {
	withErr := op(history.Write, nil, 0, 10)
	withErr.Err = "res.body.name: no such field"
	tests := []struct {
		name    string
		opts    Options
		entries []history.Entry
		want    string
	}{
		{"unknown model", Options{Model: "queue"}, nil, `model "queue" is not one of register, counter, set`},
		{"op of another model", Options{Model: Register}, []history.Entry{op(history.Add, 1, 0, 10)}, `op "add" is not one of the model's: read, write`},
		{"value not evaluated", Options{Model: Register}, []history.Entry{withErr}, "could not be evaluated: res.body.name: no such field"},
		{"read that did not end", Options{Model: Register}, []history.Entry{op(history.Read, "x", 0, -1)}, "a read that did not end"},
		{"counter adds text", Options{Model: Counter}, []history.Entry{op(history.Add, "one", 0, 10)}, `a counter adds a number, got "one"`},
		{"counter reads text", Options{Model: Counter}, []history.Entry{op(history.Read, "one", 0, 10)}, `a counter reads a number, got "one"`},
		{"set reads a value", Options{Model: Set}, []history.Entry{op(history.Read, "a", 0, 10)}, `a set reads a list, got "a"`},
		{"NaN", Options{Model: Register}, []history.Entry{op(history.Write, math.NaN(), 0, 10)}, "cannot be compared as JSON"},
		{"infinity in a set", Options{Model: Set}, []history.Entry{op(history.Add, math.Inf(1), 0, 10)}, "cannot be compared as JSON"},
		{"infinity as a key", Options{Model: Register}, []history.Entry{keyed(op(history.Write, "x", 0, 10), math.Inf(-1))}, "key:"},
		{"a number too large", Options{Model: Register}, []history.Entry{op(history.Write, json.Number("1e400"), 0, 10)}, "not a number a float64 can hold"},
		{"no time after the last", Options{Model: Register}, []history.Entry{op(history.Write, "x", 0, -1), op(history.Read, "x", 0, math.MaxInt64)}, "needs a time after the last"},
		{"counter initial", Options{Model: Counter, Initial: "zero"}, nil, "initial must be a number"},
		{"register initial", Options{Model: Register, Initial: math.NaN()}, nil, "initial:"},
		{"set initial", Options{Model: Set, Initial: "a"}, nil, "initial must be a list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Check(tt.entries, tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Check error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestCheck_ErrorTellsWhereTheOperationComesFrom(t *testing.T) {
	e := op(history.Add, 1, 0, 10)
	e.Job, e.Step, e.Run, e.Attempt = "writer", "Add one", 2, 3
	_, err := Check([]history.Entry{op(history.Write, "x", 0, 10), e}, Options{Model: Register})
	want := `operation 1 (job "writer", step "Add one", run 2, attempt 3)`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Check error = %v, want one containing %q", err, want)
	}
}

func TestCheck_UnknownWhenTheTimeIsUp(t *testing.T) {
	res, err := Check([]history.Entry{op(history.Write, "x", 0, 10)}, Options{Model: Register, TimeLimit: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != Unknown || !strings.Contains(res.Reason, "did not come to an answer in 1ns") {
		t.Errorf("Result = %+v, want unknown as the time is up", res)
	}
}

func TestCheck_TooManyOperationsThatDidNotEndForASet(t *testing.T) {
	var entries []history.Entry
	for i := range MaxUnended + 1 {
		entries = append(entries, keyed(op(history.Add, i, int64(i), -1), "k"))
	}
	entries = append(entries, keyed(op(history.Read, []any{}, 0, 1), "k"))
	start := time.Now()
	res, err := Check(entries, Options{Model: Set, TimeLimit: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != Unknown || !strings.Contains(res.Reason, `13 operations of the key "k" did not end`) {
		t.Errorf("Result = %+v, want unknown for too many operations that did not end", res)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Check took %v, want it to give up at once", d)
	}

	// As many that did not end are checked, and so are any number of a
	// register's, whose states do not double with them.
	if res := check(t, Set, entries[1:]...); res.Verdict != OK {
		t.Errorf("Verdict with %d that did not end = %s, want %s", MaxUnended, res.Verdict, OK)
	}
	var writes []history.Entry
	for i := range 50 {
		writes = append(writes, op(history.Write, i, int64(i), -1))
	}
	if res := check(t, Register, append(writes, op(history.Read, 7, 0, 100))...); res.Verdict != OK {
		t.Errorf("Verdict of a register with 50 writes that did not end = %s, want %s", res.Verdict, OK)
	}
}

func TestCheck_NoOperations(t *testing.T) {
	res := check(t, Register)
	if res.Verdict != OK || res.Operations != 0 || res.Keys != 0 {
		t.Errorf("Result = %+v, want ok with nothing checked", res)
	}
}

func TestModelOps(t *testing.T) {
	for _, m := range Models {
		if len(ModelOps(m)) == 0 {
			t.Errorf("ModelOps(%q) is empty", m)
		}
		for _, o := range ModelOps(m) {
			if !history.IsOp(o) {
				t.Errorf("ModelOps(%q) has %q, which is not an op", m, o)
			}
		}
	}
	if ModelOps("queue") != nil {
		t.Errorf("ModelOps(queue) = %v, want nil", ModelOps("queue"))
	}
}

// checkWithin gives up at its limit, though Porcupine is still in a step of
// the model, which it does not stop.
func TestCheckWithin_GivesUpAtTheLimit(t *testing.T) {
	slow := porcupine.Model{
		Init: func() any { return 0 },
		Step: func(state, _, _ any) (bool, any) {
			time.Sleep(time.Second)
			return true, state
		},
	}
	ops := []porcupine.Operation{{Call: 0, Return: 1}, {Call: 0, Return: 1}}
	start := time.Now()
	_, _, done := checkWithin(slow, ops, 20*time.Millisecond)
	if done {
		t.Error("checkWithin came to an answer, want it to give up")
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("checkWithin took %v, want it to give up at its limit", d)
	}
}

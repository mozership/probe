package history

import (
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mozership/probe/sdk"
)

func TestEntry_MapAndParseAsAnActionIsSentIt(t *testing.T) {
	entries := []Entry{
		{
			Op: Write, Value: map[string]any{"name": "x"}, Key: "user-1", HasKey: true,
			Start: 100, End: 200, Ended: true,
			Job: "Writer", JobID: "writer", Step: "Write", Index: 2, Run: 3, Attempt: 1,
		},
		{Op: Write, Value: "y", Start: 150, Job: "Writer", JobID: "writer", Step: "Write", Attempt: 2},
		{Op: Read, Start: 300, End: 400, Ended: true, Err: "res.body.name: no such field", Attempt: 1},
	}
	list := make([]any, len(entries))
	for i, e := range entries {
		list[i] = e.Map()
	}
	// An action is sent the history as protobuf carries it, in which every
	// number is a float64.
	sent, err := sdk.Sendable(map[string]any{"history": list})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(sent["history"])
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, entries) {
		t.Errorf("Parse(Sendable(Map)) =\n%+v\nwant\n%+v", got, entries)
	}
}

func TestEntry_MapLeavesOutWhatTheEntryDoesNotHave(t *testing.T) {
	m := Entry{Op: Write, Value: "x", Start: 1, Attempt: 1}.Map()
	for _, k := range []string{"key", "end", "error", "run"} {
		if _, ok := m[k]; ok {
			t.Errorf("Map()[%q] is set, want it left out", k)
		}
	}
	if m["ended"] != false {
		t.Errorf("Map()[ended] = %v, want false", m["ended"])
	}
}

func TestParse_Errors(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"nil", nil, "history is not given"},
		{"not a list", "settings", "must be a list of operations, got string"},
		{"not an operation", []any{"x"}, "history[0]: must be an operation"},
		{"no op", []any{map[string]any{"start": 1.0}}, "history[0]: op is missing"},
		{"unknown op", []any{map[string]any{"op": "cas", "start": 1.0}}, `op "cas" is not one of`},
		{"no start", []any{map[string]any{"op": "read"}}, "start is missing"},
		{"ended with no end", []any{map[string]any{"op": "read", "start": 1.0, "ended": true}}, "end is missing"},
		{"end before start", []any{map[string]any{"op": "read", "start": 5.0, "end": 1.0, "ended": true}}, "end 1 is before start 5"},
		{"text ended", []any{map[string]any{"op": "read", "start": 1.0, "ended": "true", "end": 2.0}}, "ended must be true or false, got string"},
		{"start too large", []any{map[string]any{"op": "read", "start": 1e30}}, "start 1e+30 is out of the range of an int64"},
		{"start at 2^63", []any{map[string]any{"op": "read", "start": float64(1 << 63)}}, "out of the range of an int64"},
		{"fractional start", []any{map[string]any{"op": "read", "start": 1.5}}, "start must be a whole number"},
		{"text attempt", []any{map[string]any{"op": "read", "start": 1.0, "attempt": "one"}}, "attempt must be a number"},
		{"number step", []any{map[string]any{"op": "read", "start": 1.0, "step": 1.0}}, "step must be a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.v)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Parse error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestBook_SnapshotHasWhatWasRecordedByName(t *testing.T) {
	b := NewBook()
	b.Record("settings", Entry{Op: Write, Value: "x", Attempt: 1})
	b.Record("stock", Entry{Op: Add, Value: 1, Attempt: 1})
	b.Record("settings", Entry{Op: Read, Value: "x", Ended: true, Attempt: 1})

	s := b.Snapshot()
	settings := s["settings"].([]any)
	if len(settings) != 2 || settings[0].(map[string]any)["op"] != Write || settings[1].(map[string]any)["op"] != Read {
		t.Errorf("settings = %v, want the write and then the read", settings)
	}
	if len(s["stock"].([]any)) != 1 {
		t.Errorf("stock = %v, want one entry", s["stock"])
	}
}

func TestBook_SnapshotDoesNotChangeWithWhatIsRecordedAfter(t *testing.T) {
	b := NewBook()
	b.Record("settings", Entry{Op: Write, Value: "x"})
	before := b.Snapshot()["settings"].([]any)
	// Appending to a snapshot does not reach the book's own list.
	_ = append(before, "appended")
	b.Record("settings", Entry{Op: Write, Value: "y"})

	if len(before) != 1 {
		t.Errorf("an earlier snapshot has %d entries, want 1", len(before))
	}
	after := b.Snapshot()["settings"].([]any)
	if len(after) != 2 || after[1].(map[string]any)["value"] != "y" {
		t.Errorf("settings = %v, want x and y", after)
	}
}

func TestBook_EmptyAndNil(t *testing.T) {
	if s := NewBook().Snapshot(); s == nil || len(s) != 0 {
		t.Errorf("Snapshot of an empty book = %v, want an empty map", s)
	}
	var b *Book
	b.Record("settings", Entry{Op: Write})
	if s := b.Snapshot(); s == nil || len(s) != 0 {
		t.Errorf("Snapshot of a nil book = %v, want an empty map", s)
	}
}

func TestBook_RecordConcurrently(t *testing.T) {
	b := NewBook()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			b.Record("settings", Entry{Op: Write})
			_ = b.Snapshot()
		})
	}
	wg.Wait()
	if n := len(b.Snapshot()["settings"].([]any)); n != 50 {
		t.Errorf("recorded %d entries, want 50", n)
	}
}

func TestParse_TheLeastInt64(t *testing.T) {
	got, err := Parse([]any{map[string]any{"op": "read", "start": -float64(1 << 63)}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Start != math.MinInt64 {
		t.Errorf("Start = %d, want %d", got[0].Start, int64(math.MinInt64))
	}
}

func TestBook_SinceCountsFromTheRun(t *testing.T) {
	b := NewBook()
	at := time.Now().Add(time.Second)
	if got := b.Since(at); got < int64(time.Second) || got > int64(2*time.Second) {
		t.Errorf("Since(a second from now) = %d, want about %d", got, int64(time.Second))
	}
	var nilBook *Book
	if got := nilBook.Since(at); got != 0 {
		t.Errorf("Since of a nil book = %d, want 0", got)
	}
}

func TestBook_NamesStartEmpty(t *testing.T) {
	b := NewBook("settings")
	list, ok := b.Snapshot()["settings"].([]any)
	if !ok || list == nil || len(list) != 0 {
		t.Errorf("Snapshot()[settings] = %#v, want an empty list", b.Snapshot()["settings"])
	}
}

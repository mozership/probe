// Package history keeps the operations the steps of a run made on a
// service, each with when it started and when it ended, in histories a
// workflow names, for a check of what they came to together, such as the
// consistency action makes.
//
// An entry is kept as an Entry, and given to a step as the map Map makes
// of it, which is what an action is sent and what Parse reads back.
package history

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"
)

// The operations a step can record. A model of the consistency action has
// some of them: a register reads and writes, a counter adds and reads, and a
// set adds, removes and reads.
const (
	Read   = "read"
	Write  = "write"
	Add    = "add"
	Remove = "remove"
)

// Ops are the operations a step can record, in the order they are told.
var Ops = []string{Read, Write, Add, Remove}

// IsOp reports whether op is one of Ops.
func IsOp(op string) bool {
	return slices.Contains(Ops, op)
}

// Entry is an operation a step made: an attempt of the step, as an attempt
// of a retry, a run of a repeated job and an entry of an iteration each are.
type Entry struct {
	// Op is the operation, one of Ops.
	Op string
	// Value is the value written, added or removed, or the value read.
	Value any
	// Key is the key of the operation, when HasKey; operations of
	// different keys are checked apart.
	Key    any
	HasKey bool
	// Start is when the attempt started, and End when its result came
	// back, in nanoseconds since the run started. End is set only when
	// Ended.
	Start, End int64
	// Ended is whether the attempt came to a result. One that did not,
	// as its action failed or timed out, may still have taken effect.
	Ended bool
	// Err is why the value or the key could not be evaluated, or empty.
	// An entry with one cannot be checked.
	Err string

	// Where the entry comes from.
	Job, JobID, Step string
	Index            int
	// Run is the run of a repeated job, from 1, or 0 for a job that is
	// not repeated, and Attempt the attempt of the step, from 1.
	Run, Attempt int
}

// Map returns the entry as a step reads it, and as an action is sent it.
func (e Entry) Map() map[string]any {
	m := map[string]any{
		"op":      e.Op,
		"value":   e.Value,
		"start":   e.Start,
		"ended":   e.Ended,
		"job":     e.Job,
		"job_id":  e.JobID,
		"step":    e.Step,
		"index":   e.Index,
		"attempt": e.Attempt,
	}
	if e.HasKey {
		m["key"] = e.Key
	}
	if e.Ended {
		m["end"] = e.End
	}
	if e.Err != "" {
		m["error"] = e.Err
	}
	if e.Run > 0 {
		m["run"] = e.Run
	}
	return m
}

// Parse reads the entries of a history from v, a list of the maps Map
// makes, as an action is sent them: numbers may have become float64. It
// returns an error naming the first entry that is not one.
func Parse(v any) ([]Entry, error) {
	list, ok := v.([]any)
	if !ok {
		if v == nil {
			return nil, errors.New("history is not given")
		}
		return nil, fmt.Errorf("history must be a list of operations, got %T", v)
	}
	out := make([]Entry, 0, len(list))
	for i, item := range list {
		e, err := parseEntry(item)
		if err != nil {
			return nil, fmt.Errorf("history[%d]: %w", i, err)
		}
		out = append(out, e)
	}
	return out, nil
}

func parseEntry(v any) (Entry, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return Entry{}, fmt.Errorf("must be an operation, got %T", v)
	}
	var e Entry
	var err error
	if e.Op, err = str(m, "op", true); err != nil {
		return Entry{}, err
	}
	if !IsOp(e.Op) {
		return Entry{}, fmt.Errorf("op %q is not one of %v", e.Op, Ops)
	}
	e.Value = m["value"]
	e.Key, e.HasKey = m["key"]
	if e.Start, err = integer(m, "start", true); err != nil {
		return Entry{}, err
	}
	if v, ok := m["ended"]; ok && v != nil {
		ended, ok := v.(bool)
		if !ok {
			return Entry{}, fmt.Errorf("ended must be true or false, got %T", v)
		}
		e.Ended = ended
	}
	if e.Ended {
		if e.End, err = integer(m, "end", true); err != nil {
			return Entry{}, err
		}
		if e.End < e.Start {
			return Entry{}, fmt.Errorf("end %d is before start %d", e.End, e.Start)
		}
	}
	if e.Err, err = str(m, "error", false); err != nil {
		return Entry{}, err
	}
	if e.Job, err = str(m, "job", false); err != nil {
		return Entry{}, err
	}
	if e.JobID, err = str(m, "job_id", false); err != nil {
		return Entry{}, err
	}
	if e.Step, err = str(m, "step", false); err != nil {
		return Entry{}, err
	}
	for name, dst := range map[string]*int{"index": &e.Index, "run": &e.Run, "attempt": &e.Attempt} {
		n, err := integer(m, name, false)
		if err != nil {
			return Entry{}, err
		}
		*dst = int(n)
	}
	return e, nil
}

func str(m map[string]any, name string, required bool) (string, error) {
	v, ok := m[name]
	if !ok || v == nil {
		if required {
			return "", fmt.Errorf("%s is missing", name)
		}
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string, got %T", name, v)
	}
	return s, nil
}

func integer(m map[string]any, name string, required bool) (int64, error) {
	v, ok := m[name]
	if !ok || v == nil {
		if required {
			return 0, fmt.Errorf("%s is missing", name)
		}
		return 0, nil
	}
	switch n := v.(type) {
	case int:
		return int64(n), nil
	case int64:
		return n, nil
	case float64:
		if n != math.Trunc(n) || math.IsInf(n, 0) {
			return 0, fmt.Errorf("%s must be a whole number, got %v", name, n)
		}
		// 2^63 is the first float64 an int64 cannot hold; -2^63 it can.
		if n >= 1<<63 || n < -(1<<63) {
			return 0, fmt.Errorf("%s %v is out of the range of an int64", name, n)
		}
		return int64(n), nil
	}
	return 0, fmt.Errorf("%s must be a number, got %T", name, v)
}

// Book keeps the histories of a run by their names. A nil Book keeps
// nothing. Its methods may be called concurrently.
type Book struct {
	// started is when the run started, which the times of its entries are
	// counted from.
	started time.Time

	mu      sync.Mutex
	entries map[string][]any
}

// NewBook returns a Book for a run that starts now, which holds an empty
// history for each of names, the histories the steps of the run record in,
// so that one none of them recorded in is read as empty rather than nil.
func NewBook(names ...string) *Book {
	entries := make(map[string][]any, len(names))
	for _, name := range names {
		entries[name] = []any{}
	}
	return &Book{started: time.Now(), entries: entries}
}

// Since returns t as the time of an entry: the nanoseconds since the run
// started, by the monotonic clock. They are counted from the run rather
// than from the epoch, so that they stay whole as protobuf carries them,
// as a float64, for a run of up to 104 days.
func (b *Book) Since(t time.Time) int64 {
	if b == nil {
		return 0
	}
	return int64(t.Sub(b.started))
}

// Record adds e to the history called name.
func (b *Book) Record(name string, e Entry) {
	if b == nil {
		return
	}
	m := e.Map()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries[name] = append(b.entries[name], m)
}

// Snapshot returns the histories kept so far, by their names, each a list of
// the entries as Map makes them, in the order they were recorded. It is
// never nil, so that a step reads an empty map rather than nil when none was
// recorded.
//
// The entries are shared with the Book and with every other snapshot, and
// are not to be changed; a list can be appended to, as it is capped at its
// length. Sharing them keeps a snapshot cheap for each step of a long run.
func (b *Book) Snapshot() map[string]any {
	if b == nil {
		return map[string]any{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]any, len(b.entries))
	for name, list := range b.entries {
		out[name] = slices.Clip(list)
	}
	return out
}

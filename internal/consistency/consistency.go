// Package consistency checks a history of the operations made on a
// service for linearizability against a model of it: whether there is an
// order of the operations, each taking effect at a moment between its
// start and its end, in which a single copy of the model gives every
// result that was seen.
//
// The check is Porcupine's. An operation that did not end may have taken
// effect or not, and is checked as one that may take effect at any moment
// after its start, or never.
package consistency

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/anishathalye/porcupine"
	"github.com/mozership/probe/internal/history"
)

// The models a history is checked against.
const (
	// Register is a single value, which a write replaces and a read
	// gives.
	Register = "register"
	// Counter is a number, which an add adds to and a read gives.
	Counter = "counter"
	// Set is a set of values, which an add adds to, a remove removes from
	// and a read gives, in any order.
	Set = "set"
)

// Models are the models, in the order they are told.
var Models = []string{Register, Counter, Set}

// ModelOps returns the operations of model, or nil when there is no such
// model.
func ModelOps(model string) []string {
	switch model {
	case Register:
		return []string{history.Read, history.Write}
	case Counter:
		return []string{history.Add, history.Read}
	case Set:
		return []string{history.Add, history.Remove, history.Read}
	}
	return nil
}

// The verdicts of a check.
const (
	// OK is a history that could have happened in some order.
	OK = "ok"
	// Illegal is a history that could not have.
	Illegal = "illegal"
	// Unknown is a history the check could not decide in its time.
	Unknown = "unknown"
)

// Options are what a history is checked with.
type Options struct {
	// Model is one of Models.
	Model string
	// Initial is the value of the model before any operation; nil is the
	// model's own: null for a register, 0 for a counter, no values for a
	// set.
	Initial any
	// TimeLimit is how long the check may take; zero is no limit.
	TimeLimit time.Duration
}

// Result is what a check came to.
type Result struct {
	// Verdict is OK, Illegal or Unknown.
	Verdict string
	// Operations is the number of operations checked, and Keys the number
	// of keys they were checked by.
	Operations, Keys int
	// Conflict is, for an Illegal history, the operations that cannot be
	// put in one order: those of the key that failed, in the longest order
	// found for them, the last of which could not be followed by Blocked.
	Conflict *Conflict
}

// Conflict tells why a history is Illegal.
type Conflict struct {
	// Key is the key of the operations, as JSON, or empty when the
	// history has no keys.
	Key string
	// Placed are the last operations of the longest order the check
	// found, in that order.
	Placed []history.Entry
	// Blocked is the operation that could not come next, nor any after
	// it: the first to end of those left out of the order.
	Blocked history.Entry
}

// maxPlaced is how many of the operations placed a Conflict keeps.
const maxPlaced = 5

// Check checks entries against the model opts names. It returns an error,
// without checking, when the model has no operation of an entry, an entry
// could not be evaluated, or a value is not one the model takes.
func Check(entries []history.Entry, opts Options) (Result, error) {
	m, err := newModel(opts.Model, opts.Initial)
	if err != nil {
		return Result{}, err
	}
	ops := ModelOps(opts.Model)

	// The operations by key, in the order of the keys as they first come.
	var keys []string
	byKey := map[string][]porcupine.Operation{}
	var last int64
	for i, e := range entries {
		if e.Ended {
			last = max(last, e.End)
		}
		last = max(last, e.Start)
		if err := validate(e, ops); err != nil {
			return Result{}, fmt.Errorf("operation %d (%s): %w", i, where(e), err)
		}
	}
	for i, e := range entries {
		in, out, err := m.io(e)
		if err != nil {
			return Result{}, fmt.Errorf("operation %d (%s): %w", i, where(e), err)
		}
		key := ""
		if e.HasKey {
			key = canonical(e.Key)
		}
		if _, ok := byKey[key]; !ok {
			keys = append(keys, key)
		}
		// One that did not end may take effect at any moment after it
		// started: it is given an end after every other has ended.
		end := e.End
		if !e.Ended {
			end = last + 1
		}
		byKey[key] = append(byKey[key], porcupine.Operation{
			ClientId: i, Input: in, Output: out, Call: e.Start, Return: end, Metadata: i,
		})
	}

	res := Result{Verdict: OK, Operations: len(entries), Keys: len(keys)}
	var deadline time.Time
	if opts.TimeLimit > 0 {
		deadline = time.Now().Add(opts.TimeLimit)
	}
	pm := m.porcupine()
	for _, key := range keys {
		var limit time.Duration
		if !deadline.IsZero() {
			limit = time.Until(deadline)
			if limit <= 0 {
				res.Verdict = Unknown
				return res, nil
			}
		}
		partition := byKey[key]
		verdict, info := porcupine.CheckOperationsVerbose(pm, partition, limit)
		switch verdict {
		case porcupine.Illegal:
			res.Verdict = Illegal
			res.Conflict = conflict(entries, key, partition, info)
			return res, nil
		case porcupine.Unknown:
			res.Verdict = Unknown
			return res, nil
		}
	}
	return res, nil
}

// validate returns an error for an entry the check cannot take.
func validate(e history.Entry, ops []string) error {
	if e.Err != "" {
		return fmt.Errorf("its value could not be evaluated: %s", e.Err)
	}
	if !slices.Contains(ops, e.Op) {
		return fmt.Errorf("op %q is not one of the model's: %s", e.Op, strings.Join(ops, ", "))
	}
	if e.Op == history.Read && !e.Ended {
		return errors.New("a read that did not end shows nothing and cannot be checked")
	}
	return nil
}

// where tells where an entry comes from.
func where(e history.Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "job %q, step %q", e.Job, e.Step)
	if e.Run > 0 {
		fmt.Fprintf(&b, ", run %d", e.Run)
	}
	fmt.Fprintf(&b, ", attempt %d", e.Attempt)
	return b.String()
}

// conflict tells why the operations of key in partition cannot be put in
// one order, from the longest order the check found for them.
func conflict(entries []history.Entry, key string, partition []porcupine.Operation, info porcupine.LinearizationInfo) *Conflict {
	var longest []porcupine.Operation
	for _, p := range info.PartialLinearizationsOperations() {
		for _, lin := range p {
			if len(lin) > len(longest) {
				longest = lin
			}
		}
	}
	c := &Conflict{Key: key}
	placed := map[int]bool{}
	for _, op := range longest {
		placed[op.Metadata.(int)] = true
	}
	for _, op := range longest[max(0, len(longest)-maxPlaced):] {
		c.Placed = append(c.Placed, entries[op.Metadata.(int)])
	}
	var blocked *porcupine.Operation
	for i := range partition {
		op := &partition[i]
		if placed[op.Metadata.(int)] {
			continue
		}
		if blocked == nil || op.Return < blocked.Return {
			blocked = op
		}
	}
	if blocked != nil {
		c.Blocked = entries[blocked.Metadata.(int)]
	}
	return c
}

// input is what an operation gives the model, and the model's own form of
// the value it gives.
type input struct {
	op    string
	value string
	num   float64
	// unknown is whether the operation did not end, and so may not have
	// taken effect.
	unknown bool
}

// model is one of Models, with its states as strings, so that two can be
// compared as they are: the JSON of a register's value, a counter's number,
// and the sorted JSON of a set's values.
type model struct {
	name string
	init string
}

func newModel(name string, initial any) (*model, error) {
	m := &model{name: name}
	switch name {
	case Register:
		m.init = canonical(initial)
	case Counter:
		n := 0.0
		if initial != nil {
			var ok bool
			if n, ok = number(initial); !ok {
				return nil, fmt.Errorf("initial must be a number for a counter, got %s", canonical(initial))
			}
		}
		m.init = formatNumber(n)
	case Set:
		var values []any
		if initial != nil {
			var ok bool
			if values, ok = initial.([]any); !ok {
				return nil, fmt.Errorf("initial must be a list for a set, got %s", canonical(initial))
			}
		}
		m.init = setOf(values)
	default:
		return nil, fmt.Errorf("model %q is not one of %s", name, strings.Join(Models, ", "))
	}
	return m, nil
}

// io returns what e gives the model as its input and its output.
func (m *model) io(e history.Entry) (input, string, error) {
	in := input{op: e.Op, unknown: !e.Ended}
	switch {
	case e.Op == history.Read:
		switch m.name {
		case Counter:
			n, ok := number(e.Value)
			if !ok {
				return input{}, "", fmt.Errorf("a counter reads a number, got %s", canonical(e.Value))
			}
			return in, formatNumber(n), nil
		case Set:
			values, ok := e.Value.([]any)
			if !ok {
				return input{}, "", fmt.Errorf("a set reads a list, got %s", canonical(e.Value))
			}
			return in, setOf(values), nil
		}
		return in, canonical(e.Value), nil
	case m.name == Counter:
		n, ok := number(e.Value)
		if !ok {
			return input{}, "", fmt.Errorf("a counter adds a number, got %s", canonical(e.Value))
		}
		in.num = n
	default:
		in.value = canonical(e.Value)
	}
	return in, "", nil
}

// step returns the states the model can be in after in, with the output
// out, from state; none when it cannot give out.
func (m *model) step(state string, in any, out any) []string {
	i := in.(input)
	var next string
	switch i.op {
	case history.Read:
		if out.(string) != state {
			return nil
		}
		return []string{state}
	case history.Write:
		next = i.value
	case history.Add:
		if m.name == Counter {
			n, _ := number(json.RawMessage(state))
			next = formatNumber(n + i.num)
		} else {
			next = setWith(state, i.value, true)
		}
	case history.Remove:
		next = setWith(state, i.value, false)
	}
	if i.unknown && next != state {
		return []string{state, next}
	}
	return []string{next}
}

func (m *model) porcupine() porcupine.Model {
	nm := porcupine.NondeterministicModel{
		Init: func() []any { return []any{m.init} },
		Step: func(state, in, out any) []any {
			next := m.step(state.(string), in, out)
			states := make([]any, len(next))
			for i, s := range next {
				states[i] = s
			}
			return states
		},
		Equal: func(a, b any) bool { return a.(string) == b.(string) },
		DescribeOperation: func(in, out any) string {
			i := in.(input)
			if i.op == history.Read {
				return "read -> " + out.(string)
			}
			return i.op + " " + i.value
		},
		DescribeState: func(state any) string { return state.(string) },
	}
	return nm.ToModel()
}

// canonical returns v as JSON, with the keys of its objects sorted and its
// numbers as JSON gives them, so that two values that are the same give the
// same text however they were decoded.
func canonical(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// number returns v as a number, when it is one.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case json.RawMessage:
		var f float64
		err := json.Unmarshal(n, &f)
		return f, err == nil
	}
	return 0, false
}

func formatNumber(n float64) string {
	if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
		return fmt.Sprintf("%d", int64(n))
	}
	return canonical(n)
}

// setOf returns the state of a set of values.
func setOf(values []any) string {
	seen := map[string]bool{}
	for _, v := range values {
		seen[canonical(v)] = true
	}
	return encodeSet(seen)
}

// setWith returns state with value added to it, or removed from it.
func setWith(state, value string, add bool) string {
	seen := decodeSet(state)
	if add {
		seen[value] = true
	} else {
		delete(seen, value)
	}
	return encodeSet(seen)
}

func encodeSet(seen map[string]bool) string {
	return "[" + strings.Join(slices.Sorted(maps.Keys(seen)), ",") + "]"
}

func decodeSet(state string) map[string]bool {
	var raw []json.RawMessage
	_ = json.Unmarshal([]byte(state), &raw)
	seen := make(map[string]bool, len(raw))
	for _, r := range raw {
		seen[string(r)] = true
	}
	return seen
}

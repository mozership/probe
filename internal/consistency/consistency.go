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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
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
	// Reason tells, for an Unknown history, why the check could not
	// decide it.
	Reason string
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

// MaxUnended is how many operations that did not end a key of a counter or
// a set is checked with. Each may have taken effect or not, so the states
// the model can be in double with each, as they do not for a register,
// which holds one value whichever took effect: past this many, a check
// would take longer than its time limit, which Porcupine does not stop it
// at as it merges the states.
const MaxUnended = 12

// Check checks entries against the model opts names. It returns an error,
// without checking, when the model has no operation of an entry, an entry
// could not be evaluated, or a value is not one the model takes.
func Check(entries []history.Entry, opts Options) (Result, error) {
	m, err := newModel(opts.Model, opts.Initial)
	if err != nil {
		return Result{}, err
	}
	last, err := validateAll(entries, ModelOps(opts.Model))
	if err != nil {
		return Result{}, err
	}
	parts, err := m.partitions(entries, last)
	if err != nil {
		return Result{}, err
	}

	res := Result{Verdict: OK, Operations: len(entries), Keys: len(parts)}
	var deadline time.Time
	if opts.TimeLimit > 0 {
		deadline = time.Now().Add(opts.TimeLimit)
	}
	for _, p := range parts {
		if n := p.unended; m.name != Register && n > MaxUnended {
			res.Verdict = Unknown
			res.Reason = fmt.Sprintf("%d operations%s did not end, each of which may have taken effect or not, which is more than the %d a %s is checked with", n, ofKey(p.key), MaxUnended, m.name)
			return res, nil
		}
	}
	pm := m.porcupine()
	timeUp := fmt.Sprintf("the check did not come to an answer in %s", opts.TimeLimit)
	for _, p := range parts {
		var limit time.Duration
		if !deadline.IsZero() {
			limit = time.Until(deadline)
			if limit <= 0 {
				res.Verdict, res.Reason = Unknown, timeUp
				return res, nil
			}
		}
		verdict, info, done := checkWithin(pm, p.ops, limit)
		if !done {
			res.Verdict, res.Reason = Unknown, timeUp
			return res, nil
		}
		switch verdict {
		case porcupine.Illegal:
			res.Verdict = Illegal
			res.Conflict = conflict(entries, p.key, p.ops, info)
			return res, nil
		case porcupine.Unknown:
			res.Verdict, res.Reason = Unknown, timeUp
			return res, nil
		}
	}
	return res, nil
}

// partition is the operations of one key, which are checked on their own.
type partition struct {
	key string
	ops []porcupine.Operation
	// unended is how many of ops did not end.
	unended int
}

// validateAll checks that entries can be checked against a model that has
// ops, and returns the last time one started or ended.
func validateAll(entries []history.Entry, ops []string) (int64, error) {
	var last int64
	for i, e := range entries {
		if e.Ended {
			last = max(last, e.End)
		}
		last = max(last, e.Start)
		if err := validate(e, ops); err != nil {
			return 0, fmt.Errorf("operation %d (%s): %w", i, where(e), err)
		}
	}
	// An operation that did not end is given an end after the last time,
	// which the largest int64 has none after.
	if last == math.MaxInt64 && slices.ContainsFunc(entries, func(e history.Entry) bool { return !e.Ended }) {
		return 0, errors.New("an operation that did not end needs a time after the last, which is the largest int64")
	}
	return last, nil
}

// partitions returns the operations of entries by key, in the order of the
// keys as they first come. last is the last time of entries.
func (m *model) partitions(entries []history.Entry, last int64) ([]*partition, error) {
	var parts []*partition
	byKey := map[string]*partition{}
	for i, e := range entries {
		in, out, err := m.io(e)
		if err != nil {
			return nil, fmt.Errorf("operation %d (%s): %w", i, where(e), err)
		}
		key := ""
		if e.HasKey {
			if key, err = canonical(e.Key); err != nil {
				return nil, fmt.Errorf("operation %d (%s): key: %w", i, where(e), err)
			}
		}
		p, ok := byKey[key]
		if !ok {
			p = &partition{key: key}
			byKey[key] = p
			parts = append(parts, p)
		}
		// One that did not end may take effect at any moment after it
		// started: it is given an end after every other has ended.
		end := e.End
		if !e.Ended {
			end = last + 1
			p.unended++
		}
		p.ops = append(p.ops, porcupine.Operation{
			ClientId: i, Input: in, Output: out, Call: e.Start, Return: end, Metadata: i,
		})
	}
	return parts, nil
}

// checkWithin checks the operations of a key against pm, and reports
// whether the check came to an end within limit; zero is no limit.
// Porcupine stops its search at the limit, but not the merging of states it
// may be in, nor the wait for its workers after it, so the check is left
// to end in the background, its answer no longer wanted.
func checkWithin(pm porcupine.Model, ops []porcupine.Operation, limit time.Duration) (porcupine.CheckResult, porcupine.LinearizationInfo, bool) {
	type answer struct {
		verdict porcupine.CheckResult
		info    porcupine.LinearizationInfo
	}
	ch := make(chan answer, 1)
	go func() {
		verdict, info := porcupine.CheckOperationsVerbose(pm, ops, limit)
		ch <- answer{verdict, info}
	}()
	if limit <= 0 {
		a := <-ch
		return a.verdict, a.info, true
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case a := <-ch:
		return a.verdict, a.info, true
	case <-timer.C:
		return porcupine.Unknown, porcupine.LinearizationInfo{}, false
	}
}

// ofKey tells the key of operations, as JSON, in a reason; nothing when they
// have none.
func ofKey(key string) string {
	if key == "" {
		return ""
	}
	return " of the key " + key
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
	// The orders are of the indexes of partition, as the model does not
	// partition it, and are read as they are rather than made into
	// operations, which would copy every one of them.
	var longest []int
	for _, p := range info.PartialLinearizations() {
		for _, lin := range p {
			if len(lin) > len(longest) {
				longest = lin
			}
		}
	}
	c := &Conflict{Key: key}
	placed := map[int]bool{}
	for _, id := range longest {
		placed[partition[id].Metadata.(int)] = true
	}
	for _, id := range longest[max(0, len(longest)-maxPlaced):] {
		c.Placed = append(c.Placed, entries[partition[id].Metadata.(int)])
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

// input is what an operation gives the model: its op, the canonical form
// of the value it writes, adds or removes, or the number a counter adds.
type input struct {
	op    string
	value string
	// num is the number a counter adds.
	num *big.Rat
	// unknown is whether the operation did not end, and so may not have
	// taken effect.
	unknown bool
}

// model is one of Models. Its states compare with ==: the canonical form
// of a register's value, a counter's number, exactly, as big.Rat's
// RatString gives it, and the canonical forms of a set's values, sorted and
// joined by setSep.
//
// A counter sums its adds exactly, each number as the decimal JSON writes
// it, 0.1 for the float64 nearest 0.1, so that no rounding hides an add
// that was lost, as 1e16, 1 and -1e16 would in a float64, and a read gives
// the sum exactly: 0.3 after 0.1 and 0.2.
type model struct {
	name string
	init any
}

// setSep joins the values of a set in its state. The canonical form of a
// value is compact JSON, which escapes every control character, so no
// value holds it.
const setSep = "\x00"

func newModel(name string, initial any) (*model, error) {
	m := &model{name: name}
	switch name {
	case Register:
		s, err := canonical(initial)
		if err != nil {
			return nil, fmt.Errorf("initial: %w", err)
		}
		m.init = s
	case Counter:
		n := 0.0
		if initial != nil {
			var err error
			if n, err = number(initial); err != nil {
				return nil, fmt.Errorf("initial must be a number for a counter, %w", err)
			}
		}
		m.init = decimal(n).RatString()
	case Set:
		var values []any
		if initial != nil {
			var ok bool
			if values, ok = initial.([]any); !ok {
				return nil, fmt.Errorf("initial must be a list for a set, got %s", describe(initial))
			}
		}
		s, err := setOf(values)
		if err != nil {
			return nil, fmt.Errorf("initial: %w", err)
		}
		m.init = s
	default:
		return nil, fmt.Errorf("model %q is not one of %s", name, strings.Join(Models, ", "))
	}
	return m, nil
}

// io returns what e gives the model as its input, and the state a read
// gives as its output.
func (m *model) io(e history.Entry) (input, any, error) {
	in := input{op: e.Op, unknown: !e.Ended}
	switch {
	case e.Op == history.Read && m.name == Counter:
		n, err := number(e.Value)
		if err != nil {
			return input{}, nil, fmt.Errorf("a counter reads a number, %w", err)
		}
		return in, decimal(n).RatString(), nil
	case e.Op == history.Read && m.name == Set:
		values, ok := e.Value.([]any)
		if !ok {
			return input{}, nil, fmt.Errorf("a set reads a list, got %s", describe(e.Value))
		}
		s, err := setOf(values)
		if err != nil {
			return input{}, nil, fmt.Errorf("value: %w", err)
		}
		return in, s, nil
	case e.Op == history.Read:
		s, err := canonical(e.Value)
		if err != nil {
			return input{}, nil, fmt.Errorf("value: %w", err)
		}
		return in, s, nil
	case m.name == Counter:
		n, err := number(e.Value)
		if err != nil {
			return input{}, nil, fmt.Errorf("a counter adds a number, %w", err)
		}
		in.num = decimal(n)
	default:
		s, err := canonical(e.Value)
		if err != nil {
			return input{}, nil, fmt.Errorf("value: %w", err)
		}
		in.value = s
	}
	return in, nil, nil
}

// step returns the states the model can be in after in, with the output
// out, from state; none when it cannot give out.
func (m *model) step(state any, in any, out any) []any {
	i := in.(input)
	var next any
	switch i.op {
	case history.Read:
		if out != state {
			return nil
		}
		return []any{state}
	case history.Write:
		next = i.value
	case history.Add:
		if m.name == Counter {
			next = new(big.Rat).Add(counterOf(state), i.num).RatString()
		} else {
			next = setWith(state.(string), i.value, true)
		}
	case history.Remove:
		next = setWith(state.(string), i.value, false)
	}
	if i.unknown && next != state {
		return []any{state, next}
	}
	return []any{next}
}

// decimal returns n as the number its shortest decimal form is, as JSON
// writes it: 1/10 for the float64 nearest 0.1. n is finite.
func decimal(n float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(n, 'g', -1, 64))
	return r
}

// counterOf returns state, the state of a counter, as the number it is.
func counterOf(state any) *big.Rat {
	r, _ := new(big.Rat).SetString(state.(string))
	return r
}

func (m *model) porcupine() porcupine.Model {
	nm := porcupine.NondeterministicModel{
		Init:  func() []any { return []any{m.init} },
		Step:  m.step,
		Equal: func(a, b any) bool { return a == b },
	}
	return nm.ToModel()
}

// canonical returns v as compact JSON in one form however it was decoded:
// the keys of its objects sorted, and each number as the float64 it is,
// with -0 as 0. A value JSON cannot hold, such as NaN, is an error.
func canonical(v any) (string, error) {
	n, err := normalize(v)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// normalize returns v as JSON decodes it, with each number a float64.
func normalize(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%v cannot be compared as JSON: %w", v, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return numbersAsFloats(out)
}

func numbersAsFloats(v any) (any, error) {
	switch t := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		if err != nil || math.IsInf(f, 0) {
			return nil, fmt.Errorf("%s is not a number a float64 can hold", t)
		}
		if f == 0 {
			f = 0 // not -0
		}
		return f, nil
	case []any:
		for i, e := range t {
			n, err := numbersAsFloats(e)
			if err != nil {
				return nil, err
			}
			t[i] = n
		}
	case map[string]any:
		for k, e := range t {
			n, err := numbersAsFloats(e)
			if err != nil {
				return nil, err
			}
			t[k] = n
		}
	}
	return v, nil
}

// number returns v as a finite number.
func number(v any) (float64, error) {
	n, err := normalize(v)
	if err != nil {
		return 0, err
	}
	f, ok := n.(float64)
	if !ok {
		return 0, fmt.Errorf("got %s", describe(v))
	}
	return f, nil
}

// describe returns v as an error tells it: its canonical form, or as Go
// prints it when it has none.
func describe(v any) string {
	if s, err := canonical(v); err == nil {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// setOf returns the state of a set of values.
func setOf(values []any) (string, error) {
	seen := map[string]bool{}
	for _, v := range values {
		s, err := canonical(v)
		if err != nil {
			return "", err
		}
		seen[s] = true
	}
	return encodeSet(seen), nil
}

// setWith returns state with value added to it, or removed from it.
func setWith(state, value string, add bool) string {
	seen := map[string]bool{}
	if state != "" {
		for v := range strings.SplitSeq(state, setSep) {
			seen[v] = true
		}
	}
	if add {
		seen[value] = true
	} else {
		delete(seen, value)
	}
	return encodeSet(seen)
}

func encodeSet(seen map[string]bool) string {
	return strings.Join(slices.Sorted(maps.Keys(seen)), setSep)
}

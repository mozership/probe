// Package mutation finds what a test of a step would not notice of the
// response it passed with: it changes the response a little at a time, a
// status code to another, a field removed, a list emptied, and evaluates the
// test again on each. A change the test still holds for is one it lets
// through, and where the test reads the changed field, a sign that it checks
// less than it seems to, as res.code < 500 lets a 404 through.
//
// Nothing is sent again: only the test is evaluated, against copies of what
// the action returned.
package mutation

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/mozership/probe/internal/expr"
)

// MaxMutants is the most changes made of one response. A response with
// more fields is changed in its first ones, in the order of their keys, and
// Result.Untried counts the rest.
const MaxMutants = 500

// maxDepth is how deep in a response fields are changed.
const maxDepth = 8

// skipped are the fields of a result that are not the response: what Probe
// itself reads of it, which a test does not check.
var skipped = map[string]bool{"report": true, "notes": true, "dump": true}

// part is a step of the way to a field: a key of an object, or an index of
// a list.
type part struct {
	key   string
	index int
	list  bool
}

// Mutant is a response changed in one place.
type Mutant struct {
	// Path is where it is changed, as a test reads it: res.body.items[0].id.
	Path string
	// Change is what was done there, without the value that was there, which
	// may be a secret: "changed to 404", "removed", "emptied".
	Change string
	// Res is the whole response, changed.
	Res map[string]any

	parts []part
}

// Survivor is a change the test held for.
type Survivor struct {
	Path   string `json:"path"`
	Change string `json:"change"`
}

// Result is what came of changing a response and evaluating the test of
// its step again on each change.
type Result struct {
	// Mutants is how many changes were made, and Killed how many of them
	// the test did not hold for.
	Mutants int `json:"mutants"`
	Killed  int `json:"killed"`
	// Read is how many of the changes were of the fields the test reads.
	Read int `json:"read"`
	// Survivors are the changes the test held for, of the fields it reads:
	// those it lets through.
	Survivors []Survivor `json:"survivors,omitempty"`
	// Unread are the fields of the response the test does not read, by
	// their paths, as res.headers: a change to them goes unnoticed, as
	// nothing checks them.
	Unread []string `json:"unread,omitempty"`
	// Untried is how many changes were not made, past MaxMutants.
	Untried int `json:"untried,omitempty"`
}

// Eval evaluates the test against res, a response changed, and reports
// whether it held. An error, or a value that is not true, is a test that did
// not hold.
type Eval func(res map[string]any) (bool, error)

// Check changes res, the response the test passed with, one place at a
// time, and evaluates the test again on each change with eval. A test that
// reads nothing of res is not checked, and gives nil: no change to res could
// matter to it. Nor is a test that does not hold again for res itself, as
// one that reads the time or a random number may not: what it comes to for
// a change could not be told from what it comes to anyway.
func Check(test string, res map[string]any, eval Eval) *Result {
	reads := expr.ReadChains(test, "res")
	if len(reads) == 0 {
		return nil
	}
	// A response from an action runner of a library user may hold maps and
	// slices of other types, as map[string]string headers; they are made
	// those of JSON, which can be changed, and the test evaluated on them,
	// so that if they read otherwise, the test does not hold again.
	res = normalize(res, 0).(map[string]any)
	if held, err := eval(res); err != nil || !held {
		return nil
	}
	out := &Result{}
	// Each change is evaluated as it is made and let go, so that no more
	// than one changed copy of the response is held at a time.
	g := &generator{root: res, visit: func(m Mutant) {
		out.Mutants++
		isRead := read(reads, m.parts)
		if isRead {
			out.Read++
		}
		held, err := eval(m.Res)
		if err != nil || !held {
			out.Killed++
			return
		}
		if isRead {
			out.Survivors = append(out.Survivors, Survivor{Path: m.Path, Change: m.Change})
		}
	}}
	out.Untried = g.run()
	for _, k := range sortedKeys(res) {
		if skipped[k] || empty(res[k]) || read(reads, []part{{key: k}}) {
			continue
		}
		out.Unread = append(out.Unread, path([]part{{key: k}}))
	}
	return out
}

// read reports whether a test that reads the chains, the constant keys it
// reads at each place it reads res, reads the field at parts, or one in it
// or around it: res.body is read by res.body.email, and res.body.email by
// res.body. The parts from an index of a list on are left out, as a test
// reads the items of a list as a whole, as all(res.body.items, ...) does.
func read(chains [][]string, parts []part) bool {
	var keys []string
	for _, p := range parts {
		if p.list {
			break
		}
		keys = append(keys, p.key)
	}
	for _, c := range chains {
		n := min(len(c), len(keys))
		if slices.Equal(c[:n], keys[:n]) {
			return true
		}
	}
	return false
}

// empty reports whether v holds nothing, as a field an action fills in
// with nothing does: such a field is not told as unread.
func empty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// Mutants returns the changes made of res, at most MaxMutants of them, and
// how many more there would have been. They are in the order of the keys of
// res, and each change of a field comes before those of the fields in it.
func Mutants(res map[string]any) (mutants []Mutant, untried int) {
	g := &generator{root: res, visit: func(m Mutant) { mutants = append(mutants, m) }}
	untried = g.run()
	return mutants, untried
}

// generator makes the changes of root, at most MaxMutants of them, and
// gives each to visit as it is made.
type generator struct {
	root    map[string]any
	visit   func(Mutant)
	made    int
	untried int
}

// run makes the changes, and returns how many more there would have been.
func (g *generator) run() int {
	for _, k := range sortedKeys(g.root) {
		if skipped[k] {
			continue
		}
		g.value([]part{{key: k}}, g.root[k], 1)
	}
	return g.untried
}

func (g *generator) add(parts []part, change string, v any, remove bool) {
	if g.made >= MaxMutants {
		g.untried++
		return
	}
	g.made++
	g.visit(Mutant{
		Path:   path(parts),
		Change: change,
		Res:    replace(g.root, parts, v, remove).(map[string]any),
		parts:  slices.Clone(parts),
	})
}

// value adds the changes of v, found at parts, and of what is in it.
func (g *generator) value(parts []part, v any, depth int) {
	switch v := v.(type) {
	case nil:
		g.add(parts, `changed to "x"`, "x", false)
	case bool:
		g.add(parts, fmt.Sprintf("changed to %t", !v), !v, false)
	case string:
		if v == "" {
			g.add(parts, `changed to "x"`, "x", false)
		} else {
			g.add(parts, `changed to ""`, "", false)
			g.add(parts, "changed to another string", v+"-changed", false)
		}
		g.add(parts, "changed to nil", nil, false)
	case map[string]any:
		if len(v) > 0 {
			g.add(parts, "emptied", map[string]any{}, false)
		}
		if depth < maxDepth {
			for _, k := range sortedKeys(v) {
				g.value(append(slices.Clone(parts), part{key: k}), v[k], depth+1)
			}
		}
	case []any:
		if len(v) > 0 {
			g.add(parts, "emptied", []any{}, false)
			g.add(parts, "without its last item", slices.Clone(v[:len(v)-1]), false)
			if depth < maxDepth {
				for i, item := range v {
					g.value(append(slices.Clone(parts), part{index: i, list: true}), item, depth+1)
				}
			}
		} else {
			g.add(parts, `given one item, "x"`, []any{"x"}, false)
		}
	default:
		for _, n := range numbers(v) {
			g.add(parts, n.change, n.value, false)
		}
	}
	// A field of an object can be missing too.
	if !parts[len(parts)-1].list {
		g.add(parts, "removed", nil, true)
	}
}

// statuses are what a number that may be an HTTP status is changed to: the
// status of another success, of a client error and of a server error.
var statuses = []int64{201, 404, 500}

// number is a change of a number: the value it is changed to, and the
// change told without the value it was, which may be a secret, as one more
// and one less would tell it by the number between them.
type number struct {
	value  any
	change string
}

// numbers returns what a number n is changed to, of the same type: one
// more, one less and 0, and for one that may be an HTTP status, the
// statuses. A whole number is changed as one, so that no change is lost to
// the precision of a float64, and none past the range of its type is made.
func numbers(n any) []number {
	switch v := n.(type) {
	case int:
		return integers(int64(v), math.MinInt, math.MaxInt, func(x int64) any { return int(x) })
	case int64:
		return integers(v, math.MinInt64, math.MaxInt64, func(x int64) any { return x })
	case uint64:
		var cands []number
		if v < math.MaxUint64 {
			cands = append(cands, number{v + 1, "increased by 1"})
		}
		if v > 0 {
			cands = append(cands, number{v - 1, "decreased by 1"})
		}
		cands = append(cands, number{uint64(0), "changed to 0"})
		if v >= 100 && v < 600 {
			for _, s := range statuses {
				cands = append(cands, number{uint64(s), fmt.Sprintf("changed to %d", s)})
			}
		}
		return distinct(cands, v)
	case float64:
		cands := []number{{v + 1, "increased by 1"}, {v - 1, "decreased by 1"}, {0.0, "changed to 0"}}
		if v >= 100 && v < 600 && v == math.Trunc(v) {
			for _, s := range statuses {
				cands = append(cands, number{float64(s), fmt.Sprintf("changed to %d", s)})
			}
		}
		return distinct(cands, v)
	}
	return nil
}

// integers returns the changes of v, a whole number of a type that holds
// lo to hi, made by from.
func integers(v, lo, hi int64, from func(int64) any) []number {
	var cands []number
	if v < hi {
		cands = append(cands, number{from(v + 1), "increased by 1"})
	}
	if v > lo {
		cands = append(cands, number{from(v - 1), "decreased by 1"})
	}
	cands = append(cands, number{from(0), "changed to 0"})
	if v >= 100 && v < 600 {
		for _, s := range statuses {
			cands = append(cands, number{from(s), fmt.Sprintf("changed to %d", s)})
		}
	}
	return distinct(cands, from(v))
}

// distinct returns the changes that make a value other than was and than
// those before them.
func distinct(cands []number, was any) []number {
	seen := map[any]bool{was: true}
	var out []number
	for _, c := range cands {
		if !seen[c.value] {
			seen[c.value] = true
			out = append(out, c)
		}
	}
	return out
}

// replace returns a copy of node with the value at parts replaced by v, or
// removed. Only what is on the way to parts is copied; the rest is shared,
// as nothing changes it.
func replace(node any, parts []part, v any, remove bool) any {
	p := parts[0]
	switch n := node.(type) {
	case map[string]any:
		out := maps.Clone(n)
		if len(parts) == 1 {
			if remove {
				delete(out, p.key)
			} else {
				out[p.key] = v
			}
			return out
		}
		out[p.key] = replace(n[p.key], parts[1:], v, remove)
		return out
	case []any:
		out := slices.Clone(n)
		if len(parts) == 1 {
			out[p.index] = v
			return out
		}
		out[p.index] = replace(n[p.index], parts[1:], v, remove)
		return out
	}
	return node
}

// path writes parts as a test reads them: res.body.items[0].id, and a key
// that is not a name as res.headers["content-type"].
func path(parts []part) string {
	var b strings.Builder
	b.WriteString("res")
	for _, p := range parts {
		switch {
		case p.list:
			b.WriteString("[" + strconv.Itoa(p.index) + "]")
		case isName(p.key):
			b.WriteString("." + p.key)
		default:
			b.WriteString("[" + strconv.Quote(p.key) + "]")
		}
	}
	return b.String()
}

func isName(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		if r == '_' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || (i > 0 && '0' <= r && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func sortedKeys(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

// normalize returns v with its maps of string keys made map[string]any,
// its slices and arrays []any, its numbers int64, uint64 or float64, and
// its strings and booleans of named types string and bool, as JSON decodes
// them, to depth maxDepth; a value of any other type is kept.
func normalize(v any, depth int) any {
	if v == nil || depth > maxDepth {
		return v
	}
	switch v.(type) {
	case map[string]any, []any, string, bool, int, int64, uint64, float64:
		if m, ok := v.(map[string]any); ok {
			out := make(map[string]any, len(m))
			for k, x := range m {
				out[k] = normalize(x, depth+1)
			}
			return out
		}
		if l, ok := v.([]any); ok {
			out := make([]any, len(l))
			for i, x := range l {
				out[i] = normalize(x, depth+1)
			}
			return out
		}
		return v
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Map:
		if r.Type().Key().Kind() != reflect.String {
			return v
		}
		out := make(map[string]any, r.Len())
		for it := r.MapRange(); it.Next(); {
			out[it.Key().String()] = normalize(it.Value().Interface(), depth+1)
		}
		return out
	case reflect.Slice, reflect.Array:
		if r.Kind() == reflect.Slice && r.Type().Elem().Kind() == reflect.Uint8 {
			return v
		}
		out := make([]any, r.Len())
		for i := range r.Len() {
			out[i] = normalize(r.Index(i).Interface(), depth+1)
		}
		return out
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return r.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return r.Uint()
	case reflect.Float32, reflect.Float64:
		return r.Float()
	case reflect.String:
		return r.String()
	case reflect.Bool:
		return r.Bool()
	}
	return v
}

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

// Mutant is a response changed in one place.
type Mutant struct {
	// Path is where it is changed, as a test reads it: res.body.items[0].id.
	Path string
	// Change is what was done there, without the value that was there, which
	// may be a secret: "changed to 404", "removed", "emptied".
	Change string
	// Res is the whole response, changed.
	Res map[string]any

	keys []string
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
// matter to it.
func Check(test string, res map[string]any, eval Eval) *Result {
	reads := outermost(expr.Reads(test, "res"))
	reads = append(reads, expr.ReadsByVariableKey(test, "res")...)
	if len(reads) == 0 {
		return nil
	}
	out := &Result{}
	mutants, untried := Mutants(res)
	out.Untried = untried
	for _, m := range mutants {
		out.Mutants++
		reads := read(reads, m.keys)
		if reads {
			out.Read++
		}
		held, err := eval(m.Res)
		if err != nil || !held {
			out.Killed++
			continue
		}
		if reads {
			out.Survivors = append(out.Survivors, Survivor{Path: m.Path, Change: m.Change})
		}
	}
	for _, k := range sortedKeys(res) {
		if skipped[k] || empty(res[k]) || read(reads, []string{k}) {
			continue
		}
		out.Unread = append(out.Unread, "res."+k)
	}
	return out
}

// outermost returns the chains that are not the start of another: a test
// that reads res.body.email reads res.body on the way, which is not to read
// the whole of res.body.
func outermost(chains [][]string) [][]string {
	var out [][]string
	for i, c := range chains {
		longer := slices.ContainsFunc(chains, func(d []string) bool {
			return len(d) > len(c) && slices.Equal(d[:len(c)], c)
		})
		if !longer && !slices.ContainsFunc(chains[:i], func(d []string) bool { return slices.Equal(d, c) }) {
			out = append(out, c)
		}
	}
	return out
}

// read reports whether a test that reads the chains reads the field at
// keys, or one in it or around it: res.body is read by res.body.email, and
// res.body.email by res.body. Keys past an index of a list are left out, as
// a test reads the items of a list as a whole, as all(res.body.items, ...)
// does.
func read(chains [][]string, keys []string) bool {
	if i := slices.IndexFunc(keys, isIndex); i >= 0 {
		keys = keys[:i]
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

func isIndex(k string) bool { return strings.HasPrefix(k, "[") }

// Mutants returns the changes made of res, at most MaxMutants of them, and
// how many more there would have been. They are in the order of the keys of
// res, and each change of a field comes before those of the fields in it.
func Mutants(res map[string]any) (mutants []Mutant, untried int) {
	g := &generator{root: res}
	for _, k := range sortedKeys(res) {
		if skipped[k] {
			continue
		}
		g.value([]string{k}, res[k], 1)
	}
	return g.mutants, g.untried
}

type generator struct {
	root    map[string]any
	mutants []Mutant
	untried int
}

func (g *generator) add(keys []string, change string, v any, remove bool) {
	if len(g.mutants) >= MaxMutants {
		g.untried++
		return
	}
	g.mutants = append(g.mutants, Mutant{
		Path:   path(keys),
		Change: change,
		Res:    replaced(g.root, keys, v, remove),
		keys:   slices.Clone(keys),
	})
}

// value adds the changes of v, found at keys, and of what is in it.
func (g *generator) value(keys []string, v any, depth int) {
	parentIsMap := !isIndex(keys[len(keys)-1])
	switch v := v.(type) {
	case nil:
		g.add(keys, `changed to "x"`, "x", false)
	case bool:
		g.add(keys, fmt.Sprintf("changed to %t", !v), !v, false)
	case string:
		if v == "" {
			g.add(keys, `changed to "x"`, "x", false)
		} else {
			g.add(keys, `changed to ""`, "", false)
			g.add(keys, "changed to another string", v+"-changed", false)
		}
		g.add(keys, "changed to nil", nil, false)
	case map[string]any:
		if len(v) > 0 {
			g.add(keys, "emptied", map[string]any{}, false)
		}
		if depth < maxDepth {
			for _, k := range sortedKeys(v) {
				g.value(append(slices.Clone(keys), k), v[k], depth+1)
			}
		}
	case []any:
		if len(v) > 0 {
			g.add(keys, "emptied", []any{}, false)
			g.add(keys, "without its last item", slices.Clone(v[:len(v)-1]), false)
			if depth < maxDepth {
				for i, item := range v {
					g.value(append(slices.Clone(keys), "["+strconv.Itoa(i)+"]"), item, depth+1)
				}
			}
		} else {
			g.add(keys, `given one item, "x"`, []any{"x"}, false)
		}
	default:
		for _, n := range numbers(v) {
			g.add(keys, fmt.Sprintf("changed to %v", n), n, false)
		}
	}
	// A field of an object can be missing too.
	if parentIsMap {
		g.add(keys, "removed", nil, true)
	}
}

// numbers returns what a number n is changed to, of the same type: one
// more, one less and 0, and for one that may be an HTTP status, the statuses
// of a client error, a server error and another success.
func numbers(n any) []any {
	var f float64
	var from func(float64) any
	switch v := n.(type) {
	case int:
		f, from = float64(v), func(x float64) any { return int(x) }
	case int64:
		f, from = float64(v), func(x float64) any { return int64(x) }
	case float64:
		f, from = v, func(x float64) any { return x }
	case uint64:
		f, from = float64(v), func(x float64) any { return uint64(x) }
	default:
		return nil
	}
	cands := []float64{f + 1, f - 1, 0}
	if f >= 100 && f < 600 && f == float64(int(f)) {
		cands = append(cands, 201, 404, 500)
	}
	var out []any
	seen := map[float64]bool{f: true}
	for _, c := range cands {
		if seen[c] || (c < 0 && isUnsigned(n)) {
			continue
		}
		seen[c] = true
		out = append(out, from(c))
	}
	return out
}

func isUnsigned(n any) bool {
	_, ok := n.(uint64)
	return ok
}

// replaced returns a copy of root with the value at keys replaced by v, or
// removed. Only what is on the way to keys is copied; the rest is shared,
// as nothing changes it.
func replaced(root map[string]any, keys []string, v any, remove bool) map[string]any {
	return replace(root, keys, v, remove).(map[string]any)
}

func replace(node any, keys []string, v any, remove bool) any {
	switch n := node.(type) {
	case map[string]any:
		out := maps.Clone(n)
		if len(keys) == 1 {
			if remove {
				delete(out, keys[0])
			} else {
				out[keys[0]] = v
			}
			return out
		}
		out[keys[0]] = replace(n[keys[0]], keys[1:], v, remove)
		return out
	case []any:
		i, _ := strconv.Atoi(strings.Trim(keys[0], "[]"))
		out := slices.Clone(n)
		if len(keys) == 1 {
			out[i] = v
			return out
		}
		out[i] = replace(n[i], keys[1:], v, remove)
		return out
	}
	return node
}

// path writes keys as a test reads them: res.body.items[0].id, and a key
// that is not a name as res.headers["content-type"].
func path(keys []string) string {
	var b strings.Builder
	b.WriteString("res")
	for _, k := range keys {
		switch {
		case isIndex(k):
			b.WriteString(k)
		case isName(k):
			b.WriteString("." + k)
		default:
			b.WriteString("[" + strconv.Quote(k) + "]")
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

package loosen

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/mozership/probe/internal/duration"
	"github.com/mozership/probe/internal/expr"
)

// conditions returns the conditions test joins with &&.
func conditions(test string) ([]string, bool) {
	return expr.Conditions(test)
}

// parseDuration returns the duration s, a wait, is written as; ok is false
// for a template, known only as the step runs.
func parseDuration(s string) (time.Duration, bool) {
	d, err := duration.Parse(s)
	if err != nil {
		return 0, false
	}
	return d, true
}

// compareTest tells where head, a test at key, checks less than base: the
// test removed, a condition of it removed, or a bound of it eased. A test
// whose conditions were changed in other ways is told as changed, for a
// person to tell whether it checks what it did. A condition added checks
// more, and is not told.
func compareTest(key, base, head string) []string {
	base, head = strings.TrimSpace(base), strings.TrimSpace(head)
	switch {
	case base == "" || base == head:
		return nil
	case head == "":
		return []string{fmt.Sprintf("%s removed, which was %s", key, base)}
	}
	bc, okB := conditions(base)
	hc, okH := conditions(head)
	if !okB || !okH {
		return []string{fmt.Sprintf("%s changed to %s, from %s", key, head, base)}
	}

	removed := without(bc, hc)
	added := without(hc, bc)
	var out []string
	// A bound of what is compared is weighed against one of the same
	// thing, as res.code == 201 against res.code < 500.
	for i := 0; i < len(removed); {
		was, ok := expr.BoundOf(removed[i])
		j := -1
		if ok {
			j = slices.IndexFunc(added, func(c string) bool {
				b, ok := expr.BoundOf(c)
				return ok && b.Subject == was.Subject
			})
		}
		if j < 0 {
			i++
			continue
		}
		now, _ := expr.BoundOf(added[j])
		switch weigh(was, now) {
		case looser:
			out = append(out, fmt.Sprintf("%s loosened to %s, from %s", key, added[j], removed[i]))
		case other:
			out = append(out, fmt.Sprintf("%s changed to %s, from %s", key, added[j], removed[i]))
		}
		removed = slices.Delete(removed, i, i+1)
		added = slices.Delete(added, j, j+1)
	}

	switch {
	case len(removed) == 0:
	case len(added) == 0:
		for _, c := range removed {
			out = append(out, fmt.Sprintf("%s loosened, no longer checking %s", key, c))
		}
	default:
		out = append(out, fmt.Sprintf("%s changed to check %s, no longer checking %s", key, strings.Join(added, " && "), strings.Join(removed, " && ")))
	}
	return out
}

// without returns the conditions of a that b does not have, as many times
// as a has them more than b.
func without(a, b []string) []string {
	rest := slices.Clone(b)
	var out []string
	for _, c := range a {
		if i := slices.Index(rest, c); i >= 0 {
			rest = slices.Delete(rest, i, i+1)
			continue
		}
		out = append(out, c)
	}
	return out
}

// weight is how a bound compares with what it was.
type weight int

const (
	// tighter passes nothing that the bound it was did not, and is the
	// same bound when it passes all that it did.
	tighter weight = iota
	// looser passes all that the bound it was did, and more.
	looser
	// other passes some that the bound it was did not, and fails some
	// that it passed.
	other
)

// weigh compares now, a bound, with was, one of the same subject, by the
// numbers each passes.
func weigh(was, now expr.Bound) weight {
	wider, narrower := holds(now, was), holds(was, now)
	switch {
	case wider && !narrower:
		return looser
	case narrower:
		return tighter
	}
	return other
}

// holds reports whether every number that inner passes, outer passes too.
func holds(outer, inner expr.Bound) bool {
	if outer.Op == "!=" {
		if inner.Op == "!=" {
			return inner.Value == outer.Value
		}
		return !rangeOf(inner).has(outer.Value)
	}
	if inner.Op == "!=" {
		return false
	}
	o, i := rangeOf(outer), rangeOf(inner)
	return o.below(i) && o.above(i)
}

// span is the numbers between lo and hi, each one in it unless open.
type span struct {
	lo, hi         float64
	loOpen, hiOpen bool
}

// rangeOf returns the numbers b passes; b is not !=, which passes all but
// one.
func rangeOf(b expr.Bound) span {
	inf := math.Inf(1)
	switch b.Op {
	case ">=":
		return span{lo: b.Value, hi: inf, hiOpen: true}
	case ">":
		return span{lo: b.Value, hi: inf, loOpen: true, hiOpen: true}
	case "<=":
		return span{lo: -inf, hi: b.Value, loOpen: true}
	case "<":
		return span{lo: -inf, hi: b.Value, loOpen: true, hiOpen: true}
	}
	return span{lo: b.Value, hi: b.Value}
}

// below reports whether s starts where t does or before.
func (s span) below(t span) bool {
	return s.lo < t.lo || s.lo == t.lo && (!s.loOpen || t.loOpen)
}

// above reports whether s ends where t does or after.
func (s span) above(t span) bool {
	return s.hi > t.hi || s.hi == t.hi && (!s.hiOpen || t.hiOpen)
}

func (s span) has(v float64) bool {
	return (s.lo < v || s.lo == v && !s.loOpen) && (v < s.hi || v == s.hi && !s.hiOpen)
}

package loosening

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
	// The bounds of a thing compared are weighed together, all that each
	// version sets, whatever their order: res.code >= 200 && res.code < 300
	// against res.code < 500.
	for _, subject := range boundSubjects(removed, added) {
		was, wasConds := boundsOf(bc, subject)
		now, nowConds := boundsOf(hc, subject)
		switch weigh(was, now) {
		case looser:
			out = append(out, fmt.Sprintf("%s loosened to %s, from %s", key, strings.Join(nowConds, " && "), strings.Join(wasConds, " && ")))
		case other:
			out = append(out, fmt.Sprintf("%s changed to %s, from %s", key, strings.Join(nowConds, " && "), strings.Join(wasConds, " && ")))
		}
		removed = withoutBounds(removed, subject)
		added = withoutBounds(added, subject)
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

// boundSubjects returns what the bounds of removed compare, in their order,
// that a bound of added compares too.
func boundSubjects(removed, added []string) []string {
	var out []string
	for _, c := range removed {
		b, ok := expr.BoundOf(c)
		if !ok || slices.Contains(out, b.Subject) {
			continue
		}
		if slices.ContainsFunc(added, func(c string) bool {
			a, ok := expr.BoundOf(c)
			return ok && a.Subject == b.Subject
		}) {
			out = append(out, b.Subject)
		}
	}
	return out
}

// boundsOf returns the numbers that the conditions of conds that bound
// subject pass together, with those conditions.
func boundsOf(conds []string, subject string) (numbers, []string) {
	n := numbers{span: span{lo: math.Inf(-1), hi: math.Inf(1), loOpen: true, hiOpen: true}}
	var of []string
	for _, c := range conds {
		b, ok := expr.BoundOf(c)
		if !ok || b.Subject != subject {
			continue
		}
		of = append(of, c)
		if b.Op == "!=" {
			n.out = append(n.out, b.Value)
			continue
		}
		n.span = n.span.intersect(rangeOf(b))
	}
	return n.normal(), of
}

// normal returns n with the numbers left out at the ends of its span made
// open ends, and those out of its span dropped, so that res.n >= 0 &&
// res.n != 0 is the same as res.n > 0.
func (n numbers) normal() numbers {
	var out []float64
	for _, v := range n.out {
		if v == n.span.lo {
			n.span.loOpen = true
		}
		if v == n.span.hi {
			n.span.hiOpen = true
		}
		if v != n.span.lo && v != n.span.hi && n.span.has(v) {
			out = append(out, v)
		}
	}
	n.out = out
	return n
}

// withoutBounds returns conds without those that bound subject.
func withoutBounds(conds []string, subject string) []string {
	return slices.DeleteFunc(conds, func(c string) bool {
		b, ok := expr.BoundOf(c)
		return ok && b.Subject == subject
	})
}

// weight is how the bounds of a thing compare with what they were.
type weight int

const (
	// tighter pass nothing that the bounds they were did not, and are the
	// same when they pass all that those did.
	tighter weight = iota
	// looser pass all that the bounds they were did, and more.
	looser
	// other pass some that the bounds they were did not, and fail some
	// that those passed.
	other
)

// weigh compares now, the numbers bounds pass, with was, those the bounds
// of the same thing passed.
func weigh(was, now numbers) weight {
	wider, narrower := holds(now, was), holds(was, now)
	switch {
	case wider && !narrower:
		return looser
	case narrower:
		return tighter
	}
	return other
}

// numbers are the numbers in a span but those left out of it, as bounds
// joined by && pass them.
type numbers struct {
	span span
	out  []float64
}

func (n numbers) has(v float64) bool {
	return n.span.has(v) && !slices.Contains(n.out, v)
}

// holds reports whether every number that inner passes, outer passes too.
// A number left out of inner's span at its end is not looked for, so such
// bounds may be told as changed where they only checked more.
func holds(outer, inner numbers) bool {
	if inner.span.empty() {
		return true
	}
	if !outer.span.below(inner.span) || !outer.span.above(inner.span) {
		return false
	}
	return !slices.ContainsFunc(outer.out, inner.has)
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

// intersect returns the numbers both s and t hold.
func (s span) intersect(t span) span {
	if t.lo > s.lo || t.lo == s.lo && t.loOpen {
		s.lo, s.loOpen = t.lo, t.loOpen
	}
	if t.hi < s.hi || t.hi == s.hi && t.hiOpen {
		s.hi, s.hiOpen = t.hi, t.hiOpen
	}
	return s
}

func (s span) empty() bool {
	return s.lo > s.hi || s.lo == s.hi && (s.loOpen || s.hiOpen)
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

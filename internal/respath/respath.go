// Package respath writes the place of a value in a step's response as an
// expression reads it, such as res.body.items[0].id.
package respath

import (
	"strconv"
	"strings"
)

// Part is one step of the way to a value: a key of an object, or the index
// of an item of a list.
type Part struct {
	Key   string
	Index int
	List  bool
}

// Key returns the part of the key k of an object.
func Key(k string) Part { return Part{Key: k} }

// Index returns the part of the item i of a list.
func Index(i int) Part { return Part{Index: i, List: true} }

// String writes parts as an expression reads the value at them: res, then
// each key as .key, or as ["key"] when it is not a name, and each index as
// [i].
func String(parts []Part) string {
	var b strings.Builder
	b.WriteString("res")
	for _, p := range parts {
		switch {
		case p.List:
			b.WriteString("[" + strconv.Itoa(p.Index) + "]")
		case isName(p.Key):
			b.WriteString("." + p.Key)
		default:
			b.WriteString("[" + strconv.Quote(p.Key) + "]")
		}
	}
	return b.String()
}

// Within reports whether the place path is at, or is in, the value at
// outer, both as String writes them: res.body.id is within res.body, and
// res.bodyx is not.
func Within(path, outer string) bool {
	if !strings.HasPrefix(path, outer) {
		return false
	}
	rest := path[len(outer):]
	return rest == "" || rest[0] == '.' || rest[0] == '['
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

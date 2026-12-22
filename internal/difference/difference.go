// Package difference finds where the response of a step differs from the
// one an earlier run recorded, leaving out the places that differ from one
// run to the next whatever the change, such as an id made anew or the time.
package difference

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mozership/probe/internal/jsonutil"
	"github.com/mozership/probe/internal/respath"
)

// Difference is a place where a response differs from the one recorded,
// and how.
type Difference struct {
	// Path is where, as a test reads it: res.body.items[0].id.
	Path string `json:"path"`
	// Change is how, as `changed from false to true`, `added as "admin"`,
	// `removed` or `had 3 items, has 2`.
	Change string `json:"change"`
}

// skipped are the fields of a result that are not the response, or that
// another field holds as well: what Probe itself reads of it, and the text
// of a JSON body, which is res.body read.
var skipped = map[string]bool{"report": true, "notes": true, "dump": true}

// readAs are the fields whose text another field holds read as JSON, when
// it has it: stdout of JSON is res.json too.
var readAs = map[string]string{"stdout": "json"}

// volatileHeaders are the headers that differ from one response to the
// next as a rule, by their names in lower case. Two runs made within the
// same second would not tell Date apart, for one.
var volatileHeaders = map[string]bool{
	"date": true, "age": true, "expires": true, "last-modified": true, "etag": true,
	"set-cookie": true, "x-request-id": true, "request-id": true, "x-correlation-id": true,
	"x-trace-id": true, "traceparent": true, "server-timing": true, "x-runtime": true,
	"x-response-time": true, "cf-ray": true, "x-amz-request-id": true, "x-amzn-requestid": true,
	"x-amzn-trace-id": true,
}

// maxDepth is how deep in a response the values are compared; what is
// deeper is compared whole.
const maxDepth = 16

// Find returns where now, a step's response, differs from base, the one
// recorded, in the order of their sorted keys, leaving out each place at
// or within one of volatile, as Volatile gives them, and the headers that
// differ as a rule.
func Find(base, now map[string]any, volatile []string) []Difference {
	f := &finder{volatile: volatile}
	f.object(nil, normalize(base), normalize(now), 0)
	return f.out
}

// Volatile returns the places where a and b, the responses of one step in
// two runs made one after the other, differ: those differ whatever the
// change, and are not compared.
func Volatile(a, b map[string]any) []string {
	var out []string
	for _, d := range Find(a, b, nil) {
		out = append(out, d.Path)
	}
	return out
}

type finder struct {
	volatile []string
	out      []Difference
}

func (f *finder) add(parts []respath.Part, change string) {
	path := respath.String(parts)
	for _, v := range f.volatile {
		if respath.Within(path, v) {
			return
		}
	}
	// A header may hold a list of values, as http.Header does, whose items
	// are within it.
	if len(parts) >= 2 && parts[0].Key == "headers" && !parts[1].List && volatileHeaders[strings.ToLower(parts[1].Key)] {
		return
	}
	f.out = append(f.out, Difference{Path: path, Change: change})
}

// object compares the fields of two objects, base and now, at parts.
func (f *finder) object(parts []respath.Part, base, now map[string]any, depth int) {
	keys := slices.Sorted(maps.Keys(base))
	for k := range now {
		if _, ok := base[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		if depth == 0 && skipped[k] {
			continue
		}
		if as, ok := readAs[k]; ok && depth == 0 && readAsJSON(base, k, as) && readAsJSON(now, k, as) {
			continue
		}
		// rawbody is the text of a JSON body, which res.body holds read
		// and is compared as. It is left out on a side where it is not
		// there, as a run records it, or where res.body is it read; the
		// text of a body JSON could not read is compared.
		if depth == 0 && k == "rawbody" && rawbodyRead(base) && rawbodyRead(now) {
			continue
		}
		at := append(slices.Clone(parts), respath.Key(k))
		b, inBase := base[k]
		n, inNow := now[k]
		switch {
		case !inNow:
			f.add(at, "removed")
		case !inBase:
			f.add(at, "added as "+describe(n))
		default:
			f.value(at, b, n, depth+1)
		}
	}
}

// value compares base and now, the values at parts.
func (f *finder) value(parts []respath.Part, base, now any, depth int) {
	if depth <= maxDepth {
		if b, ok := base.(map[string]any); ok {
			if n, ok := now.(map[string]any); ok {
				f.object(parts, b, n, depth)
				return
			}
		}
		if b, ok := base.([]any); ok {
			if n, ok := now.([]any); ok {
				if len(b) != len(n) {
					f.add(parts, fmt.Sprintf("had %s, has %d", items(len(b)), len(n)))
				}
				for i := range min(len(b), len(n)) {
					f.value(append(slices.Clone(parts), respath.Index(i)), b[i], n[i], depth+1)
				}
				return
			}
		}
	}
	if !equal(base, now) {
		f.add(parts, "changed from "+describe(base)+" to "+describe(now))
	}
}

// readAsJSON reports whether the field k of res is text that the field as
// holds read as JSON, as res.json holds stdout of JSON. An action may give
// res.json of its own, which stdout is not then.
func readAsJSON(res map[string]any, k, as string) bool {
	text, ok := res[k].(string)
	if !ok {
		return false
	}
	read, ok := res[as]
	if !ok {
		return false
	}
	v, err := decode([]byte(text))
	if err != nil {
		return false
	}
	return equal(v, read)
}

// equal reports whether a and b, values as JSON decodes them, are the
// same: numbers by their values, so that -0 is 0, and objects and lists by
// what they hold.
func equal(a, b any) bool {
	return reflect.DeepEqual(a, b)
}

// maxShown is how many characters of a string are shown.
const maxShown = 60

// describe writes v short: a string quoted and cut, an object and a list
// by what they are.
func describe(v any) string {
	switch v := v.(type) {
	case nil:
		return "nil"
	case string:
		if utf8.RuneCountInString(v) > maxShown {
			v = string([]rune(v)[:maxShown]) + "…"
		}
		return strconv.Quote(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case exactNumber:
		return string(v)
	case map[string]any:
		return "an object"
	case []any:
		return "a list of " + items(len(v))
	}
	return fmt.Sprint(v)
}

func items(n int) string {
	if n == 1 {
		return "1 item"
	}
	return strconv.Itoa(n) + " items"
}

// normalize returns v as JSON would decode it, so that a response an action
// returned compares with one read from a report: a number is a float64, but
// one a float64 rounds an exactNumber, a map of another type a
// map[string]any. One that cannot be written as JSON is kept as it is.
func normalize(v map[string]any) map[string]any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	out, err := decode(data)
	if err != nil {
		return v
	}
	if m, ok := out.(map[string]any); ok {
		return m
	}
	return v
}

// exactNumber is a number a float64 does not hold exactly, such as a whole
// one past 2^53 or 0.12345678901234567891, written in decimal as short as
// it is exact: two such numbers that differ are told apart, and the same
// number written otherwise, as 1.50e1 and 15.0, is the same.
type exactNumber string

// decode reads data as JSON as normalize returns it: each number as a
// float64, but one a float64 rounds as an exactNumber.
func decode(data []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	// The whole text is the value: one with more after it is not JSON.
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("more than one JSON value")
	}
	return numbers(v), nil
}

func numbers(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, e := range val {
			val[k] = numbers(e)
		}
	case []any:
		for i, e := range val {
			val[i] = numbers(e)
		}
	case json.Number:
		f, err := val.Float64()
		if err != nil {
			return val.String()
		}
		if !jsonutil.ExactFloat(val.String(), f) {
			if r, ok := jsonutil.Rat(val.String()); ok {
				return exactNumber(decimalString(r))
			}
		}
		return f
	}
	return v
}

// rawbodyRead reports whether res has no rawbody, or one that res.body is
// read from.
func rawbodyRead(res map[string]any) bool {
	if _, ok := res["rawbody"]; !ok {
		return true
	}
	return readAsJSON(res, "rawbody", "body")
}

// decimalString writes r, a number written in decimal, as short as it is
// exact: its denominator is 2^a·5^b, so max(a, b) digits after the point
// hold it.
func decimalString(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String()
	}
	d := new(big.Int).Set(r.Denom())
	twos := int(d.TrailingZeroBits())
	d.Rsh(d, uint(twos))
	fives := 0
	five, m := big.NewInt(5), new(big.Int)
	for {
		q, rem := new(big.Int).QuoRem(d, five, m)
		if rem.Sign() != 0 {
			break
		}
		d = q
		fives++
	}
	return r.FloatString(max(twos, fives))
}

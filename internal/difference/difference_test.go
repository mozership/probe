package difference

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	base := map[string]any{
		"code": 200.0,
		"headers": map[string]any{
			"Content-Type": "application/json",
			"Date":         "Mon, 21 Dec 2026 10:00:00 GMT",
		},
		"body": map[string]any{
			"admin": false,
			"email": "alice@example.com",
			"items": []any{map[string]any{"id": 1.0}, map[string]any{"id": 2.0}},
			"old":   "x",
		},
		"rawbody": `{"admin":false,"email":"alice@example.com","items":[{"id":1},{"id":2}],"old":"x"}`,
		"notes":   []any{},
	}
	now := map[string]any{
		"code": 200, // as an action returns it, not as JSON decodes it
		"headers": map[string]string{
			"Content-Type": "application/json; charset=utf-8",
			"Date":         "Mon, 21 Dec 2026 10:00:01 GMT",
		},
		"body": map[string]any{
			"admin": true,
			"email": "alice@example.com",
			"items": []any{map[string]any{"id": 1}},
			"role":  "owner",
		},
		"rawbody": `{"admin":true,"email":"alice@example.com","items":[{"id":1}],"role":"owner"}`,
	}
	want := []Difference{
		{"res.body.admin", "changed from false to true"},
		{"res.body.items", "had 2 items, has 1"},
		{"res.body.old", "removed"},
		{"res.body.role", `added as "owner"`},
		{`res.headers["Content-Type"]`, `changed from "application/json" to "application/json; charset=utf-8"`},
	}
	if got := Find(base, now, nil); !slices.Equal(got, want) {
		t.Errorf("Find() =\n%v\nwant\n%v", got, want)
	}
}

func TestFind_Volatile(t *testing.T) {
	base := map[string]any{"body": map[string]any{"id": "a1", "meta": map[string]any{"at": "10:00", "by": "x"}, "name": "n"}}
	now := map[string]any{"body": map[string]any{"id": "b2", "meta": map[string]any{"at": "10:01", "by": "y"}, "name": "m"}}
	got := Find(base, now, []string{"res.body.id", "res.body.meta"})
	want := []Difference{{"res.body.name", `changed from "n" to "m"`}}
	if !slices.Equal(got, want) {
		t.Errorf("Find() = %v, want %v", got, want)
	}
}

func TestFind_Same(t *testing.T) {
	res := map[string]any{"code": 200, "body": map[string]any{"items": []any{1, "a", nil, true}}}
	if got := Find(normalize(res), res, nil); len(got) != 0 {
		t.Errorf("Find() = %v, want none", got)
	}
}

func TestFind_KindChanged(t *testing.T) {
	got := Find(map[string]any{"body": map[string]any{"a": []any{1.0}}}, map[string]any{"body": map[string]any{"a": map[string]any{}}}, nil)
	want := []Difference{{"res.body.a", "changed from a list of 1 item to an object"}}
	if !slices.Equal(got, want) {
		t.Errorf("Find() = %v, want %v", got, want)
	}
}

func TestVolatile(t *testing.T) {
	a := map[string]any{"pid": 101.0, "stdout": "hi\n", "body": map[string]any{"token": "t1", "items": []any{"a"}}}
	b := map[string]any{"pid": 202.0, "stdout": "hi\n", "body": map[string]any{"token": "t2", "items": []any{"a", "b"}}}
	got := Volatile(a, b)
	want := []string{"res.body.items", "res.body.token", "res.pid"}
	if !slices.Equal(got, want) {
		t.Errorf("Volatile() = %v, want %v", got, want)
	}
}

func TestDescribe(t *testing.T) {
	for v, want := range map[any]string{
		"a":                     `"a"`,
		1.5:                     "1.5",
		1e21:                    "1000000000000000000000",
		true:                    "true",
		strings.Repeat("x", 61): `"` + strings.Repeat("x", 60) + `…"`,
	} {
		if got := describe(v); got != want {
			t.Errorf("describe(%v) = %q, want %q", v, got, want)
		}
	}
	if got := describe(nil); got != "nil" {
		t.Errorf("describe(nil) = %q", got)
	}
	if got := describe([]any{1, 2}); got != "a list of 2 items" {
		t.Errorf("describe(list) = %q", got)
	}
}

func TestFind_StdoutReadAsJSON(t *testing.T) {
	base := map[string]any{"stdout": `{"a":1}`, "json": map[string]any{"a": 1.0}}
	now := map[string]any{"stdout": `{"a":2}`, "json": map[string]any{"a": 2.0}}
	want := []Difference{{"res.json.a", "changed from 1 to 2"}}
	if got := Find(base, now, nil); !slices.Equal(got, want) {
		t.Errorf("Find() = %v, want %v", got, want)
	}
	// stdout that is not JSON in one of them is compared.
	delete(now, "json")
	now["stdout"] = "oops"
	if got := Find(base, now, nil); len(got) != 2 {
		t.Errorf("Find() = %v, want res.json removed and res.stdout changed", got)
	}
}

func TestFind_HeaderOfValues(t *testing.T) {
	// The values of a header given as a list, as http.Header gives them.
	base := map[string]any{"headers": map[string]any{"Date": []any{"10:00"}, "Vary": []any{"Accept"}}}
	now := map[string]any{"headers": map[string][]string{"Date": {"10:01"}, "Vary": {"Origin"}}}
	want := []Difference{{`res.headers.Vary[0]`, `changed from "Accept" to "Origin"`}}
	if got := Find(base, now, nil); !slices.Equal(got, want) {
		t.Errorf("Find() = %v, want %v", got, want)
	}
}

func TestFind_StdoutNotReadAsJSON(t *testing.T) {
	// An action gave res.json of its own, which stdout is not.
	base := map[string]any{"stdout": "before", "json": map[string]any{}}
	now := map[string]any{"stdout": "after", "json": map[string]any{}}
	want := []Difference{{"res.stdout", `changed from "before" to "after"`}}
	if got := Find(base, now, nil); !slices.Equal(got, want) {
		t.Errorf("Find() = %v, want %v", got, want)
	}
}

func TestFind_NegativeZero(t *testing.T) {
	base := map[string]any{"n": math.Copysign(0, -1), "l": []any{math.Copysign(0, -1)}}
	now := map[string]any{"n": 0, "l": []any{0}}
	if got := Find(base, now, nil); len(got) != 0 {
		t.Errorf("Find() = %v, want none: -0 is 0", got)
	}
}

func TestFind_LargeWholeNumbers(t *testing.T) {
	base := map[string]any{"json": map[string]any{"id": json.Number("9007199254740992"), "code": 200.0}}
	now := map[string]any{"json": map[string]any{"id": int64(9007199254740993), "code": int64(200)}}
	got := Find(base, now, nil)
	if len(got) != 1 || got[0].Path != "res.json.id" || got[0].Change != "changed from 9007199254740992 to 9007199254740993" {
		t.Errorf("Find = %v, want the id changed alone", got)
	}
	now["json"].(map[string]any)["id"] = uint64(9007199254740992)
	if got := Find(base, now, nil); len(got) != 0 {
		t.Errorf("Find = %v, want none", got)
	}
}

func TestFind_StdoutWithMoreAfterJSON(t *testing.T) {
	base := map[string]any{"stdout": "{\"id\":1}\nlog before", "json": map[string]any{"id": 1.0}}
	now := map[string]any{"stdout": "{\"id\":1}\nlog after", "json": map[string]any{"id": 1.0}}
	if got := Find(base, now, nil); len(got) != 1 || got[0].Path != "res.stdout" {
		t.Errorf("Find = %v, want res.stdout", got)
	}
}

func TestFind_Rawbody(t *testing.T) {
	bad := func(text string) map[string]any {
		return map[string]any{"rawbody": text, "body": map[string]any{"error_message": "invalid character 'i'"}}
	}
	if got := Find(bad("{id:1}"), bad("{id:2}"), nil); len(got) != 1 || got[0].Path != "res.rawbody" {
		t.Errorf("Find = %v, want res.rawbody for a body JSON could not read", got)
	}
	good := map[string]any{"rawbody": `{"id":1}`, "body": map[string]any{"id": 1.0}}
	recorded := map[string]any{"body": map[string]any{"id": 1.0}}
	if got := Find(good, recorded, nil); len(got) != 0 {
		t.Errorf("Find = %v, want none for a JSON body recorded without its text", got)
	}
}

func TestFind_FractionsAFloatRounds(t *testing.T) {
	// The two differ past what a float64 holds.
	base := map[string]any{"body": map[string]any{"rate": json.Number("0.12345678901234567891"), "same": json.Number("1.00000000000000000001")}}
	now := map[string]any{"body": map[string]any{"rate": json.Number("0.12345678901234567892"), "same": json.Number("100000000000000000001e-20")}}
	got := Find(base, now, nil)
	if len(got) != 1 || got[0].Path != "res.body.rate" || got[0].Change != "changed from 0.12345678901234567891 to 0.12345678901234567892" {
		t.Errorf("Find = %v, want res.body.rate changed alone", got)
	}
	// A number a float64 holds exactly compares with one given as a float64.
	base = map[string]any{"body": map[string]any{"half": json.Number("0.50")}}
	now = map[string]any{"body": map[string]any{"half": 0.5}}
	if got := Find(base, now, nil); len(got) != 0 {
		t.Errorf("Find = %v, want none", got)
	}
}

func TestFind_NumbersWrittenOtherwise(t *testing.T) {
	same := [][2]any{
		{json.Number("0.10"), 0.1},
		{json.Number("0e99999999999999999999"), 0.0},
		{json.Number("-0.0e-99999999999999999999"), json.Number("0")},
		{json.Number("0.1e-100"), json.Number("1e-101")},
		{json.Number("1" + strings.Repeat("0", 309)), json.Number("1" + strings.Repeat("0", 309) + ".0")},
		{json.Number("1e400"), json.Number("10e399")},
		{json.Number("1e99999999999999999999"), json.Number("1e99999999999999999999")},
		{json.Number("-0.0"), 0.0},
	}
	for _, tt := range same {
		if got := Find(map[string]any{"n": tt[0]}, map[string]any{"n": tt[1]}, nil); len(got) != 0 {
			t.Errorf("%v and %v: Find = %v, want none", tt[0], tt[1], got)
		}
	}
	differ := [][2]any{
		{json.Number("1.2345678901234567891e-101"), json.Number("1.2345678901234567892e-101")},
		{json.Number("0.10000000000000000001"), 0.1},
		// A float64 reads them the same.
		{json.Number("1000000000000000100"), json.Number("1000000000000000128")},
		// A float64 is the decimal JSON writes it as.
		{json.Number("0.1000000000000000055511151231257827021181583404541015625"), 0.1},
		{json.Number("1e400"), json.Number("1e401")},
		{json.Number("1" + strings.Repeat("0", 309)), "1" + strings.Repeat("0", 309)},
	}
	for _, tt := range differ {
		if got := Find(map[string]any{"n": tt[0]}, map[string]any{"n": tt[1]}, nil); len(got) != 1 {
			t.Errorf("%v and %v: Find = %v, want res.n", tt[0], tt[1], got)
		}
	}
}

func TestDecimalString(t *testing.T) {
	for in, want := range map[string]string{
		"1.50e1": "15", "0.000123": "0.000123", "-12.5": "-12.5", "1e400": "1e400",
		"1.2345678901234567891e-101": "1.2345678901234567891e-101", "0": "0", "-0.0e5": "0",
	} {
		d, ok := readDecimal(in)
		if !ok || d.String() != want {
			t.Errorf("readDecimal(%q) = %v, %v, want %s", in, d, ok, want)
		}
	}
}

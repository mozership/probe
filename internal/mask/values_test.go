package mask

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/respath"
)

func TestMasker_Map(t *testing.T) {
	m := New([]string{"S"}, map[string]string{"S": "sekret"})
	original := map[string]any{
		"url": "http://x/?k=sekret",
		"headers": map[string]any{
			"Authorization": "Bearer abc",
			"Accept":        "text/plain",
		},
		"plain":  map[string]string{"cookie": "sid=1", "x": "sekret"},
		"list":   []any{"sekret", map[string]any{"set-cookie": "a=b"}},
		"names":  []string{"sekret"},
		"number": 3,
	}
	snapshot := fmt.Sprintf("%#v", original)

	got := m.Map(original)

	if got["url"] != "http://x/?k=<secret:S>" {
		t.Errorf("url = %v", got["url"])
	}
	headers := got["headers"].(map[string]any)
	if headers["Authorization"] != redactedValue || headers["Accept"] != "text/plain" {
		t.Errorf("headers = %v", headers)
	}
	plain := got["plain"].(map[string]any)
	if plain["cookie"] != redactedValue || plain["x"] != "<secret:S>" {
		t.Errorf("map[string]string = %v", plain)
	}
	list := got["list"].([]any)
	if list[0] != "<secret:S>" || list[1].(map[string]any)["set-cookie"] != redactedValue {
		t.Errorf("list = %v", list)
	}
	if names := got["names"].([]any); names[0] != "<secret:S>" {
		t.Errorf("names = %v", names)
	}
	if got["number"] != 3 {
		t.Errorf("number = %v", got["number"])
	}

	if fmt.Sprintf("%#v", original) != snapshot {
		t.Error("Map must not change the original")
	}

	var nilMasker *Masker
	if r := nilMasker.Map(map[string]any{"cookie": "c", "k": "v"}); r["cookie"] != redactedValue || r["k"] != "v" {
		t.Errorf("a nil masker should still redact credential headers, got %v", r)
	}
	if m.Map(nil) != nil {
		t.Error("nil should stay nil")
	}
}

// TestMasker_MapRedactsURLPassword covers the password in a URL under dsn or
// url, which Map hides by where it stands, whatever its length, and so also
// when it is too short to be learned as a value.
func TestMasker_MapRedactsURLPassword(t *testing.T) {
	with := map[string]any{
		"dsn":     "postgres://app:pw@db/main",
		"url":     "redis://u:p%40w@h:6379/0",
		"conn":    map[string]string{"DSN": "mysql://root:a@tcp(db:3306)/app"},
		"query":   "select 1",
		"plain":   "https://example.com/a@b",
		"noPass":  map[string]any{"url": "redis://app@cache"},
		"longPwd": map[string]any{"dsn": "postgres://app:long-password@db/main"},
	}
	m := New(nil, nil)
	m.Learn(with)

	got := m.Map(with)
	want := map[string]any{
		"dsn":     "postgres://app:<redacted>@db/main",
		"url":     "redis://u:<redacted>@h:6379/0",
		"conn":    map[string]any{"DSN": "mysql://root:<redacted>@tcp(db:3306)/app"},
		"query":   "select 1",
		"plain":   "https://example.com/a@b",
		"noPass":  map[string]any{"url": "redis://app@cache"},
		"longPwd": map[string]any{"dsn": "postgres://app:<redacted>@db/main"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Map() = %#v, want %#v", got, want)
	}
	if with["dsn"] != "postgres://app:pw@db/main" {
		t.Errorf("Map changed the original: %v", with["dsn"])
	}
	if got := New(nil, nil).Map(map[string]any{"url": "redis://:p@ss@cache"}); got["url"] != "redis://:<redacted>@cache" {
		t.Errorf("a password with an @ = %v", got["url"])
	}
}

// TestMasker_ShortSecretAsNumber covers a short secret that reaches Map as a
// number, as 123 does when a JSON body is parsed: it is masked as the whole
// value it is, while other numbers are left as they are.
func TestMasker_ShortSecretAsNumber(t *testing.T) {
	m := New([]string{"PIN"}, map[string]string{"PIN": "123"})
	got := m.Map(map[string]any{
		"pin":   float64(123),
		"int":   123,
		"other": float64(1234),
		"list":  []any{float64(123), float64(12)},
		"flag":  true,
	})
	want := map[string]any{
		"pin":   "<secret:PIN>",
		"int":   "<secret:PIN>",
		"other": float64(1234),
		"list":  []any{"<secret:PIN>", float64(12)},
		"flag":  true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Map() = %#v, want %#v", got, want)
	}
	if got := New(nil, nil).Value(float64(123)); got != float64(123) {
		t.Errorf("a masker with no secrets changed a number: %v", got)
	}
}

func TestMasker_Data(t *testing.T) {
	m := New([]string{"S", "PIN"}, map[string]string{"S": "sekret", "PIN": "123"})
	original := map[string]any{
		"pin":      123,
		"password": "plain",
		"cookies":  map[string]any{"sid": "1"},
		"url":      "https://user:pass@example.com/sekret",
		"sekret":   []any{"sekret", map[string]string{"authorization": "sekret"}},
		"names":    []string{"x sekret"},
		"number":   3,
	}
	snapshot := fmt.Sprintf("%#v", original)

	got := m.Data(original)

	want := map[string]any{
		"pin":        "<secret:PIN>",
		"password":   "plain",
		"cookies":    map[string]any{"sid": "1"},
		"url":        "https://user:<redacted>@example.com/<secret:S>",
		"<secret:S>": []any{"<secret:S>", map[string]any{"authorization": "<secret:S>"}},
		"names":      []any{"x <secret:S>"},
		"number":     3,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Data = %#v, want %#v", got, want)
	}
	if fmt.Sprintf("%#v", original) != snapshot {
		t.Error("Data changed the original")
	}
	var none *Masker
	if got := none.Data("sekret"); got != "sekret" {
		t.Errorf("nil Data = %v", got)
	}
}

// A map of strings is masked by its keys as Map masks a request.
func TestMasker_ValueOfStringMapAsMap(t *testing.T) {
	m := New([]string{"TOKEN"}, map[string]string{"TOKEN": "s3cr3t-token"})
	strs := map[string]string{
		"Authorization": "Bearer abc",
		"cookie":        "a",
		"url":           "redis://app:pw@host/0",
		"dsn":           "postgres://app:secret@db/main",
		"note":          "uses s3cr3t-token",
	}
	anys := make(map[string]any, len(strs))
	for k, v := range strs {
		anys[k] = v
	}
	if got, want := m.Value(strs), any(m.Map(anys)); !reflect.DeepEqual(got, want) {
		t.Errorf("Value() = %v, want %v as Map gives", got, want)
	}
}

func TestMasker_Response(t *testing.T) {
	m := New([]string{"KEY"}, map[string]string{"KEY": "key-0123456789"})
	got := m.Response(map[string]any{
		"json": map[string]any{"key-0123456789": []any{map[string]any{"key-0123456789": "v"}}},
	})
	if strings.Contains(fmt.Sprint(got), "key-0123456789") {
		t.Errorf("Response = %v, want the key masked at every depth", got)
	}
	if _, ok := got["json"]; !ok {
		t.Errorf("Response = %v, want the top-level key kept", got)
	}
	if m.Response(nil) != nil {
		t.Error("Response(nil) != nil")
	}
}

func TestMasker_Response_ShortKey(t *testing.T) {
	m := New([]string{"PIN"}, map[string]string{"PIN": "123"})
	got := m.Response(map[string]any{"json": map[string]any{"123": "v"}})
	if _, ok := got["json"].(map[string]any)["123"]; ok {
		t.Errorf("Response = %v, want the short secret key hidden", got)
	}
}

func TestMasker_Response_Collisions(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer tok-aaaaaaaaaaaaaaaaaaaa"}})
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer tok-bbbbbbbbbbbbbbbbbbbb"}})
	res := map[string]any{"json": map[string]any{"tok-aaaaaaaaaaaaaaaaaaaa": 1.0, "tok-bbbbbbbbbbbbbbbbbbbb": 2.0}}
	first := fmt.Sprint(m.Response(res))
	for range 20 {
		if got := fmt.Sprint(m.Response(res)); got != first {
			t.Fatalf("Response = %s, then %s, want the same", first, got)
		}
	}
	got := m.Response(res)["json"].(map[string]any)
	if len(got) != 2 || strings.Contains(first, "tok-") {
		t.Errorf("Response = %s, want both entries kept, hidden", first)
	}
}

func TestMasker_Response_LiteralSuffix(t *testing.T) {
	// A key the object has as it is hidden is not taken by one made apart.
	m := New(nil, nil)
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer tok-aaaaaaaaaaaaaaaaaaaa"}})
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer tok-bbbbbbbbbbbbbbbbbbbb"}})
	res := map[string]any{"json": map[string]any{"tok-aaaaaaaaaaaaaaaaaaaa": 1.0, "tok-bbbbbbbbbbbbbbbbbbbb": 2.0, "<redacted>#2": 3.0}}
	first := fmt.Sprint(m.Response(res))
	for range 20 {
		if got := m.Response(res)["json"].(map[string]any); len(got) != 3 || fmt.Sprint(m.Response(res)) != first {
			t.Fatalf("Response = %v, want three entries, the same each time", got)
		}
	}
	if got := m.Response(res)["json"].(map[string]any)["<redacted>#2"]; got != 3.0 {
		t.Errorf("<redacted>#2 = %v, want the literal key's value", got)
	}
}

func TestMasker_ResponseKeys(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer tok-aaaaaaaaaaaaaaaaaaaa"}})
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer tok-bbbbbbbbbbbbbbbbbbbb"}})
	res := map[string]any{"json": map[string]any{
		"tok-aaaaaaaaaaaaaaaaaaaa": map[string]any{"at": 1.0},
		"tok-bbbbbbbbbbbbbbbbbbbb": map[string]any{"at": 2.0},
	}}
	out, place, same := m.ResponseKeys(res)
	if want := []string{`res.json["<redacted>"]`, `res.json["<redacted>#2"]`}; !slices.Equal(same, want) {
		t.Errorf("same = %v, want %v", same, want)
	}
	for _, k := range []string{"tok-aaaaaaaaaaaaaaaaaaaa", "tok-bbbbbbbbbbbbbbbbbbbb"} {
		want := res["json"].(map[string]any)[k].(map[string]any)["at"]
		p := place([]respath.Part{respath.Key("json"), respath.Key(k), respath.Key("at")})
		got := out["json"].(map[string]any)[p[1].Key].(map[string]any)["at"]
		if got != want {
			t.Errorf("place of %s = %v, holding %v, want %v", k, p, got, want)
		}
	}
}

func TestMasker_LearnValues(t *testing.T) {
	m := New(nil, nil)
	m.LearnValues([]string{"tok-cccccccccccccccccccc", ""})
	if got := m.String("key tok-cccccccccccccccccccc"); strings.Contains(got, "tok-") {
		t.Errorf("String = %q, want the value learned hidden", got)
	}
	if got := m.Learned(); len(got) != 1 {
		t.Errorf("Learned = %v, want the one value", got)
	}
}

func TestMasker_Response_NumericSecret(t *testing.T) {
	m := New([]string{"PIN", "LONG"}, map[string]string{"PIN": "123", "LONG": "123456789"})
	got := fmt.Sprint(m.Response(map[string]any{"json": []any{123.0, int64(123456789), 123456789.0, 42.0}}))
	if strings.Contains(got, "123") || !strings.Contains(got, "42") {
		t.Errorf("Response = %s, want both numeric secrets hidden", got)
	}
}

func TestMasker_Response_NumberAsWritten(t *testing.T) {
	m := New([]string{"PIN"}, map[string]string{"PIN": "123456"})
	got := fmt.Sprint(m.Response(map[string]any{"json": []any{json.Number("123456")}}))
	if strings.Contains(got, "123456") {
		t.Errorf("Response = %s, want the secret read from a report hidden", got)
	}
}

func TestMasker_Response_LargeNumericSecretWritten(t *testing.T) {
	m := New([]string{"PIN"}, map[string]string{"PIN": "9007199254740993"})
	for _, n := range []json.Number{"9007199254740993", "9007199254740993.0", "9.007199254740993e15"} {
		got := fmt.Sprint(m.Response(map[string]any{"json": []any{n}}))
		if strings.Contains(got, "9007") {
			t.Errorf("Response(%s) = %s, want the secret hidden", n, got)
		}
	}
}

func TestMasker_Response_NumericSecretSpellings(t *testing.T) {
	m := New([]string{"PIN"}, map[string]string{"PIN": "0.1234567890123456789"})
	for _, n := range []json.Number{"0.1234567890123456789", "1.234567890123456789e-1", "0.12345678901234567890", "12345678901234567.89e-17"} {
		got := fmt.Sprint(m.Response(map[string]any{"json": []any{n, json.Number("0.5")}}))
		if strings.Contains(got, "1234") || !strings.Contains(got, "0.5") {
			t.Errorf("Response(%s) = %s, want the secret hidden and 0.5 kept", n, got)
		}
	}
	m = New([]string{"RATE"}, map[string]string{"RATE": "0.25"})
	for _, v := range []any{0.25, json.Number("2.5e-1"), float32(0.25)} {
		if got := fmt.Sprint(m.Response(map[string]any{"json": []any{v}})); strings.Contains(got, "25") {
			t.Errorf("Response(%v) = %s, want the secret hidden", v, got)
		}
	}
}

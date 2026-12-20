package mutation

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/expr"
)

func evalWith(t *testing.T, test string) Eval {
	t.Helper()
	e := &expr.Expr{}
	return func(res map[string]any) (bool, error) {
		out, err := e.Eval(test, map[string]any{"res": res})
		if err != nil {
			return false, err
		}
		held, _ := out.(bool)
		return held, nil
	}
}

func response() map[string]any {
	return map[string]any{
		"code":    200,
		"headers": map[string]any{"content-type": "application/json"},
		"body": map[string]any{
			"email": "alice@example.com",
			"admin": false,
			"items": []any{map[string]any{"id": 1.0}},
		},
		"report": "GET / 200",
	}
}

func TestCheck(t *testing.T) {
	for _, tt := range []struct {
		name, test string
		survivors  []Survivor
		unread     []string
	}{
		{
			name: "a bound that lets other statuses through",
			test: "res.code < 500",
			survivors: []Survivor{
				{"res.code", "increased by 1"},
				{"res.code", "decreased by 1"},
				{"res.code", "changed to 0"},
				{"res.code", "changed to 404"},
			},
			unread: []string{"res.body", "res.headers"},
		},
		{
			name:   "a status checked exactly",
			test:   "res.code == 200",
			unread: []string{"res.body", "res.headers"},
		},
		{
			name: "a field checked only to be there",
			test: `res.code == 200 && res.body.email != nil`,
			survivors: []Survivor{
				{"res.body.email", `changed to ""`},
				{"res.body.email", "changed to another string"},
			},
			unread: []string{"res.headers"},
		},
		{
			name:   "a field checked whole",
			test:   `res.code == 200 && res.body.email == "alice@example.com"`,
			unread: []string{"res.headers"},
		},
		{
			name: "a list read as a whole",
			test: `res.code == 200 && all(res.body.items, .id > 0)`,
			survivors: []Survivor{
				{"res.body.items", "emptied"},
				{"res.body.items", "without its last item"},
				{"res.body.items[0].id", "increased by 1"},
			},
			unread: []string{"res.headers"},
		},
		{
			name: "a key that is not a name",
			test: `res.code == 200 && res.headers["content-type"] startsWith "application/"`,
			survivors: []Survivor{
				{`res.headers["content-type"]`, "changed to another string"},
			},
			unread: []string{"res.body"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := Check(tt.test, response(), evalWith(t, tt.test))
			if got == nil {
				t.Fatal("Check() = nil")
			}
			if !slices.Equal(got.Survivors, tt.survivors) {
				t.Errorf("survivors = %v, want %v", got.Survivors, tt.survivors)
			}
			if !slices.Equal(got.Unread, tt.unread) {
				t.Errorf("unread = %v, want %v", got.Unread, tt.unread)
			}
			if len(got.Survivors) > got.Read || got.Read > got.Mutants || got.Killed > got.Mutants {
				t.Errorf("killed %d and %d survivors of %d mutants", got.Killed, len(got.Survivors), got.Mutants)
			}
		})
	}
}

func TestCheck_EmptyFieldsAreNotUnread(t *testing.T) {
	res := map[string]any{"code": 200, "cookies": map[string]any{}, "filepath": "", "trailer": nil}
	got := Check("res.code == 200", res, evalWith(t, "res.code == 200"))
	if got == nil || len(got.Unread) != 0 {
		t.Errorf("Check() = %+v, want no field unread", got)
	}
}

func TestCheck_ReadsNothingOfRes(t *testing.T) {
	if got := Check("outputs.ok == true", response(), evalWith(t, "true")); got != nil {
		t.Errorf("Check() = %+v, want nil", got)
	}
}

func TestCheck_ReadByAVariableKey(t *testing.T) {
	// res[k] may read any field, so none is left as unread.
	test := `res[vars.k] == 200`
	e := &expr.Expr{}
	got := Check(test, response(), func(res map[string]any) (bool, error) {
		out, err := e.Eval(test, map[string]any{"res": res, "vars": map[string]any{"k": "code"}})
		held, _ := out.(bool)
		return held, err
	})
	if got == nil || len(got.Unread) != 0 {
		t.Errorf("Check() = %+v, want every field read", got)
	}
}

func TestMutants_LeavesResAsItIs(t *testing.T) {
	res := response()
	mutants, _ := Mutants(res)
	if len(mutants) == 0 {
		t.Fatal("no mutants")
	}
	want := response()
	if res["code"] != want["code"] || res["body"].(map[string]any)["email"] != "alice@example.com" || len(res["body"].(map[string]any)["items"].([]any)) != 1 {
		t.Errorf("res changed: %v", res)
	}
	for _, m := range mutants {
		if m.Path == "res.report" {
			t.Errorf("report is changed: %+v", m)
		}
	}
}

func TestMutants_Removed(t *testing.T) {
	mutants, _ := Mutants(map[string]any{"body": map[string]any{"id": 1}})
	var removed bool
	for _, m := range mutants {
		if m.Path == "res.body.id" && m.Change == "removed" {
			removed = true
			if _, ok := m.Res["body"].(map[string]any)["id"]; ok {
				t.Errorf("res.body.id is still there: %v", m.Res)
			}
		}
	}
	if !removed {
		t.Error("res.body.id is never removed")
	}
}

func TestMutants_Capped(t *testing.T) {
	body := map[string]any{}
	for i := range MaxMutants {
		body["k"+string(rune('a'+i%26))+string(rune('a'+i/26%26))] = i
	}
	mutants, untried := Mutants(map[string]any{"body": body})
	if len(mutants) != MaxMutants || untried == 0 {
		t.Errorf("got %d mutants and %d untried, want %d and more", len(mutants), untried, MaxMutants)
	}
}

func TestPath(t *testing.T) {
	for _, tt := range []struct {
		parts []part
		want  string
	}{
		{[]part{{key: "body"}, {key: "items"}, {index: 0, list: true}, {key: "id"}}, "res.body.items[0].id"},
		{[]part{{key: "headers"}, {key: "content-type"}}, `res.headers["content-type"]`},
		{[]part{{key: "_a1"}}, "res._a1"},
		{[]part{{key: "1a"}}, `res["1a"]`},
		{[]part{{key: "body"}, {key: "[0]"}}, `res.body["[0]"]`},
	} {
		if got := path(tt.parts); got != tt.want {
			t.Errorf("path(%v) = %s, want %s", tt.parts, got, tt.want)
		}
	}
}

func TestCheck_WholeResponse(t *testing.T) {
	// len(res) reads the response whole, so a change of any field counts.
	test := "len(res) > 0"
	got := Check(test, response(), evalWith(t, test))
	if got == nil || got.Read != got.Mutants || len(got.Unread) != 0 {
		t.Errorf("Check() = %+v, want every change read", got)
	}
}

func TestCheck_ObjectReadWholeAndAField(t *testing.T) {
	// len(res.body) reads the body whole, though res.body.email reads a
	// field of it elsewhere, so a change of res.body.admin counts.
	test := `len(res.body) == 3 && res.body.email != nil`
	got := Check(test, response(), evalWith(t, test))
	if got == nil || !slices.Contains(got.Survivors, Survivor{"res.body.admin", "changed to true"}) {
		t.Errorf("Check() = %+v, want res.body.admin let through", got)
	}
}

func TestCheck_AKeyLikeAnIndex(t *testing.T) {
	// A key that looks like an index is a key: it can be removed, and a
	// test that reads it reads it.
	res := map[string]any{"body": map[string]any{"[0]": "a"}}
	test := `res.body["[0]"] != nil`
	got := Check(test, res, evalWith(t, test))
	if got == nil || !slices.Contains(got.Survivors, Survivor{`res.body["[0]"]`, `changed to ""`}) {
		t.Errorf("Check() = %+v, want the key read", got)
	}
	mutants, _ := Mutants(res)
	if !slices.ContainsFunc(mutants, func(m Mutant) bool { return m.Path == `res.body["[0]"]` && m.Change == "removed" }) {
		t.Errorf("the key is never removed: %v", mutants)
	}
}

func TestNumbers(t *testing.T) {
	for _, tt := range []struct {
		n    any
		want []number
	}{
		{200, []number{{201, "increased by 1"}, {199, "decreased by 1"}, {0, "changed to 0"}, {404, "changed to 404"}, {500, "changed to 500"}}},
		{0, []number{{1, "increased by 1"}, {-1, "decreased by 1"}}},
		{int64(9007199254740992), []number{{int64(9007199254740993), "increased by 1"}, {int64(9007199254740991), "decreased by 1"}, {int64(0), "changed to 0"}}},
		{int64(math.MaxInt64), []number{{int64(math.MaxInt64 - 1), "decreased by 1"}, {int64(0), "changed to 0"}}},
		{uint64(0), []number{{uint64(1), "increased by 1"}}},
		{200.0, []number{{201.0, "increased by 1"}, {199.0, "decreased by 1"}, {0.0, "changed to 0"}, {404.0, "changed to 404"}, {500.0, "changed to 500"}}},
		{1.5, []number{{2.5, "increased by 1"}, {0.5, "decreased by 1"}, {0.0, "changed to 0"}}},
		{"x", nil},
	} {
		if got := numbers(tt.n); !slices.Equal(got, tt.want) {
			t.Errorf("numbers(%v) = %v, want %v", tt.n, got, tt.want)
		}
	}
}

func TestCheck_ANumberIsNotTold(t *testing.T) {
	// A number is told changed without the value it was, which one more
	// and one less would tell.
	res := map[string]any{"pin": 123456}
	test := "res.pin > 0"
	got := Check(test, res, evalWith(t, test))
	for _, s := range got.Survivors {
		if strings.Contains(s.Change, "12345") {
			t.Errorf("survivor %+v tells the value", s)
		}
	}
	want := []Survivor{{"res.pin", "increased by 1"}, {"res.pin", "decreased by 1"}}
	if !slices.Equal(got.Survivors, want) {
		t.Errorf("survivors = %v, want %v", got.Survivors, want)
	}
}

func TestCheck_ATestThatDoesNotHoldAgain(t *testing.T) {
	// A test that comes to another value each time it is evaluated is not
	// checked: the changes it would seem to notice may be its own.
	calls := 0
	got := Check("res.code == 200", response(), func(map[string]any) (bool, error) {
		calls++
		return calls%2 == 0, nil
	})
	if got != nil {
		t.Errorf("Check() = %+v, want nil", got)
	}
}

func TestCheck_TypedMaps(t *testing.T) {
	// A header map of strings, as an action runner may return, is changed
	// as one decoded from JSON would be.
	res := map[string]any{"headers": map[string]string{"content-type": "application/json"}, "code": int32(200)}
	test := `res.headers["content-type"] != nil && res.code == 200`
	got := Check(test, res, evalWith(t, test))
	if got == nil {
		t.Fatal("Check() = nil")
	}
	want := []Survivor{
		{"res.headers[\"content-type\"]", `changed to ""`},
		{"res.headers[\"content-type\"]", "changed to another string"},
	}
	if !slices.Equal(got.Survivors, want) {
		t.Errorf("survivors = %v, want %v", got.Survivors, want)
	}
}

func TestNormalize_NamedScalars(t *testing.T) {
	type status string
	type code int64
	type ok bool
	got := normalize(map[string]any{"s": status("up"), "c": code(200), "o": ok(true)}, 0)
	want := map[string]any{"s": "up", "c": int64(200), "o": true}
	if !maps.Equal(got.(map[string]any), want) {
		t.Errorf("normalize() = %#v, want %#v", got, want)
	}
}

package mutation

import (
	"slices"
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
				{"res.code", "changed to 201"},
				{"res.code", "changed to 199"},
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
				{"res.body.items[0].id", "changed to 2"},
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
	for keys, want := range map[string]string{
		"body,items,[0],id":    "res.body.items[0].id",
		"headers,content-type": `res.headers["content-type"]`,
		"_a1":                  "res._a1",
		"1a":                   `res["1a"]`,
	} {
		if got := path(splitKeys(keys)); got != want {
			t.Errorf("path(%s) = %s, want %s", keys, got, want)
		}
	}
}

func splitKeys(s string) []string {
	var out []string
	start := 0
	for i := range len(s) + 1 {
		if i == len(s) || s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return out
}

package expr

import (
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, ok := range []string{`res.code == 200`, `all(res.body.items, #.active)`, `outputs['create-user'].id ?? ""`} {
		if err := Parse(ok); err != nil {
			t.Errorf("Parse(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{`res.code ==`, `res.code = 200`, `(res.code == 200`} {
		if err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) = nil, want an error", bad)
		}
	}
}

func TestReads(t *testing.T) {
	tests := []struct {
		input string
		want  [][]string
	}{
		{`outputs.auth.token`, [][]string{{"auth"}, {"auth", "token"}}},
		{`outputs['create-user'].id`, [][]string{{"create-user"}, {"create-user", "id"}}},
		{`outputs.token`, [][]string{{"token"}}},
		{`outputs?.auth?.token ?? ""`, [][]string{{"auth"}, {"auth", "token"}, {"auth", "token"}}},
		{`outputs[vars.id].token`, nil},
		{`res.outputs.token`, nil},
		{`vars.outputs`, nil},
		{`outputs.auth.token ==`, nil},
	}
	for _, tt := range tests {
		if got := Reads(tt.input, "outputs"); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Reads(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestReadsByVariableKey(t *testing.T) {
	tests := []struct {
		input string
		want  [][]string
	}{
		{`outputs[vars.id].token`, [][]string{{}}},
		{`outputs.auth[vars.key]`, [][]string{{"auth"}}},
		{`outputs?.auth?.[vars.key] ?? ""`, [][]string{{"auth"}}},
		{`outputs.auth.token`, nil},
		{`outputs['create-user'].id`, nil},
		{`vars.outputs[k]`, nil},
		{`outputs[k] ==`, nil},
	}
	for _, tt := range tests {
		if got := ReadsByVariableKey(tt.input, "outputs"); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ReadsByVariableKey(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestReadsNothing(t *testing.T) {
	tests := map[string]bool{
		`true`:                          true,
		`1 == 1`:                        true,
		`len("abc") == 3`:               true,
		`res.code == 200`:               false,
		`status == 0`:                   false,
		`len(res.body) > 0`:             false,
		`all([1, 2], # > 0)`:            false,
		`res.code ==`:                   false,
		`upper("a") == lower("A") + ""`: true,
	}
	for input, want := range tests {
		if got := ReadsNothing(input); got != want {
			t.Errorf("ReadsNothing(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{`res.code == 200 && vars.id == outputs.login.id`, []string{"res", "vars", "outputs"}},
		{`steps.login.code == 1`, []string{"steps"}},
		{`len(res.body) > 0 && now() != nil`, []string{"res"}},
		{`all(res.body.items, #.active) && any(res.body.items, .id == vars.id)`, []string{"res", "vars"}},
		{`let n = len(res.body); n > 0 && n < limit`, []string{"res", "limit"}},
		{`{a: res.code}.a == 200`, []string{"res"}},
		{`$env.res.code == 200`, nil},
		{`1 == 1`, nil},
		{`res.code ==`, nil},
	}
	for _, tt := range tests {
		if got := Names(tt.input); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Names(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestReadChains(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  [][]string
	}{
		{`res.code == 200`, [][]string{{"code"}}},
		{`res.body.email == "a" && len(res.body) == 2`, [][]string{{"body", "email"}, {"body"}}},
		{`len(res) > 0`, [][]string{{}}},
		{`res[vars.k] == 1`, [][]string{{}}},
		{`res.body[vars.k] == 1`, [][]string{{"body"}}},
		{`res?.body?.email != nil`, [][]string{{"body", "email"}}},
		{`all(res.body.items, .id > 0)`, [][]string{{"body", "items"}}},
		{`res.body.items[0].id == 1`, [][]string{{"body", "items"}}},
		{`vars.x == 1`, nil},
		{`res.`, nil},
		{`$env.res.code < 500`, [][]string{{"code"}}},
		{`$env["res"].body.email != nil`, [][]string{{"body", "email"}}},
		{`$env.res.code < 500 && res.status == "200"`, [][]string{{"code"}, {"status"}}},
		{`$env.vars.x == 1`, nil},
		{`len($env) > 0`, [][]string{{}}},
		{`$env[vars.k] == 1`, [][]string{{}}},
		{`template("{{ res.code }}") == "200"`, [][]string{{"code"}}},
		{`res.code == 200 && template('{{ res.body.email != "" }}') == "true"`, [][]string{{"code"}, {"body", "email"}}},
		{`template('{{ template("{{ res.status }}") }}') == "200"`, [][]string{{"status"}}},
		{`template(vars.t) == "200"`, [][]string{{}}},
		{`template("{{ vars.x }}") == "1"`, nil},
	} {
		got := ReadChains(tt.input, "res")
		if len(got) != len(tt.want) {
			t.Errorf("ReadChains(%q) = %v, want %v", tt.input, got, tt.want)
			continue
		}
		for i := range got {
			if strings.Join(got[i], ".") != strings.Join(tt.want[i], ".") {
				t.Errorf("ReadChains(%q) = %v, want %v", tt.input, got, tt.want)
				break
			}
		}
	}
}

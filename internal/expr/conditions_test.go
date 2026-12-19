package expr

import (
	"reflect"
	"testing"
)

func TestConditions(t *testing.T) {
	tests := []struct {
		input string
		want  []string
		ok    bool
	}{
		{`res.code == 200`, []string{`res.code == 200`}, true},
		{`res.code == 200 && res.body.total == 1200`, []string{`res.code == 200`, `res.body.total == 1200`}, true},
		{`(res.code==200) and (res.body.ok)`, []string{`res.code == 200`, `res.body.ok`}, true},
		{`a && (b && c)`, []string{`a`, `b`, `c`}, true},
		{`a || b && c`, []string{`a || (b && c)`}, true},
		{`type(res.code) != type(1.0) && res.n >= 2.0 && res.m < 0.5`, []string{`type(res.code) != type(1.0)`, `res.n >= 2.0`, `res.m < 0.5`}, true},
		{`type(res.code) != type(1)`, []string{`type(res.code) != type(1)`}, true},
		{`res.code ==`, nil, false},
	}
	for _, tt := range tests {
		got, ok := Conditions(tt.input)
		if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Conditions(%q) = %q, %v, want %q, %v", tt.input, got, ok, tt.want, tt.ok)
		}
	}
}

func TestBoundOf(t *testing.T) {
	tests := []struct {
		cond string
		want Bound
		ok   bool
	}{
		{`res.code == 201`, Bound{"res.code", "==", 201}, true},
		{`rate >= 0.99`, Bound{"rate", ">=", 0.99}, true},
		{`0.99 <= rate`, Bound{"rate", ">=", 0.99}, true},
		{`500 > res.code`, Bound{"res.code", "<", 500}, true},
		{`res.body.delta > -5`, Bound{"res.body.delta", ">", -5}, true},
		{`len(res.body.items) != 0`, Bound{"len(res.body.items)", "!=", 0}, true},
		{`res.code == res.body.code`, Bound{}, false},
		{`res.body.name == "a"`, Bound{}, false},
		{`1 == 1`, Bound{}, false},
		{`res.code in [200, 201]`, Bound{}, false},
		{`res.ok`, Bound{}, false},
		{`res.code ==`, Bound{}, false},
		{`count([res.code], type(#) != type(1.0)) == 0`, Bound{"count([res.code], type(#) != type(1.0))", "==", 0}, true},
		{`res.n >= 9007199254740991`, Bound{"res.n", ">=", 9007199254740991}, true},
		{`res.n >= 9007199254740992`, Bound{}, false},
		{`res.n == 9007199254740992.0`, Bound{}, false},
		{`res.n < -9007199254740992`, Bound{}, false},
		{`res.n >= 9007199254740993`, Bound{}, false},
		{`res.n >= -9007199254740993`, Bound{}, false},
	}
	for _, tt := range tests {
		got, ok := BoundOf(tt.cond)
		if ok != tt.ok || got != tt.want {
			t.Errorf("BoundOf(%q) = %+v, %v, want %+v, %v", tt.cond, got, ok, tt.want, tt.ok)
		}
	}
}

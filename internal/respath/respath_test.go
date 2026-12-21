package respath

import "testing"

func TestString(t *testing.T) {
	for _, tt := range []struct {
		parts []Part
		want  string
	}{
		{nil, "res"},
		{[]Part{Key("body"), Key("items"), Index(0), Key("id")}, "res.body.items[0].id"},
		{[]Part{Key("headers"), Key("content-type")}, `res.headers["content-type"]`},
		{[]Part{Key("body"), Key("[0]")}, `res.body["[0]"]`},
		{[]Part{Key("1st")}, `res["1st"]`},
	} {
		if got := String(tt.parts); got != tt.want {
			t.Errorf("String(%v) = %q, want %q", tt.parts, got, tt.want)
		}
	}
}

func TestWithin(t *testing.T) {
	for _, tt := range []struct {
		path, outer string
		want        bool
	}{
		{"res.body", "res.body", true},
		{"res.body.id", "res.body", true},
		{"res.body[0]", "res.body", true},
		{`res.body["a-b"]`, "res.body", true},
		{"res.bodyx", "res.body", false},
		{"res.body", "res.body.id", false},
	} {
		if got := Within(tt.path, tt.outer); got != tt.want {
			t.Errorf("Within(%q, %q) = %t, want %t", tt.path, tt.outer, got, tt.want)
		}
	}
}

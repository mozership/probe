package jsonutil

import "testing"

func TestLargeWhole(t *testing.T) {
	for s, want := range map[string]string{
		"9007199254740993":     "9007199254740993",
		"9007199254740993.0":   "9007199254740993",
		"9.007199254740993e15": "9007199254740993",
		"-1e20":                "-100000000000000000000",
		"9007199254740992":     "",
		"9007199254740993.5":   "",
		"1e400":                "",
		"1e1000000000":         "",
		"42":                   "",
	} {
		n, ok := LargeWhole(s)
		if got := ""; ok {
			got = n.String()
			if got != want {
				t.Errorf("LargeWhole(%s) = %s, want %q", s, got, want)
			}
		} else if want != "" {
			t.Errorf("LargeWhole(%s) = false, want %s", s, want)
		}
	}
}

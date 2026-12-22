package jsonutil

import (
	"strconv"
	"testing"
)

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

func TestShortestFloat(t *testing.T) {
	for s, want := range map[string]bool{
		"0.5": true, "200": true, "0.1": true, "0.10": true, "1e-1": true, "1000000000000000100": true,
		"1e400": false, "1.234567890123456789e-101": false, "0.1234567890123456789": false,
		"0.1000000000000000055511151231257827021181583404541015625": false, "1000000000000000128": false,
	} {
		f, _ := strconv.ParseFloat(s, 64)
		if got := ShortestFloat(s, f); got != want {
			t.Errorf("ShortestFloat(%s) = %t, want %t", s, got, want)
		}
	}
}

func TestRat(t *testing.T) {
	a, _ := Rat("0.1")
	for _, s := range []string{"1e-1", "0.10", "1E-1", "+0.1"} {
		if b, ok := Rat(s); !ok || a.Cmp(b) != 0 {
			t.Errorf("Rat(%s) = %v, %t, want 1/10", s, b, ok)
		}
	}
	for _, s := range []string{"", "abc", "1/3", "0x10", "0b101", "0o123", "0X1p-2", "1e1000000000", "1_000", "Inf", "NaN", "1e"} {
		if _, ok := Rat(s); ok {
			t.Errorf("Rat(%q) = true, want false", s)
		}
	}
}

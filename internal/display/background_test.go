package display

import "testing"

func TestLightBackground(t *testing.T) {
	tests := []struct {
		name, answer string
		want         bool
	}{
		{"white", "\033]11;rgb:ffff/ffff/ffff\033\\\033[?62;c", true},
		{"white ended by a bell", "\033]11;rgb:ffff/ffff/ffff\a\033[?1;2c", true},
		{"white in two digits", "\033]11;rgb:ff/ff/ff\033\\", true},
		{"white with an alpha", "\033]11;rgba:ffff/ffff/ffff/ffff\033\\", true},
		{"a pale yellow", "\033]11;rgb:fdfd/f6f6/e3e3\033\\", true},
		{"black", "\033]11;rgb:0000/0000/0000\033\\", false},
		{"a dark blue", "\033]11;rgb:0000/2b2b/3636\033\\", false},
		{"after what was typed", "abc\033]11;rgb:ffff/ffff/ffff\033\\", true},
		{"no color told", "\033[?62;c", false},
		{"no answer", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := lightBackground([]byte(tt.answer)); got != tt.want {
				t.Errorf("lightBackground(%q) = %v, want %v", tt.answer, got, tt.want)
			}
		})
	}
}

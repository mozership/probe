package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScreen(t *testing.T) {
	tests := []struct {
		name, text string
		want       []string
	}{
		{"lines", "a\r\n\r\nb\r\n\r\n", []string{"a", "", "b"}},
		{"erases the rest of a line", "long\rab\x1b[K\r\n", []string{"ab"}},
		{
			"leaves nothing of the running jobs",
			"\x1b[?25l\r+ A  0.1s\x1b[K\r\n+ B  0.1s\x1b[K\r\n  jobs 0/2\x1b[K\x1b[J" +
				"\r\x1b[2A+ B  0.2s\x1b[K\r\n  jobs 1/2\x1b[K\x1b[J" +
				"\r\x1b[1A\x1b[J\x1b[?25hDone\r\n",
			[]string{"Done"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, line := range screen(tt.text) {
				got = append(got, text(line))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("screen(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func TestScreenStyle(t *testing.T) {
	line := screen("\x1b[31;1me\x1b[0;22m:\x1b[38;2;0;175;0mg\x1b[0m\x1b[90md")[0]
	want := []cell{{"e", red, true}, {":", "", false}, {"g", green, false}, {"d", dim, false}}
	if !slices.Equal(line, want) {
		t.Errorf("got %v, want %v", line, want)
	}
}

func TestMisspell(t *testing.T) {
	b, err := os.ReadFile(workflowFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := misspell(string(b)); err != nil {
		t.Error(err)
	}
	if _, err := misspell("name: Other\n"); err == nil {
		t.Error("no error for a workflow without what is to be misspelled")
	}
}

func TestDraw(t *testing.T) {
	out := outputs{checkDraft: "2 errors\r\n", checkFixed: "No problems found\r\n", run: "Sign-up\r\n", refused: "refused\r\n"}
	for _, d := range demos {
		p, err := draw(d.captions, out)
		if err != nil {
			t.Fatal(err)
		}
		if svg := p.render(-1); !strings.Contains(svg, "@keyframes") {
			t.Errorf("%s: the picture is not animated", d.lang)
		}
		svg := p.render(9 * time.Second)
		if strings.Contains(svg, "@keyframes") || !strings.Contains(svg, ">errors</tspan>") || strings.Contains(svg, ">refused</tspan>") {
			t.Errorf("%s: the frame at 9s is not the first scene, still:\n%s", d.lang, svg)
		}
	}

	long := strings.Repeat("x", cols)
	if _, err := draw([3]string{long, "", ""}, out); err == nil {
		t.Error("no error for a caption longer than the terminal is wide")
	}
}

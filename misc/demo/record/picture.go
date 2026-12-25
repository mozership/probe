package main

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	cols       = 92
	fontSize   = 13
	charWidth  = 7.83 // the advance of one character of the monospace font, at fontSize
	lineHeight = 19
	padding    = 20
	bar        = 34 // the title bar of the terminal
)

// How the demo is paced. A caption is typed faster than a command, and its
// first character comes a moment after its prompt.
const (
	commandPace = 45 * time.Millisecond
	captionPace = 28 * time.Millisecond
	typingDelay = 300 * time.Millisecond
	linePace    = 120 * time.Millisecond
)

// step is a part of a scene: a line that is typed, a character each pace, or
// with no pace the output of a command, which comes a line at a time.
type step struct {
	lines [][]cell
	pace  time.Duration
	pause time.Duration // the time from its end to the next step
	gap   int           // the empty lines after it
}

func command(line string) step {
	return step{
		lines: [][]cell{append(plain("$ ", dim, false), plain(line, foreground, true)...)},
		pace:  commandPace,
		pause: 500 * time.Millisecond,
	}
}

// caption is followed by an empty line, to set it off from the command it is
// about.
func caption(line string) step {
	return step{
		lines: [][]cell{append(plain("# ", dim, false), plain(line, note, false)...)},
		pace:  captionPace,
		pause: 700 * time.Millisecond,
		gap:   1,
	}
}

func output(text string) step {
	return step{lines: screen(text), pause: 600 * time.Millisecond}
}

// item is a line of the picture, seen from start to end of each round.
type item struct {
	row        int
	cells      []cell
	start, end time.Duration
	pace       time.Duration
}

type picture struct {
	total    time.Duration
	items    []item
	captions []string
}

// scene adds a scene that is seen from start to end: its caption, then steps
// in the order they appear.
func (p *picture) scene(start, end time.Duration, about string, steps []step) error {
	p.captions = append(p.captions, about)
	t := start + 400*time.Millisecond
	row := 0
	for _, s := range append([]step{caption(about)}, steps...) {
		for _, line := range s.lines {
			if s.pace > 0 {
				if len(line) > cols {
					return fmt.Errorf("a typed line is longer than the terminal is wide: %q", text(line))
				}
				p.items = append(p.items, item{row, line, t, end, s.pace})
				row++
				t += typingDelay + s.pace*time.Duration(len(line)-2)
				continue
			}
			for _, part := range wrap(line) {
				p.items = append(p.items, item{row, part, t, end, 0})
				row++
			}
			t += linePace
		}
		row += s.gap
		t += s.pause
	}
	return nil
}

func text(line []cell) string {
	var b strings.Builder
	for _, c := range line {
		b.WriteString(c.text)
	}
	return b.String()
}

// wrap breaks a line at cols, as the terminal did.
func wrap(line []cell) [][]cell {
	if len(line) == 0 {
		return [][]cell{nil}
	}
	return slices.Collect(slices.Chunk(line, cols))
}

// span is when something is seen, in hundredths of a percent of a round.
type span struct{ from, to int }

func (s span) class() string { return fmt.Sprintf("s%d_%d", s.from, s.to) }

// css is the animation of the class of s: seen from one stop to the other,
// and not before or after. Two stops a hair apart make the change a step,
// not a fade.
func (s span) css(total time.Duration) string {
	percent := func(n int) string { return fmt.Sprintf("%d.%02d%%", n/100, n%100) }
	var stops strings.Builder
	from := s.from
	if from > 0 {
		stops.WriteString("0%," + percent(from) + "{opacity:0}")
		from++
	}
	stops.WriteString(percent(from) + "," + percent(s.to) + "{opacity:1}")
	if s.to < 10000 {
		stops.WriteString(percent(s.to+1) + ",100%{opacity:0}")
	}
	return fmt.Sprintf("@keyframes %[1]s{%[2]s}\n.%[1]s{opacity:0;animation:%[1]s %[3]ds linear infinite}",
		s.class(), stops.String(), int(total.Seconds()))
}

// render returns the picture as an SVG: animated, or when freeze is not
// negative as it stands at that time.
func (p *picture) render(freeze time.Duration) string {
	rows := 0
	for _, it := range p.items {
		rows = max(rows, it.row+1)
	}
	w := int(math.Round(cols*charWidth + 2*padding))
	h := bar + rows*lineHeight + 2*padding

	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	add(`<rect x="0.5" y="0.5" width="%d" height="%d" rx="8" fill="%s" stroke="%s"/>`, w-1, h-1, background, border)
	for i, color := range []string{"#ff5f57", "#febc2e", "#28c840"} {
		add(`<circle cx="%d" cy="%d" r="5.5" fill="%s" opacity="0.85"/>`, padding+i*18, bar/2, color)
	}

	spans := map[string]span{}
	// show draws cells from the column col on, seen from start to end.
	show := func(row, col int, cells []cell, start, end time.Duration) {
		y := bar + padding + fontSize - 2 + row*lineHeight
		if freeze >= 0 {
			if start <= freeze && freeze < end {
				add(`<text y="%d.0">%s</text>`, y, tspans(col, cells))
			}
			return
		}
		s := span{p.share(start), p.share(end)}
		spans[s.class()] = s
		add(`<text y="%d.0" class="%s">%s</text>`, y, s.class(), tspans(col, cells))
	}
	for _, it := range p.items {
		if it.pace == 0 {
			show(it.row, 0, it.cells, it.start, it.end)
			continue
		}
		// The first two cells, "$ " or "# ", come at once, and the rest a
		// character at a time.
		show(it.row, 0, it.cells[:2], it.start, it.end)
		for i, c := range it.cells[2:] {
			if !c.blank() {
				show(it.row, i+2, []cell{c}, it.start+typingDelay+it.pace*time.Duration(i), it.end)
			}
		}
	}

	style := []string{fmt.Sprintf("text{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,'Liberation Mono','Hiragino Sans','Noto Sans JP',monospace;font-size:%dpx;fill:%s;white-space:pre}", fontSize, foreground)}
	for _, name := range slices.Sorted(maps.Keys(spans)) {
		style = append(style, spans[name].css(p.total))
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %[1]d %[2]d" width="%[1]d" height="%[2]d" role="img">
<title>%[3]s</title>
<style>%[4]s</style>
%[5]s
</svg>
`, w, h, escaper.Replace(strings.Join(p.captions, " ")), strings.Join(style, "\n"), strings.Join(out, "\n"))
}

// share is how far into a round t is, in hundredths of a percent.
func (p *picture) share(t time.Duration) int {
	return int(math.Round(float64(t) / float64(p.total) * 10000))
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")

// tspans draws cells from the column col on. Each run of one style is placed
// by its column, so that a glyph the font draws wider does not move what
// follows it.
func tspans(col int, cells []cell) string {
	var b strings.Builder
	for i := 0; i < len(cells); {
		first := cells[i]
		if first.blank() {
			i++
			continue
		}
		s, shift, next := first.text, 0.0, i+1
		if wide(first.text) {
			// A wide character stands alone, in the middle of its two columns.
			shift = (2*charWidth - fontSize) / 2
		} else {
			for next < len(cells) {
				c := cells[next]
				if c.blank() || wide(c.text) || c.color != first.color || c.bold != first.bold {
					break
				}
				s += c.text
				next++
			}
		}
		// The conversion keeps the product from being fused with the sum,
		// which on some machines would round a position another way.
		fmt.Fprintf(&b, `<tspan x="%.1f"`, padding+float64(float64(col+i)*charWidth)+shift)
		if first.color != "" {
			fmt.Fprintf(&b, ` fill="%s"`, first.color)
		}
		if first.bold {
			b.WriteString(` font-weight="700"`)
		}
		b.WriteString(">" + escaper.Replace(s) + "</tspan>")
		i = next
	}
	return b.String()
}

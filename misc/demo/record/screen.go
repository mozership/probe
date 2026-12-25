package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// The colors of the picture.
const (
	foreground = "#d8e6f3"
	dim        = "#7f95a8"
	background = "#17222c"
	border     = "#2f4355"
	red        = "#ff7b72"
	green      = "#56d364"
	yellow     = "#e3b341"
	blue       = "#79c0ff"
	note       = "#a9c4dc" // the comment that says what a scene is about
)

// cell is a character of the terminal. color is empty for the color of the
// terminal's text, and text for the second column of a wide character.
type cell struct {
	text  string
	color string
	bold  bool
}

func (c cell) blank() bool { return c.text == "" || c.text == " " }

var escape = regexp.MustCompile(`^\x1b\[([0-9;?]*)([A-Za-z])`)

// screen plays text as a terminal would, and returns its lines. While jobs
// run, Probe draws a line for each and draws over them: it goes back to the
// first with a carriage return and ESC[A, and erases with ESC[K the rest of a
// line and with ESC[J all that comes after the cursor, so that they leave
// nothing behind.
func screen(text string) [][]cell {
	lines := [][]cell{nil}
	row, col := 0, 0
	var pen cell
	for text != "" {
		if m := escape.FindStringSubmatch(text); m != nil {
			text = text[len(m[0]):]
			switch m[2] {
			case "A":
				n, err := strconv.Atoi(m[1])
				if err != nil {
					n = 1
				}
				row = max(row-n, 0)
			case "J":
				lines = lines[:row+1]
				lines[row] = lines[row][:min(col, len(lines[row]))]
			case "K":
				lines[row] = lines[row][:min(col, len(lines[row]))]
			case "m":
				pen = pen.style(m[1])
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		switch {
		case r == '\r':
			col = 0
		case r == '\n':
			row++
			if row == len(lines) {
				lines = append(lines, nil)
			}
			col = 0
		case r >= ' ':
			for len(lines[row]) <= col {
				lines[row] = append(lines[row], cell{text: " "})
			}
			lines[row][col] = cell{string(r), pen.color, pen.bold}
			col++
		}
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func blank(line []cell) bool {
	for _, c := range line {
		if !c.blank() {
			return false
		}
	}
	return true
}

// style returns c in the style that args, those of an ESC[m, set.
func (c cell) style(args string) cell {
	var codes []int
	for _, s := range strings.Split(args, ";") {
		if n, err := strconv.Atoi(s); err == nil {
			codes = append(codes, n)
		}
	}
	if len(codes) == 0 {
		codes = []int{0}
	}
	for i := 0; i < len(codes); i++ {
		switch code := codes[i]; code {
		case 0:
			c.color, c.bold = "", false
		case 1:
			c.bold = true
		case 22:
			c.bold = false
		case 39:
			c.color = ""
		case 38:
			if i+4 < len(codes) && codes[i+1] == 2 {
				c.color = tone(codes[i+2], codes[i+3], codes[i+4])
				i += 4
			}
		case 31, 91:
			c.color = red
		case 32, 92:
			c.color = green
		case 33, 93:
			c.color = yellow
		case 34, 94, 36, 96:
			c.color = blue
		case 37, 90:
			c.color = dim
		}
	}
	return c
}

// tone returns the color of the picture nearest to one Probe prints, which
// is picked for a terminal.
func tone(r, g, b int) string {
	switch {
	case g > r && g > b:
		return green
	case r > g && r > b:
		if g > 120 {
			return yellow
		}
		return red
	case b > r:
		return blue
	}
	return dim
}

// plain returns the cells of text. A character a terminal draws two columns
// wide, as it does kana and kanji, is followed by an empty cell that holds
// its second column.
func plain(text, color string, bold bool) []cell {
	var cells []cell
	for _, r := range text {
		cells = append(cells, cell{string(r), color, bold})
		if wide(string(r)) {
			cells = append(cells, cell{"", color, bold})
		}
	}
	return cells
}

func wide(s string) bool {
	p, _ := width.LookupString(s)
	return p.Kind() == width.EastAsianWide || p.Kind() == width.EastAsianFullwidth
}

package display

import (
	"regexp"
	"strconv"
)

// askBackground asks a terminal for the color of its background, and then for
// what kind of terminal it is. Nearly every terminal answers the second, so
// that one that does not know the first is not waited for.
const askBackground = "\033]11;?\033\\\033[c"

var (
	// backgroundAnswer is the color, each part of it in one to four
	// hexadecimal digits.
	backgroundAnswer = regexp.MustCompile("\033\\]11;rgba?:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})")
	// kindAnswer is what comes last.
	kindAnswer = regexp.MustCompile("\033\\[\\?[0-9;]*c")
)

// lightBackground reports whether the answer of a terminal tells of a light
// background. One that tells of none is taken to be dark.
func lightBackground(answer []byte) bool {
	m := backgroundAnswer.FindSubmatch(answer)
	if m == nil {
		return false
	}
	var rgb [3]float64
	for i, part := range m[1:] {
		// The digits were matched, and four of them fit.
		n, _ := strconv.ParseUint(string(part), 16, 16)
		rgb[i] = float64(n) / float64(uint(1)<<(4*len(part))-1)
	}
	return 0.299*rgb[0]+0.587*rgb[1]+0.114*rgb[2] > 0.5
}

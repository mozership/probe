package jsonutil

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// maxExponent bounds the exponent of a number LargeWhole reads, so that one
// written as 1e1000000000 is not made into a billion digits.
const maxExponent = 100

// LargeWhole returns the number s, as JSON writes it, when it is whole and
// past 2^53, which a float64 does not hold exactly, however it is written,
// such as 9007199254740993.0 or 9.007199254740993e15. It reports false for
// any other, and for one whose exponent is past 100.
func LargeWhole(s string) (*big.Int, bool) {
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > maxExponent || e < -maxExponent {
			return nil, false
		}
	}
	var r big.Rat
	if _, ok := r.SetString(s); !ok || !r.IsInt() {
		return nil, false
	}
	n := r.Num()
	if n.CmpAbs(big.NewInt(1<<53)) <= 0 {
		return nil, false
	}
	return n, true
}

// ShortestFloat reports whether s, a number as JSON writes it, is f written
// in the shortest way that reads back as f, or another way to write that,
// as 0.10 or 1e-1 for 0.1: whether f, which JSON writes so, is the decimal
// s is. 0.1000000000000000055511151231257827021181583404541015625, which a
// float64 reads as 0.1 too, is not, and neither is a number whose exponent
// is past 100, which is taken as not.
func ShortestFloat(s string, f float64) bool {
	a, ok := Rat(s)
	if !ok {
		return false
	}
	b, ok := Rat(strconv.FormatFloat(f, 'g', -1, 64))
	return ok && a.Cmp(b) == 0
}

// Rat returns the number s, as JSON or a person writes it, exactly, such as
// 0.1, 1e-1 and 0.10 as the same. It reports false for text that is not a
// number, and for one whose exponent is past 100, which is not made into a
// rational that large.
func Rat(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if !decimal.MatchString(s) {
		return nil, false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > maxExponent || e < -maxExponent {
			return nil, false
		}
	}
	var r big.Rat
	if _, ok := r.SetString(s); !ok {
		return nil, false
	}
	return &r, true
}

// decimal matches a number written in decimal, as JSON or a person writes
// it, and nothing else: big.Rat reads 0b101, 0o17, 0x10 and 1/3 as numbers
// too.
var decimal = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)

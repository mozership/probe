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

// ExactFloat reports whether f is the number s, as JSON writes it, exactly:
// whether a float64 holds s without rounding. One whose exponent is past
// 100 is not read exactly, so as not to make a rational of it that large:
// it is taken as rounded, and kept as it is written.
func ExactFloat(s string, f float64) bool {
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > maxExponent || e < -maxExponent {
			return false
		}
	}
	var r, g big.Rat
	if _, ok := r.SetString(s); !ok || g.SetFloat64(f) == nil {
		return true
	}
	return r.Cmp(&g) == 0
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

package difference

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// exactNumber is a number a float64 does not hold as it is written, such as
// a whole one past 2^53, 0.12345678901234567891 or 1e400, in a form of its
// own whatever way it was written: two such numbers that differ are told
// apart, and the same number written otherwise, as 1.50e1 and 15.0, is the
// same. It is read from text alone, so that 1e1000000000 costs no more than
// 1e1 does.
type exactNumber string

// number returns s, a number as JSON writes it, as a float64 when it is the
// float64 it reads as, written in the shortest way or another, and as an
// exactNumber when it is not, or is past what a float64 holds.
func number(s string) any {
	d, ok := readDecimal(s)
	if !ok {
		// An exponent past what an int holds.
		return exactNumber(s)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err == nil {
		if short, ok := readDecimal(strconv.FormatFloat(f, 'e', -1, 64)); ok && short == d {
			return f
		}
	}
	return exactNumber(d.String())
}

// is reports whether n is f, exactly: whether n is one of the ways to write
// f other than its shortest, as 0.1000000000000000055511151231257827021181583404541015625
// is 0.1 read as a float64.
func (n exactNumber) is(f float64) bool {
	d, ok := readDecimal(string(n))
	if !ok {
		return false
	}
	// The exact decimal of a float64 is within 10^-1075 and 10^309.
	if top := d.exp + len(d.digits); top < -1100 || top > 400 {
		return false
	}
	var r, g big.Rat
	if _, ok := r.SetString(d.sign() + d.digits + "e" + strconv.Itoa(d.exp)); !ok || g.SetFloat64(f) == nil {
		return false
	}
	return r.Cmp(&g) == 0
}

// decimal is a number as digits times 10^exp, with no zero at either end
// of the digits; 0 is "0" times 10^0, whatever its sign.
type decimal struct {
	neg    bool
	digits string
	exp    int
}

var decimalText = regexp.MustCompile(`^(-?)(\d*)(?:\.(\d*))?(?:[eE]([+-]?\d+))?$`)

// readDecimal reads s, a number written in decimal. It reports false for
// one that is not, and for one whose exponent an int does not hold.
func readDecimal(s string) (decimal, bool) {
	m := decimalText.FindStringSubmatch(s)
	if m == nil || m[2]+m[3] == "" {
		return decimal{}, false
	}
	exp := 0
	if m[4] != "" {
		e, err := strconv.Atoi(m[4])
		if err != nil {
			return decimal{}, false
		}
		exp = e
	}
	digits := strings.TrimLeft(m[2]+m[3], "0")
	if digits == "" {
		return decimal{digits: "0"}, true
	}
	trimmed := strings.TrimRight(digits, "0")
	shift := len(digits) - len(trimmed)
	// exp - len(frac) + shift, with no int overflow.
	e := int64(exp) - int64(len(m[3])) + int64(shift)
	if e != int64(int(e)) || e > 1<<40 || e < -(1<<40) {
		return decimal{}, false
	}
	return decimal{neg: m[1] == "-", digits: trimmed, exp: int(e)}, true
}

func (d decimal) sign() string {
	if d.neg {
		return "-"
	}
	return ""
}

// maxPlain is how long a number written without an exponent may be.
const maxPlain = 80

// String writes d without an exponent, as 0.000123 or 1500, when that is
// short, and with one, as 1.23e-400, when it is not.
func (d decimal) String() string {
	n := len(d.digits)
	switch {
	case d.exp >= 0 && n+d.exp <= maxPlain:
		return d.sign() + d.digits + strings.Repeat("0", d.exp)
	case d.exp < 0 && max(n, -d.exp)+2 <= maxPlain:
		if n > -d.exp {
			return d.sign() + d.digits[:n+d.exp] + "." + d.digits[n+d.exp:]
		}
		return d.sign() + "0." + strings.Repeat("0", -d.exp-n) + d.digits
	}
	out := d.sign() + d.digits[:1]
	if n > 1 {
		out += "." + d.digits[1:]
	}
	return out + "e" + strconv.Itoa(d.exp+n-1)
}

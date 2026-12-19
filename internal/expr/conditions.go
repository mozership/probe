package expr

import (
	"math"
	"strconv"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
)

// Conditions returns the conditions input joins with && at its top, in
// their order, each written as the parser reads it, so that two written
// apart only in spacing or in parentheses are the same. An || is one
// condition, whatever it holds. ok is false when input does not parse.
func Conditions(input string) (conds []string, ok bool) {
	tree, err := parser.Parse(input)
	if err != nil {
		return nil, false
	}
	ast.Walk(&tree.Node, wholeFloats{})
	for _, n := range conjuncts(tree.Node) {
		conds = append(conds, n.String())
	}
	return conds, true
}

// wholeFloats has a float written as a whole number, as 1.0, printed with
// its fraction: the parser prints it as 1, the integer, which a condition
// may tell apart from it, as type(1.0) does.
type wholeFloats struct{}

func (wholeFloats) Visit(node *ast.Node) {
	f, ok := (*node).(*ast.FloatNode)
	if !ok || f.Value != math.Trunc(f.Value) || math.IsInf(f.Value, 0) {
		return
	}
	// The node is only printed, never evaluated, so a name that reads as
	// the number does.
	ast.Patch(node, &ast.IdentifierNode{Value: strconv.FormatFloat(f.Value, 'f', 1, 64)})
}

// A Bound is a condition that compares what an expression evaluates to
// with a number written in it, as res.code == 200 does, read with the
// number on the right: 0.99 <= rate is rate >= 0.99.
type Bound struct {
	// Subject is what is compared, written as the parser reads it.
	Subject string
	// Op is the comparison: ==, !=, <, <=, > or >=.
	Op string
	// Value is the number it is compared with.
	Value float64
}

// flipped are the comparisons that hold with their sides swapped.
var flipped = map[string]string{
	"==": "==",
	"!=": "!=",
	"<":  ">",
	"<=": ">=",
	">":  "<",
	">=": "<=",
}

// BoundOf returns cond, one condition, as a Bound when it compares an
// expression with a number written in it; ok is false otherwise, and when
// cond does not parse.
func BoundOf(cond string) (b Bound, ok bool) {
	tree, err := parser.Parse(cond)
	if err != nil {
		return Bound{}, false
	}
	n, isBinary := tree.Node.(*ast.BinaryNode)
	if !isBinary {
		return Bound{}, false
	}
	op, known := flipped[n.Operator]
	if !known {
		return Bound{}, false
	}
	if v, isNumber := number(n.Right); isNumber && !isLiteral(n.Left) {
		return Bound{Subject: subject(&n.Left), Op: n.Operator, Value: v}, true
	}
	if v, isNumber := number(n.Left); isNumber && !isLiteral(n.Right) {
		return Bound{Subject: subject(&n.Right), Op: op, Value: v}, true
	}
	return Bound{}, false
}

// subject returns what a bound compares, written as Conditions writes it,
// a float that is a whole number with its fraction.
func subject(n *ast.Node) string {
	ast.Walk(n, wholeFloats{})
	return (*n).String()
}

// maxExact is 2^53, past which a float64 does not hold every whole number:
// 2^53 + 1 is read as 2^53.
const maxExact = 1 << 53

// number returns the number n is written as, a negative one included. A
// number as large as 2^53 or more is not returned: a float64 cannot tell
// it from the next whole number, and an integer compared with a float is
// compared as a float64, so bounds of such numbers that differ, or that
// are written as an integer in one version and a float in the other, would
// be taken as the same.
func number(n ast.Node) (float64, bool) {
	switch v := n.(type) {
	case *ast.IntegerNode:
		if v.Value >= maxExact || v.Value <= -maxExact {
			return 0, false
		}
		return float64(v.Value), true
	case *ast.FloatNode:
		if math.Abs(v.Value) >= maxExact {
			return 0, false
		}
		return v.Value, true
	case *ast.UnaryNode:
		if v.Operator == "-" {
			if x, ok := number(v.Node); ok {
				return -x, true
			}
		}
	}
	return 0, false
}

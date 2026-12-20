package expr

import (
	"slices"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
)

// Parse reports whether input is an expression that parses, without
// evaluating it, so that a workflow can be checked before it runs. Its
// error tells how input is likely meant to be written where it is written
// as another language would write it, as a *HintError.
func Parse(input string) error {
	_, err := parser.Parse(input)
	return withHints(input, err)
}

// Reads returns the constant keys that input, an expression, reads from the
// object name, as chains: outputs.auth.token is read as [auth token], and
// as [auth] too. A key read in a way that cannot be known before it runs,
// such as name[k], is not returned. An expression that does not parse reads
// nothing here.
func Reads(input, name string) [][]string {
	tree, err := parser.Parse(input)
	if err != nil {
		return nil
	}
	c := &chainCollector{name: name}
	ast.Walk(&tree.Node, c)
	return c.chains
}

type chainCollector struct {
	name   string
	chains [][]string
}

func (c *chainCollector) Visit(node *ast.Node) {
	if chain, ok := memberChain(*node, c.name); ok && len(chain) > 0 {
		c.chains = append(c.chains, chain)
	}
}

// ReadsByVariableKey returns where input, an expression, reads the object
// name by a key that cannot be known before it runs, as the chains of the
// constant keys read before that key: outputs[vars.id].token is read as [],
// and outputs.auth[k] as [auth]. An expression that does not parse reads
// nothing here.
func ReadsByVariableKey(input, name string) [][]string {
	tree, err := parser.Parse(input)
	if err != nil {
		return nil
	}
	c := &variableKeyCollector{name: name}
	ast.Walk(&tree.Node, c)
	return c.chains
}

type variableKeyCollector struct {
	name   string
	chains [][]string
}

func (c *variableKeyCollector) Visit(node *ast.Node) {
	m, ok := (*node).(*ast.MemberNode)
	if !ok {
		return
	}
	if _, constant := m.Property.(*ast.StringNode); constant {
		return
	}
	if chain, ok := memberChain(m.Node, c.name); ok {
		c.chains = append(c.chains, append([]string{}, chain...))
	}
}

// memberChain returns the constant keys read from the identifier name by n,
// a chain of member accesses such as name.a.b, or false when n is not one.
func memberChain(n ast.Node, name string) ([]string, bool) {
	switch v := n.(type) {
	case *ast.IdentifierNode:
		return nil, v.Value == name
	case *ast.MemberNode:
		key, ok := v.Property.(*ast.StringNode)
		if !ok {
			return nil, false
		}
		chain, ok := memberChain(v.Node, name)
		if !ok {
			return nil, false
		}
		return append(chain, key.Value), true
	case *ast.ChainNode:
		return memberChain(v.Node, name)
	}
	return nil, false
}

// ReadsNothing reports whether input, an expression that parses, reads no
// variable, so that it evaluates the same whatever it is evaluated against,
// as true or 1 == 1 does. A function it calls, such as now(), is not a
// variable.
func ReadsNothing(input string) bool {
	tree, err := parser.Parse(input)
	if err != nil {
		return false
	}
	f := &identFinder{callees: map[ast.Node]bool{}}
	ast.Walk(&tree.Node, f)
	// Walk visits the callee of a call before the call, so which
	// identifiers are callees is known only once it is done.
	for _, id := range f.idents {
		if !f.callees[id] {
			return false
		}
	}
	return !f.pointer
}

type identFinder struct {
	callees map[ast.Node]bool
	idents  []ast.Node
	pointer bool
	// declared are the names let declares.
	declared map[string]bool
}

func (f *identFinder) Visit(node *ast.Node) {
	switch n := (*node).(type) {
	case *ast.CallNode:
		f.callees[n.Callee] = true
	case *ast.IdentifierNode:
		f.idents = append(f.idents, n)
	case *ast.PointerNode:
		// # in a predicate reads the element the predicate is given.
		f.pointer = true
	case *ast.VariableDeclaratorNode:
		if f.declared == nil {
			f.declared = map[string]bool{}
		}
		f.declared[n.Name] = true
	}
}

// Names returns the names that input, an expression, reads from what it is
// evaluated against, in the order they first come: vars and outputs in
// vars.id == outputs.login.id. A function it calls, a name let declares and
// $env, which is what it is evaluated against as a whole, are not among
// them. An expression that does not parse reads nothing here.
func Names(input string) []string {
	tree, err := parser.Parse(input)
	if err != nil {
		return nil
	}
	f := &identFinder{callees: map[ast.Node]bool{}}
	ast.Walk(&tree.Node, f)
	// Walk visits the callee of a call before the call, so which
	// identifiers are callees is known only once it is done.
	var names []string
	for _, n := range f.idents {
		id := n.(*ast.IdentifierNode)
		if f.callees[n] || f.declared[id.Value] || id.Value == "$env" || slices.Contains(names, id.Value) {
			continue
		}
		names = append(names, id.Value)
	}
	return names
}

// ReadChains returns, for each place input, an expression, reads the
// object name, the constant keys it reads there, as one chain: in
// res.body.email == "a" && len(res.body) == 2, res is read as [body email]
// and as [body]. A place that reads name whole, as len(res) does, or by a
// key that cannot be known before it runs, as res[k] does, is the chain of
// the keys before it, [] for name itself. An expression that does not parse
// reads nothing here.
//
// What the templates in the argument of template() read is read too; an
// argument that is not a string literal may read anything, and so reads
// name whole.
func ReadChains(input, name string) [][]string {
	return readChains(input, name, 0)
}

func readChains(input, name string, depth int) [][]string {
	tree, err := parser.Parse(input)
	if err != nil {
		return nil
	}
	c := &placeCollector{name: name, inner: map[ast.Node]bool{}}
	ast.Walk(&tree.Node, c)
	var out [][]string
	for _, n := range c.nodes {
		if c.inner[n] {
			continue
		}
		chain, _ := readChain(n, name)
		out = append(out, append([]string{}, chain...))
	}
	for _, arg := range c.templates {
		lit, ok := arg.(*ast.StringNode)
		if !ok || depth >= maxTemplateDepth {
			out = append(out, []string{})
			continue
		}
		for _, span := range findTemplates(lit.Value) {
			out = append(out, readChains(span.expr, name, depth+1)...)
		}
	}
	return out
}

// placeCollector collects the nodes that read name, and those of them that
// a constant key of another reads further: those are not places of their
// own.
type placeCollector struct {
	name      string
	nodes     []ast.Node
	inner     map[ast.Node]bool
	templates []ast.Node
}

func (c *placeCollector) Visit(node *ast.Node) {
	n := *node
	if call, ok := n.(*ast.CallNode); ok {
		if id, ok := call.Callee.(*ast.IdentifierNode); ok && id.Value == "template" {
			// The argument is evaluated as templates against the same
			// environment; one that is not given is read as nothing.
			if len(call.Arguments) > 0 {
				c.templates = append(c.templates, call.Arguments[0])
			}
		}
	}
	if m, ok := n.(*ast.MemberNode); ok {
		if _, constant := m.Property.(*ast.StringNode); constant {
			if id, ok := m.Node.(*ast.IdentifierNode); ok && id.Value == envName {
				// $env.res reads res, and $env.other does not: neither
				// reads the whole environment.
				c.inner[id] = true
			}
		}
	}
	if _, ok := readChain(n, c.name); !ok {
		return
	}
	if _, chained := n.(*ast.ChainNode); chained {
		// The chain wraps the member it reads, which is visited too.
		return
	}
	c.nodes = append(c.nodes, n)
	if m, ok := n.(*ast.MemberNode); ok {
		if _, constant := m.Property.(*ast.StringNode); constant {
			inner := m.Node
			if ch, ok := inner.(*ast.ChainNode); ok {
				inner = ch.Node
			}
			c.inner[inner] = true
		}
	}
}

// envName is the variable an expression reads the whole environment by,
// as $env.res or $env["res"] reads res.
const envName = "$env"

// readChain is memberChain, with name read by way of $env too: $env.name
// is name, and $env itself, as len($env) or $env[k] reads it, may be name
// read whole.
func readChain(n ast.Node, name string) ([]string, bool) {
	switch v := n.(type) {
	case *ast.IdentifierNode:
		return nil, v.Value == name || v.Value == envName
	case *ast.MemberNode:
		key, ok := v.Property.(*ast.StringNode)
		if !ok {
			return nil, false
		}
		if id, ok := v.Node.(*ast.IdentifierNode); ok && id.Value == envName {
			return nil, key.Value == name
		}
		chain, ok := readChain(v.Node, name)
		if !ok {
			return nil, false
		}
		return append(chain, key.Value), true
	case *ast.ChainNode:
		return readChain(v.Node, name)
	}
	return nil, false
}

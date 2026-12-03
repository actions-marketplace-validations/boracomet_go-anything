package python

// `sys.argv` read by hand: a site that is not enumerated, unless a parser consumes it.
//
// `parser.parse_args(sys.argv[1:])` gives the arguments to the parser, which the detector
// already reads; `sys.argv[0]` is the program name. Everything else (`sys.argv[1]`,
// `len(sys.argv)`, a loop over `sys.argv`) reads arguments that cannot be enumerated. The port of
// `python/argv.rs`.

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

type pendingArgv struct {
	name string
	line int
}

// argvState is what the detector has seen of `sys.argv`.
type argvState struct {
	// sites are the lines of the reads by hand.
	sites []int
	// pending are the variables that receive `sys.argv`, with the line: a site, unless a parser
	// reads them.
	pending []pendingArgv
	// consumed are the names passed to a parser.
	consumed map[string]bool
}

// argvUse is what a read of `sys.argv` becomes.
type argvUse struct {
	kind argvUseKind
	name string
}

type argvUseKind int

const (
	// argvIgnored: the program name, or the arguments given to a parser.
	argvIgnored argvUseKind = iota
	// argvSite: a read by hand.
	argvSite
	// argvNamed: the arguments are stored under this name: a site if no parser reads that name.
	argvNamed
)

// argvReference: a reference to `sys.argv` (or to `argv` after `from sys import argv`).
func (c *ctx) argvReference(n *sitter.Node) {
	at := syntax.Line(n)
	u := c.argvUse(n)
	switch u.kind {
	case argvSite:
		c.argv.sites = append(c.argv.sites, at)
	case argvNamed:
		c.argv.pending = append(c.argv.pending, pendingArgv{u.name, at})
	}
}

func (c *ctx) argvUse(n *sitter.Node) argvUse {
	current := n
	for i := 0; i < maxChain; i++ {
		parent := current.Parent()
		if parent == nil {
			return argvUse{kind: argvSite}
		}
		is := func(field string) bool { return isField(parent, field, current) }
		switch parent.Kind() {
		case "subscript":
			if is("value") {
				if isProgramName(parent, c.src) {
					return argvUse{kind: argvIgnored}
				}
				current = parent
				continue
			}
			return argvUse{kind: argvSite}
		case "parenthesized_expression", "boolean_operator", "conditional_expression":
			current = parent
		case "argument_list", "keyword_argument":
			return c.argvArgument(parent, current)
		case "assignment":
			if is("right") {
				return c.argvNamed(parent.ChildByFieldName("left"))
			}
			return argvUse{kind: argvSite}
		case "default_parameter", "typed_default_parameter":
			if is("value") {
				return c.argvNamed(parent.ChildByFieldName("name"))
			}
			return argvUse{kind: argvSite}
		default:
			return argvUse{kind: argvSite}
		}
	}
	return argvUse{kind: argvSite}
}

// argvArgument: the arguments passed to a call: a parser consumes them, a function of the file
// stores them under the name of its parameter, any other call reads them its own way.
func (c *ctx) argvArgument(parent, current *sitter.Node) argvUse {
	list := parent
	var keywordName *sitter.Node
	if parent.Kind() == "keyword_argument" {
		list = parent.Parent()
		if list == nil {
			return argvUse{kind: argvSite}
		}
		keywordName = parent.ChildByFieldName("name")
	}
	call := list.Parent()
	if call == nil || call.Kind() != "call" {
		return argvUse{kind: argvSite}
	}
	if c.parserCall(call) {
		return argvUse{kind: argvIgnored}
	}
	function := call.ChildByFieldName("function")
	if function == nil {
		return argvUse{kind: argvSite}
	}
	definition, ok := c.functions[c.text(function)]
	if !ok {
		return argvUse{kind: argvSite}
	}
	names := parameterNames(definition, c.src)
	name := ""
	switch {
	case keywordName != nil:
		name = c.text(keywordName)
	default:
		for i, p := range readArgs(call, c.src).positional {
			if p.Id() == current.Id() {
				if i < len(names) {
					name = names[i]
				}
				break
			}
		}
	}
	if name == "" {
		return argvUse{kind: argvSite}
	}
	return argvUse{kind: argvNamed, name: name}
}

// parserCall: the call gives its arguments to a parser: `x.parse_args(...)`, `cli.main(args=...)`
// or the call of a click command or a typer app.
func (c *ctx) parserCall(call *sitter.Node) bool {
	if _, method, ok := methodCall(call, c.src); ok && isParseMethod(method) {
		return true
	}
	f := call.ChildByFieldName("function")
	if f == nil {
		return false
	}
	if v := c.valueOf(f); v.kind == valueKnown && (v.v.kind == varClick || v.v.kind == varTyper) {
		return true
	}
	if r, m, ok := methodCall(call, c.src); ok && m == "main" {
		if v := c.valueOf(r); v.kind == valueKnown && v.v.kind == varClick {
			return true
		}
	}
	return false
}

// argvParseCall: a parser call: the names it receives are no longer reads by hand.
func (c *ctx) argvParseCall(call *sitter.Node) {
	if !c.parserCall(call) {
		return
	}
	a := readArgs(call, c.src)
	given := append([]*sitter.Node(nil), a.positional...)
	for _, k := range a.keywords {
		given = append(given, k.value)
	}
	for _, node := range given {
		for node.Kind() == "subscript" || node.Kind() == "parenthesized_expression" {
			inner := node.ChildByFieldName("value")
			if inner == nil {
				inner = node.NamedChild(0)
			}
			if inner != nil && inner.Id() == node.Id() {
				inner = nil
			}
			if inner == nil {
				break
			}
			node = inner
		}
		if node.Kind() == "identifier" {
			if c.argv.consumed == nil {
				c.argv.consumed = map[string]bool{}
			}
			c.argv.consumed[c.text(node)] = true
		}
	}
}

// argvFinish reports the first line where `sys.argv` is read by hand, once the consumed names
// are removed.
func (c *ctx) argvFinish() {
	state := c.argv
	c.argv = argvState{}
	first, ok := 0, false
	note := func(at int) {
		if !ok || at < first {
			first, ok = at, true
		}
	}
	for _, at := range state.sites {
		note(at)
	}
	for _, p := range state.pending {
		if !state.consumed[p.name] {
			note(p.line)
		}
	}
	if ok {
		c.unresolved(obligations.Flag, first, "sys.argv is read directly")
		c.unresolved(obligations.Command, first, "sys.argv is read directly")
	}
}

func (c *ctx) argvNamed(target *sitter.Node) argvUse {
	if target != nil && target.Kind() == "identifier" {
		return argvUse{kind: argvNamed, name: c.text(target)}
	}
	return argvUse{kind: argvSite}
}

// isProgramName: `sys.argv[0]`, the program name, not an argument.
func isProgramName(subscript *sitter.Node, src []byte) bool {
	i := subscript.ChildByFieldName("subscript")
	return i != nil && i.Kind() == "integer" && syntax.Text(i, src) == "0"
}

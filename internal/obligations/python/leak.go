package python

// Tracked objects that leave the file: the rule is inverted. An argparse parser, a click command
// or group, a Typer app are read only through recognised forms (method, alias, `parents=`,
// `add_command`, `add_typer`, call, a function of the file that does not pass it on). Any other
// reference is a leak: passed to an unknown function, stored in an attribute or a collection, used
// as a default value... What code elsewhere adds to it cannot be seen: a site says so, in the
// families concerned. The port of rust-anything's `python/leak.rs`.

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// harmless are the built-in functions that look at an object without keeping it.
var harmless = setOf("print", "isinstance", "issubclass", "repr", "str", "id", "type", "hasattr", "getattr", "len", "bool", "callable")

const (
	// climb is how many levels of parentheses or conditional expressions are crossed.
	climb = 8
	// bodyNodes is how many nodes are read in the body of a function that receives a tracked
	// object.
	bodyNodes = 5000
	// hops is how many functions of the file are followed when they pass the object on to each
	// other.
	hops = 4
)

type leakKey struct {
	name string
	line int
}

type escapeKey struct {
	function  uintptr
	parameter string
}

type leakState struct {
	// reported are the leaks already reported: (object, line).
	reported map[leakKey]bool
	// escapes: for (function, parameter), does the parameter leave the file?
	escapes map[escapeKey]bool
}

type useKind int

const (
	useConsumed useKind = iota
	// useLeak: the object leaves the file; how says how.
	useLeak
	// useLocal: the object is passed to a function of the file, under this parameter name.
	useLocal
)

// use is what becomes of a reference to a tracked object.
type use struct {
	kind      useKind
	how       string
	function  *sitter.Node
	parameter string
}

var consumed = use{kind: useConsumed}

func leaks(how string) use { return use{kind: useLeak, how: how} }

// trackedReference: a reference to a variable that holds a tracked object.
func (c *ctx) trackedReference(n *sitter.Node) {
	if n.Kind() != "identifier" && n.Kind() != "attribute" {
		return
	}
	v, ok := c.variableAt(n)
	if !ok || v.kind == varWeb {
		return
	}
	// Climbing the tree costs the depth of the node: only for a tracked name.
	if n.Kind() == "identifier" && (!isReference(n) || c.isParameter(n)) {
		return
	}
	c.leakCheck(n, v, key(n, c.src))
}

// factoryCall: `register(build_parser())`: the object returned by a factory of the file.
func (c *ctx) factoryCall(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil || function.Kind() != "identifier" {
		return
	}
	if _, ok := c.returns[c.text(function)]; !ok {
		return
	}
	if val := c.factoryValue(function); val.kind == valueKnown && val.v.kind != varWeb {
		c.leakCheck(call, val.v, c.text(function)+"()")
	}
}

func (c *ctx) leakCheck(n *sitter.Node, v variable, name string) {
	var how string
	u := c.useOf(n)
	switch u.kind {
	case useConsumed:
		return
	case useLeak:
		how = u.how
	case useLocal:
		if !c.parameterEscapes(u.function, u.parameter, 0) {
			return
		}
		callee := ""
		if nn := u.function.ChildByFieldName("name"); nn != nil {
			callee = c.text(nn)
		}
		how = fmt.Sprintf("passed to %s, which hands it on to code outside this file", callee)
	}
	at := syntax.Line(n)
	if c.leaks.reported == nil {
		c.leaks.reported = map[leakKey]bool{}
	}
	k := leakKey{name, at}
	if c.leaks.reported[k] {
		return
	}
	c.leaks.reported[k] = true
	var what string
	var families [2]obligations.Family
	switch v.kind {
	case varParser, varSubparsers:
		what = "argparse parser " + name
		families = [2]obligations.Family{obligations.Flag, obligations.Command}
	case varClick:
		what = "click command " + name
		families = [2]obligations.Family{obligations.Command, obligations.Flag}
	default:
		what = "typer app " + name
		families = [2]obligations.Family{obligations.Command, obligations.Flag}
	}
	reason := fmt.Sprintf("%s is %s; what is added to it there is not enumerated", what, how)
	for _, f := range families {
		c.unresolved(f, at, reason)
	}
}

// useOf is what the code around n does with the object.
func (c *ctx) useOf(n *sitter.Node) use {
	cur := n
	for i := 0; i < climb; i++ {
		parent := cur.Parent()
		if parent == nil {
			return consumed
		}
		is := func(field string) bool { return isField(parent, field, cur) }
		switch kind := parent.Kind(); kind {
		case "parenthesized_expression", "conditional_expression", "await":
			cur = parent
		// A method, an attribute, a call of the object itself: forms read elsewhere.
		case "attribute", "call", "expression_statement", "comparison_operator", "not_operator",
			"boolean_operator", "global_statement", "nonlocal_statement", "delete_statement",
			"if_statement", "elif_clause", "while_statement", "assert_statement", "return_statement",
			"yield", "interpolation", "subscript":
			return consumed
		case "assignment", "augmented_assignment":
			if !is("right") {
				return consumed
			}
			if kind == "assignment" {
				return c.stored(parent)
			}
			return leaks("used in an expression of kind " + strings.ReplaceAll(kind, "_", " "))
		case "argument_list":
			return c.argumentUse(parent, cur, "")
		case "keyword_argument":
			if is("value") {
				keyword := ""
				if nn := parent.ChildByFieldName("name"); nn != nil {
					keyword = c.text(nn)
				}
				if list := parent.Parent(); list != nil {
					return c.argumentUse(list, parent, keyword)
				}
				return consumed
			}
			return leaks("used in an expression of kind " + strings.ReplaceAll(kind, "_", " "))
		case "list", "tuple":
			if c.isParentsList(parent) {
				return consumed
			}
			return leaks("stored in a collection")
		case "set", "dictionary", "pair", "expression_list":
			return leaks("stored in a collection")
		default:
			return leaks("used in an expression of kind " + strings.ReplaceAll(kind, "_", " "))
		}
	}
	return leaks("used in an expression that is not followed")
}

// stored: `x = object` keeps the object in the file (`x` or `self.x` are tracked); any other
// attribute or an unpacking stores it where others read it.
func (c *ctx) stored(assignment *sitter.Node) use {
	left := assignment.ChildByFieldName("left")
	if left == nil {
		return consumed
	}
	followed := left.Kind() == "identifier" ||
		(left.Kind() == "attribute" && strings.HasPrefix(key(left, c.src), "self."))
	if followed {
		return consumed
	}
	return leaks("stored in " + clip(c.text(left)))
}

// isParentsList: `parents=[object]`: read by the argparse detector.
func (c *ctx) isParentsList(list *sitter.Node) bool {
	k := list.Parent()
	if k == nil || k.Kind() != "keyword_argument" {
		return false
	}
	n := k.ChildByFieldName("name")
	return n != nil && c.text(n) == "parents"
}

// argumentUse: the object is an argument (`argument` is its node in the list) of the call that
// owns list.
func (c *ctx) argumentUse(list, argument *sitter.Node, keyword string) use {
	call := list.Parent()
	if call == nil || call.Kind() != "call" {
		return leaks("used in a class or decorator argument")
	}
	if _, method, ok := methodCall(call, c.src); ok && (method == "add_command" || method == "add_typer") {
		return consumed
	}
	function := call.ChildByFieldName("function")
	if function == nil {
		return consumed
	}
	callee := c.text(function)
	if function.Kind() == "identifier" && harmless[callee] {
		return consumed
	}
	if function.Kind() == "identifier" {
		if definition, ok := c.functions[callee]; ok {
			names := parameterNames(definition, c.src)
			parameter, found := keyword, keyword != ""
			if !found {
				for i, p := range readArgs(call, c.src).positional {
					if p.Id() == argument.Id() {
						if i < len(names) {
							parameter, found = names[i], true
						}
						break
					}
				}
			}
			if found {
				return use{kind: useLocal, function: definition, parameter: parameter}
			}
			return leaks("passed to " + clip(callee))
		}
	}
	return leaks("passed to " + clip(callee))
}

// parameterEscapes: does the parameter of function leave the file (passed to an unknown function,
// stored...)? The functions of the file that pass it to each other are followed over `hops`
// levels; beyond that, or in a body that is too large, the answer is yes: the safe side.
func (c *ctx) parameterEscapes(function *sitter.Node, parameter string, depth int) bool {
	k := escapeKey{function.Id(), parameter}
	if c.leaks.escapes == nil {
		c.leaks.escapes = map[escapeKey]bool{}
	}
	if known, ok := c.leaks.escapes[k]; ok {
		return known
	}
	// A function that calls itself: the answer is no while it is being read.
	c.leaks.escapes[k] = false
	escapes := depth >= hops || c.bodyEscapes(function, parameter, depth)
	c.leaks.escapes[k] = escapes
	return escapes
}

func (c *ctx) bodyEscapes(function *sitter.Node, parameter string, depth int) bool {
	body := function.ChildByFieldName("body")
	if body == nil {
		return false
	}
	stack := []*sitter.Node{body}
	seen := 0
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		seen++
		if seen > bodyNodes {
			return true
		}
		if n.Kind() == "identifier" && c.text(n) == parameter && isReference(n) {
			u := c.useOf(n)
			switch u.kind {
			case useLeak:
				return true
			case useLocal:
				if c.parameterEscapes(u.function, u.parameter, depth+1) {
					return true
				}
			}
		}
		stack = append(stack, syntax.NamedChildren(n)...)
	}
	return false
}

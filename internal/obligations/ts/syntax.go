package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// Small helpers to read the tree: literals, calls, members and objects. They are rust-anything's
// `ts/syntax.rs` over tree-sitter nodes. `inner` is oxc's `get_inner_expression`: parentheses and
// the type-only wrappers (`as`, `satisfies`, `!`, `<T>x`) are looked through.

// maxDepth bounds any recursion on the tree: beyond it, the result is "unresolved".
const maxDepth = 256

// inner looks through parentheses and type wrappers.
func inner(n *sitter.Node) *sitter.Node {
	for n != nil {
		switch n.Kind() {
		case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression", "type_assertion":
			next := firstNamed(n)
			if next == nil {
				return n
			}
			n = next
		default:
			return n
		}
	}
	return n
}

func firstNamed(n *sitter.Node) *sitter.Node {
	if n == nil || n.NamedChildCount() == 0 {
		return nil
	}
	return n.NamedChild(0)
}

// children are the named children of a node, comments left out.
func children(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() != "comment" {
			out = append(out, c)
		}
	}
	return out
}

func hasToken(n *sitter.Node, kind string) bool {
	for _, c := range syntax.Children(n) {
		if !c.IsNamed() && c.Kind() == kind {
			return true
		}
	}
	return false
}

func sameNode(a, b *sitter.Node) bool { return a != nil && b != nil && a.Id() == b.Id() }

// field is the child of a node under a field name; nil when there is none.
func field(n *sitter.Node, name string) *sitter.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name)
}

// line is the 1-based line a node starts on.
func line(n *sitter.Node) int { return syntax.Line(n) }

// stringContent is the value of a string literal's source text, escapes not interpreted beyond
// the quotes.
func stringContent(lit string) string {
	if len(lit) >= 2 {
		return lit[1 : len(lit)-1]
	}
	return lit
}

// text is the value of a text literal: a string, or a template without expressions.
func (c *collector) text(n *sitter.Node) (string, bool) {
	n = inner(n)
	if n == nil {
		return "", false
	}
	switch n.Kind() {
	case "string":
		return stringValue(c.src, n), true
	case "template_string":
		if hasChild(n, "template_substitution") {
			return "", false
		}
		return stringContent(syntax.Text(n, c.src)), true
	}
	return "", false
}

func hasChild(n *sitter.Node, kind string) bool {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == kind {
			return true
		}
	}
	return false
}

// stringValue reads a string literal, interpreting the usual escapes.
func stringValue(src []byte, n *sitter.Node) string {
	var b strings.Builder
	for _, c := range syntax.NamedChildren(n) {
		switch c.Kind() {
		case "string_fragment":
			b.WriteString(syntax.Text(c, src))
		case "escape_sequence":
			t := syntax.Text(c, src)
			switch t {
			case `\n`:
				b.WriteByte('\n')
			case `\t`:
				b.WriteByte('\t')
			case `\r`:
				b.WriteByte('\r')
			default:
				b.WriteString(strings.TrimPrefix(t, `\`))
			}
		}
	}
	return b.String()
}

// texts is a text, or an array of texts; ok is false as soon as an element is not a literal.
func (c *collector) texts(n *sitter.Node) ([]string, bool) {
	n = inner(n)
	if n == nil {
		return nil, false
	}
	if n.Kind() == "array" {
		return c.arrayTexts(n)
	}
	if t, ok := c.text(n); ok {
		return []string{t}, true
	}
	return nil, false
}

func (c *collector) arrayTexts(array *sitter.Node) ([]string, bool) {
	var out []string
	for _, e := range children(array) {
		t, ok := c.text(e)
		if !ok {
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}

// asCall is the call the expression is (through parentheses, types and `?.`).
func asCall(n *sitter.Node) *sitter.Node {
	n = inner(n)
	if n != nil && n.Kind() == "call_expression" {
		return n
	}
	return nil
}

// asMember is the member access the expression is: `a.b`, or `a["b"]`/`a[b]` (through
// parentheses, types and `?.`).
func asMember(n *sitter.Node) *sitter.Node {
	n = inner(n)
	if n != nil && (n.Kind() == "member_expression" || n.Kind() == "subscript_expression") {
		return n
	}
	return nil
}

// object is what a member access reads from: `a` in `a.b`.
func object(member *sitter.Node) *sitter.Node { return field(member, "object") }

// memberName is the static property name of a member access (`b` in `a.b`, `a["b"]`).
func (c *collector) memberName(member *sitter.Node) (string, bool) {
	if member == nil {
		return "", false
	}
	switch member.Kind() {
	case "member_expression":
		if p := field(member, "property"); p != nil {
			return syntax.Text(p, c.src), true
		}
	case "subscript_expression":
		if idx := field(member, "index"); idx != nil {
			return c.text(idx)
		}
	}
	return "", false
}

// callee is what a call calls.
func callee(call *sitter.Node) *sitter.Node { return field(call, "function") }

// args are the arguments of a call (or of a `new`), comments left out.
func args(call *sitter.Node) []*sitter.Node {
	a := field(call, "arguments")
	if a == nil || a.Kind() != "arguments" {
		return nil
	}
	return children(a)
}

// method is the name of the method called: `option` in `a.option(...)`.
func (c *collector) method(call *sitter.Node) (string, bool) {
	m := asMember(callee(call))
	return c.memberName(m)
}

// receiver is what the method is called on: `a` in `a.option(...)`.
func receiver(call *sitter.Node) *sitter.Node {
	m := asMember(callee(call))
	if m == nil {
		return nil
	}
	return object(m)
}

// methodNode is where to write the line of a method call: the method name, not the start of the
// chain (a chain spans several lines).
func methodNode(call *sitter.Node) *sitter.Node {
	if m := asMember(callee(call)); m != nil {
		if p := field(m, "property"); p != nil {
			return p
		}
		if i := field(m, "index"); i != nil {
			return i
		}
	}
	return call
}

// ident is the name an identifier expression has.
func (c *collector) ident(n *sitter.Node) (string, bool) {
	n = inner(n)
	if n != nil && n.Kind() == "identifier" {
		return syntax.Text(n, c.src), true
	}
	return "", false
}

// lastName is the name of the last segment of a reference: `app` for `app` or `this.app`.
func (c *collector) lastName(n *sitter.Node) (string, bool) {
	if name, ok := c.ident(n); ok {
		return name, true
	}
	return c.memberName(asMember(n))
}

// keyName is the name of a property key written out in full.
func (c *collector) keyName(key *sitter.Node) (string, bool) {
	if key == nil {
		return "", false
	}
	switch key.Kind() {
	case "property_identifier", "identifier", "private_property_identifier", "number":
		return syntax.Text(key, c.src), true
	case "string":
		return stringValue(c.src, key), true
	}
	return "", false
}

// prop is the value of the property `name` of an object literal; a shorthand `{ name }` reads as
// the identifier.
func (c *collector) prop(obj *sitter.Node, name string) *sitter.Node {
	if obj == nil || obj.Kind() != "object" {
		return nil
	}
	for _, p := range children(obj) {
		switch p.Kind() {
		case "pair":
			if k, ok := c.keyName(field(p, "key")); ok && k == name {
				return field(p, "value")
			}
		case "shorthand_property_identifier":
			if syntax.Text(p, c.src) == name {
				return p
			}
		}
	}
	return nil
}

func isFunction(n *sitter.Node) bool {
	n = inner(n)
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "function_expression", "function", "arrow_function", "generator_function":
		return true
	}
	return false
}

// objectOf is the object literal an expression is.
func objectOf(n *sitter.Node) *sitter.Node {
	n = inner(n)
	if n != nil && n.Kind() == "object" {
		return n
	}
	return nil
}

// objectProps are the properties of an object literal that have a key and a value, as (key node,
// value node) pairs; shorthand properties give the identifier twice.
func (c *collector) objectProps(obj *sitter.Node) (keys, values []*sitter.Node) {
	for _, p := range children(obj) {
		switch p.Kind() {
		case "pair":
			keys, values = append(keys, field(p, "key")), append(values, field(p, "value"))
		case "shorthand_property_identifier":
			keys, values = append(keys, p), append(values, p)
		}
	}
	return
}

func (c *collector) nodeText(n *sitter.Node) string { return syntax.Text(n, c.src) }

// isRequireCall reports `require("x")`, with the literal it names.
func (c *collector) requireCall(n *sitter.Node) (string, bool) {
	call := asCall(n)
	if call == nil {
		return "", false
	}
	if name, ok := c.ident(callee(call)); !ok || name != "require" {
		return "", false
	}
	a := args(call)
	if len(a) != 1 {
		return "", false
	}
	return c.text(a[0])
}

// identifiers collects the names a binding pattern declares.
func (c *collector) bindingNames(p *sitter.Node, out *[]string, depth int) {
	if p == nil || depth > maxDepth {
		return
	}
	switch p.Kind() {
	case "identifier", "shorthand_property_identifier_pattern":
		*out = append(*out, c.nodeText(p))
	case "object_pattern", "array_pattern":
		for _, x := range children(p) {
			c.bindingNames(x, out, depth+1)
		}
	case "pair_pattern":
		c.bindingNames(field(p, "value"), out, depth+1)
	case "assignment_pattern", "object_assignment_pattern":
		c.bindingNames(field(p, "left"), out, depth+1)
	case "rest_pattern":
		c.bindingNames(firstNamed(p), out, depth+1)
	case "required_parameter", "optional_parameter":
		c.bindingNames(field(p, "pattern"), out, depth+1)
	}
}

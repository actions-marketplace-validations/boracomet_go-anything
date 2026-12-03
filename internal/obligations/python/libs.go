package python

// The libraries for which an `import` alone is not enough to give a site: a web framework without
// a detector and an environment library count only when they are used. The port of
// rust-anything's `python/libs.rs`.
//
// `decouple.config("PORT")` and `env.int("PORT")` (environs) name their variable: these are
// reads. Any other use of an environment library, or of a framework without a detector, is a site
// that is not enumerated, once per library, at the first line that uses it.

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// environsReaders are the typed readers of `environs`: `env.int("PORT")`.
var environsReaders = setOf(
	"str", "int", "bool", "float", "decimal", "list", "dict", "json", "datetime", "date", "time",
	"timedelta", "url", "uuid", "path", "log_level", "enum",
)

type libsState struct {
	// reported are the libraries already reported.
	reported map[string]bool
	// environs are the variables that hold an `environs.Env()`.
	environs map[string]bool
}

func (s *libsState) init() {
	if s.reported == nil {
		s.reported = map[string]bool{}
		s.environs = map[string]bool{}
	}
}

// libraryReference: a reference whose qualified name starts at a library of the list.
func (c *ctx) libraryReference(n *sitter.Node, qualified string) {
	c.libs.init()
	// The bare module name (`decouple` in `decouple.config`): the attribute is what counts.
	if !containsDot(qualified) {
		return
	}
	pkg := head(qualified)
	switch {
	case contains(otherServers, pkg):
		c.librarySite(pkg, obligations.Route, syntax.Line(n), fmt.Sprintf("requests are handled by %s, which has no detector", pkg))
	case contains(envHelpers, pkg) && !c.namedReader(n, qualified):
		c.librarySite(pkg, obligations.Env, syntax.Line(n), fmt.Sprintf("environment variables are read through %s; they are not enumerated", pkg))
	}
}

func containsDot(s string) bool {
	for _, r := range s {
		if r == '.' {
			return true
		}
	}
	return false
}

func (c *ctx) librarySite(pkg string, family obligations.Family, at int, reason string) {
	if !c.libs.reported[pkg] {
		c.libs.reported[pkg] = true
		c.unresolved(family, at, reason)
	}
}

// namedReader: the reference is a read that names its variable, or the `environs` constructor
// stored in a variable: libraryCall and libraryAssign handle them.
func (c *ctx) namedReader(n *sitter.Node, qualified string) bool {
	switch head(qualified) + "." + last(qualified) {
	case "decouple.config":
		return isCalled(n)
	case "decouple.Csv", "decouple.Choices", "decouple.undefined":
		return true
	case "environs.Env":
		return c.environsTarget(n) != "" || isCalled(n)
	case "environs.EnvError", "environs.ValidationError":
		return true
	}
	return false
}

// environsTarget: `x = Env()` or `self.env = Env()`: the key of the variable.
func (c *ctx) environsTarget(n *sitter.Node) string {
	call := n.Parent()
	if call == nil || call.Kind() != "call" {
		return ""
	}
	assignment := call.Parent()
	if assignment == nil || assignment.Kind() != "assignment" {
		return ""
	}
	left := assignment.ChildByFieldName("left")
	if left == nil {
		return ""
	}
	return key(left, c.src)
}

// libraryAssign: `x = environs.Env()`: the variable holds the reader.
func (c *ctx) libraryAssign(assignment *sitter.Node) {
	c.libs.init()
	call := assignment.ChildByFieldName("right")
	if call == nil || call.Kind() != "call" {
		return
	}
	f := call.ChildByFieldName("function")
	if f == nil {
		return
	}
	if c.qualify(f) == "environs.Env" {
		if left := assignment.ChildByFieldName("left"); left != nil {
			if k := key(left, c.src); k != "" {
				c.libs.environs[k] = true
			}
		}
	}
}

// libraryCall: `config("NAME")` of decouple and `env.int("NAME")` of environs.
func (c *ctx) libraryCall(call *sitter.Node) {
	c.libs.init()
	f := call.ChildByFieldName("function")
	if f == nil {
		return
	}
	if c.qualify(f) == "decouple.config" {
		a := readArgs(call, c.src)
		c.libraryRead(a, "option", "decouple", syntax.Line(call), "")
		return
	}
	receiver, method, ok := methodCall(call, c.src)
	if !ok || !c.isEnvirons(receiver) {
		return
	}
	switch {
	case environsReaders[method]:
		a := readArgs(call, c.src)
		if prefix, ok := c.environsPrefix(call); ok {
			c.libraryRead(a, "name", "environs", syntax.Line(call), prefix)
		} else {
			c.recognise(obligations.Env, "environs")
			c.unresolved(obligations.Env, syntax.Line(call), "environs reads this variable under a prefix that is not a string literal; it is not enumerated")
		}
	case method == "prefixed":
		// A literal prefix opened by `with` is added to the names read below it; any other use
		// hides the names it produces.
		literal := false
		if p := readArgs(call, c.src).get(0, "prefix"); p != nil {
			_, literal = literalString(p, c.src)
		}
		if !(literal && withItem(call)) {
			c.unresolved(obligations.Env, syntax.Line(call), "environs reads its variables under a prefix; they are not enumerated")
		}
	}
}

// isEnvirons: the receiver is a tracked `environs.Env()`, or the constructor call itself.
func (c *ctx) isEnvirons(receiver *sitter.Node) bool {
	if k := key(receiver, c.src); k != "" && c.libs.environs[k] {
		return true
	}
	if receiver.Kind() == "call" {
		if f := receiver.ChildByFieldName("function"); f != nil {
			return c.qualify(f) == "environs.Env"
		}
	}
	return false
}

// environsPrefix is the prefix that the enclosing `with env.prefixed("P_"):` blocks add to the
// name read, from the outermost to the innermost; ok is false when one of them is not a literal.
func (c *ctx) environsPrefix(call *sitter.Node) (string, bool) {
	var parts []string
	for node := call; node.Parent() != nil; {
		parent := node.Parent()
		node = parent
		if parent.Kind() != "with_statement" {
			continue
		}
		// The body is the `body` child: a call in the `with_item`s themselves is not below it.
		b := parent.ChildByFieldName("body")
		if b == nil || !(b.StartByte() <= call.StartByte() && call.EndByte() <= b.EndByte()) {
			continue
		}
		var items []*sitter.Node
		for _, ch := range syntax.NamedChildren(parent) {
			if ch.Kind() != "with_clause" {
				continue
			}
			for _, i := range syntax.NamedChildren(ch) {
				if i.Kind() == "with_item" {
					items = append(items, i)
				}
			}
		}
		for k := len(items) - 1; k >= 0; k-- {
			value := items[k].ChildByFieldName("value")
			if value == nil {
				continue
			}
			if value.Kind() == "as_pattern" {
				cs := syntax.NamedChildren(value)
				if len(cs) == 0 {
					continue
				}
				value = cs[0]
			}
			receiver, method, ok := methodCall(value, c.src)
			if !ok || method != "prefixed" || !c.isEnvirons(receiver) {
				continue
			}
			p := readArgs(value, c.src).get(0, "prefix")
			if p == nil {
				return "", false
			}
			prefix, ok := literalString(p, c.src)
			if !ok {
				return "", false
			}
			parts = append(parts, prefix)
		}
	}
	out := ""
	for i := len(parts) - 1; i >= 0; i-- {
		out += parts[i]
	}
	return out, true
}

func (c *ctx) libraryRead(a args, keyword, library string, at int, prefix string) {
	c.recognise(obligations.Env, library)
	var name string
	ok := false
	if k := a.get(0, keyword); k != nil {
		name, ok = literalString(k, c.src)
	}
	if !ok {
		c.unresolved(obligations.Env, at, notLiteral)
		return
	}
	detail := ""
	d := a.keyword("default")
	if d == nil {
		d = a.get(1, "default")
	}
	if d != nil {
		detail = "default " + clip(c.text(d))
	}
	c.found(obligations.Env, prefix+name, at, "", detail)
}

// withItem: the call is the value of a `with` (`with env.prefixed("P_"):` or `... as p:`).
func withItem(call *sitter.Node) bool {
	p := call.Parent()
	if p != nil && p.Kind() == "as_pattern" {
		p = p.Parent()
	}
	return p != nil && p.Kind() == "with_item"
}

// isCalled: the reference is the `function` of a call.
func isCalled(n *sitter.Node) bool {
	p := n.Parent()
	return p != nil && p.Kind() == "call" && isField(p, "function", n)
}

package boundaries

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Python's `ord(c)` is the code point of a character. A function that compares one with 32 takes a
// character, so the inputs around that constant are the characters 31, 32 and 33, which no
// generated text is.

// codePointOf is what subject is the code point of: `c` for `ord(c)` and for a name of this
// function assigned from it. nil for anything else.
func (s *scan) codePointOf(subject *sitter.Node, e *env) *sitter.Node {
	if s.lang != core.LangPython {
		return nil
	}
	n := unwrap(subject)
	if n == nil {
		return nil
	}
	if isIdentifier(n) {
		return e.ords[s.text(n)]
	}
	return s.ordValue(n)
}

// codePoints are the names fn assigns an `ord(..)` to, in its own scope: an assignment in a
// function or a class inside it does not reach a comparison here.
func (s *scan) codePoints(fn *sitter.Node) map[string]*sitter.Node {
	if s.lang != core.LangPython {
		return nil
	}
	out := map[string]*sitter.Node{}
	syntax.Walk(fn, func(n *sitter.Node) bool {
		if n.Id() != fn.Id() && (functionKinds[n.Kind()] || n.Kind() == "class_definition") {
			return false
		}
		if n.Kind() != "assignment" {
			return true
		}
		left := syntax.Field(n, "left")
		if left == nil || left.Kind() != "identifier" {
			return true
		}
		if of := s.ordValue(syntax.Field(n, "right")); of != nil {
			out[s.text(left)] = of
		}
		return true
	})
	return out
}

// ordValue is the argument of `ord(c)`, in parentheses or as a branch of a conditional
// (`ord(c) if c else 0`). A sum of code points is no code point.
func (s *scan) ordValue(n *sitter.Node) *sitter.Node {
	if n = unwrap(n); n == nil {
		return nil
	}
	switch n.Kind() {
	case "conditional_expression":
		parts := syntax.NamedChildren(n)
		if len(parts) != 3 {
			return nil
		}
		if of := s.ordValue(parts[0]); of != nil {
			return of
		}
		return s.ordValue(parts[2])
	case "call":
		f, args := syntax.Field(n, "function"), syntax.Field(n, "arguments")
		if f == nil || args == nil || f.Kind() != "identifier" || s.text(f) != "ord" {
			return nil
		}
		if named := syntax.NamedChildren(args); len(named) == 1 {
			return named[0]
		}
	}
	return nil
}

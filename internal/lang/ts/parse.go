package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// grammarFor picks the tree-sitter grammar from the file's extension: TypeScript for .ts, .mts
// and .cts; TSX for .tsx and .jsx (JSX in a .js file goes to the JavaScript grammar, which
// parses it too); JavaScript for the rest. A component's script is parsed as TypeScript.
func grammarFor(path string) syntax.Grammar {
	switch {
	case hasSuffix(path, ".tsx", ".jsx"):
		return syntax.TSX
	case hasSuffix(path, ".ts", ".mts", ".cts", ".vue", ".svelte", ".astro"):
		return syntax.TypeScript
	case hasSuffix(path, ".js", ".mjs", ".cjs"):
		return syntax.JavaScript
	}
	return syntax.TypeScript
}

func hasSuffix(s string, suffixes ...string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

// file is a parsed source: the tree, its text, and small helpers over nodes.
type file struct {
	tree *syntax.Tree
	src  []byte
}

// parseFile parses text as the file at path would be. It never fails: a grammar that cannot be
// loaded returns nil.
func parseFile(path, text string) *file {
	tree, err := syntax.Parse(grammarFor(path), []byte(text))
	if err != nil {
		return nil
	}
	return &file{tree: tree, src: []byte(text)}
}

func (f *file) close() { f.tree.Close() }

func (f *file) root() *sitter.Node { return f.tree.Root() }

func (f *file) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return string(f.src[n.StartByte():n.EndByte()])
}

// line is the 1-based line a node starts on.
func line(n *sitter.Node) int { return int(n.StartPosition().Row) + 1 }

// named returns the named children of a node, comments left out.
func named(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); c.Kind() != "comment" {
			out = append(out, c)
		}
	}
	return out
}

// children returns all children of a node.
func children(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); i < n.ChildCount(); i++ {
		out = append(out, n.Child(i))
	}
	return out
}

// hasChildKind reports whether a direct child (named or not) has the kind.
func hasChildKind(n *sitter.Node, kind string) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.Child(i).Kind() == kind {
			return true
		}
	}
	return false
}

// walkNodes visits a node and all its descendants in source order. visit returns false to skip the
// node's children.
func walkNodes(n *sitter.Node, visit func(*sitter.Node) bool) {
	if !visit(n) {
		return
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		walkNodes(n.Child(i), visit)
	}
}

// unquote returns the text of a string literal node without its quotes.
func (f *file) unquote(n *sitter.Node) string {
	t := f.text(n)
	if len(t) >= 2 {
		return t[1 : len(t)-1]
	}
	return t
}

// stringValue is the value of a string literal node (kind "string"), with the common escapes
// resolved; ok is false for anything else.
func (f *file) stringValue(n *sitter.Node) (string, bool) {
	if n == nil || n.Kind() != "string" {
		return "", false
	}
	// Fragments and escape sequences are children of the string node.
	var b strings.Builder
	for _, c := range named(n) {
		switch c.Kind() {
		case "string_fragment":
			b.WriteString(f.text(c))
		case "escape_sequence":
			b.WriteString(unescape(f.text(c)))
		}
	}
	return b.String(), true
}

func unescape(s string) string {
	if len(s) < 2 {
		return s
	}
	switch s[1] {
	case 'n':
		return "\n"
	case 't':
		return "\t"
	case 'r':
		return "\r"
	case '0':
		return "\x00"
	case 'b':
		return "\b"
	case 'f':
		return "\f"
	case 'v':
		return "\v"
	}
	return s[1:]
}

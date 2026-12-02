package syntax

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Text is the source text of a node ("" for a nil node).
func Text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(src)
}

// Line is the 1-based line a node starts on.
func Line(n *sitter.Node) int { return int(n.StartPosition().Row) + 1 }

// Field is the child of a node under a grammar field name (nil when there is none).
func Field(n *sitter.Node, name string) *sitter.Node { return n.ChildByFieldName(name) }

// NamedChildren lists a node's named children in source order.
func NamedChildren(n *sitter.Node) []*sitter.Node {
	count := n.NamedChildCount()
	out := make([]*sitter.Node, 0, count)
	for i := uint(0); i < count; i++ {
		if c := n.NamedChild(i); c != nil {
			out = append(out, c)
		}
	}
	return out
}

// Children lists all of a node's children (named and anonymous) in source order.
func Children(n *sitter.Node) []*sitter.Node {
	count := n.ChildCount()
	out := make([]*sitter.Node, 0, count)
	for i := uint(0); i < count; i++ {
		if c := n.Child(i); c != nil {
			out = append(out, c)
		}
	}
	return out
}

// FieldChildren lists the children a node holds under a field name that repeats (the `name`
// of `from m import a, b`).
func FieldChildren(n *sitter.Node, name string) []*sitter.Node {
	var out []*sitter.Node
	count := n.ChildCount()
	for i := uint(0); i < count; i++ {
		if n.FieldNameForChild(uint32(i)) == name {
			if c := n.Child(i); c != nil {
				out = append(out, c)
			}
		}
	}
	return out
}

// Walk visits every node of the tree under root, depth first, parents before children, in
// source order. visit returns false to skip the node's children.
func Walk(root *sitter.Node, visit func(*sitter.Node) bool) {
	stack := []*sitter.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !visit(n) {
			continue
		}
		cs := Children(n)
		for i := len(cs) - 1; i >= 0; i-- {
			stack = append(stack, cs[i])
		}
	}
}

// CodeLines counts the lines that are neither blank nor start with one of the comment
// prefixes (or equal a prefix's trimmed form): the plain case of rust-anything's
// `syntax::code_lines`, which is what Python and the `#` languages use. A size means the same
// everywhere, so every plugin counts with this.
func CodeLines(text string, comment []string) int {
	n := 0
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		if l == "" {
			continue
		}
		skip := false
		for _, c := range comment {
			if strings.HasPrefix(l, c) || l == strings.TrimRight(c, " ") {
				skip = true
				break
			}
		}
		if !skip {
			n++
		}
	}
	return n
}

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
// prefixes (or equal a prefix's trimmed form), as rust-anything's `syntax::code_lines` does. A
// size means the same everywhere, so every plugin counts with this. A `/*` among the prefixes
// opens a block when a line starts with it, and every line up to the `*/` is a comment, with or
// without a leading `*`; code after the `*/` still counts. A `=begin` among them (Ruby) opens a
// block when a line starts with `=begin` at column 0 and ends on a line starting with `=end`.
// (The reference's PowerShell `<#` blocks belong to the PowerShell plugin.)
func CodeLines(text string, comment []string) int {
	for _, c := range comment {
		if c == "/*" {
			return cStyleCodeLines(text, comment)
		}
	}
	for _, c := range comment {
		switch c {
		case "=begin":
			return rubyCodeLines(text, comment)
		case "<#":
			return powerShellCodeLines(text, comment)
		}
	}
	n := 0
	for _, raw := range strings.Split(text, "\n") {
		if isCode(strings.TrimSpace(raw), comment) {
			n++
		}
	}
	return n
}

// isCode reports whether a trimmed line is neither blank nor starts with a comment prefix.
func isCode(l string, comment []string) bool {
	if l == "" {
		return false
	}
	for _, c := range comment {
		if strings.HasPrefix(l, c) || l == strings.TrimRight(c, " ") {
			return false
		}
	}
	return true
}

// rubyBlockMarker reports whether a raw line opens or closes a Ruby `=begin`/`=end` block: the
// marker at column 0, then the end of the line or whitespace.
func rubyBlockMarker(raw, marker string) bool {
	rest, ok := strings.CutPrefix(raw, marker)
	return ok && (rest == "" || strings.TrimLeft(rest, " \t\r\v\f") != rest)
}

func rubyCodeLines(text string, comment []string) int {
	var prefixes []string
	for _, c := range comment {
		if c != "=begin" {
			prefixes = append(prefixes, c)
		}
	}
	inBlock := false
	n := 0
	for _, raw := range strings.Split(text, "\n") {
		if inBlock {
			if rubyBlockMarker(raw, "=end") {
				inBlock = false
			}
			continue
		}
		if rubyBlockMarker(raw, "=begin") {
			inBlock = true
			continue
		}
		if isCode(strings.TrimSpace(raw), prefixes) {
			n++
		}
	}
	return n
}

// cStyleCodeLines is CodeLines for the `/* ... */` languages. A block opens only at the start of
// a line: a `/*` after code, or inside a string, is not looked for, because a wrong guess would
// turn the rest of the file into a comment.
func cStyleCodeLines(text string, comment []string) int {
	inBlock := false
	n := 0
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		// Drop the blocks at the start of what is left: `*/ /* b */ code` leaves `code`.
		for {
			if inBlock {
				end := strings.Index(line, "*/")
				if end < 0 {
					line = ""
					break
				}
				inBlock = false
				line = strings.TrimSpace(line[end+2:])
			} else if rest, ok := strings.CutPrefix(line, "/*"); ok {
				inBlock = true
				line = rest
			} else {
				break
			}
		}
		if isCode(line, comment) {
			n++
		}
	}
	return n
}

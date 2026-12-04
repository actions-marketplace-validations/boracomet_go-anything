// Ports Prettier 3.10.1 src/language-js/parse/postprocess/index.js and
// merge-nestled-jsdoc-comments.js for the typescript parser. (TemplateElement ranges and
// single-type unions are produced directly by the parser.)
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package parse

import (
	"strings"
	"unicode"

	"format_go/port/js/ast"
	"format_go/port/options"
)

var contentEndTypes = map[string]bool{
	"ExpressionStatement": true, "Directive": true, "ImportDeclaration": true, "ExportDefaultDeclaration": true,
	"ExportNamedDeclaration": true, "ExportAllDeclaration": true, "ReturnStatement": true, "ThrowStatement": true,
	"DoWhileStatement": true, "ClassProperty": true, "PropertyDefinition": true, "ClassPrivateProperty": true,
	"ClassAccessorProperty": true, "AccessorProperty": true, "AbstractPropertyDefinition": true,
	"TSAbstractPropertyDefinition": true, "TSAbstractAccessorProperty": true,
}

func postprocess(prog *ast.Program) error {
	prog.Comments = mergeNestledJsdocComments(prog.Comments)
	src := prog.Text
	var stripped string
	strip := func() string {
		if stripped == "" {
			b := []byte(src)
			for _, c := range prog.Comments {
				for i := c.Start; i < c.End; i++ {
					if b[i] != '\n' && b[i] != '\r' {
						b[i] = ' '
					}
				}
			}
			stripped = string(b)
		}
		return stripped
	}
	var bad string
	var visit func(n *ast.Node) *ast.Node
	visit = func(n *ast.Node) *ast.Node {
		if n == nil {
			return nil
		}
		switch n.Type {
		case "JSDocNullable", "_Import":
			bad = n.Type
		}
		if contentEndTypes[n.Type] && n.End > 0 && src[n.End-1] == ';' {
			text := strip()
			start := locStart(n)
			end := n.End - 1
			before := text[start:end]
			cleaned := strings.TrimRightFunc(before, isJSWhitespace)
			n.Set("__contentEnd", float64(end-(len(before)-len(cleaned))))
		}
		for _, f := range n.Fields() {
			switch v := f.Value.(type) {
			case *ast.Node:
				if v != nil && v.Type != "" {
					if r := visit(v); r != v {
						n.Set(f.Key, r)
					}
				}
			case []*ast.Node:
				for i, c := range v {
					if c != nil {
						v[i] = visit(c)
					}
				}
			}
		}
		if n.Type == "LogicalExpression" {
			return rebalance(n)
		}
		return n
	}
	visit(prog.Root)
	if bad != "" {
		return options.Unsupported("typescript parser: %s", bad)
	}
	return nil
}

func isJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\v', '\f', ' ', 0xA0, 0xFEFF, '\n', '\r', 0x2028, 0x2029:
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func locStart(n *ast.Node) int {
	start := n.Start
	var decs []*ast.Node
	if d := n.N("declaration"); d != nil && d.Has("decorators") {
		decs = d.L("decorators")
	} else {
		decs = n.L("decorators")
	}
	if len(decs) > 0 && decs[0].Start < start {
		return decs[0].Start
	}
	return start
}

func isUnbalanced(n *ast.Node) bool {
	r := n.N("right")
	return n.Type == "LogicalExpression" && r.Is("LogicalExpression") && r.S("operator") == n.S("operator")
}

func rebalance(n *ast.Node) *ast.Node {
	if !isUnbalanced(n) {
		return n
	}
	op := n.S("operator")
	l, r := n.N("left"), n.N("right")
	inner := node("LogicalExpression", l.Start, r.N("left").End).Set("operator", op).Set("left", l).Set("right", r.N("left"))
	return rebalance(node("LogicalExpression", n.Start, n.End).Set("operator", op).Set("left", rebalance(inner)).Set("right", r.N("right")))
}

func isIndentableBlockComment(c *ast.Node) bool {
	if c.Type != "Block" || !strings.Contains(c.Value, "\n") {
		return false
	}
	for _, line := range strings.Split("*"+c.Value+"*", "\n") {
		if !strings.HasPrefix(strings.TrimLeftFunc(line, isJSWhitespace), "*") {
			return false
		}
	}
	return true
}

func mergeNestledJsdocComments(comments []*ast.Node) []*ast.Node {
	if len(comments) < 2 {
		return comments
	}
	var following *ast.Node
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if following != nil && c.End == following.Start && isIndentableBlockComment(c) && isIndentableBlockComment(following) {
			comments = append(comments[:i+1], comments[i+2:]...)
			c.Value += "*//*" + following.Value
			c.End = following.End
		}
		following = c
	}
	return comments
}

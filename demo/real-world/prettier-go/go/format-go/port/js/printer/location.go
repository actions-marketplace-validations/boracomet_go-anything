// Port of Prettier 3.10.1 src/language-js/location/ (start.js, overrides.js,
// end-with-full-text.js, comparison.js).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

// locStart is location/start.js.
func locStart(n *ast.Node) int {
	start := n.Start
	var decs []*ast.Node
	if d := n.N("declaration"); d != nil && d.Has("decorators") {
		decs = d.L("decorators")
	} else {
		decs = n.L("decorators")
	}
	if len(decs) > 0 && decs[0] != nil {
		if s := locStart(decs[0]); s < start {
			return s
		}
	}
	return start
}

// locEndWithFullText is location/end-with-full-text.js.
func locEndWithFullText(n *ast.Node) int { return n.End }

func getContentEnd(n *ast.Node) int {
	if v, ok := n.Get("__contentEnd"); ok {
		if f, ok := v.(float64); ok {
			return int(f)
		}
	}
	return n.End
}

// locEnd is location/overrides.js.
func locEnd(n *ast.Node) int {
	switch n.Type {
	case "IfStatement":
		if a := n.N("alternate"); a != nil {
			return locEnd(a)
		}
		return locEnd(n.N("consequent"))
	case "ForInStatement", "ForOfStatement", "ForStatement", "LabeledStatement", "WithStatement", "WhileStatement":
		return locEnd(n.N("body"))
	case "BreakStatement", "ContinueStatement":
		if l := n.N("label"); l != nil {
			return locEnd(l)
		}
		if n.Type == "BreakStatement" {
			return locStart(n) + 5
		}
		return locStart(n) + 8
	case "DebuggerStatement":
		return locStart(n) + 8
	case "VariableDeclaration":
		d := n.L("declarations")
		if len(d) > 0 {
			return locEnd(d[len(d)-1])
		}
	case "ExpressionStatement", "Directive", "ImportDeclaration", "ExportDefaultDeclaration",
		"ExportNamedDeclaration", "ExportAllDeclaration", "ReturnStatement", "ThrowStatement",
		"DoWhileStatement", "ClassProperty", "PropertyDefinition", "ClassPrivateProperty",
		"ClassAccessorProperty", "AccessorProperty", "AbstractPropertyDefinition",
		"TSAbstractPropertyDefinition", "TSAbstractAccessorProperty":
		return getContentEnd(n)
	}
	return n.End
}

func hasSameLocStart(a, b *ast.Node) bool { return locStart(a) == locStart(b) }

func hasSameLoc(a, b *ast.Node) bool {
	return locStart(a) == locStart(b) && locEnd(a) == locEnd(b)
}

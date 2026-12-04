// Port of Prettier 3.10.1 src/language-js/utilities/is-simple-call-argument.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

var isSingleWordType = typeCheck("Identifier", "ThisExpression", "Super", "PrivateName", "PrivateIdentifier")

// isSimpleCallArgument is isSimpleCallArgument(node, depth); depth defaults to 2.
func isSimpleCallArgument(n *ast.Node, depth ...int) bool {
	d := 2
	if len(depth) > 0 {
		d = depth[0]
	}
	return isSimpleCallArgumentDepth(n, d)
}

func isSimpleCallArgumentDepth(n *ast.Node, depth int) bool {
	if depth <= 0 {
		return false
	}
	isChildSimple := func(c *ast.Node) bool { return isSimpleCallArgumentDepth(c, depth-1) }
	n = stripChainElementWrappers(n)
	if isRegExpLiteral(n) {
		pattern := n.S("pattern")
		if !n.Has("pattern") {
			pattern = n.N("regex").S("pattern")
		}
		return doc.StringWidth(pattern) <= 5
	}
	if isLiteral(n) || isSingleWordType(n) || n.Type == "ArgumentPlaceholder" {
		return true
	}
	if n.Type == "TemplateLiteral" {
		for _, q := range n.L("quasis") {
			if strings.Contains(q.N("value").S("raw"), "\n") {
				return false
			}
		}
		for _, e := range n.L("expressions") {
			if !isChildSimple(e) {
				return false
			}
		}
		return true
	}
	if isObjectExpression(n) {
		for _, prop := range n.L("properties") {
			if prop.B("computed") {
				return false
			}
			if prop.B("shorthand") {
				continue
			}
			if v := prop.N("value"); v == nil || !isChildSimple(v) {
				return false
			}
		}
		return true
	}
	if isArrayExpression(n) {
		for _, x := range n.L("elements") {
			if x != nil && !isChildSimple(x) {
				return false
			}
		}
		return true
	}
	if isCallLikeExpression(n) {
		if n.Type == "ImportExpression" || isSimpleCallArgumentDepth(n.N("callee"), depth) {
			args := getCallArguments(n)
			if len(args) > depth {
				return false
			}
			for _, a := range args {
				if !isChildSimple(a) {
					return false
				}
			}
			return true
		}
		return false
	}
	if isMemberExpression(n) {
		return isSimpleCallArgumentDepth(n.N("object"), depth) && isSimpleCallArgumentDepth(n.N("property"), depth)
	}
	if (n.Type == "UnaryExpression" && (n.S("operator") == "!" || n.S("operator") == "-" || n.S("operator") == "+" || n.S("operator") == "~")) ||
		n.Type == "UpdateExpression" {
		return isSimpleCallArgumentDepth(n.N("argument"), depth)
	}
	return false
}

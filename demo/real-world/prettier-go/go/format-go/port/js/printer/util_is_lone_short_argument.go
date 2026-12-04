// Port of Prettier 3.10.1 src/language-js/utilities/is-lone-short-argument.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"
	"unicode/utf16"

	"format_go/port/js/ast"
)

// jsLen is a JavaScript string's .length (UTF-16 units).
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

// isLoneShortArgument is isLoneShortArgument(node, options); printWidth is options.printWidth.
func isLoneShortArgument(n *ast.Node, printWidth int, singleQuote bool) bool {
	if hasComment(n, 0) {
		return false
	}
	threshold := float64(printWidth) * 0.25
	if n.Type == "ThisExpression" ||
		(n.Type == "Identifier" && float64(jsLen(n.S("name"))) <= threshold) ||
		(isSignedNumericLiteral(n) && !hasComment(n.N("argument"), 0)) {
		return true
	}
	if n.Type == "Literal" && n.N("regex") != nil {
		if pat := n.N("regex").S("pattern"); pat != "" {
			return float64(jsLen(pat)) <= threshold
		}
	}
	if n.Type == "RegExpLiteral" && n.S("pattern") != "" {
		return float64(jsLen(n.S("pattern"))) <= threshold
	}
	if isStringLiteral(n) {
		return float64(jsLen(printString(getRaw(n), singleQuote))) <= threshold
	}
	if n.Type == "TemplateLiteral" {
		raw := n.L("quasis")[0].N("value").S("raw")
		return len(n.L("expressions")) == 0 && float64(jsLen(raw)) <= threshold && !strings.Contains(raw, "\n")
	}
	if n.Type == "UnaryExpression" {
		// isLoneShortArgument(node.argument, { printWidth }): singleQuote is undefined there.
		return isLoneShortArgument(n.N("argument"), printWidth, false)
	}
	if n.Type == "CallExpression" && len(n.L("arguments")) == 0 && n.N("callee").Type == "Identifier" {
		return float64(jsLen(n.N("callee").S("name"))) <= threshold-2
	}
	return isLiteral(n)
}

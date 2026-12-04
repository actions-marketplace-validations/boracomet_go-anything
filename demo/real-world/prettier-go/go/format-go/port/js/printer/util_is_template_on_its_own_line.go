// Port of Prettier 3.10.1 src/language-js/utilities/is-template-on-its-own-line.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

// isTemplateOnItsOwnLine is isTemplateOnItsOwnLine(node, text).
func isTemplateOnItsOwnLine(n *ast.Node, text string) bool {
	return ((n.Type == "TemplateLiteral" && templateLiteralHasNewLines(n)) ||
		(n.Type == "TaggedTemplateExpression" && templateLiteralHasNewLines(n.N("quasi")))) &&
		!hasNewline(text, locStart(n), true)
}

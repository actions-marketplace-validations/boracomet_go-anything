// Port of Prettier 3.10.1 src/language-js/utilities/is-boolean-type-coercion.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

func isBooleanTypeCoercion(n *ast.Node) bool {
	return n.Type == "CallExpression" && !n.B("optional") && len(n.L("arguments")) == 1 &&
		n.N("callee").Type == "Identifier" && n.N("callee").S("name") == "Boolean"
}

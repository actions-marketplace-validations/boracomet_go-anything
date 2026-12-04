// Port of Prettier 3.10.1 src/language-js/utilities/template-literal-has-new-lines.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/js/ast"
)

// templateLiteralHasNewLines is templateLiteralHasNewLines(template).
func templateLiteralHasNewLines(t *ast.Node) bool {
	for _, q := range t.L("quasis") {
		if v := q.N("value"); v != nil && strings.Contains(v.S("raw"), "\n") {
			return true
		}
	}
	return false
}

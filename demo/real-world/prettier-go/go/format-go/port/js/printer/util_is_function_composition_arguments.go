// Port of Prettier 3.10.1 src/language-js/utilities/is-function-composition-arguments.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

// isFunctionCompositionArguments is isFunctionCompositionArguments(args).
func isFunctionCompositionArguments(args []*ast.Node) bool {
	if len(args) <= 1 {
		return false
	}
	count := 0
	for _, arg := range args {
		if isFunctionOrArrowExpr(arg) {
			count++
			if count > 1 {
				return true
			}
		} else {
			arg = stripChainElementWrappers(arg)
			if isCallExpression(arg) {
				for _, c := range getCallArguments(arg) {
					if isFunctionOrArrowExpr(c) {
						return true
					}
				}
			}
		}
	}
	return false
}

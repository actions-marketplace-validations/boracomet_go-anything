// Port of Prettier 3.10.1 src/language-js/utilities/is-long-curried-call-expression.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// isLongCurriedCallExpression is isLongCurriedCallExpression(path).
func isLongCurriedCallExpression(path *AstPath) bool {
	n, parent, key := path.Node(), path.Parent(), path.Key()
	return key == "callee" && isCallExpression(n) && isCallExpression(parent) &&
		len(parent.L("arguments")) > 0 && len(n.L("arguments")) > len(parent.L("arguments"))
}

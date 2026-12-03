// Ports parts of eslint/lib/rules/utils/ast-utils.js (ESLint 10.15.0). Rule ports add the
// functions they need here, keeping the JavaScript's names.

package rules

import "eslintgo/ast"

// isNullLiteral is astUtils.isNullLiteral: a `null` literal (not a regex or bigint whose
// value is null).
func isNullLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNull
}

// isStaticTemplateLiteral is astUtils.isStaticTemplateLiteral: a template literal without
// expressions.
func isStaticTemplateLiteral(node *ast.Node) bool {
	return node.Type == "TemplateLiteral" && len(node.Expressions) == 0
}

// isFunction is astUtils.isFunction.
func isFunction(node *ast.Node) bool {
	if node == nil {
		return false
	}
	switch node.Type {
	case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression":
		return true
	}
	return false
}

// literalTypeOf is `typeof node.value` for a Literal.
func literalTypeOf(node *ast.Node) string {
	switch node.LitKind {
	case ast.LitString:
		return "string"
	case ast.LitNumber:
		return "number"
	case ast.LitBool:
		return "boolean"
	case ast.LitBigInt:
		return "bigint"
	}
	return "object" // null, RegExp (or null for an invalid one)
}

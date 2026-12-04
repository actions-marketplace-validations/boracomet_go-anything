// Port of Prettier 3.10.1 src/language-js/utilities/call-or-new-expression-parentheses.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

// getCallOrNewExpressionClosingParenthesisIndex returns -1 for Prettier's undefined.
func (p *printer) getCallOrNewExpressionClosingParenthesisIndex(n *ast.Node) int {
	i := locEnd(n) - 1
	if i < 0 || i >= len(p.text) || p.text[i] != ')' {
		return -1
	}
	return i
}

// getCallOrNewExpressionOpeningParenthesisIndex returns -1 for Prettier's undefined.
func (p *printer) getCallOrNewExpressionOpeningParenthesisIndex(n *ast.Node) int {
	if p.getCallOrNewExpressionClosingParenthesisIndex(n) == -1 {
		return -1
	}
	text := p.stripComments()
	startNode := n.N("typeArguments")
	if startNode == nil {
		startNode = n.N("callee")
	}
	return indexOfFrom(text, "(", locEnd(startNode))
}

// isInsideCallOrNewExpressionParentheses: whether nodeOrComment is between the call's
// argument parentheses.
func (p *printer) isInsideCallOrNewExpressionParentheses(n, nodeOrComment *ast.Node) bool {
	closing := p.getCallOrNewExpressionClosingParenthesisIndex(n)
	if closing == -1 {
		return false
	}
	if locEnd(nodeOrComment) > closing {
		return false
	}
	opening := p.getCallOrNewExpressionOpeningParenthesisIndex(n)
	if opening == -1 {
		return false
	}
	return locStart(nodeOrComment) > opening
}

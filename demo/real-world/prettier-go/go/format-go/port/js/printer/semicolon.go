// Port of Prettier 3.10.1 src/language-js/semicolon/semicolon.js and
// semicolon/should-ignored-node-print-semicolon.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

func (p *printer) isEligibleForLeadingSemicolon() bool {
	if p.o.Semi {
		return false
	}
	n := p.path.Node()
	if n.Type != "ExpressionStatement" {
		return false
	}
	key, parent := p.path.Key(), p.path.Parent()
	if (key == "body" && parent.Is("Program", "BlockStatement", "StaticBlock", "TSModuleBlock")) ||
		(key == "consequent" && parent.Type == "SwitchCase") {
		return true
	}
	return false
}

func (p *printer) shouldExpressionStatementPrintLeadingSemicolon() bool {
	if !p.isEligibleForLeadingSemicolon() {
		return false
	}
	var r bool
	p.path.Do(func() { r = p.expressionNeedsAsiProtection() }, "expression")
	return r
}

func (p *printer) shouldIgnoredExpressionStatementPrintLeadingSemicolon() bool {
	if !p.isEligibleForLeadingSemicolon() {
		return false
	}
	switch charAt(p.text, locStart(p.path.Node())) {
	case '[', '(', '`', '+', '-', '/', '<', ':':
		return true
	}
	return false
}

func (p *printer) expressionNeedsAsiProtection() bool {
	n := p.path.Node()
	switch n.Type {
	case "ParenthesizedExpression", "TypeCastExpression", "TSTypeAssertion", "ArrayExpression",
		"ArrayPattern", "TemplateLiteral", "TemplateElement", "RegExpLiteral":
		return true
	case "ArrowFunctionExpression":
		if !p.shouldPrintParamsWithoutParens() {
			return true
		}
	case "UnaryExpression":
		if n.B("prefix") && (n.S("operator") == "+" || n.S("operator") == "-") {
			return true
		}
	case "BindExpression":
		if n.N("object") == nil {
			return true
		}
	case "Literal":
		if n.N("regex") != nil {
			return true
		}
	default:
		if isJsxElement(n) {
			return true
		}
	}
	if p.needsParens() {
		return true
	}
	if !hasNakedLeftSide(n) {
		return false
	}
	var r bool
	p.path.Do(func() { r = p.expressionNeedsAsiProtection() }, getLeftSidePathName(n)...)
	return r
}

func shouldIgnoredPrintSemicolonNode(n *ast.Node) bool {
	switch n.Type {
	case "ExpressionStatement", "Directive", "ImportDeclaration", "ExportDefaultDeclaration",
		"ExportNamedDeclaration", "ExportAllDeclaration", "ReturnStatement", "ThrowStatement",
		"DoWhileStatement", "ClassProperty", "PropertyDefinition", "ClassPrivateProperty",
		"ClassAccessorProperty", "AccessorProperty", "AbstractPropertyDefinition",
		"TSAbstractPropertyDefinition", "TSAbstractAccessorProperty":
		if v, ok := n.Get("__contentEnd"); ok && v != nil {
			if f, ok := v.(float64); !ok || f != 0 {
				return true
			}
		}
	}
	switch n.Type {
	case "BreakStatement", "ContinueStatement", "DebuggerStatement", "VariableDeclaration":
		return true
	case "IfStatement":
		if a := n.N("alternate"); a != nil {
			return shouldIgnoredPrintSemicolonNode(a)
		}
		return shouldIgnoredPrintSemicolonNode(n.N("consequent"))
	case "ForInStatement", "ForOfStatement", "ForStatement", "LabeledStatement", "WithStatement", "WhileStatement":
		return shouldIgnoredPrintSemicolonNode(n.N("body"))
	}
	return false
}

func (p *printer) shouldIgnoredNodePrintSemicolon() bool {
	return !isForXStatementInitializer(p.path) && shouldIgnoredPrintSemicolonNode(p.path.Node())
}

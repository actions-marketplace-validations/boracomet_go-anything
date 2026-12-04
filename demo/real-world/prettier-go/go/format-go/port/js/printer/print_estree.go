// Port of Prettier 3.10.1 src/language-js/print/estree.js (printEstree).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printEstreeNode is estree.js printEstree.
func (p *printer) printEstreeNode(args *printArgs) D {
	n := p.path.Node()
	if isLiteral(n) {
		return p.printLiteral()
	}
	switch n.Type {
	case "ExpressionStatement":
		return p.printExpressionStatement()
	case "ChainExpression":
		return p.print("expression")
	case "ParenthesizedExpression":
		e := n.N("expression")
		if !hasComment(e, 0) && (isObjectExpression(e) || isArrayExpression(e)) {
			return []D{"(", p.print("expression"), ")"}
		}
		return doc.GroupB([]D{"(", doc.IndentB([]D{doc.Softline, p.print("expression")}), doc.Softline, ")"})
	case "AssignmentExpression":
		return p.printAssignmentExpression()
	case "VariableDeclarator":
		return p.printVariableDeclarator()
	case "BinaryExpression", "LogicalExpression":
		return p.printBinaryishExpression()
	case "AssignmentPattern":
		return []D{p.print("left"), " = ", p.print("right")}
	case "OptionalMemberExpression", "MemberExpression":
		return p.printMemberExpression()
	case "MetaProperty":
		return []D{p.print("meta"), ".", p.print("property")}
	case "BindExpression":
		return p.printBindExpression()
	case "Identifier":
		return p.printIdentifier()
	case "SpreadElement", "RestElement":
		return p.printRestOrSpreadElement()
	case "FunctionDeclaration", "FunctionExpression":
		return p.printFunction(args)
	case "ArrowFunctionExpression":
		return p.printArrowFunction(args)
	case "YieldExpression":
		return p.printYieldExpression()
	case "AwaitExpression":
		return p.printAwaitExpression()
	case "ExportDefaultDeclaration", "ExportNamedDeclaration", "ExportAllDeclaration":
		return p.printExportDeclaration()
	case "ImportDeclaration":
		return p.printImportDeclaration()
	case "ImportSpecifier", "ExportSpecifier", "ImportNamespaceSpecifier", "ExportNamespaceSpecifier",
		"ImportDefaultSpecifier", "ExportDefaultSpecifier":
		return p.printModuleSpecifier()
	case "ImportAttribute":
		return p.printProperty()
	case "Program", "BlockStatement", "StaticBlock":
		return p.printBlock()
	case "ClassBody":
		return p.printClassBody()
	case "ThrowStatement":
		return p.printThrowStatement()
	case "ReturnStatement":
		return p.printReturnStatement()
	case "NewExpression", "ImportExpression", "OptionalCallExpression", "CallExpression":
		return p.printCallExpression()
	case "ObjectExpression", "ObjectPattern":
		return p.printObject()
	case "Property":
		if isMethod(n) {
			return p.printMethod()
		}
		return p.printProperty()
	case "Decorator":
		return []D{"@", p.print("expression")}
	case "ArrayExpression", "ArrayPattern":
		return p.printArray()
	case "SequenceExpression":
		return p.printSequenceExpression()
	case "ThisExpression":
		return "this"
	case "Super":
		return "super"
	case "Directive":
		return []D{p.print("value"), p.printSemicolon()}
	case "UnaryExpression":
		op := n.S("operator")
		parts := []D{op}
		if op != "" && op[len(op)-1] >= 'a' && op[len(op)-1] <= 'z' {
			parts = append(parts, " ")
		}
		arg := p.print("argument")
		if hasComment(n.N("argument"), 0) {
			parts = append(parts, doc.GroupB([]D{"(", doc.IndentB([]D{doc.Softline, arg}), doc.Softline, ")"}))
		} else {
			parts = append(parts, arg)
		}
		return parts
	case "UpdateExpression":
		if n.B("prefix") {
			return []D{n.S("operator"), p.print("argument"), ""}
		}
		return []D{"", p.print("argument"), n.S("operator")}
	case "ConditionalExpression":
		return p.printTernary(args)
	case "VariableDeclaration":
		return p.printVariableDeclaration()
	case "IfStatement":
		return p.printIfStatement()
	case "ForStatement":
		return p.printForStatement()
	case "WithStatement", "WhileStatement":
		return p.printWhileStatement()
	case "DoWhileStatement":
		return p.printDoWhileStatement()
	case "ForInStatement", "ForOfStatement":
		return p.printForXStatement()
	case "BreakStatement", "ContinueStatement":
		kw := "continue"
		if n.Type == "BreakStatement" {
			kw = "break"
		}
		var label D = ""
		if n.N("label") != nil {
			label = []D{" ", p.print("label")}
		}
		return []D{kw, label, p.printSemicolon()}
	case "LabeledStatement":
		sep := ": "
		if n.N("body").Type == "EmptyStatement" && !hasComment(n.N("body"), cfLeading) {
			sep = ":"
		}
		return []D{p.print("label"), sep, p.print("body")}
	case "TryStatement":
		return p.printTryStatement()
	case "CatchClause":
		return p.printCatchClause()
	case "SwitchStatement":
		return p.printSwitchStatement()
	case "SwitchCase":
		return p.printSwitchCase()
	case "DebuggerStatement":
		return []D{"debugger", p.printSemicolon()}
	case "ClassDeclaration", "ClassExpression":
		return p.printClass()
	case "MethodDefinition":
		return p.printClassMethod()
	case "PropertyDefinition", "AccessorProperty":
		return p.printClassProperty()
	case "TemplateElement":
		return doc.ReplaceEndOfLine(templateElementRaw(n), doc.Literalline)
	case "TemplateLiteral":
		return p.printTemplateLiteral()
	case "TaggedTemplateExpression":
		return p.printTaggedTemplateExpression()
	case "PrivateIdentifier":
		return []D{"#", n.S("name")}
	case "EmptyStatement":
		if isMeaningfulEmptyStatement(n, p.path.Parent()) {
			return ";"
		}
	}
	p.unsupported("node type %s", n.Type)
	return nil
}

// templateElementRaw is TemplateElement's value.raw (value is an untyped object node).
func templateElementRaw(n *ast.Node) string {
	return n.N("value").S("raw")
}

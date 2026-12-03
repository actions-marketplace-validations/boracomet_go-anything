// Port of Prettier 3.10.1 src/language-js/print/object.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

var isPrintingImportAttributes = typeCheck("ImportDeclaration", "ExportDefaultDeclaration",
	"ExportNamedDeclaration", "ExportAllDeclaration", "DeclareExportDeclaration", "DeclareExportAllDeclaration")

// printObject is printObject (ObjectExpression, ObjectPattern, the import attributes of
// Import/Export declarations, TSEnumBody).
func (p *printer) printObject() D {
	n, parent := p.path.Node(), p.path.Parent()

	isEnumBody := isEnumBodyNode(n)
	isImportAttributes := isPrintingImportAttributes(n)
	if n.Type == "EnumBody" {
		p.unsupported("flow EnumBody")
	}
	hasUnknownMembers := false

	property := "properties"
	switch {
	case isEnumBody:
		property = "members"
	case isImportAttributes:
		property = "attributes"
	case isNamespaceSpecifier(n):
		p.unsupported("namespace specifier exportsFilter")
	}
	children := n.L(property)

	objectWrapPreserve := p.o.ObjectWrap == "" || p.o.ObjectWrap == "preserve"
	if !objectWrapPreserve {
		p.unsupported("objectWrap %s", p.o.ObjectWrap)
	}

	shouldBreak := isEnumBody
	if !shouldBreak && n.Type == "ObjectPattern" &&
		parent.Type != "FunctionDeclaration" &&
		parent.Type != "FunctionExpression" &&
		parent.Type != "ArrowFunctionExpression" &&
		parent.Type != "ObjectMethod" &&
		parent.Type != "ClassMethod" &&
		parent.Type != "ClassPrivateMethod" &&
		parent.Type != "AssignmentPattern" &&
		parent.Type != "CatchClause" {
		for _, prop := range n.L("properties") {
			v := prop.N("value")
			if v != nil && (v.Type == "ObjectPattern" || v.Type == "ArrayPattern") {
				shouldBreak = true
				break
			}
		}
	}
	if !shouldBreak && n.Type != "ObjectPattern" && objectWrapPreserve && len(children) > 0 &&
		p.hasNewLineAfterOpeningBrace(n, children[0]) {
		shouldBreak = true
	}

	var separatorParts []D
	var parts []D
	p.path.Each(func(int) {
		c := p.path.Node()
		result := append(append([]D{}, separatorParts...), p.print())
		separatorParts = []D{",", doc.LineD}
		if p.isNextLineEmpty(c) {
			separatorParts = append(separatorParts, doc.Hardline)
		}
		parts = append(parts, result)
	}, property)

	canHaveTrailingSeparator := !(hasUnknownMembers || (len(children) > 0 && children[len(children)-1] != nil && children[len(children)-1].Type == "RestElement"))

	var content D
	if len(parts) == 0 {
		content = doc.GroupB([]D{
			"{",
			p.printDanglingCommentsInList(nil),
			"}",
			p.printOptionalToken(),
			p.printTypeAnnotationProperty(""),
		})
	} else {
		var spacing D = doc.Softline
		if p.o.BracketSpacing {
			spacing = doc.LineD
		}
		var tc D = ""
		if canHaveTrailingSeparator {
			tc = p.printTrailingComma("")
		}
		content = []D{
			"{",
			doc.IndentB(append([]D{spacing}, parts...)),
			tc,
			spacing,
			"}",
			p.printOptionalToken(),
			p.printTypeAnnotationProperty(""),
		}
	}

	hug := func(node *ast.Node, name string, _ int) bool { return p.shouldHugTheOnlyParameter(node, name) }
	if p.path.Match(func(node *ast.Node, _ string, _ int) bool {
		return node.Type == "ObjectPattern" && len(node.L("decorators")) == 0
	}, hug) ||
		(isObjectType(n) &&
			(p.path.Match(nil,
				func(_ *ast.Node, name string, _ int) bool { return name == "typeAnnotation" },
				func(_ *ast.Node, name string, _ int) bool { return name == "typeAnnotation" },
				hug) ||
				p.path.Match(nil,
					func(node *ast.Node, name string, _ int) bool {
						return node.Type == "FunctionTypeParam" && name == "typeAnnotation"
					},
					hug))) ||
		(!shouldBreak && p.path.Match(
			func(node *ast.Node, _ string, _ int) bool { return node.Type == "ObjectPattern" },
			func(node *ast.Node, _ string, _ int) bool {
				return node.Type == "AssignmentExpression" || node.Type == "VariableDeclarator"
			})) {
		return content
	}

	return doc.GroupOpts(content, shouldBreak, nil)
}

func isEnumBodyNode(n *ast.Node) bool { return isEnumBody(n) }

func (p *printer) hasNewLineAfterOpeningBrace(n, firstProperty *ast.Node) bool {
	firstPropertyStart := locStart(firstProperty)
	openingBraceIndex := locStart(n)
	if isPrintingImportAttributes(n) {
		s := p.stripComments()
		end := firstPropertyStart + 1
		if end > len(s) {
			end = len(s)
		}
		openingBraceIndex = strings.LastIndex(s[:end], "{")
		if openingBraceIndex < 0 {
			p.unsupported("import attributes without `{`")
		}
	}
	if charAt(p.text, openingBraceIndex) != '{' {
		p.unsupported("object without `{` at its start")
	}
	return hasNewlineInRange(p.text, openingBraceIndex, firstPropertyStart)
}

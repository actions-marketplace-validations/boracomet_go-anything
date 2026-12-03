// Port of Prettier 3.10.1 src/language-js/print/class-body.js and
// src/language-js/utilities/class-members.js (without Flow's ObjectTypeAnnotation and
// RecordDeclarationBody, which are refused).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// iterateClassMembersPath is class-members.js iterateClassMembersPath; fn gets the member's
// next sibling and whether it is the last one.
func (p *printer) iterateClassMembersPath(fn func(next *ast.Node, isLast bool)) {
	n := p.path.Node()
	var field string
	switch n.Type {
	case "ClassBody", "StructBody", "TSInterfaceBody":
		field = "body"
	case "TSTypeLiteral":
		field = "members"
	default:
		p.unsupported("class members of %s", n.Type)
	}
	p.path.Each(func(int) { fn(p.path.Next(), p.path.IsLast()) }, field)
}

// isNonEmptyClassBody is class-members.js isNonEmptyClassBody.
func isNonEmptyClassBody(n *ast.Node) bool {
	if n.Type == "ObjectTypeAnnotation" {
		for _, f := range []string{"properties", "indexers", "callProperties", "internalSlots"} {
			if len(n.L(f)) > 0 {
				return true
			}
		}
		return false
	}
	if n.Type == "RecordDeclarationBody" {
		return len(n.L("elements")) > 0
	}
	return len(n.L("body")) > 0
}

// printClassBody is printClassBody (ClassBody, TSInterfaceBody, TSTypeLiteral).
func (p *printer) printClassBody() D {
	n := p.path.Node()
	if n.Type == "ObjectTypeAnnotation" || n.Type == "RecordDeclarationBody" || n.Type == "StructBody" {
		p.unsupported("flow %s", n.Type)
	}
	var parts []D
	isObjectType := !p.isClassBody()
	var separator D = doc.Hardline
	if isObjectType {
		separator = doc.LineD
	}
	hasDanglingComments := hasComment(n, cfDangling)

	openingBrace, closingBrace := "{", "}"
	isEmpty := true
	var firstMember *ast.Node

	p.iterateClassMembersPath(func(next *ast.Node, isLast bool) {
		node := p.path.Node()
		if firstMember == nil {
			firstMember = node
		}
		isEmpty = false
		parts = append(parts, p.print())

		if !isObjectType && (p.shouldPrintSemicolonAfterClassProperty(node, next) ||
			p.shouldPrintSemicolonAfterInterfaceProperty(node, next)) {
			parts = append(parts, ";")
		}

		if !isLast {
			parts = append(parts, separator)
			if p.isNextLineEmpty(node) {
				parts = append(parts, doc.Hardline)
			}
		}
	})

	if hasDanglingComments {
		parts = append(parts, p.printDanglingComments(danglingOpts{}))
	}

	if isObjectType {
		shouldBreak := hasComment(n, cfDangling|cfLine) ||
			((p.o.ObjectWrap == "" || p.o.ObjectWrap == "preserve") && firstMember != nil &&
				hasNewlineInRange(p.text, locStart(n), locStart(firstMember)))

		var content D
		if len(parts) == 0 {
			content = openingBrace + closingBrace
		} else {
			var spacing D = doc.LineD
			if !p.o.BracketSpacing || (isEmpty && !shouldBreak) {
				spacing = doc.Softline
			}
			content = []D{
				openingBrace,
				doc.IndentB(append([]D{spacing}, parts...)),
				spacing,
				closingBrace,
			}
		}

		hug := func(node *ast.Node, name string, _ int) bool { return p.shouldHugTheOnlyParameter(node, name) }
		if p.path.Match(nil,
			func(_ *ast.Node, name string, _ int) bool { return name == "typeAnnotation" },
			func(_ *ast.Node, name string, _ int) bool { return name == "typeAnnotation" },
			hug) ||
			p.path.Match(nil,
				func(node *ast.Node, name string, _ int) bool {
					return node.Type == "FunctionTypeParam" && name == "typeAnnotation"
				},
				hug) {
			return content
		}
		return doc.GroupOpts(content, shouldBreak, nil)
	}

	var body D = ""
	if len(parts) > 0 {
		body = []D{doc.IndentB([]D{doc.Hardline, parts}), doc.Hardline}
	}
	return []D{openingBrace, body, closingBrace}
}

// isClassBody is class-body.js isClassBody(path) for the current node.
func (p *printer) isClassBody() bool {
	return isClassBodyNode(p.path.Node(), p.path.Key(), p.path.Parent())
}

func isClassBodyNode(n *ast.Node, key string, parent *ast.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "ObjectTypeAnnotation" {
		return key == "body" && parent != nil &&
			(parent.Type == "InterfaceDeclaration" || parent.Type == "DeclareInterface" || parent.Type == "DeclareClass")
	}
	return n.Type == "ClassBody" || n.Type == "StructBody" || n.Type == "TSInterfaceBody" || n.Type == "RecordDeclarationBody"
}

// printClassMemberSemicolon is printClassMemberSemicolon(path, options).
func (p *printer) printClassMemberSemicolon() D {
	parent := p.path.Parent()
	parentIsClassBody := p.path.CallParent(func() any {
		return isClassBodyNode(p.path.Node(), p.path.Key(), p.path.Parent())
	}, 0).(bool)
	if parentIsClassBody {
		if parent.Type == "ObjectTypeAnnotation" {
			return ";"
		}
		return p.printSemicolon()
	}

	if parent.Type == "TSTypeLiteral" {
		if p.path.IsLast() {
			if p.o.Semi {
				return doc.IfBreakB(";", "")
			}
			return ""
		}
		if p.o.Semi || p.shouldPrintSemicolonAfterInterfaceProperty(p.path.Node(), p.path.Next()) {
			return ";"
		}
		return doc.IfBreakB("", ";")
	}
	return ""
}

var isClassPropertyNode = typeCheck("ClassProperty", "PropertyDefinition", "ClassPrivateProperty",
	"ClassAccessorProperty", "AccessorProperty", "AbstractPropertyDefinition",
	"TSAbstractPropertyDefinition", "TSAbstractAccessorProperty")

func isKeywordProperty(n *ast.Node) bool {
	if n.B("computed") || n.N("typeAnnotation") != nil {
		return false
	}
	key := n.N("key")
	if key == nil || key.Type != "Identifier" {
		return false
	}
	name := key.S("name")
	return name == "static" || name == "get" || name == "set"
}

func (p *printer) shouldPrintSemicolonAfterClassProperty(n, next *ast.Node) bool {
	if p.o.Semi || !isClassPropertyNode(n) {
		return false
	}
	if n.N("value") == nil && isKeywordProperty(n) {
		return true
	}
	if next == nil {
		return false
	}
	if next.B("static") || next.S("accessibility") != "" || next.B("readonly") {
		return false
	}
	if !next.B("computed") {
		if k := next.N("key"); k != nil && k.Type == "Identifier" {
			if name := k.S("name"); name == "in" || name == "instanceof" {
				return true
			}
		}
	}
	if isClassPropertyNode(next) && next.Type != "AbstractPropertyDefinition" && !next.B("static") &&
		next.N("variance") != nil && !next.B("declare") {
		return true
	}
	switch next.Type {
	case "ClassProperty", "PropertyDefinition", "AbstractPropertyDefinition", "TSAbstractPropertyDefinition":
		return next.B("computed")
	case "MethodDefinition", "AbstractMethodDefinition", "TSAbstractMethodDefinition", "ClassMethod", "ClassPrivateMethod":
		var isAsync, isGenerator bool
		if v := next.N("value"); v != nil {
			isAsync, isGenerator = v.B("async"), v.B("generator")
		} else {
			isAsync, isGenerator = next.B("async"), next.B("generator")
		}
		if isAsync || next.S("kind") == "get" || next.S("kind") == "set" {
			return false
		}
		return next.B("computed") || isGenerator
	case "TSIndexSignature":
		return true
	}
	return false
}

func (p *printer) shouldPrintSemicolonAfterInterfaceProperty(n, next *ast.Node) bool {
	if p.o.Semi || n.Type != "TSPropertySignature" {
		return false
	}
	if isKeywordProperty(n) {
		return true
	}
	if next == nil {
		return false
	}
	if next.Type == "TSCallSignatureDeclaration" {
		if n.Type == "TSPropertySignature" && n.N("typeAnnotation") != nil {
			return false
		}
		return true
	}
	return false
}

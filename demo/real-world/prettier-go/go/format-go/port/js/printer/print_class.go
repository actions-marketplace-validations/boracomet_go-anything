// Port of Prettier 3.10.1 src/language-js/print/class.js and
// src/utilities/create-group-id-mapper.js (getHeritageGroupId).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

var isInterface = typeCheck("TSInterfaceDeclaration", "DeclareInterface", "InterfaceDeclaration", "InterfaceTypeAnnotation")

// getHeritageGroupId is createGroupIdMapper("heritageGroup"): one id per node, kept on the
// node.
func getHeritageGroupId(n *ast.Node) *doc.GroupID {
	if v, ok := n.Get("$heritageGroupId"); ok {
		if id, ok := v.(*doc.GroupID); ok {
			return id
		}
	}
	id := doc.NewID("heritageGroup")
	n.Set("$heritageGroupId", id)
	return id
}

// printClass is printClass (ClassDeclaration, ClassExpression, TSInterfaceDeclaration).
func (p *printer) printClass() D {
	d := p.printClassWithoutDecorators()
	n := p.path.Node()
	if n.Type == "ClassExpression" && len(n.L("decorators")) > 0 {
		decoratorsDoc := p.printDecorators()
		if p.needsParens() {
			return []D{doc.IndentB([]D{doc.Softline, decoratorsDoc, d}), doc.Softline}
		}
		return []D{decoratorsDoc, d}
	}
	return d
}

func (p *printer) printClassWithoutDecorators() D {
	n := p.path.Node()
	switch n.Type {
	case "ClassDeclaration", "ClassExpression", "TSInterfaceDeclaration":
	default:
		p.unsupported("printClass on %s", n.Type)
	}
	isPrintingInterface := isInterface(n)
	keyword := "class"
	if isPrintingInterface {
		keyword = "interface"
	}

	parts := []D{p.printDeclareToken(), printAbstractToken(n), keyword}

	groupMode := p.shouldPrintClassInGroupMode()

	var partsGroup, extendsParts []D

	if n.Type != "InterfaceTypeAnnotation" {
		if n.N("id") != nil {
			partsGroup = append(partsGroup, " ")
		}
		for _, property := range []string{"id", "typeParameters"} {
			if n.N(property) != nil {
				var leading, trailing D
				p.path.Do(func() { leading, trailing = p.printCommentsSeparately(nil) }, property)
				partsGroup = append(partsGroup, leading, p.print(property), doc.IndentB(trailing))
			}
		}
	}

	if sc := n.N("superClass"); sc != nil {
		printed := []D{p.printSuperClass()}
		if n.N("superTypeArguments") != nil {
			printed = append(printed, p.print("superTypeArguments"))
		}
		var inner D
		if isJsxElement(sc) && !hasNodeIgnoreComment(sc) {
			inner = printed
		} else {
			inner = p.path.Call(func() any { return p.printComments(printed) }, "superClass")
		}
		printedExt := []D{"extends ", inner}
		if groupMode {
			extendsParts = append(extendsParts, doc.LineD, doc.GroupB(printedExt))
		} else {
			extendsParts = append(extendsParts, " ", printedExt)
		}
	} else {
		extendsParts = append(extendsParts, p.printHeritageClauses("extends"))
	}

	extendsParts = append(extendsParts, p.printHeritageClauses("mixins"), p.printHeritageClauses("implements"))

	var heritageGroupID *doc.GroupID
	if groupMode {
		heritageGroupID = getHeritageGroupId(n)
		g := append(append([]D{}, partsGroup...), doc.IndentB(extendsParts))
		parts = append(parts, doc.GroupOpts(g, false, heritageGroupID))
	} else {
		parts = append(parts, partsGroup...)
		parts = append(parts, extendsParts...)
	}

	if !isPrintingInterface && groupMode && isNonEmptyClassBody(n.N("body")) {
		parts = append(parts, doc.IfBreakID(doc.Hardline, " ", heritageGroupID))
	} else {
		parts = append(parts, " ")
	}

	parts = append(parts, p.print("body"))
	return parts
}

func hasMultipleHeritage(n *ast.Node) bool {
	count := 0
	if n.N("superClass") != nil {
		count = 1
	}
	for _, listName := range []string{"extends", "mixins", "implements"} {
		if v, ok := n.Get(listName); ok {
			if l, ok := v.([]*ast.Node); ok {
				count += len(l)
			}
		}
		if count > 1 {
			return true
		}
	}
	return count > 1
}

func (p *printer) shouldPrintClassInGroupMode() bool {
	n := p.path.Node()
	if hasComment(n.N("id"), cfTrailing) ||
		hasComment(n.N("typeParameters"), cfTrailing) ||
		hasComment(n.N("superClass"), 0) ||
		hasMultipleHeritage(n) {
		return true
	}
	if n.N("superClass") != nil {
		if p.path.Parent().Type == "AssignmentExpression" {
			return false
		}
		return n.N("superTypeArguments") == nil && isMemberExpression(stripChainElementWrappers(n.N("superClass")))
	}

	var heritage *ast.Node
	for _, listName := range []string{"extends", "mixins", "implements"} {
		if l := n.L(listName); len(l) > 0 && l[0] != nil {
			heritage = l[0]
			break
		}
	}
	if heritage == nil {
		return false
	}
	return (heritage.Type == "InterfaceExtends" && heritage.N("id").Type == "QualifiedTypeIdentifier" && heritage.N("typeArguments") == nil) ||
		((heritage.Type == "TSClassImplements" || heritage.Type == "TSInterfaceHeritage") &&
			isMemberExpression(heritage.N("expression")) && heritage.N("typeArguments") == nil)
}

func (p *printer) printHeritageClauses(listName string) D {
	n := p.path.Node()
	if len(n.L(listName)) == 0 {
		return ""
	}
	printedLeadingComments := p.printDanglingComments(danglingOpts{marker: listName})
	heritageClausesDoc := doc.Join([]D{",", doc.LineD}, p.mapPrint(listName))

	if !hasMultipleHeritage(n) {
		printed := []D{listName + " ", printedLeadingComments, heritageClausesDoc}
		if p.shouldPrintClassInGroupMode() {
			return []D{doc.LineD, doc.GroupB(printed)}
		}
		return []D{" ", printed}
	}

	var hl D = printedLeadingComments
	if truthyDoc(printedLeadingComments) {
		hl = doc.Hardline
	}
	return []D{
		doc.LineD,
		printedLeadingComments,
		hl,
		listName,
		doc.GroupB(doc.IndentB([]D{doc.LineD, heritageClausesDoc})),
	}
}

func (p *printer) printSuperClass() D {
	printed := p.print("superClass")
	if p.path.Parent().Type == "AssignmentExpression" {
		return doc.GroupB(doc.IfBreakB([]D{"(", doc.IndentB([]D{doc.Softline, printed}), doc.Softline, ")"}, printed))
	}
	return printed
}

// printClassMethod is printClassMethod (MethodDefinition, TSAbstractMethodDefinition,
// TSDeclareMethod).
func (p *printer) printClassMethod() D {
	n := p.path.Node()
	var parts []D
	if len(n.L("decorators")) > 0 {
		parts = append(parts, p.printClassMemberDecorators())
	}
	parts = append(parts, printTypeScriptAccessibilityToken(n))
	if n.B("static") {
		parts = append(parts, "static ")
	}
	parts = append(parts, printAbstractToken(n))
	if n.B("override") {
		parts = append(parts, "override ")
	}
	parts = append(parts, p.printMethod())
	return parts
}

// printClassProperty is printClassProperty (PropertyDefinition, AccessorProperty,
// TSAbstractPropertyDefinition, TSAbstractAccessorProperty).
func (p *printer) printClassProperty() D {
	n := p.path.Node()
	var parts []D
	if len(n.L("decorators")) > 0 {
		parts = append(parts, p.printClassMemberDecorators())
	}
	parts = append(parts, p.printDeclareToken(), printTypeScriptAccessibilityToken(n))
	if n.B("static") {
		parts = append(parts, "static ")
	}
	parts = append(parts, printAbstractToken(n))
	if n.B("override") {
		parts = append(parts, "override ")
	}
	if n.B("readonly") {
		parts = append(parts, "readonly ")
	}
	if n.N("variance") != nil {
		p.unsupported("flow variance")
	}
	if n.Type == "ClassAccessorProperty" || n.Type == "AccessorProperty" || n.Type == "TSAbstractAccessorProperty" {
		parts = append(parts, "accessor ")
	}
	parts = append(parts,
		p.printKey(),
		p.printOptionalToken(),
		p.printDefiniteToken(),
		p.printTypeAnnotationProperty(""),
	)

	isAbstractProperty := isAbstractPropertyDef(n) || n.Type == "TSAbstractAccessorProperty"
	right := "value"
	if isAbstractProperty {
		right = ""
	}
	return []D{p.printAssignment(D(parts), " =", right), p.printSemicolon()}
}

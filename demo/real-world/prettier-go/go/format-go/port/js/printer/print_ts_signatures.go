// Port of Prettier 3.10.1 src/language-js/print/index-signature.js, method-signature.js and parameter-property.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/doc"

// printIndexSignature is index-signature.js printIndexSignature (TSIndexSignature).
func (p *printer) printIndexSignature() D {
	n := p.path.Node()
	// The TypeScript parser accepts multiple parameters here. If you're
	// using them, it makes sense to have a trailing comma. But if you
	// aren't, this is more like a computed property name than an array.
	// So we leave off the trailing comma when there's just one parameter.
	var trailingComma D = ""
	if len(n.L("parameters")) > 1 {
		trailingComma = p.printTrailingComma("")
	}
	parametersGroup := doc.GroupB([]D{
		doc.IndentB([]D{doc.Softline, doc.Join([]D{", ", doc.Softline}, p.mapPrint("parameters"))}),
		trailingComma,
		doc.Softline,
	})
	isClassMember := p.path.Key() == "body" && p.path.Parent().Type == "ClassBody"
	var static, readonly, params D = "", "", ""
	if isClassMember && n.B("static") {
		static = "static "
	}
	if n.B("readonly") {
		readonly = "readonly "
	}
	if v, ok := n.Get("parameters"); ok && v != nil {
		params = parametersGroup
	}
	return []D{
		doc.GroupB([]D{static, readonly, "[", params, "]", p.printTypeAnnotationProperty("")}),
		p.printClassMemberSemicolon(),
	}
}

// printMethodSignature is method-signature.js printMethodSignature (TSMethodSignature).
func (p *printer) printMethodSignature() D {
	n := p.path.Node()
	kind := ""
	if k := n.S("kind"); k != "" && k != "method" {
		kind = k + " "
	}
	parts := []D{printTypeScriptAccessibilityToken(n), kind, p.printKey(), p.printOptionalToken()}
	parametersDoc := p.printFunctionParameters(false, true)
	returnTypeDoc := p.printTypeAnnotationProperty("returnType")
	if p.shouldGroupFunctionParameters(n, returnTypeDoc) {
		parts = append(parts, doc.GroupB(parametersDoc))
	} else {
		parts = append(parts, parametersDoc)
	}
	if n.N("returnType") != nil {
		parts = append(parts, doc.GroupB(returnTypeDoc))
	}
	return []D{doc.GroupB(parts), p.printClassMemberSemicolon()}
}

// printParameterProperty is parameter-property.js printParameterProperty (TSParameterProperty).
func (p *printer) printParameterProperty() D {
	n := p.path.Node()
	if n.Type != "TSParameterProperty" {
		p.unsupported("flow parameter property")
	}
	parts := []D{p.printDeclareToken(), printTypeScriptAccessibilityToken(n)}
	if n.B("static") {
		parts = append(parts, "static ")
	}
	if n.B("override") {
		parts = append(parts, "override ")
	}
	if n.B("readonly") {
		parts = append(parts, "readonly ")
	}
	if n.N("variance") != nil {
		parts = append(parts, p.print("variance"))
	}
	return append(parts, p.print("parameter"))
}

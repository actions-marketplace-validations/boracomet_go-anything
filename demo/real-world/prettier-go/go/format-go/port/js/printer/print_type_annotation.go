// Port of Prettier 3.10.1 src/language-js/print/type-annotation.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/js/ast"
)

// shouldHugType is type-annotation.js shouldHugType.
func (p *printer) shouldHugType(n *ast.Node) bool {
	if isSimpleType(n) || isObjectType(n) {
		return true
	}
	if isUnionType(n) {
		return shouldHugUnionType(n)
	}
	return false
}

// printTypeAnnotationProperty is type-annotation.js printTypeAnnotationProperty(path, print,
// propertyName); "" is the default "typeAnnotation".
func (p *printer) printTypeAnnotationProperty(propertyName string) D {
	if propertyName == "" {
		propertyName = "typeAnnotation"
	}
	typeAnnotation := p.path.Node().N(propertyName)
	if typeAnnotation == nil {
		return ""
	}
	shouldPrintLeadingSpace := false
	if isTypeAnnotation(typeAnnotation) {
		firstToken := p.path.Call(func() any { return p.getTypeAnnotationFirstToken() }, propertyName).(string)
		if firstToken == "=>" || (firstToken == ":" && hasComment(typeAnnotation, cfLeading)) {
			shouldPrintLeadingSpace = true
		}
	}
	if shouldPrintLeadingSpace {
		return []D{" ", p.print(propertyName)}
	}
	return p.print(propertyName)
}

// getTypeAnnotationFirstToken is type-annotation.js getTypeAnnotationFirstToken. Flow-only
// shapes (TypeAnnotation) never occur in the typescript-estree AST; they are refused.
func (p *printer) getTypeAnnotationFirstToken() string {
	if p.path.Match(
		func(n *ast.Node, _ string, _ int) bool { return n.Type == "TSTypeAnnotation" },
		func(n *ast.Node, key string, _ int) bool {
			return (key == "returnType" || key == "typeAnnotation") && (n.Type == "TSFunctionType" || n.Type == "TSConstructorType")
		},
	) {
		return "=>"
	}
	if p.path.Match(
		func(n *ast.Node, _ string, _ int) bool { return n.Type == "TSTypeAnnotation" },
		func(n *ast.Node, key string, _ int) bool {
			return key == "typeAnnotation" && (n.Type == "TSJSDocNullableType" || n.Type == "TSJSDocNonNullableType" || n.Type == "TSTypePredicate")
		},
	) {
		return ""
	}
	if p.path.Node().Type == "TypeAnnotation" {
		p.unsupported("flow TypeAnnotation")
	}
	return ":"
}

// printTypeAnnotation is type-annotation.js printTypeAnnotation (TSTypeAnnotation).
func (p *printer) printTypeAnnotation() D {
	token := p.getTypeAnnotationFirstToken()
	if token != "" {
		return []D{token, " ", p.print("typeAnnotation")}
	}
	return p.print("typeAnnotation")
}

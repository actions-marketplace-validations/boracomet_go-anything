// Port of Prettier 3.10.1 src/language-js/print/function-type.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/doc"

// printFunctionType is function-type.js printFunctionType (TSFunctionType,
// TSCallSignatureDeclaration, TSConstructorType, TSConstructSignatureDeclaration).
func (p *printer) printFunctionType() D {
	n := p.path.Node()
	parts := []D{printAbstractToken(n)}
	if isConstructorType(n) || n.Type == "TSConstructSignatureDeclaration" {
		parts = append(parts, "new ")
	}
	var parametersDoc D = p.printFunctionParameters(false, true)

	returnTypeDoc := []D{}
	if n.Type == "FunctionTypeAnnotation" || n.Type == "ConstructorTypeAnnotation" {
		p.unsupported("flow function type")
	} else {
		returnTypeDoc = append(returnTypeDoc, p.printTypeAnnotationProperty("returnType"))
	}

	if p.shouldGroupFunctionParameters(n, returnTypeDoc) {
		parametersDoc = doc.GroupB(parametersDoc)
	}
	parts = append(parts, parametersDoc, returnTypeDoc)

	var semi D = ""
	if n.Type == "TSConstructSignatureDeclaration" || n.Type == "TSCallSignatureDeclaration" {
		semi = p.printClassMemberSemicolon()
	}
	return []D{doc.GroupB(parts), semi}
}

// Port of Prettier 3.10.1 src/language-js/print/array-type.js, infer-type.js, type-query.js, rest-type.js, non-null-expression.js,
// js-doc-type.js, namespace-export-declaration.js, export-assignment.js and
// import-equals-declaration.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printArrayType is array-type.js printArrayType.
func (p *printer) printArrayType() D {
	return []D{p.print("elementType"), "[]"}
}

// printInferType is infer-type.js printInferType.
func (p *printer) printInferType() D {
	return []D{"infer ", p.print("typeParameter")}
}

// printTypeQuery is type-query.js printTypeQuery (TSTypeQuery).
func (p *printer) printTypeQuery() D {
	n := p.path.Node()
	argumentPropertyName := "argument"
	if n.Type == "TSTypeQuery" {
		argumentPropertyName = "exprName"
	}
	return []D{"typeof ", p.print(argumentPropertyName), p.print("typeArguments")}
}

// printRestType is rest-type.js printRestType (TSRestType).
func (p *printer) printRestType() D {
	n := p.path.Node()
	if n.Type == "TupleTypeSpreadElement" {
		p.unsupported("flow tuple spread")
	}
	return []D{"...", p.print("typeAnnotation")}
}

// printNonNullExpression is non-null-expression.js printNonNullExpression.
func (p *printer) printNonNullExpression() D {
	return []D{p.print("expression"), "!"}
}

// printJSDocType is js-doc-type.js printJSDocType.
func (p *printer) printJSDocType(token string) D {
	n := p.path.Node()
	if n.B("postfix") {
		return []D{"", p.printTypeAnnotationProperty(""), token}
	}
	return []D{token, p.printTypeAnnotationProperty(""), ""}
}

// printNamespaceExportDeclaration is namespace-export-declaration.js.
func (p *printer) printNamespaceExportDeclaration() D {
	return []D{"export as namespace ", p.print("id"), p.printSemicolon()}
}

// printExportAssignment is export-assignment.js printExportAssignment.
func (p *printer) printExportAssignment() D {
	var semi D = p.printSemicolon()
	if p.path.Node().N("expression").Type == "DeclareFunction" {
		semi = ""
	}
	return []D{"export = ", p.print("expression"), semi}
}

// printImportEqualsDeclaration is import-equals-declaration.js printImportEqualsDeclaration.
func (p *printer) printImportEqualsDeclaration() D {
	n := p.path.Node()
	var exp D = ""
	if n.Type == "ImportEqualsDeclaration" && n.B("isExport") {
		exp = "export "
	}
	return []D{exp, "import ", p.printImportKind(n, false), p.print("id"), " = ", p.print("moduleReference"), p.printSemicolon()}
}

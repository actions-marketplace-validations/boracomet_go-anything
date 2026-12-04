// Port of Prettier 3.10.1 src/language-js/print/typescript.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
)

// printTypescript is typescript.js printTypescript; false for nodes it does not handle
// (JavaScript's undefined).
func (p *printer) printTypescript(args *printArgs) (D, bool) {
	n := p.path.Node()

	// TypeScript nodes always starts with `TS`
	if !strings.HasPrefix(n.Type, "TS") {
		return nil, false
	}

	if isTsKeywordType(n) {
		// TS keyword types stars with `TS`, ends with `Keyword`
		return strings.ToLower(n.Type[2 : len(n.Type)-7]), true
	}

	switch n.Type {
	case "TSThisType":
		return "this", true
	case "TSTypeAssertion":
		return p.printTypeAssertion(), true
	case "TSDeclareFunction":
		return p.printFunction(nil), true
	case "TSExportAssignment":
		return p.printExportAssignment(), true
	case "TSModuleBlock":
		return p.printBlock(), true
	case "TSInterfaceBody", "TSTypeLiteral":
		return p.printClassBody(), true
	case "TSTypeAliasDeclaration":
		return p.printTypeAlias(), true
	case "TSQualifiedName":
		return []D{p.print("left"), ".", p.print("right")}, true
	case "TSAbstractMethodDefinition", "TSDeclareMethod":
		return p.printClassMethod(), true
	case "TSAbstractAccessorProperty", "TSAbstractPropertyDefinition":
		return p.printClassProperty(), true
	case "TSInterfaceHeritage", "TSClassImplements", "TSInstantiationExpression":
		return []D{p.print("expression"), p.print("typeArguments")}, true
	case "TSTemplateLiteralType":
		return p.printTemplateLiteral(), true
	case "TSNamedTupleMember":
		return p.printNamedTupleMember(), true
	case "TSRestType":
		return p.printRestType(), true
	case "TSOptionalType":
		return []D{p.print("typeAnnotation"), "?"}, true
	case "TSInterfaceDeclaration":
		return p.printClass(), true
	case "TSTypeParameterDeclaration", "TSTypeParameterInstantiation":
		return p.printTypeParameters("params"), true
	case "TSTypeParameter":
		return p.printTypeParameter(), true
	case "TSAsExpression", "TSSatisfiesExpression":
		return p.printBinaryCastExpression(), true
	case "TSArrayType":
		return p.printArrayType(), true
	case "TSPropertySignature":
		var readonly D = ""
		if n.B("readonly") {
			readonly = "readonly "
		}
		return []D{
			doc.GroupB([]D{
				readonly,
				p.printKey(),
				p.printOptionalToken(),
				p.printTypeAnnotationProperty(""),
			}),
			p.printClassMemberSemicolon(),
		}, true
	case "TSParameterProperty":
		return p.printParameterProperty(), true
	case "TSTypeQuery":
		return p.printTypeQuery(), true
	case "TSIndexSignature":
		return p.printIndexSignature(), true
	case "TSTypePredicate":
		return p.printTypePredicate(), true
	case "TSNonNullExpression":
		return p.printNonNullExpression(), true
	case "TSImportType":
		var qualifier D = ""
		if n.N("qualifier") != nil {
			qualifier = []D{".", p.print("qualifier")}
		}
		return []D{
			p.printCallExpression(),
			qualifier,
			p.printTypeParameters("typeArguments"),
		}, true
	case "TSLiteralType":
		return p.print("literal"), true
	case "TSIndexedAccessType":
		return p.printIndexedAccessType(), true
	case "TSTypeOperator":
		return []D{n.S("operator"), " ", p.print("typeAnnotation")}, true
	case "TSMappedType":
		return p.printTypeScriptMappedType(), true
	case "TSMethodSignature":
		return p.printMethodSignature(), true
	case "TSNamespaceExportDeclaration":
		return p.printNamespaceExportDeclaration(), true
	case "TSEnumDeclaration":
		return p.printEnumDeclaration(), true
	case "TSEnumBody":
		return p.printObject(), true
	case "TSEnumMember":
		return p.printEnumMember(), true
	case "TSImportEqualsDeclaration":
		return p.printImportEqualsDeclaration(), true
	case "TSExternalModuleReference":
		return p.printCallExpression(), true
	case "TSModuleDeclaration":
		return p.printModuleDeclaration(), true
	case "TSConditionalType":
		return p.printTernary(nil), true
	case "TSInferType":
		return p.printInferType(), true
	case "TSIntersectionType":
		return p.printIntersectionType(), true
	case "TSUnionType":
		return p.printUnionType(args), true
	case "TSFunctionType", "TSCallSignatureDeclaration", "TSConstructorType", "TSConstructSignatureDeclaration":
		return p.printFunctionType(), true
	case "TSTupleType":
		return p.printArray(), true
	case "TSTypeReference":
		return []D{p.print("typeName"), p.printTypeParameters("typeArguments")}, true
	case "TSTypeAnnotation":
		return p.printTypeAnnotation(), true
	case "TSEmptyBodyFunctionExpression":
		return p.printMethodValue(), true

	// These are not valid TypeScript. Printing them just for the sake of error recovery.
	case "TSJSDocAllType":
		return "*", true
	case "TSJSDocUnknownType":
		return "?", true
	case "TSJSDocNullableType":
		return p.printJSDocType("?"), true
	case "TSJSDocNonNullableType":
		return p.printJSDocType("!"), true
	}
	p.unsupported("unexpected TypeScript node %s", n.Type)
	return nil, false
}

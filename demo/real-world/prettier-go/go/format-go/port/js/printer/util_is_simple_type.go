// Port of Prettier 3.10.1 src/language-js/utilities/is-simple-type.js, is-ts-keyword-type.js,
// is-flow-keyword-type.js and is-simple-type-annotation.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/js/ast"
)

// isTsKeywordType is is-ts-keyword-type.js.
func isTsKeywordType(n *ast.Node) bool {
	return strings.HasPrefix(n.Type, "TS") && strings.HasSuffix(n.Type, "Keyword")
}

var isFlowKeywordType = typeCheck("AnyTypeAnnotation", "ThisTypeAnnotation", "NumberTypeAnnotation",
	"VoidTypeAnnotation", "BooleanTypeAnnotation", "BigIntTypeAnnotation", "SymbolTypeAnnotation",
	"StringTypeAnnotation", "NeverTypeAnnotation", "UndefinedTypeAnnotation", "UnknownTypeAnnotation",
	"EmptyTypeAnnotation", "MixedTypeAnnotation")

var isSimpleTypeAnnotation = typeCheck("TSThisType", "NullLiteralTypeAnnotation",
	"BooleanLiteralTypeAnnotation", "StringLiteralTypeAnnotation", "BigIntLiteralTypeAnnotation",
	"NumberLiteralTypeAnnotation", "TSLiteralType", "TSTemplateLiteralType", "TemplateLiteralTypeAnnotation")

// isSimpleType is is-simple-type.js.
func isSimpleType(n *ast.Node) bool {
	if n == nil {
		return false
	}
	return isTsKeywordType(n) || isFlowKeywordType(n) || isSimpleTypeAnnotation(n) ||
		((n.Type == "GenericTypeAnnotation" || n.Type == "TSTypeReference") && n.N("typeArguments") == nil)
}

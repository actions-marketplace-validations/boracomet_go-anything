// Port of Prettier 3.10.1 src/language-js/utilities/node-types.js, literal.js,
// create-type-check-function.js, get-raw.js, is-signed-numeric-literal.js, get-precedence.js,
// should-flatten.js, is-bitwise-operator.js, is-memberish.js, is-object-property.js,
// is-method.js, function-parameters.js, comment-types.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

func typeCheck(types ...string) func(*ast.Node) bool {
	set := map[string]bool{}
	for _, t := range types {
		set[t] = true
	}
	return func(n *ast.Node) bool { return n != nil && set[n.Type] }
}

var (
	isBinaryCastExpression = typeCheck("TSAsExpression", "TSSatisfiesExpression", "AsExpression", "AsConstExpression", "SatisfiesExpression")
	isSatisfiesExpression  = typeCheck("SatisfiesExpression", "TSSatisfiesExpression")
	isUnionType            = typeCheck("TSUnionType", "UnionTypeAnnotation")
	isIntersectionType     = typeCheck("TSIntersectionType", "IntersectionTypeAnnotation")
	isTupleType            = typeCheck("TupleTypeAnnotation", "TSTupleType")
	isConditionalType      = typeCheck("TSConditionalType", "ConditionalTypeAnnotation")
	isTemplateLiteralType  = typeCheck("TSTemplateLiteralType", "TemplateLiteralTypeAnnotation")
	isImportType           = typeCheck("TSImportType", "ImportType")
	isExternalModuleRef    = typeCheck("TSExternalModuleReference", "ExternalModuleReference")
	isTypeAlias            = typeCheck("TSTypeAliasDeclaration", "TypeAlias")
	isReturnOrThrowStmt    = typeCheck("ReturnStatement", "ThrowStatement")
	isUnaryLikeNode        = typeCheck("ReturnStatement", "ThrowStatement", "YieldExpression", "UnaryExpression")
	isExportDeclaration    = typeCheck("ExportDefaultDeclaration", "DeclareExportDeclaration", "ExportNamedDeclaration", "ExportAllDeclaration", "DeclareExportAllDeclaration")
	isExportAssignment     = typeCheck("TSExportAssignment", "ExportAssignment")
	isAbstractMethodDef    = typeCheck("AbstractMethodDefinition", "TSAbstractMethodDefinition")
	isAbstractPropertyDef  = typeCheck("AbstractPropertyDefinition", "TSAbstractPropertyDefinition")
	isParameterProperty    = typeCheck("TSParameterProperty", "ParameterProperty")
	isNonNullExpression    = typeCheck("TSNonNullExpression", "NonNullExpression")
	isArrayExpression      = typeCheck("ArrayExpression")
	isObjectExpression     = typeCheck("ObjectExpression")
	isLiteral              = typeCheck("Literal", "BooleanLiteral", "BigIntLiteral", "DirectiveLiteral", "NullLiteral", "NumericLiteral", "RegExpLiteral", "StringLiteral")
	isObjectType           = typeCheck("ObjectTypeAnnotation", "TSTypeLiteral", "TSMappedType")
	isFunctionOrArrowExpr  = typeCheck("FunctionExpression", "ArrowFunctionExpression")
	isJsxElement           = typeCheck("JSXElement", "JSXFragment")
	isBinaryish            = typeCheck("BinaryExpression", "LogicalExpression", "NGPipeExpression")
	isCallExpression       = typeCheck("CallExpression", "OptionalCallExpression")
	isMemberExpression     = typeCheck("MemberExpression", "OptionalMemberExpression")
	isCallOrNewExpression  = typeCheck("CallExpression", "OptionalCallExpression", "NewExpression")
	isCallLikeExpression   = typeCheck("CallExpression", "OptionalCallExpression", "NewExpression", "ImportExpression")
	isChainElementWrapper  = typeCheck("ChainExpression", "TSNonNullExpression", "NonNullExpression")
	isArrayType            = typeCheck("TSArrayType", "ArrayTypeAnnotation")
	isTypeParameterInst    = typeCheck("TSTypeParameterInstantiation", "TypeParameterInstantiation")
	isTypeAnnotation       = typeCheck("TSTypeAnnotation", "TypeAnnotation")
	isModuleDeclaration    = typeCheck("TSModuleDeclaration", "DeclareModule", "DeclareNamespace")
	isConstructorType      = typeCheck("TSConstructorType", "ConstructorTypeAnnotation")
	isClass                = typeCheck("ClassDeclaration", "ClassExpression")
	isNamespaceSpecifier   = typeCheck("ImportNamespaceSpecifier", "ExportNamespaceSpecifier")
	isEnumDeclaration      = typeCheck("TSEnumDeclaration", "EnumDeclaration", "DeclareEnum")
	isEnumBody             = typeCheck("TSEnumBody", "EnumBody")
	isBlockCommentNode     = typeCheck("Block", "CommentBlock", "MultiLine")
	isLineCommentNode      = typeCheck("Line", "CommentLine", "SingleLine", "HashbangComment", "HTMLOpen", "HTMLClose", "Hashbang", "InterpreterDirective")
)

func isOptionalTupleMember(n *ast.Node) bool {
	return n != nil && (n.Type == "TSOptionalType" || (n.Type == "TupleTypeElement" && n.B("optional")))
}

func isBigIntLiteral(n *ast.Node) bool {
	return n != nil && (n.Type == "BigIntLiteral" || (n.Type == "Literal" && n.S("bigint") != ""))
}

func isBooleanLiteral(n *ast.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "BooleanLiteral" {
		return true
	}
	v, _ := n.Get("value")
	_, ok := v.(bool)
	return n.Type == "Literal" && ok
}

func isNumericLiteral(n *ast.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "NumericLiteral" {
		return true
	}
	v, _ := n.Get("value")
	_, ok := v.(float64)
	return n.Type == "Literal" && ok
}

func isRegExpLiteral(n *ast.Node) bool {
	return n != nil && (n.Type == "RegExpLiteral" || (n.Type == "Literal" && n.Has("regex") && n.N("regex") != nil))
}

func isStringLiteral(n *ast.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "StringLiteral" {
		return true
	}
	v, _ := n.Get("value")
	_, ok := v.(string)
	return n.Type == "Literal" && ok
}

func isNullLiteral(n *ast.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "NullLiteral" {
		return true
	}
	if n.Type != "Literal" {
		return false
	}
	v, ok := n.Get("value")
	return ok && v == nil && !n.Has("regex") && n.S("bigint") == ""
}

// getRaw is get-raw.js.
func getRaw(n *ast.Node) string {
	if e := n.N("extra"); e != nil && e.Has("raw") {
		return e.S("raw")
	}
	return n.S("raw")
}

func isSignedNumericLiteral(n *ast.Node) bool {
	return n.Type == "UnaryExpression" && (n.S("operator") == "+" || n.S("operator") == "-") && isNumericLiteral(n.N("argument"))
}

var precedence = func() map[string]int {
	m := map[string]int{}
	for i, ops := range [][]string{{"|>"}, {"??"}, {"||"}, {"&&"}, {"|"}, {"^"}, {"&"},
		{"==", "===", "!=", "!=="}, {"<", ">", "<=", ">=", "in", "instanceof"},
		{">>", "<<", ">>>"}, {"+", "-"}, {"*", "/", "%"}, {"**"}} {
		for _, o := range ops {
			m[o] = i
		}
	}
	return m
}()

// getPrecedence is get-precedence.js (-1 when unknown: undefined).
func getPrecedence(op string) int {
	if p, ok := precedence[op]; ok {
		return p
	}
	return -1
}

var (
	equalityOperators       = map[string]bool{"==": true, "!=": true, "===": true, "!==": true}
	multiplicativeOperators = map[string]bool{"*": true, "/": true, "%": true}
	bitshiftOperators       = map[string]bool{">>": true, ">>>": true, "<<": true}
)

// shouldFlatten is should-flatten.js.
func shouldFlatten(parentOp, nodeOp string) bool {
	if getPrecedence(nodeOp) != getPrecedence(parentOp) {
		return false
	}
	if parentOp == "**" {
		return false
	}
	if equalityOperators[parentOp] && equalityOperators[nodeOp] {
		return false
	}
	if (nodeOp == "%" && multiplicativeOperators[parentOp]) || (parentOp == "%" && multiplicativeOperators[nodeOp]) {
		return false
	}
	if nodeOp != parentOp && multiplicativeOperators[nodeOp] && multiplicativeOperators[parentOp] {
		return false
	}
	if bitshiftOperators[parentOp] && bitshiftOperators[nodeOp] {
		return false
	}
	if parentOp == ">" && nodeOp == "<" {
		return false
	}
	return true
}

func isBitwiseOperator(op string) bool {
	return bitshiftOperators[op] || op == "|" || op == "^" || op == "&"
}

func isMemberish(n *ast.Node) bool {
	return isMemberExpression(n) || (n.Type == "BindExpression" && n.N("object") != nil)
}

func isMethod(n *ast.Node) bool {
	return (n.B("method") && n.S("kind") == "init") || n.S("kind") == "get" || n.S("kind") == "set"
}

func isObjectProperty(n *ast.Node) bool {
	return n != nil && (n.Type == "ObjectProperty" || (n.Type == "Property" && !isMethod(n)))
}

// getFunctionParameters is function-parameters.js.
func getFunctionParameters(n *ast.Node) []*ast.Node {
	var out []*ast.Node
	if t := n.N("this"); t != nil {
		out = append(out, t)
	}
	out = append(out, n.L("params")...)
	if r := n.N("rest"); r != nil {
		out = append(out, r)
	}
	return out
}

// iterateFunctionParametersPath is function-parameters.js.
func iterateFunctionParametersPath(path *AstPath, fn func(i int)) {
	n := path.Node()
	idx := 0
	cb := func() { fn(idx); idx++ }
	if n.N("this") != nil {
		path.Do(cb, "this")
	}
	path.Each(func(int) { cb() }, "params")
	if n.N("rest") != nil {
		path.Do(cb, "rest")
	}
}

func hasRestParameter(n *ast.Node) bool {
	if n.N("rest") != nil {
		return true
	}
	ps := getFunctionParameters(n)
	return len(ps) > 0 && ps[len(ps)-1] != nil && ps[len(ps)-1].Type == "RestElement"
}

func isNonEmptyArray(l []*ast.Node) bool { return len(l) > 0 }

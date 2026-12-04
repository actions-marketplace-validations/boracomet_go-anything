// Port of Prettier 3.10.1 src/language-js/print/assignment.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printAssignment is printAssignment(path, options, print, leftDoc, operator,
// rightPropertyName); "" for rightPropertyName is JS's undefined.
func (p *printer) printAssignment(leftDoc D, operator D, rightPropertyName string) D {
	layout := p.chooseLayout(leftDoc, rightPropertyName)

	var rightDoc D = ""
	if rightPropertyName != "" {
		rightDoc = p.printWith(&printArgs{assignmentLayout: layout}, rightPropertyName)
	}

	switch layout {
	// First break after operator, then the sides are broken independently on their own lines
	case "break-after-operator":
		return doc.GroupB([]D{doc.GroupB(leftDoc), operator, doc.GroupB(doc.IndentB([]D{doc.LineD, rightDoc}))})

	// First break right-hand side, then left-hand side
	case "never-break-after-operator":
		return doc.GroupB([]D{doc.GroupB(leftDoc), operator, " ", rightDoc})

	// First break right-hand side, then after operator
	case "fluid":
		groupID := doc.NewID("assignment")
		return doc.GroupB([]D{
			doc.GroupB(leftDoc),
			operator,
			doc.GroupOpts(doc.IndentB(doc.LineD), false, groupID),
			doc.LineSuffixBoundary,
			doc.IndentIfBreakB(rightDoc, groupID, false),
		})

	case "break-lhs":
		return doc.GroupB([]D{leftDoc, operator, " ", doc.GroupB(rightDoc)})

	// Parts of assignment chains aren't wrapped in groups.
	// Once one of them breaks, the chain breaks too.
	case "chain":
		return []D{doc.GroupB(leftDoc), operator, doc.LineD, rightDoc}

	case "chain-tail":
		return []D{doc.GroupB(leftDoc), operator, doc.IndentB([]D{doc.LineD, rightDoc})}

	case "chain-tail-arrow-chain":
		return []D{doc.GroupB(leftDoc), operator, rightDoc}

	case "only-left":
		return leftDoc
	}
	return nil
}

func (p *printer) printAssignmentExpression() D {
	n := p.path.Node()
	return p.printAssignment(p.print("left"), []D{" ", n.S("operator")}, "right")
}

func (p *printer) printVariableDeclarator() D {
	return p.printAssignment(p.print("id"), " =", "init")
}

func (p *printer) chooseLayout(leftDoc D, rightPropertyName string) string {
	n := p.path.Node()
	var rightNode *ast.Node
	if rightPropertyName != "" {
		rightNode = n.N(rightPropertyName)
	}

	if rightNode == nil {
		return "only-left"
	}

	// Short assignment chains (only 2 segments) are NOT formatted as chains.
	//   1) a = b = c; (expression statements)
	//   2) var/let/const a = b = c;

	isTail := !isAssignment(rightNode)
	shouldUseChainFormatting := p.path.Match(
		func(n *ast.Node, _ string, _ int) bool { return isAssignment(n) },
		func(n *ast.Node, _ string, _ int) bool { return isAssignmentOrVariableDeclarator(n) },
		func(n *ast.Node, _ string, _ int) bool {
			return !isTail || (n.Type != "ExpressionStatement" && n.Type != "VariableDeclaration")
		},
	)
	if shouldUseChainFormatting {
		if !isTail {
			return "chain"
		}
		if rightNode.Type == "ArrowFunctionExpression" && rightNode.N("body").Type == "ArrowFunctionExpression" {
			return "chain-tail-arrow-chain"
		}
		return "chain-tail"
	}
	isHeadOfLongChain := !isTail && isAssignment(rightNode.N("right"))

	if isHeadOfLongChain ||
		(isUnionType(rightNode) && !shouldHugUnionType(rightNode)) ||
		p.hasLeadingOwnLineComment(rightNode) ||
		hasComment(rightNode, cfLeading, isIndentableBlockComment) {
		return "break-after-operator"
	}

	if n.Type == "ImportAttribute" ||
		(rightNode.Type == "CallExpression" && rightNode.N("callee").S("name") == "require") ||
		// do not put values on a separate line from the key in JSON
		p.path.Root().Type == "JsonRoot" {
		return "never-break-after-operator"
	}

	canBreakLeftDoc := doc.CanBreak(leftDoc)

	if isComplexDestructuring(n) ||
		hasComplexTypeAnnotation(n) ||
		(p.isArrowFunctionVariableDeclarator(n) && canBreakLeftDoc) {
		return "break-lhs"
	}

	// wrapping object properties with very short keys usually doesn't add much value
	hasShortKey := p.isObjectPropertyWithShortKey(n, leftDoc)

	if p.path.Call(func() any { return p.shouldBreakAfterOperator(hasShortKey) }, rightPropertyName).(bool) {
		return "break-after-operator"
	}

	if isComplexTypeAliasParams(n) {
		return "break-lhs"
	}

	if !canBreakLeftDoc &&
		(hasShortKey ||
			rightNode.Type == "TemplateLiteral" ||
			rightNode.Type == "TaggedTemplateExpression" ||
			isBooleanLiteral(rightNode) ||
			isNumericLiteral(rightNode) ||
			rightNode.Type == "ClassExpression") {
		return "never-break-after-operator"
	}

	return "fluid"
}

func (p *printer) shouldBreakAfterOperator(hasShortKey bool) bool {
	rightNode := p.path.Node()

	if isBinaryish(rightNode) && !p.shouldInlineLogicalExpression(rightNode) {
		return true
	}

	switch rightNode.Type {
	case "StringLiteralTypeAnnotation", "SequenceExpression":
		return true
	case "TSConditionalType", "ConditionalTypeAnnotation":
		if !p.o.ExperimentalTernaries && !shouldBreakBeforeConditionalType(rightNode) {
			break
		}
		return true
	case "ConditionalExpression":
		if !p.o.ExperimentalTernaries {
			test := rightNode.N("test")
			return isBinaryish(test) && !p.shouldInlineLogicalExpression(test)
		}
		return rightNode.N("consequent").Type == "ConditionalExpression" ||
			rightNode.N("alternate").Type == "ConditionalExpression"
	case "ClassExpression":
		return isNonEmptyArray(rightNode.L("decorators"))
	}

	if hasShortKey {
		return false
	}

	node := rightNode
	var propertiesForPath []any
	for {
		if node.Type == "UnaryExpression" || node.Type == "AwaitExpression" ||
			(node.Type == "YieldExpression" && node.N("argument") != nil) {
			node = node.N("argument")
			propertiesForPath = append(propertiesForPath, "argument")
		} else if isNonNullExpression(node) {
			node = node.N("expression")
			propertiesForPath = append(propertiesForPath, "expression")
		} else {
			break
		}
	}
	if isStringLiteral(node) {
		return true
	}
	var poorly bool
	if len(propertiesForPath) == 0 {
		poorly = p.isPoorlyBreakableMemberOrCallChain(false)
	} else {
		poorly = p.path.Call(func() any { return p.isPoorlyBreakableMemberOrCallChain(false) }, propertiesForPath...).(bool)
	}
	return poorly
}

// prefer to break destructuring assignment
// if it includes default values or non-shorthand properties
func isComplexDestructuring(n *ast.Node) bool {
	if isAssignmentOrVariableDeclarator(n) {
		leftNode := n.N("left")
		if leftNode == nil {
			leftNode = n.N("id")
		}
		if leftNode.Type != "ObjectPattern" {
			return false
		}
		props := leftNode.L("properties")
		if len(props) <= 2 {
			return false
		}
		for _, property := range props {
			if isObjectProperty(property) &&
				(!property.B("shorthand") || (property.N("value") != nil && property.N("value").Type == "AssignmentPattern")) {
				return true
			}
		}
	}
	return false
}

func isAssignment(n *ast.Node) bool {
	return n != nil && n.Type == "AssignmentExpression"
}

func isAssignmentOrVariableDeclarator(n *ast.Node) bool {
	return isAssignment(n) || (n != nil && n.Type == "VariableDeclarator")
}

func isComplexTypeAliasParams(n *ast.Node) bool {
	typeParams := getTypeParametersFromTypeAlias(n)
	if isNonEmptyArray(typeParams) {
		constraintPropertyName := "bound"
		if n.Type == "TSTypeAliasDeclaration" {
			constraintPropertyName = "constraint"
		}
		if len(typeParams) > 1 {
			for _, param := range typeParams {
				if param.N(constraintPropertyName) != nil || param.N("default") != nil {
					return true
				}
			}
		}
	}
	return false
}

func getTypeParametersFromTypeAlias(n *ast.Node) []*ast.Node {
	if isTypeAlias(n) {
		if tp := n.N("typeParameters"); tp != nil {
			return tp.L("params")
		}
	}
	return nil
}

func hasComplexTypeAnnotation(n *ast.Node) bool {
	if n.Type != "VariableDeclarator" {
		return false
	}
	typeAnnotation := n.N("id").N("typeAnnotation")
	if typeAnnotation == nil || typeAnnotation.N("typeAnnotation") == nil {
		return false
	}
	typeParams := getTypeParametersFromTypeReference(typeAnnotation.N("typeAnnotation"))
	if !isNonEmptyArray(typeParams) || len(typeParams) <= 1 {
		return false
	}
	for _, param := range typeParams {
		if isNonEmptyArray(getTypeParametersFromTypeReference(param)) || param.Type == "TSConditionalType" {
			return true
		}
	}
	return false
}

func (p *printer) isArrowFunctionVariableDeclarator(n *ast.Node) bool {
	return n.Type == "VariableDeclarator" && n.N("init") != nil && n.N("init").Type == "ArrowFunctionExpression"
}

func getTypeParametersFromTypeReference(n *ast.Node) []*ast.Node {
	var typeArguments *ast.Node
	switch n.Type {
	case "GenericTypeAnnotation", "TSTypeReference":
		typeArguments = n.N("typeArguments")
	}
	if typeArguments == nil {
		return nil
	}
	return typeArguments.L("params")
}

// isPoorlyBreakableMemberOrCallChain: a chain with no calls at all or whose calls are all
// without arguments or with lone short arguments, excluding chains printed by printMemberChain.
func (p *printer) isPoorlyBreakableMemberOrCallChain(deep bool) bool {
	n := p.path.Node()
	goDeeper := func() any { return p.isPoorlyBreakableMemberOrCallChain(true) }

	if isChainElementWrapper(n) {
		return p.path.Call(goDeeper, "expression").(bool)
	}

	if isCallExpression(n) {
		d := p.printCallExpression()
		if doc.LabelOf(d) == "member-chain" {
			return false
		}

		args := getCallArguments(n)
		isPoorlyBreakableCall := len(args) == 0 ||
			(len(args) == 1 && isLoneShortArgument(args[0], p.o.PrintWidth, p.o.SingleQuote))
		if !isPoorlyBreakableCall {
			return false
		}

		if p.isCallExpressionWithComplexTypeArguments(n) {
			return false
		}

		return p.path.Call(goDeeper, "callee").(bool)
	}

	if isMemberExpression(n) {
		return p.path.Call(goDeeper, "object").(bool)
	}

	return deep && (n.Type == "Identifier" || n.Type == "ThisExpression")
}

func (p *printer) isObjectPropertyWithShortKey(n *ast.Node, keyDoc D) bool {
	if !isObjectProperty(n) {
		return false
	}
	keyDoc = doc.CleanDoc(keyDoc)
	const minOverlapForBreak = 3
	s, ok := keyDoc.(string)
	return ok && doc.StringWidth(s) < p.o.TabWidth+minOverlapForBreak
}

func (p *printer) isCallExpressionWithComplexTypeArguments(n *ast.Node) bool {
	var typeArgs []*ast.Node
	if ta := n.N("typeArguments"); ta != nil {
		typeArgs = ta.L("params")
	}
	if isNonEmptyArray(typeArgs) {
		if len(typeArgs) > 1 {
			return true
		}
		if len(typeArgs) == 1 {
			firstArg := typeArgs[0]
			if isUnionType(firstArg) || isIntersectionType(firstArg) ||
				firstArg.Type == "TSTypeLiteral" || firstArg.Type == "ObjectTypeAnnotation" {
				return true
			}
		}
		if doc.WillBreak(p.print("typeArguments")) {
			return true
		}
	}
	return false
}

func isGeneric(n *ast.Node) bool {
	switch n.Type {
	case "FunctionTypeAnnotation", "ConstructorTypeAnnotation", "TSFunctionType", "TSConstructorType":
		return n.N("typeParameters") != nil
	case "GenericTypeAnnotation", "TSTypeReference":
		return n.N("typeArguments") != nil
	}
	return false
}

func shouldBreakBeforeConditionalType(n *ast.Node) bool {
	return isGeneric(n.N("checkType")) || isGeneric(n.N("extendsType"))
}

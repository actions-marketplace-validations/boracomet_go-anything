// Port of Prettier 3.10.1 src/language-js/print/binaryish.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

func (p *printer) isInlineLogicalExpression(n *ast.Node) bool {
	if n.Type != "LogicalExpression" {
		return false
	}
	if !p.shouldInlineLogicalExpression(n) {
		return false
	}
	if isBinaryish(n.N("left")) && shouldFlatten(n.S("operator"), n.N("left").S("operator")) {
		return p.isInlineLogicalExpression(n.N("left"))
	}
	return true
}

// isHackStylePipeline: the `|>` operator is not parsed by typescript-estree; met, it is
// refused.
func (p *printer) isHackStylePipeline() bool {
	n := p.path.Node()
	if n.Type == "BinaryExpression" && n.S("operator") == "|>" {
		p.unsupported("pipeline operator")
	}
	return false
}

// printBinaryishExpression prints BinaryExpression and LogicalExpression (NGPipeExpression is
// Angular only).
func (p *printer) printBinaryishExpression() D {
	path := p.path
	n, parent, grandparent, key := path.Node(), path.Parent(), path.Grandparent(), path.Key()
	if n.Type == "NGPipeExpression" {
		p.unsupported("NGPipeExpression")
	}
	isInsideParenthesis := key != "body" &&
		(parent.Type == "IfStatement" || parent.Type == "WhileStatement" ||
			parent.Type == "SwitchStatement" || parent.Type == "DoWhileStatement")

	parts := p.printBinaryishExpressions(false, isInsideParenthesis)

	//   if (
	//     this.hasPlugin("dynamicImports") && this.lookahead().type === tt.parenLeft
	//   ) {
	//
	// looks super weird, we want to break the children if the parent breaks
	//
	//   if (
	//     this.hasPlugin("dynamicImports") &&
	//     this.lookahead().type === tt.parenLeft
	//   ) {
	if isInsideParenthesis {
		return parts
	}

	if p.isHackStylePipeline() {
		return doc.GroupB(parts)
	}

	// Break between the parens in
	// unaries or in a member or specific call expression, i.e.
	//
	//   (
	//     a &&
	//     b &&
	//     c
	//   ).call()
	if (key == "callee" && isCallOrNewExpression(parent)) ||
		// `UnaryExpression` adds parentheses and indention when argument has comment
		(parent.Type == "UnaryExpression" && !hasComment(n, 0)) ||
		(isMemberExpression(parent) && !parent.B("computed")) {
		return doc.GroupB([]D{doc.IndentB(append([]D{doc.Softline}, parts...)), doc.Softline})
	}

	// Avoid indenting sub-expressions in some cases where the first sub-expression is already
	// indented accordingly. We should indent sub-expressions where the first case isn't indented.
	shouldNotIndent := (key == "argument" && isUnaryLikeNode(parent)) ||
		(parent.Type == "JSXExpressionContainer" && grandparent.Type == "JSXAttribute") ||
		(n.S("operator") != "|" && parent.Type == "JsExpressionRoot") ||
		(n.Type != "NGPipeExpression" &&
			((parent.Type == "NGRoot" && p.o.Parser == "__ng_binding") ||
				(parent.Type == "NGMicrosyntaxExpression" && grandparent.Type == "NGMicrosyntax" &&
					len(grandparent.L("body")) == 1))) ||
		(n == parent.N("body") && parent.Type == "ArrowFunctionExpression") ||
		(n != parent.N("body") && parent.Type == "ForStatement") ||
		(parent.Type == "ConditionalExpression" && !isReturnOrThrowStmt(grandparent) && !isCallOrNewExpression(grandparent)) ||
		parent.Type == "TemplateLiteral" ||
		(key == "arguments" && isBooleanTypeCoercion(parent))

	shouldIndentIfInlining := parent.Type == "AssignmentExpression" ||
		parent.Type == "VariableDeclarator" ||
		parent.Type == "ClassProperty" ||
		parent.Type == "PropertyDefinition" ||
		isAbstractPropertyDef(parent) ||
		parent.Type == "ClassPrivateProperty" ||
		isObjectProperty(parent)

	if shouldNotIndent ||
		p.isInlineLogicalExpression(n) ||
		(!p.shouldInlineLogicalExpression(n) && shouldIndentIfInlining) {
		return doc.GroupB(parts)
	}

	// If the right part is a JSX node, we include it in a separate group to
	// prevent it breaking the whole chain, so we can print the expression like:
	//
	//   foo && bar && (
	//     <Foo>
	//       <Bar />
	//     </Foo>
	//   )

	hasJsx := isJsxElement(n.N("right"))

	firstGroupIndex := -1
	for i, part := range parts {
		if _, ok := part.(*doc.Group); ok {
			firstGroupIndex = i
			break
		}
	}

	// Separate the leftmost expression, possibly with its leading comments.
	headLen := 1
	if firstGroupIndex != -1 {
		headLen = firstGroupIndex + 1
	}
	if headLen > len(parts) {
		headLen = len(parts)
	}
	headParts := parts[:headLen]

	restEnd := len(parts)
	if hasJsx {
		restEnd = len(parts) - 1
	}
	var rest []D
	if restEnd > headLen {
		rest = parts[headLen:restEnd]
	}
	rest = append([]D{}, rest...)

	groupID := doc.NewID("logicalChain")

	chainParts := append(append([]D{}, headParts...), doc.IndentB(rest))
	chain := doc.GroupOpts(chainParts, false, groupID)

	if !hasJsx {
		return chain
	}

	jsxPart := parts[len(parts)-1]
	return doc.GroupB([]D{chain, doc.IndentIfBreakB(jsxPart, groupID, false)})
}

// printBinaryishExpressions groups subsequent operators with the same precedence level under
// a single group.
func (p *printer) printBinaryishExpressions(isNested, isInsideParenthesis bool) []D {
	n := p.path.Node()

	if !isBinaryish(n) {
		return []D{doc.GroupB(p.print())}
	}

	// Flatten left-associative chains without recursing into every left node.
	var flattenedLeft []any
	currentNode := n
	for isBinaryish(currentNode.N("left")) {
		leftNode := currentNode.N("left")
		if !shouldFlatten(currentNode.S("operator"), leftNode.S("operator")) {
			break
		}
		flattenedLeft = append(flattenedLeft, "left")
		currentNode = leftNode
	}

	parts := []D{}
	for depth := len(flattenedLeft); depth >= 0; depth-- {
		nested := isNested || depth != 0
		cur := parts
		parts = p.path.Call(func() any {
			return p.printBinaryishExpressionPart(cur, nested, isInsideParenthesis)
		}, flattenedLeft[:depth]...).([]D)
	}

	return parts
}

func (p *printer) printBinaryishExpressionPart(parts []D, isNested, isInsideParenthesis bool) []D {
	n := p.path.Node()

	// The innermost expression prints its left operand. Every outer expression
	// adds an operator and right operand to the already flattened parts.
	if len(parts) == 0 {
		parts = append(parts, doc.GroupB(p.print("left")))
	}

	shouldInline := p.shouldInlineLogicalExpression(n)
	rightNodeToCheckComments := n.N("right")
	if rightNodeToCheckComments.Type == "ChainExpression" {
		rightNodeToCheckComments = rightNodeToCheckComments.N("expression")
	}
	// NGPipeExpression, `|>` and Vue filters are not supported here.
	lineBeforeOperator := false
	if n.S("operator") == "|>" {
		p.unsupported("pipeline operator")
	}

	operator := n.S("operator")
	var rightSuffix D = ""

	var right D
	if shouldInline {
		var r D
		if p.hasLeadingOwnLineComment(rightNodeToCheckComments) {
			r = doc.IndentB([]D{doc.LineD, p.print("right"), rightSuffix})
		} else {
			r = []D{" ", p.print("right"), rightSuffix}
		}
		right = []D{operator, r}
	} else {
		rightContent := p.print("right")
		if p.o.ExperimentalOperatorPosition == "start" {
			p.unsupported("experimentalOperatorPosition")
		}
		var before, after D = "", doc.LineD
		if lineBeforeOperator {
			before, after = doc.LineD, " "
		}
		right = []D{before, operator, after, rightContent, rightSuffix}
	}

	// If there's only a single binary expression, we want to create a group
	// in order to avoid having a small right part like -1 be on its own line.
	parent := p.path.Parent()
	shouldBreak := hasComment(n.N("left"), cfTrailing|cfLine)
	shouldGroup := shouldBreak ||
		(!(isInsideParenthesis && n.Type == "LogicalExpression") &&
			parent.Type != n.Type &&
			n.N("left").Type != n.Type &&
			n.N("right").Type != n.Type)
	if shouldGroup {
		right = doc.GroupOpts(right, shouldBreak, nil)
	}

	if lineBeforeOperator {
		parts = append(parts, "", right)
	} else {
		parts = append(parts, " ", right)
	}

	// The root comments are already printed, but we need to manually print
	// the other ones since we don't call the normal print on BinaryExpression,
	// only for the left and right parts
	if isNested && hasComment(n, 0) {
		printed := doc.CleanDoc(p.printComments(parts))
		switch v := printed.(type) {
		case *doc.Fill:
			return v.Parts
		case []D:
			return v
		}
		return []D{printed}
	}

	return parts
}

func (p *printer) shouldInlineLogicalExpression(n *ast.Node) bool {
	if n.Type != "LogicalExpression" {
		return false
	}
	right := n.N("right")
	if isObjectExpression(right) && len(right.L("properties")) > 0 {
		return true
	}
	if isArrayExpression(right) && len(right.L("elements")) > 0 {
		return true
	}
	if isJsxElement(right) {
		return true
	}
	return false
}

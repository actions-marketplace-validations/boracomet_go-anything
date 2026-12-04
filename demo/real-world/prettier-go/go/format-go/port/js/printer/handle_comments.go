// Port of Prettier 3.10.1 src/language-js/comments/handle-comments.js and
// src/language-js/comments/attach/*.js (handle-for-x-statement-comments.js,
// handle-if-statement-comments.js, handle-switch-statement-comments.js,
// handle-while-like-comments.js, union-type.js, utilities.js).
//
// Flow-only, component/hook and match syntax handlers are kept where they only test node
// types (those types never appear in typescript-estree ASTs, so they never fire);
// handleMatchOrPatternComments is ported as-is for the same reason.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/js/ast"
)

type commentHandler func(p *printer, ctx *commentContext) bool

func runCommentHandlers(p *printer, ctx *commentContext, handlers []commentHandler) bool {
	for _, h := range handlers {
		if h(p, ctx) {
			return true
		}
	}
	return false
}

var ownLineCommentHandlers = []commentHandler{
	(*printer).handleCommentInEmptyParens,
	(*printer).handleIgnoreComments,
	(*printer).handleClosureTypeCastComments,
	(*printer).handleConditionalExpressionComments,
	(*printer).handleLastFunctionParameterComments,
	(*printer).handleMemberExpressionComments,
	(*printer).handleIfStatementComments,
	(*printer).handleWhileLikeComments,
	(*printer).handleSwitchStatementComments,
	(*printer).handleTryStatementComments,
	(*printer).handleClassComments,
	(*printer).handleForXStatementComments,
	(*printer).handleUnionTypeComments,
	(*printer).handleMatchOrPatternComments,
	(*printer).handleOnlyComments,
	(*printer).handleModuleSpecifiersComments,
	(*printer).handleAssignmentPatternComments,
	(*printer).handleMethodNameComments,
	(*printer).handleLabeledStatementComments,
	(*printer).handleNestedConditionalExpressionComments,
	(*printer).handleCommentsInDestructuringPattern,
	(*printer).handleTSMappedTypeComments,
	(*printer).handleBinaryCastExpressionComment,
	(*printer).handleUnionTypeLeadingComments,
	(*printer).handleSequenceExpressionLeadingComment,
}

var endOfLineCommentHandlers = []commentHandler{
	(*printer).handleCommentInEmptyParens,
	(*printer).handleClosureTypeCastComments,
	(*printer).handleLastFunctionParameterComments,
	(*printer).handleConditionalExpressionComments,
	(*printer).handleModuleSpecifiersComments,
	(*printer).handleIfStatementComments,
	(*printer).handleWhileLikeComments,
	(*printer).handleSwitchStatementComments,
	(*printer).handleTryStatementComments,
	(*printer).handleClassComments,
	(*printer).handleForXStatementComments,
	(*printer).handleLabeledStatementComments,
	(*printer).handleCallExpressionComments,
	(*printer).handlePropertyComments,
	(*printer).handleOnlyComments,
	(*printer).handleAssignmentLikeComments,
	(*printer).handleSwitchDefaultCaseComments,
	(*printer).handleLastUnionElementInExpression,
	(*printer).handleLastBinaryOperatorOperand,
	(*printer).handleCommentsInDestructuringPattern,
	(*printer).handleTSMappedTypeComments,
	(*printer).handleArrowExpressionComments,
	(*printer).handleParenthesizedExpressionTrailingComment,
	(*printer).handlePropertySignatureComments,
	(*printer).handleBinaryCastExpressionComment,
	(*printer).handleTaggedTemplateExpressionComments,
	(*printer).handleSequenceExpressionLeadingComment,
}

var remainingCommentHandlers = []commentHandler{
	(*printer).handleCommentInEmptyParens,
	(*printer).handleIgnoreComments,
	(*printer).handleClosureTypeCastComments,
	(*printer).handleIfStatementComments,
	(*printer).handleWhileLikeComments,
	(*printer).handleSwitchStatementComments,
	(*printer).handleForXStatementComments,
	(*printer).handleMethodNameComments,
	(*printer).handleOnlyComments,
	(*printer).handleAssignmentLikeComments,
	(*printer).handleTSMappedTypeComments,
	(*printer).handleCommentAfterArrowParams,
	(*printer).handleFunctionNameComments,
	(*printer).handleTSFunctionTrailingComments,
	(*printer).handleParenthesizedExpressionTrailingComment,
	(*printer).handlePropertySignatureComments,
	(*printer).handleBinaryCastExpressionComment,
	(*printer).handleUnionTypeLeadingComments,
	(*printer).handleSequenceExpressionLeadingComment,
}

func (p *printer) handleOwnLineComment(ctx *commentContext) bool {
	return runCommentHandlers(p, ctx, ownLineCommentHandlers)
}

func (p *printer) handleEndOfLineComment(ctx *commentContext) bool {
	return runCommentHandlers(p, ctx, endOfLineCommentHandlers)
}

func (p *printer) handleRemainingComment(ctx *commentContext) bool {
	return runCommentHandlers(p, ctx, remainingCommentHandlers)
}

// ---- small helpers ----

// indexOfFrom is String.prototype.indexOf(sub, from): -1 when not found.
func indexOfFrom(s, sub string, from int) int {
	if from < 0 {
		from = 0
	}
	if from > len(s) {
		from = len(s)
	}
	i := strings.Index(s[from:], sub)
	if i < 0 {
		return -1
	}
	return i + from
}

// lastIndexOfFrom is String.prototype.lastIndexOf(sub, from): the last match starting at or
// before from, -1 when none.
func lastIndexOfFrom(s, sub string, from int) int {
	if from < 0 {
		from = 0
	}
	end := from + len(sub)
	if end > len(s) {
		end = len(s)
	}
	return strings.LastIndex(s[:end], sub)
}

// sliceJS is String.prototype.slice(start, end) for 0 <= offsets (clamped).
func sliceJS(s string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	if start >= end {
		return ""
	}
	return s[start:end]
}

func lastNode(l []*ast.Node) *ast.Node {
	if len(l) == 0 {
		return nil
	}
	return l[len(l)-1]
}

func firstNode(l []*ast.Node) *ast.Node {
	if len(l) == 0 {
		return nil
	}
	return l[0]
}

// ---- attach/utilities.js ----

func isSingleLineBlockComment(c *ast.Node, text string) bool {
	return isBlockCommentNode(c) && !hasNewlineInRange(text, locStart(c), locEnd(c))
}

func isSingleLineComment(c *ast.Node, text string) bool {
	return isLineCommentNode(c) || isSingleLineBlockComment(c, text)
}

func addCommentToPossibleBlockStatement(n, c *ast.Node) bool {
	if n.Type == "BlockStatement" {
		return addBlockFirstComment(n, c)
	}
	return addLeadingComment(n, c)
}

func addBlockFirstComment(n, c *ast.Node) bool {
	var child *ast.Node
	switch {
	case n.Type == "BlockStatement" || n.Type == "TSModuleBlock":
		for _, s := range n.L("body") {
			if s.Type != "EmptyStatement" {
				child = s
				break
			}
		}
	case n.Type == "ClassBody" || n.Type == "StructBody" || n.Type == "TSInterfaceBody":
		child = firstNode(n.L("body"))
	case n.Type == "RecordDeclarationBody":
		child = firstNode(n.L("elements"))
	case n.Type == "ObjectTypeAnnotation":
		child = firstNode(n.L("properties"))
	case isEnumBody(n):
		child = firstNode(n.L("members"))
	}
	if child != nil {
		addLeadingComment(child, c)
	} else {
		addDanglingComment(n, c, "")
	}
	return true
}

// ---- attach/union-type.js ----

func (p *printer) shouldAttachToUnionTypeFirstElement(n *ast.Node, ctx *commentContext) bool {
	if isUnionType(n) && isSingleLineBlockComment(ctx.comment, ctx.text) && !isPrettierIgnoreComment(ctx.comment) {
		text := p.stripComments()
		between := sliceJS(text, locEnd(ctx.comment), locStart(n))
		return strings.Trim(between, " \t") == ""
	}
	return false
}

func (p *printer) addLeadingCommentToPossibleUnionType(n *ast.Node, ctx *commentContext) bool {
	if p.shouldAttachToUnionTypeFirstElement(n, ctx) {
		return addLeadingComment(n.L("types")[0], ctx.comment)
	}
	return addLeadingComment(n, ctx.comment)
}

// ---- attach/handle-for-x-statement-comments.js ----

func (p *printer) handleForXStatementComments(ctx *commentContext) bool {
	comment, enc, pre, fol := ctx.comment, ctx.enclosingNode, ctx.precedingNode, ctx.followingNode
	if enc.Is("ForInStatement", "ForOfStatement") && pre == enc.N("left") && fol == enc.N("right") {
		kw := "of"
		if enc.Type == "ForInStatement" {
			kw = "in"
		}
		keywordIndex := indexOfFrom(p.stripComments(), kw, locEnd(pre))
		if locStart(comment) > keywordIndex {
			addLeadingComment(fol, comment)
		} else {
			addTrailingComment(pre, comment)
		}
		return true
	}
	if enc.Is("ForInStatement", "ForOfStatement", "ForStatement") && fol != nil && fol == enc.N("body") {
		closing := lastIndexOfFrom(p.stripComments(), ")", locStart(fol))
		if locStart(comment) > closing {
			return addLeadingComment(fol, comment)
		}
	}
	return false
}

// ---- attach/handle-if-statement-comments.js ----

func (p *printer) handleIfStatementComments(ctx *commentContext) bool {
	comment, pre, enc, fol, text := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode, ctx.text
	if !enc.Is("IfStatement") || fol == nil {
		return false
	}
	if getNextNonSpaceNonCommentCharacter(text, locEnd(comment)) == ')' {
		if pre == nil {
			p.unsupported("addTrailingComment(undefined) in handleIfStatementComments")
		}
		return addTrailingComment(pre, comment)
	}
	if fol == enc.N("consequent") {
		return addLeadingComment(fol, comment)
	}
	if pre == enc.N("consequent") && fol == enc.N("alternate") {
		return p.handleIfCommentsBetween(ctx)
	}
	return false
}

func (p *printer) handleIfCommentsBetween(ctx *commentContext) bool {
	comment, pre, enc, fol, text := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode, ctx.text
	elseTokenIndex := indexOfFrom(p.stripComments(), "else", locEnd(enc.N("consequent")))
	if locStart(comment) >= elseTokenIndex {
		return addLeadingComment(fol, comment)
	}
	isConsequentBlockStatement := pre.Type == "BlockStatement"
	if !isConsequentBlockStatement && isSingleLineComment(comment, text) &&
		!hasNewlineInRange(text, locEnd(pre), locStart(comment)) {
		return addTrailingComment(pre, comment)
	}
	return addDanglingComment(enc, comment, "")
}

// ---- attach/handle-switch-statement-comments.js ----

func (p *printer) handleSwitchStatementComments(ctx *commentContext) bool {
	enc := ctx.enclosingNode
	if !(enc.Is("SwitchStatement") && len(enc.L("cases")) == 0 && ctx.followingNode == nil &&
		ctx.precedingNode == enc.N("discriminant")) {
		return false
	}
	if getNextNonSpaceNonCommentCharacter(ctx.text, locEnd(ctx.comment)) == '}' {
		return addDanglingComment(enc, ctx.comment, "")
	}
	return false
}

// ---- attach/handle-while-like-comments.js ----

func (p *printer) handleWhileLikeComments(ctx *commentContext) bool {
	enc, fol, pre, comment := ctx.enclosingNode, ctx.followingNode, ctx.precedingNode, ctx.comment
	if !(enc.Is("WhileStatement", "WithStatement") && fol != nil) {
		return false
	}
	if getNextNonSpaceNonCommentCharacter(ctx.text, locEnd(comment)) == ')' {
		if pre == nil {
			p.unsupported("addTrailingComment(undefined) in handleWhileLikeComments")
		}
		return addTrailingComment(pre, comment)
	}
	if enc.N("body") == fol {
		return addLeadingComment(fol, comment)
	}
	return false
}

// ---- handle-comments.js ----

func (p *printer) handleClosureTypeCastComments(ctx *commentContext) bool {
	fol, enc, comment := ctx.followingNode, ctx.enclosingNode, ctx.comment
	if fol != nil && isTypeCastComment(comment) {
		target := fol
		if enc.Is("ConditionalExpression") && isNullishCoalescing(fol) {
			target = fol.N("left")
		}
		return addLeadingComment(target, comment)
	}
	return false
}

func (p *printer) handleTryStatementComments(ctx *commentContext) bool {
	comment, pre, enc, fol := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode
	if !enc.Is("TryStatement", "CatchClause") || fol == nil {
		return false
	}
	if enc.Type == "CatchClause" && pre != nil {
		return addTrailingComment(pre, comment)
	}
	if fol.Type == "BlockStatement" {
		return addBlockFirstComment(fol, comment)
	}
	if fol.Type == "TryStatement" {
		fin := fol.N("finalizer")
		if fin == nil {
			p.unsupported("handleTryStatementComments: no finalizer")
		}
		return addCommentToPossibleBlockStatement(fin, comment)
	}
	if fol.Type == "CatchClause" {
		return addCommentToPossibleBlockStatement(fol.N("body"), comment)
	}
	return false
}

func (p *printer) handleMemberExpressionComments(ctx *commentContext) bool {
	if isMemberExpression(ctx.enclosingNode) && ctx.followingNode.Is("Identifier") {
		return addLeadingComment(ctx.enclosingNode, ctx.comment)
	}
	return false
}

func (p *printer) handleNestedConditionalExpressionComments(ctx *commentContext) bool {
	if !p.o.ExperimentalTernaries {
		return false
	}
	enc, fol := ctx.enclosingNode, ctx.followingNode
	if !(enc.Is("ConditionalExpression") || isConditionalType(enc)) {
		return false
	}
	if fol.Is("ConditionalExpression") || isConditionalType(fol) {
		return addDanglingComment(enc, ctx.comment, "")
	}
	return false
}

func (p *printer) handleConditionalExpressionComments(ctx *commentContext) bool {
	comment, pre, enc, fol, text := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode, ctx.text
	isSameLineAsPrecedingNode := pre != nil && !hasNewlineInRange(text, locEnd(pre), locStart(comment))
	if (pre == nil || !isSameLineAsPrecedingNode) &&
		(enc.Is("ConditionalExpression") || isConditionalType(enc)) && fol != nil {
		if p.o.ExperimentalTernaries && enc.N("alternate") == fol &&
			!(isBlockCommentNode(comment) && !hasNewlineInRange(p.text, locStart(comment), locEnd(comment))) {
			return addDanglingComment(enc, comment, "")
		}
		return addLeadingComment(fol, comment)
	}
	return false
}

var isClassLikeNode = typeCheck("ClassDeclaration", "ClassExpression", "StructDeclaration", "DeclareClass",
	"DeclareInterface", "InterfaceDeclaration", "RecordDeclaration", "TSInterfaceDeclaration")

func (p *printer) handleClassComments(ctx *commentContext) bool {
	comment, pre, enc, fol := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode
	if fol != nil && (isClassLikeNode(enc) || isModuleDeclaration(enc) || isEnumDeclaration(enc)) &&
		fol == enc.N("body") {
		return addBlockFirstComment(enc.N("body"), comment)
	}
	if isClassLikeNode(enc) {
		decorators := enc.L("decorators")
		if len(decorators) > 0 && !fol.Is("Decorator") {
			return addTrailingComment(decorators[len(decorators)-1], comment)
		}
		if fol != nil && pre != nil {
			superClass := enc.N("superClass")
			typeParameters := enc.N("typeParameters")
			if superClass != nil && fol == superClass &&
				(pre == enc.N("id") || (typeParameters != nil && pre == typeParameters)) {
				return addTrailingComment(pre, comment)
			}
			for _, property := range []string{"implements", "extends", "mixins"} {
				firstHeritageClause := firstNode(enc.L(property))
				if firstHeritageClause == nil {
					// `undefined === followingNode` is false (followingNode is set).
					continue
				}
				if fol == firstHeritageClause {
					if pre == enc.N("id") || (typeParameters != nil && pre == typeParameters) ||
						(superClass != nil && pre == superClass) {
						if trimJS(sliceJS(p.stripComments(), locEnd(comment), locStart(firstHeritageClause))) == property {
							return addTrailingComment(pre, comment)
						}
					} else {
						return addDanglingComment(enc, comment, property)
					}
				}
			}
		}
	}
	return false
}

var isPropertyLikeNode = typeCheck("ClassMethod", "ClassProperty", "PropertyDefinition",
	"AbstractPropertyDefinition", "AbstractMethodDefinition", "TSAbstractPropertyDefinition",
	"TSAbstractMethodDefinition", "TSDeclareMethod", "MethodDefinition", "ClassAccessorProperty",
	"AccessorProperty", "TSAbstractAccessorProperty", "TSParameterProperty", "ParameterProperty")

func (p *printer) handleMethodNameComments(ctx *commentContext) bool {
	placement, comment, pre, enc, fol, text := ctx.placement, ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode, ctx.text
	if enc != nil && pre != nil &&
		getNextNonSpaceNonCommentCharacter(text, locEnd(comment)) == '(' &&
		(enc.Type == "Property" || enc.Type == "TSDeclareMethod" || isAbstractMethodDef(enc)) &&
		pre.Type == "Identifier" && enc.N("key") == pre &&
		getNextNonSpaceNonCommentCharacter(text, locEnd(pre)) != ':' {
		return addTrailingComment(pre, comment)
	}
	if isPropertyLikeNode(enc) && fol == nil && placement == "remaining" {
		target := enc
		if getNextNonSpaceNonCommentCharacter(text, locEnd(comment)) == '(' {
			target = pre
		}
		if target == nil {
			p.unsupported("addTrailingComment(undefined) in handleMethodNameComments")
		}
		return addTrailingComment(target, comment)
	}
	if pre.Is("Decorator") && isPropertyLikeNode(enc) && (isLineCommentNode(comment) || placement == "ownLine") {
		return addTrailingComment(pre, comment)
	}
	return false
}

var isFunctionLikeNode = typeCheck("FunctionDeclaration", "FunctionExpression", "ClassMethod",
	"MethodDefinition", "ObjectMethod", "ComponentDeclaration", "HookDeclaration")

func (p *printer) handleFunctionNameComments(ctx *commentContext) bool {
	if getNextNonSpaceNonCommentCharacter(ctx.text, locEnd(ctx.comment)) != '(' {
		return false
	}
	if ctx.precedingNode != nil && isFunctionLikeNode(ctx.enclosingNode) {
		return addTrailingComment(ctx.precedingNode, ctx.comment)
	}
	return false
}

func (p *printer) handleCommentAfterArrowParams(ctx *commentContext) bool {
	enc := ctx.enclosingNode
	if !enc.Is("ArrowFunctionExpression") {
		return false
	}
	index := getNextNonSpaceNonCommentCharacterIndex(ctx.text, locEnd(ctx.comment))
	if index != noIndex && sliceJS(ctx.text, index, index+2) == "=>" {
		return addDanglingComment(enc, ctx.comment, "commentBeforeArrow")
	}
	return false
}

func (p *printer) isInArgumentOrParameterParentheses(n, comment *ast.Node) bool {
	commentStart := locStart(comment)
	nodeEnd := locEnd(n)
	if commentStart >= nodeEnd {
		return false
	}
	commentEnd := locEnd(comment)
	nodeStart := locStart(n)
	if commentEnd <= nodeStart {
		return false
	}
	text := p.stripComments()
	return strings.HasSuffix(trimEndJS(sliceJS(text, 0, locStart(comment))), "(") &&
		strings.HasPrefix(trimStartJS(sliceJS(text, locEnd(comment), len(text))), ")")
}

var isFlowComponent = typeCheck("ComponentDeclaration", "DeclareComponent", "ComponentTypeAnnotation")

var isRealFunctionLikeNode = typeCheck("ArrowFunctionExpression", "FunctionExpression",
	"FunctionDeclaration", "ObjectMethod", "ClassMethod", "TSDeclareFunction",
	"TSCallSignatureDeclaration", "TSConstructSignatureDeclaration", "TSMethodSignature",
	"TSConstructorType", "ConstructorTypeAnnotation", "TSFunctionType", "FunctionTypeAnnotation",
	"TSDeclareMethod", "HookDeclaration")

func (p *printer) handleCommentInEmptyParens(ctx *commentContext) bool {
	enc, comment := ctx.enclosingNode, ctx.comment
	if enc == nil {
		return false
	}
	if isCallLikeExpression(enc) && len(getCallArguments(enc)) == 0 &&
		p.isInArgumentOrParameterParentheses(enc, comment) {
		return addDanglingComment(enc, comment, "")
	}
	var functionNode *ast.Node
	if isRealFunctionLikeNode(enc) || isFlowComponent(enc) || enc.Type == "HookTypeAnnotation" {
		functionNode = enc
	} else if enc.Type == "MethodDefinition" || isAbstractMethodDef(enc) ||
		(enc.Type == "Property" && isMethod(enc)) {
		functionNode = enc.N("value")
	}
	if functionNode != nil && len(getFunctionParameters(functionNode)) == 0 &&
		p.isInArgumentOrParameterParentheses(functionNode, comment) {
		return addDanglingComment(functionNode, comment, "")
	}
	return false
}

func (p *printer) handleLastFunctionParameterComments(ctx *commentContext) bool {
	comment, pre, enc, fol, text := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode, ctx.text
	// Flow function type definitions
	if pre.Is("FunctionTypeParam") &&
		enc.Is("FunctionTypeAnnotation", "ConstructorTypeAnnotation", "HookTypeAnnotation") &&
		!fol.Is("FunctionTypeParam") {
		return addTrailingComment(pre, comment)
	}
	// "DeclareComponent" and "ComponentTypeAnnotation" definitions
	if pre.Is("ComponentTypeParameter") && enc.Is("DeclareComponent", "ComponentTypeAnnotation") &&
		!fol.Is("ComponentTypeParameter") {
		return addTrailingComment(pre, comment)
	}
	// Real functions and TypeScript function type definitions
	if (pre.Is("Identifier", "AssignmentPattern", "ObjectPattern", "ArrayPattern", "RestElement") ||
		isParameterProperty(pre)) &&
		(isRealFunctionLikeNode(enc) ||
			(enc.Is("TSAbstractMethodDefinition", "MethodDefinition") &&
				enc.N("value").Is("TSEmptyBodyFunctionExpression"))) &&
		getNextNonSpaceNonCommentCharacter(text, locEnd(comment)) == ')' {
		return addTrailingComment(pre, comment)
	}
	// "ComponentParameter" definitions
	if pre.Is("ComponentParameter", "RestElement") && enc.Is("ComponentDeclaration", "DeclareComponent") &&
		getNextNonSpaceNonCommentCharacter(text, locEnd(comment)) == ')' {
		return addTrailingComment(pre, comment)
	}
	// Comment between function parameters parentheses and function body
	if !isBlockCommentNode(comment) && fol.Is("BlockStatement") && isFunctionLikeNode(enc) {
		var functionBody *ast.Node
		if enc.Type == "MethodDefinition" {
			functionBody = enc.N("value").N("body")
		} else {
			functionBody = enc.N("body")
		}
		if functionBody == fol {
			if getNextNonSpaceNonCommentCharacterIndex(text, locEnd(comment)) == locStart(fol) {
				return addBlockFirstComment(fol, comment)
			}
		}
	}
	return false
}

func (p *printer) handleLabeledStatementComments(ctx *commentContext) bool {
	if ctx.enclosingNode.Is("LabeledStatement") {
		return addLeadingComment(ctx.enclosingNode, ctx.comment)
	}
	return false
}

func (p *printer) handleCallExpressionComments(ctx *commentContext) bool {
	enc := ctx.enclosingNode
	if isCallOrNewExpression(enc) && ctx.precedingNode != nil && enc.N("callee") == ctx.precedingNode &&
		len(enc.L("arguments")) > 0 && p.isInsideCallOrNewExpressionParentheses(enc, ctx.comment) {
		return addLeadingComment(enc.L("arguments")[0], ctx.comment)
	}
	return false
}

func setPrettierIgnore(p *printer, n *ast.Node) {
	if n == nil {
		// Prettier throws a TypeError here.
		p.unsupported("prettier-ignore comment with no following node")
	}
	n.Set("prettierIgnore", true)
}

func (p *printer) handleUnionTypeComments(ctx *commentContext) bool {
	comment, pre, enc, fol := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode
	if isUnionType(enc) {
		if isPrettierIgnoreComment(comment) {
			setPrettierIgnore(p, fol)
			comment.Unignore = true
		}
		if pre != nil {
			return addTrailingComment(pre, comment)
		}
		return false
	}
	if isUnionType(fol) && isPrettierIgnoreComment(comment) {
		setPrettierIgnore(p, firstNode(fol.L("types")))
		comment.Unignore = true
	}
	return false
}

func (p *printer) handleMatchOrPatternComments(ctx *commentContext) bool {
	comment, pre, enc, fol := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.followingNode
	if enc.Is("MatchOrPattern") {
		if isPrettierIgnoreComment(comment) {
			setPrettierIgnore(p, fol)
			comment.Unignore = true
		}
		if pre != nil {
			return addTrailingComment(pre, comment)
		}
		return false
	}
	if fol.Is("MatchOrPattern") && isPrettierIgnoreComment(comment) {
		setPrettierIgnore(p, firstNode(fol.L("types")))
		comment.Unignore = true
	}
	return false
}

func (p *printer) handlePropertyComments(ctx *commentContext) bool {
	if isObjectProperty(ctx.enclosingNode) {
		return addLeadingComment(ctx.enclosingNode, ctx.comment)
	}
	return false
}

func (p *printer) handleOnlyComments(ctx *commentContext) bool {
	comment, enc, root := ctx.comment, ctx.enclosingNode, ctx.ast
	// With Flow the enclosingNode is undefined so use the AST instead.
	if root != nil {
		if v, ok := root.Get("body"); ok {
			if l, isList := v.([]*ast.Node); isList && len(l) == 0 {
				if ctx.isLastComment {
					addDanglingComment(root, comment, "")
				} else {
					addLeadingComment(root, comment)
				}
				return true
			}
		}
	}
	if enc.Is("Program") && len(enc.L("body")) == 0 && len(enc.L("directives")) == 0 {
		if ctx.isLastComment {
			addDanglingComment(enc, comment, "")
		} else {
			addLeadingComment(enc, comment)
		}
		return true
	}
	return false
}

func (p *printer) handleModuleSpecifiersComments(ctx *commentContext) bool {
	comment, pre, enc := ctx.comment, ctx.precedingNode, ctx.enclosingNode
	if enc.Is("ImportSpecifier", "ExportSpecifier") {
		return addLeadingComment(enc, comment)
	}
	isImportDeclaration := pre.Is("ImportSpecifier") && enc.Is("ImportDeclaration")
	isExportDeclaration := pre.Is("ExportSpecifier") && enc.Is("ExportNamedDeclaration")
	if (isImportDeclaration || isExportDeclaration) && hasNewline(ctx.text, locEnd(comment), false) {
		return addTrailingComment(pre, comment)
	}
	return false
}

func (p *printer) handleAssignmentPatternComments(ctx *commentContext) bool {
	if ctx.enclosingNode.Is("AssignmentPattern") {
		return addLeadingComment(ctx.enclosingNode, ctx.comment)
	}
	return false
}

var isAssignmentLikeNode = typeCheck("VariableDeclarator", "AssignmentExpression", "TypeAlias", "TSTypeAliasDeclaration")

var isComplexExprNode = typeCheck("ObjectExpression", "ArrayExpression", "TemplateLiteral",
	"TaggedTemplateExpression", "ObjectTypeAnnotation", "TSTypeLiteral")

func (p *printer) handleAssignmentLikeComments(ctx *commentContext) bool {
	comment, enc, fol := ctx.comment, ctx.enclosingNode, ctx.followingNode
	if isAssignmentLikeNode(enc) && fol != nil && ctx.placement == "endOfLine" &&
		(isComplexExprNode(fol) || isBlockCommentNode(comment)) {
		return p.addLeadingCommentToPossibleUnionType(fol, ctx)
	}
	if isTypeAlias(enc) && fol != nil {
		leftSide := enc.N("id")
		equalsTokenIndex := indexOfFrom(p.stripComments(), "=", locEnd(leftSide))
		if locStart(comment) >= equalsTokenIndex {
			return p.addLeadingCommentToPossibleUnionType(fol, ctx)
		}
	}
	return false
}

func (p *printer) handleTaggedTemplateExpressionComments(ctx *commentContext) bool {
	enc, fol := ctx.enclosingNode, ctx.followingNode
	if enc.Is("TaggedTemplateExpression") && fol == enc.N("quasi") {
		if fol == nil {
			return false
		}
		return addLeadingComment(fol, ctx.comment)
	}
	return false
}

func (p *printer) handleTSFunctionTrailingComments(ctx *commentContext) bool {
	enc, pre := ctx.enclosingNode, ctx.precedingNode
	if ctx.followingNode == nil &&
		(enc.Is("TSMethodSignature", "TSDeclareFunction") || isAbstractMethodDef(enc)) &&
		(pre == nil || pre != enc.N("returnType")) &&
		getNextNonSpaceNonCommentCharacter(ctx.text, locEnd(ctx.comment)) == ';' {
		return addTrailingComment(enc, ctx.comment)
	}
	return false
}

func (p *printer) handleIgnoreComments(ctx *commentContext) bool {
	enc := ctx.enclosingNode
	if isPrettierIgnoreComment(ctx.comment) && enc.Is("TSMappedType") && ctx.followingNode != nil &&
		ctx.followingNode == enc.N("key") {
		enc.Set("prettierIgnore", true)
		ctx.comment.Unignore = true
		return true
	}
	return false
}

func (p *printer) isBeforeMappedTypeOpeningBracket(n, comment *ast.Node) bool {
	bracketIndex := indexOfFrom(p.stripComments(), "[", locStart(n))
	return locEnd(comment) < bracketIndex
}

func (p *printer) handleTSMappedTypeComments(ctx *commentContext) bool {
	enc := ctx.enclosingNode
	if !enc.Is("TSMappedType") {
		return false
	}
	if p.isBeforeMappedTypeOpeningBracket(enc, ctx.comment) {
		return addDanglingComment(enc, ctx.comment, "")
	}
	return false
}

func (p *printer) handleSwitchDefaultCaseComments(ctx *commentContext) bool {
	enc, fol, comment := ctx.enclosingNode, ctx.followingNode, ctx.comment
	if enc == nil || enc.Type != "SwitchCase" || enc.N("test") != nil || fol == nil ||
		fol != firstNode(enc.L("consequent")) {
		return false
	}
	if fol.Type == "BlockStatement" && isLineCommentNode(comment) {
		return addBlockFirstComment(fol, comment)
	}
	return addDanglingComment(enc, comment, "")
}

func (p *printer) handleLastUnionElementInExpression(ctx *commentContext) bool {
	pre, enc, fol := ctx.precedingNode, ctx.enclosingNode, ctx.followingNode
	if isUnionType(pre) &&
		((isArrayType(enc) && fol == nil) || isIntersectionType(enc) || isUnionType(enc)) {
		return addTrailingComment(lastNode(pre.L("types")), ctx.comment)
	}
	return false
}

func (p *printer) handleCommentsInDestructuringPattern(ctx *commentContext) bool {
	comment, enc, pre, fol, text := ctx.comment, ctx.enclosingNode, ctx.precedingNode, ctx.followingNode, ctx.text
	if enc != nil && fol != nil && enc.Is("ObjectPattern", "ArrayPattern") &&
		enc.N("typeAnnotation") == fol && isTypeAnnotation(fol) {
		closing := byte(']')
		if enc.Type == "ObjectPattern" {
			closing = '}'
		}
		if getNextNonSpaceNonCommentCharacter(text, locEnd(comment)) == closing {
			if pre != nil {
				return addTrailingComment(pre, comment)
			}
			return addDanglingComment(enc, comment, "")
		}
		return addLeadingComment(fol, comment)
	}
	return false
}

func (p *printer) handleLastBinaryOperatorOperand(ctx *commentContext) bool {
	comment, pre, enc, text := ctx.comment, ctx.precedingNode, ctx.enclosingNode, ctx.text
	if ctx.followingNode == nil && enc.Is("UnaryExpression") && pre.Is("LogicalExpression", "BinaryExpression") {
		right := pre.N("right")
		if hasNewlineInRange(text, locStart(enc.N("argument")), locStart(right)) &&
			isSingleLineComment(comment, text) &&
			!hasNewlineInRange(text, locStart(right), locStart(comment)) {
			return addTrailingComment(right, comment)
		}
	}
	return false
}

func (p *printer) handlePropertySignatureComments(ctx *commentContext) bool {
	enc, fol, comment := ctx.enclosingNode, ctx.followingNode, ctx.comment
	if fol == nil {
		return false
	}
	var keyNode, valueNode *ast.Node
	switch {
	case enc.Is("TSPropertySignature"):
		keyNode, valueNode = enc.N("key"), enc.N("typeAnnotation")
	case enc.Is("TSMappedType"):
		keyNode = enc.N("nameType")
		if keyNode == nil {
			keyNode = enc.N("constraint")
		}
		valueNode = enc.N("typeAnnotation")
	case enc.Is("ObjectTypeProperty", "ObjectTypeIndexer"):
		keyNode, valueNode = enc.N("key"), enc.N("value")
	case enc.Is("ObjectTypeInternalSlot"):
		keyNode, valueNode = enc.N("id"), enc.N("value")
	case enc.Is("ObjectTypeMappedTypeProperty"):
		keyNode = enc.N("nameType")
		if keyNode == nil {
			keyNode = enc.N("sourceType")
		}
		valueNode = enc.N("propType")
	default:
		return false
	}
	if ctx.placement == "endOfLine" && (isUnionType(fol) || isIntersectionType(fol)) {
		return addLeadingComment(fol, comment)
	}
	if valueNode != nil && isBlockCommentNode(comment) {
		if keyNode == nil {
			p.unsupported("handlePropertySignatureComments: no key node")
		}
		colonTokenIndex := indexOfFrom(p.stripComments(), ":", locEnd(keyNode))
		if colonTokenIndex < locStart(comment) {
			return p.addLeadingCommentToPossibleUnionType(fol, ctx)
		}
	}
	return false
}

func (p *printer) handleBinaryCastExpressionComment(ctx *commentContext) bool {
	enc, pre, fol, comment := ctx.enclosingNode, ctx.precedingNode, ctx.followingNode, ctx.comment
	if isBinaryCastExpression(enc) && pre != nil && pre == enc.N("expression") &&
		!isSingleLineComment(comment, ctx.text) {
		if fol != nil {
			addLeadingComment(fol, comment)
		} else {
			addTrailingComment(enc, comment)
		}
		return true
	}
	return false
}

func (p *printer) isCommentBeforeArrowFunctionExpressionArrow(comment, arrow *ast.Node) bool {
	arrowTokenIndex := lastIndexOfFrom(p.stripComments(), "=>", locStart(arrow.N("body")))
	return locEnd(comment) < arrowTokenIndex
}

func (p *printer) handleArrowExpressionComments(ctx *commentContext) bool {
	enc, fol, pre := ctx.enclosingNode, ctx.followingNode, ctx.precedingNode
	if !enc.Is("ArrowFunctionExpression") || fol == nil || pre == nil {
		return false
	}
	if !p.isCommentBeforeArrowFunctionExpressionArrow(ctx.comment, enc) {
		return addCommentToPossibleBlockStatement(fol, ctx.comment)
	}
	return false
}

func getEnclosingAssignmentChainExpressionStatement(n *ast.Node, ancestors []*ast.Node) *ast.Node {
	child := n
	for _, ancestor := range ancestors {
		if (ancestor.Type == "AssignmentExpression" && ancestor.N("right") == child) ||
			(ancestor.Type == "ArrowFunctionExpression" && ancestor.N("body") == child) {
			child = ancestor
			continue
		}
		if ancestor.Type == "ExpressionStatement" && ancestor.N("expression") == child {
			return ancestor
		}
		return nil
	}
	return nil
}

func (p *printer) handleSequenceExpressionLeadingComment(ctx *commentContext) bool {
	enc, fol := ctx.enclosingNode, ctx.followingNode
	if ctx.precedingNode == nil && enc.Is("SequenceExpression") && fol != nil &&
		fol == firstNode(enc.L("expressions")) {
		return addLeadingComment(enc, ctx.comment)
	}
	return false
}

func (p *printer) handleParenthesizedExpressionTrailingComment(ctx *commentContext) bool {
	comment, enc, pre := ctx.comment, ctx.enclosingNode, ctx.precedingNode
	if ctx.followingNode == nil && enc != nil && pre != nil {
		if enc.Type == "ExpressionStatement" && enc.N("expression") == pre {
			return addTrailingComment(enc, comment)
		}
		isAssignment := pre.Type == "AssignmentExpression"
		if (isAssignment && enc.Type == "AssignmentExpression" && enc.N("right") == pre) ||
			(pre.Type == "ArrowFunctionExpression" && enc.Type == "ArrowFunctionExpression" &&
				enc.N("body") == pre) {
			var rest []*ast.Node
			if len(ctx.ancestors) > 1 {
				rest = ctx.ancestors[1:]
			}
			if es := getEnclosingAssignmentChainExpressionStatement(enc, rest); es != nil {
				return addTrailingComment(es, comment)
			}
		}
		isSequence := pre.Type == "SequenceExpression"
		if (isSequence || isAssignment) &&
			((enc.Type == "ArrowFunctionExpression" && enc.N("body") == pre) ||
				(enc.Type == "VariableDeclarator" && enc.N("init") == pre) ||
				(enc.Type == "ReturnStatement" && enc.N("argument") == pre) ||
				(enc.Type == "AssignmentExpression" && enc.N("right") == pre)) {
			if isSequence {
				return addTrailingComment(lastNode(pre.L("expressions")), comment)
			}
			return addTrailingComment(pre.N("right"), comment)
		}
	}
	return false
}

func (p *printer) handleUnionTypeLeadingComments(ctx *commentContext) bool {
	if p.shouldAttachToUnionTypeFirstElement(ctx.followingNode, ctx) {
		return addLeadingComment(ctx.followingNode.L("types")[0], ctx.comment)
	}
	return false
}

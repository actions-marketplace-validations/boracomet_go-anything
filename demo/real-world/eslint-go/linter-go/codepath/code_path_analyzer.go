// Ports eslint/lib/linter/code-path-analysis/code-path-analyzer.js (ESLint 10.15.0), and the
// traversal that drives it in lib/languages/js/source-code/source-code.js (`traverse`) with
// lib/shared/traverser.js.

// Package codepath is ESLint's code path analysis: CodePath, CodePathSegment and the
// analyzer that, wrapped around a node event sink, emits the code path events interleaved
// with the node events in ESLint's order.
package codepath

import (
	"strings"

	"eslintgo/ast"
)

// EventSink receives what the analyzer emits: the wrapped node events (EnterNode,
// LeaveNode, the JavaScript's `original.enterNode/leaveNode`) and the code path events (the
// JavaScript's `emit(eventName, args)`), in ESLint's order.
type EventSink interface {
	EnterNode(node *ast.Node)
	LeaveNode(node *ast.Node)
	OnCodePathStart(codePath *CodePath, node *ast.Node)
	OnCodePathEnd(codePath *CodePath, node *ast.Node)
	OnCodePathSegmentStart(segment *CodePathSegment, node *ast.Node)
	OnCodePathSegmentEnd(segment *CodePathSegment, node *ast.Node)
	OnUnreachableCodePathSegmentStart(segment *CodePathSegment, node *ast.Node)
	OnUnreachableCodePathSegmentEnd(segment *CodePathSegment, node *ast.Node)
	OnCodePathSegmentLoop(fromSegment, toSegment *CodePathSegment, node *ast.Node)
}

//------------------------------------------------------------------------------
// Helpers
//------------------------------------------------------------------------------

func isCaseNode(node *ast.Node) bool { return node.Test != nil }

func isPropertyDefinitionValue(node *ast.Node) bool {
	parent := node.Parent
	return parent != nil && parent.Type == "PropertyDefinition" && parent.Value == node
}

func isHandledLogicalOperator(operator string) bool {
	return operator == "&&" || operator == "||" || operator == "??"
}

func isLogicalAssignmentOperator(operator string) bool {
	return operator == "&&=" || operator == "||=" || operator == "??="
}

// getLabel returns the label of the LabeledStatement around node, or "".
func getLabel(node *ast.Node) string {
	if node.Parent.Type == "LabeledStatement" {
		return node.Parent.Label.Name
	}
	return ""
}

func isForkingByTrueOrFalse(node *ast.Node) bool {
	parent := node.Parent
	switch parent.Type {
	case "ConditionalExpression", "IfStatement", "WhileStatement", "DoWhileStatement", "ForStatement":
		return parent.Test == node
	case "LogicalExpression":
		return isHandledLogicalOperator(parent.Operator)
	case "AssignmentExpression":
		return isLogicalAssignmentOperator(parent.Operator)
	}
	return false
}

// isSimpleConstantTrue is `getBooleanValueIfSimpleConstant(node) === true`: node is a
// Literal whose value is truthy.
func isSimpleConstantTrue(node *ast.Node) bool {
	if node.Type != "Literal" {
		return false
	}
	switch node.LitKind {
	case ast.LitString:
		return node.Str != ""
	case ast.LitNumber:
		return node.Num != 0 && node.Num == node.Num
	case ast.LitBool:
		return node.Bool
	case ast.LitNull:
		return false
	case ast.LitRegExp:
		return !node.RegexValueNull
	case ast.LitBigInt:
		return !bigintIsZero(node.Bigint)
	}
	return false
}

func bigintIsZero(s string) bool {
	if len(s) > 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X', 'o', 'O', 'b', 'B':
			s = s[2:]
		}
	}
	return strings.Trim(s, "0_") == ""
}

func isIdentifierReference(node *ast.Node) bool {
	parent := node.Parent
	switch parent.Type {
	case "LabeledStatement", "BreakStatement", "ContinueStatement", "ArrayPattern", "RestElement",
		"ImportSpecifier", "ImportDefaultSpecifier", "ImportNamespaceSpecifier", "CatchClause":
		return false
	case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression", "ClassDeclaration",
		"ClassExpression", "VariableDeclarator":
		return parent.ID != node
	case "Property", "PropertyDefinition", "MethodDefinition":
		return parent.Key != node || parent.Computed || parent.Shorthand
	case "AssignmentPattern":
		return parent.Key != node
	}
	return true
}

// isBreakableType is ast-utils' breakableTypePattern.
func isBreakableType(t string) bool {
	switch t {
	case "WhileStatement", "DoWhileStatement", "ForStatement", "ForInStatement", "ForOfStatement", "SwitchStatement":
		return true
	}
	return false
}

func (a *Analyzer) emitSegmentEnd(segment *CodePathSegment, node *ast.Node) {
	if segment.Reachable {
		a.inner.OnCodePathSegmentEnd(segment, node)
	} else {
		a.inner.OnUnreachableCodePathSegmentEnd(segment, node)
	}
}

// forwardCurrentToHead updates the current segments with the head segments, emitting the
// segment end and start events.
func forwardCurrentToHead(a *Analyzer, node *ast.Node) {
	state := a.codePath.internal
	currentSegments := state.currentSegments
	headSegments := state.forkContext.head()
	end := max(len(currentSegments), len(headSegments))
	at := func(list []*CodePathSegment, i int) *CodePathSegment {
		if i < len(list) {
			return list[i]
		}
		return nil
	}

	for i := 0; i < end; i++ {
		currentSegment := at(currentSegments, i)
		headSegment := at(headSegments, i)
		if currentSegment != headSegment && currentSegment != nil {
			a.emitSegmentEnd(currentSegment, node)
		}
	}

	state.currentSegments = headSegments

	for i := 0; i < end; i++ {
		currentSegment := at(currentSegments, i)
		headSegment := at(headSegments, i)
		if currentSegment != headSegment && headSegment != nil {
			markUsed(headSegment)
			if headSegment.Reachable {
				a.inner.OnCodePathSegmentStart(headSegment, node)
			} else {
				a.inner.OnUnreachableCodePathSegmentStart(headSegment, node)
			}
		}
	}
}

// leaveFromCurrentSegment ends the current segments (when a code path ends).
func leaveFromCurrentSegment(a *Analyzer, node *ast.Node) {
	state := a.codePath.internal
	for _, currentSegment := range state.currentSegments {
		a.emitSegmentEnd(currentSegment, node)
	}
	state.currentSegments = []*CodePathSegment{}
}

// preprocess updates the code path for the position of node in its parent.
func preprocess(a *Analyzer, node *ast.Node) {
	state := a.codePath.internal
	parent := node.Parent

	switch parent.Type {
	case "CallExpression":
		if parent.Optional && len(parent.Arguments) >= 1 && parent.Arguments[0] == node {
			state.makeOptionalRight()
		}
	case "MemberExpression":
		if parent.Optional && parent.Property == node {
			state.makeOptionalRight()
		}
	case "LogicalExpression":
		if parent.Right == node && isHandledLogicalOperator(parent.Operator) {
			state.makeLogicalRight()
		}
	case "AssignmentExpression":
		if parent.Right == node && isLogicalAssignmentOperator(parent.Operator) {
			state.makeLogicalRight()
		}
	case "ConditionalExpression", "IfStatement":
		if parent.Consequent == node {
			state.makeIfConsequent()
		} else if parent.Alternate == node {
			state.makeIfAlternate()
		}
	case "SwitchCase":
		if len(parent.ConsequentList) > 0 && parent.ConsequentList[0] == node {
			state.makeSwitchCaseBody(false, parent.Test == nil)
		}
	case "TryStatement":
		if parent.Handler == node {
			state.makeCatchBlock()
		} else if parent.Finalizer == node {
			state.makeFinallyBlock()
		}
	case "WhileStatement":
		if parent.Test == node {
			state.makeWhileTest(isSimpleConstantTrue(node))
		} else {
			assert(parent.Body == node)
			state.makeWhileBody()
		}
	case "DoWhileStatement":
		if parent.Body == node {
			state.makeDoWhileBody()
		} else {
			assert(parent.Test == node)
			state.makeDoWhileTest(isSimpleConstantTrue(node))
		}
	case "ForStatement":
		if parent.Test == node {
			state.makeForTest(isSimpleConstantTrue(node))
		} else if parent.Update == node {
			state.makeForUpdate()
		} else if parent.Body == node {
			state.makeForBody()
		}
	case "ForInStatement", "ForOfStatement":
		if parent.Left == node {
			state.makeForInOfLeft()
		} else if parent.Right == node {
			state.makeForInOfRight()
		} else {
			assert(parent.Body == node)
			state.makeForInOfBody()
		}
	case "AssignmentPattern":
		if parent.Right == node {
			state.pushForkContext(false)
			state.forkBypassPath()
			state.forkPath()
		}
	}
}

func assert(ok bool) {
	if !ok {
		panic("AssertionError")
	}
}

// processCodePathToEnter updates the code path for the type of node on entering it.
func processCodePathToEnter(a *Analyzer, node *ast.Node) {
	codePath := a.codePath
	var state *CodePathState
	if codePath != nil {
		state = codePath.internal
	}
	parent := node.Parent

	startCodePath := func(origin string) {
		if codePath != nil {
			forwardCurrentToHead(a, node)
		}
		codePath = newCodePath(a.idGenerator.Next(), origin, codePath, a.onLooped)
		a.codePath = codePath
		state = codePath.internal
		a.inner.OnCodePathStart(codePath, node)
	}

	if isPropertyDefinitionValue(node) {
		startCodePath("class-field-initializer")
	}

	switch node.Type {
	case "Program":
		startCodePath("program")
	case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression":
		startCodePath("function")
	case "StaticBlock":
		startCodePath("class-static-block")
	case "ChainExpression":
		state.pushChainContext()
	case "CallExpression":
		if node.Optional {
			state.makeOptionalNode()
		}
	case "MemberExpression":
		if node.Optional {
			state.makeOptionalNode()
		}
	case "LogicalExpression":
		if isHandledLogicalOperator(node.Operator) {
			state.pushChoiceContext(node.Operator, isForkingByTrueOrFalse(node))
		}
	case "AssignmentExpression":
		if isLogicalAssignmentOperator(node.Operator) {
			state.pushChoiceContext(node.Operator[:len(node.Operator)-1], isForkingByTrueOrFalse(node))
		}
	case "ConditionalExpression", "IfStatement":
		state.pushChoiceContext("test", false)
	case "SwitchStatement":
		hasCase := false
		for _, c := range node.Cases {
			if isCaseNode(c) {
				hasCase = true
				break
			}
		}
		state.pushSwitchContext(hasCase, getLabel(node))
	case "TryStatement":
		state.pushTryContext(node.Finalizer != nil)
	case "SwitchCase":
		if parent.Discriminant != node && (len(parent.Cases) == 0 || parent.Cases[0] != node) {
			state.forkPath()
		}
	case "WhileStatement", "DoWhileStatement", "ForStatement", "ForInStatement", "ForOfStatement":
		state.pushLoopContext(node.Type, getLabel(node))
	case "LabeledStatement":
		if !isBreakableType(node.Body.Type) {
			state.pushBreakContext(false, node.Label.Name)
		}
	}

	forwardCurrentToHead(a, node)
}

// processCodePathToExit updates the code path for the type of node on leaving it.
func processCodePathToExit(a *Analyzer, node *ast.Node) {
	state := a.codePath.internal
	dontForward := false

	labelName := func() string {
		if node.Label != nil {
			return node.Label.Name
		}
		return ""
	}

	switch node.Type {
	case "ChainExpression":
		state.popChainContext()
	case "IfStatement", "ConditionalExpression":
		state.popChoiceContext()
	case "LogicalExpression":
		if isHandledLogicalOperator(node.Operator) {
			state.popChoiceContext()
		}
	case "AssignmentExpression":
		if isLogicalAssignmentOperator(node.Operator) {
			state.popChoiceContext()
		}
	case "SwitchStatement":
		state.popSwitchContext()
	case "SwitchCase":
		if len(node.ConsequentList) == 0 {
			state.makeSwitchCaseBody(true, node.Test == nil)
		}
		if state.forkContext.reachable() {
			dontForward = true
		}
	case "TryStatement":
		state.popTryContext()
	case "BreakStatement":
		forwardCurrentToHead(a, node)
		state.makeBreak(labelName())
		dontForward = true
	case "ContinueStatement":
		forwardCurrentToHead(a, node)
		state.makeContinue(labelName())
		dontForward = true
	case "ReturnStatement":
		forwardCurrentToHead(a, node)
		state.makeReturn()
		dontForward = true
	case "ThrowStatement":
		forwardCurrentToHead(a, node)
		state.makeThrow()
		dontForward = true
	case "Identifier":
		if isIdentifierReference(node) {
			state.makeFirstThrowablePathInTryOrCatchBlock()
			dontForward = true
		}
	case "CallExpression", "ImportExpression", "MemberExpression", "NewExpression":
		state.makeFirstThrowablePathInTryOrCatchBlock()
	case "YieldExpression":
		state.makeYield()
	case "WhileStatement", "DoWhileStatement", "ForStatement", "ForInStatement", "ForOfStatement":
		state.popLoopContext()
	case "AssignmentPattern":
		state.popForkContext()
	case "LabeledStatement":
		if !isBreakableType(node.Body.Type) {
			state.popBreakContext()
		}
	}

	if !dontForward {
		forwardCurrentToHead(a, node)
	}
}

// postprocess finalizes the code path of node when it ends one.
func postprocess(a *Analyzer, node *ast.Node) {
	endCodePath := func() {
		codePath := a.codePath
		codePath.internal.makeFinal()
		leaveFromCurrentSegment(a, node)
		a.inner.OnCodePathEnd(codePath, node)
		a.codePath = a.codePath.Upper
	}

	switch node.Type {
	case "Program", "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression", "StaticBlock":
		endCodePath()
	case "CallExpression":
		if node.Optional && len(node.Arguments) == 0 {
			a.codePath.internal.makeOptionalRight()
		}
	}

	if isPropertyDefinitionValue(node) {
		endCodePath()
	}
}

//------------------------------------------------------------------------------
// Public Interface
//------------------------------------------------------------------------------

// Analyzer is the CodePathAnalyzer: it wraps an EventSink, keeps the code path state while
// nodes are entered and left, and emits the code path events.
type Analyzer struct {
	inner       EventSink
	codePath    *CodePath
	idGenerator *IDGenerator
	currentNode *ast.Node
}

// NewAnalyzer returns an analyzer that wraps inner.
func NewAnalyzer(inner EventSink) *Analyzer {
	return &Analyzer{inner: inner, idGenerator: NewIDGenerator("s")}
}

// CodePath is the code path the analysis is in (nil outside the program).
func (a *Analyzer) CodePath() *CodePath { return a.codePath }

// CurrentNode is the node being entered or left (nil between calls).
func (a *Analyzer) CurrentNode() *ast.Node { return a.currentNode }

// EnterNode processes entering node (whose Parent must be set) and calls inner.EnterNode.
func (a *Analyzer) EnterNode(node *ast.Node) {
	a.currentNode = node
	if node.Parent != nil {
		preprocess(a, node)
	}
	processCodePathToEnter(a, node)
	a.inner.EnterNode(node)
	a.currentNode = nil
}

// LeaveNode processes leaving node and calls inner.LeaveNode.
func (a *Analyzer) LeaveNode(node *ast.Node) {
	a.currentNode = node
	processCodePathToExit(a, node)
	a.inner.LeaveNode(node)
	postprocess(a, node)
	a.currentNode = nil
}

func (a *Analyzer) onLooped(fromSegment, toSegment *CodePathSegment) {
	if fromSegment.Reachable && toSegment.Reachable {
		a.inner.OnCodePathSegmentLoop(fromSegment, toSegment, a.currentNode)
	}
}

// Traverse walks the tree from root as ESLint's Traverser does (ast.VisitorKeys order, nil
// children and array holes skipped), setting each node's Parent (root's to nil), and feeds
// the analyzer around sink: SourceCode#traverse for an ESTree.
func Traverse(root *ast.Node, sink EventSink) {
	a := NewAnalyzer(sink)
	var walk func(node, parent *ast.Node)
	walk = func(node, parent *ast.Node) {
		node.Parent = parent
		a.EnterNode(node)
		node.EachChild(func(child *ast.Node) { walk(child, node) })
		a.LeaveNode(node)
	}
	walk(root, nil)
}

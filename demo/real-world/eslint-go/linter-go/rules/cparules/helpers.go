// Ports the parts of eslint/lib/rules/utils/ast-utils.js, utils/code-path-utils.js and
// utils/fix-tracker.js (ESLint 10.15.0) that the rules of this group use. These are private
// copies under the JavaScript names until package astutils has them.

package cparules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
	"eslintgo/source"
)

func register(name string, r *rule.Rule) { rules.Register(name, r) }

//------------------------------------------------------------------------------
// A JavaScript Set of code path segments (insertion order, as the rules iterate it)
//------------------------------------------------------------------------------

type segSet struct{ list []*codepath.CodePathSegment }

func newSegSet() *segSet { return &segSet{} }

func (s *segSet) add(seg *codepath.CodePathSegment) {
	for _, x := range s.list {
		if x == seg {
			return
		}
	}
	s.list = append(s.list, seg)
}

func (s *segSet) delete(seg *codepath.CodePathSegment) {
	for i, x := range s.list {
		if x == seg {
			s.list = append(s.list[:i:i], s.list[i+1:]...)
			return
		}
	}
}

func (s *segSet) size() int { return len(s.list) }

// items is a snapshot of the set in iteration order.
func (s *segSet) items() []*codepath.CodePathSegment {
	return append([]*codepath.CodePathSegment(nil), s.list...)
}

// isAnySegmentReachable is code-path-utils.js isAnySegmentReachable.
func isAnySegmentReachable(segments []*codepath.CodePathSegment) bool {
	for _, s := range segments {
		if s.Reachable {
			return true
		}
	}
	return false
}

//------------------------------------------------------------------------------
// ast-utils.js
//------------------------------------------------------------------------------

// statementListParents is STATEMENT_LIST_PARENTS.
var statementListParents = map[string]bool{
	"Program": true, "BlockStatement": true, "StaticBlock": true, "SwitchCase": true,
}

// isFunction is isFunction (anyFunctionPattern).
func isFunction(node *ast.Node) bool {
	if node == nil {
		return false
	}
	switch node.Type {
	case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression":
		return true
	}
	return false
}

// isLoop is isLoop (anyLoopPattern).
func isLoop(node *ast.Node) bool {
	if node == nil {
		return false
	}
	switch node.Type {
	case "DoWhileStatement", "ForStatement", "ForInStatement", "ForOfStatement", "WhileStatement":
		return true
	}
	return false
}

// isInLoop is isInLoop.
func isInLoop(node *ast.Node) bool {
	for cur := node; cur != nil && !isFunction(cur); cur = cur.Parent {
		if isLoop(cur) {
			return true
		}
	}
	return false
}

// getUpperFunction is getUpperFunction.
func getUpperFunction(node *ast.Node) *ast.Node {
	for cur := node; cur != nil; cur = cur.Parent {
		if isFunction(cur) {
			return cur
		}
	}
	return nil
}

// isNullLiteral is isNullLiteral.
func isNullLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNull
}

// isNullOrUndefined is isNullOrUndefined.
func isNullOrUndefined(node *ast.Node) bool {
	return isNullLiteral(node) ||
		(node.Type == "Identifier" && node.Name == "undefined") ||
		(node.Type == "UnaryExpression" && node.Operator == "void")
}

// isCallee is isCallee.
func isCallee(node *ast.Node) bool {
	return node.Parent.Type == "CallExpression" && node.Parent.Callee == node
}

// literalString is String(node.value) for a Literal whose value is not null; ok is false when
// the value is null (or cannot be formatted here).
func literalString(node *ast.Node) (string, bool) {
	switch node.LitKind {
	case ast.LitString:
		return node.Str, true
	case ast.LitNumber:
		return numberToString(node.Num), true
	case ast.LitBool:
		if node.Bool {
			return "true", true
		}
		return "false", true
	case ast.LitRegExp:
		if node.RegexValueNull {
			return "", false
		}
		return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true
	case ast.LitBigInt:
		// String(BigInt) is the decimal digits: only plain decimal literals are known here.
		b := node.Bigint
		for i := 0; i < len(b); i++ {
			if b[i] < '0' || b[i] > '9' {
				rule.Bail("String() of bigint literal %s", b)
			}
		}
		b = strings.TrimLeft(b, "0")
		if b == "" {
			b = "0"
		}
		return b, true
	}
	return "", false
}

// getStaticStringValue is getStaticStringValue; ok false is null.
func getStaticStringValue(node *ast.Node) (string, bool) {
	switch node.Type {
	case "Literal":
		if s, ok := literalString(node); ok {
			return s, true
		}
		if isNullLiteral(node) {
			return "null", true
		}
		if node.Regex != nil {
			return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true
		}
		if node.LitKind == ast.LitBigInt {
			return node.Bigint, true
		}
	case "TemplateLiteral":
		if len(node.Expressions) == 0 && len(node.Quasis) == 1 {
			q := node.Quasis[0]
			if q.CookedNull {
				return "", false
			}
			return q.Cooked, true
		}
	}
	return "", false
}

// getStaticPropertyName is getStaticPropertyName; ok false is null.
func getStaticPropertyName(node *ast.Node) (string, bool) {
	if node == nil {
		return "", false
	}
	var prop *ast.Node
	switch node.Type {
	case "ChainExpression":
		return getStaticPropertyName(node.Expression)
	case "Property", "PropertyDefinition", "MethodDefinition":
		prop = node.Key
	case "MemberExpression":
		prop = node.Property
	}
	if prop != nil {
		if prop.Type == "Identifier" && !node.Computed {
			return prop.Name, true
		}
		return getStaticStringValue(prop)
	}
	return "", false
}

// skipChainExpression is skipChainExpression.
func skipChainExpression(node *ast.Node) *ast.Node {
	if node != nil && node.Type == "ChainExpression" {
		return node.Expression
	}
	return node
}

// isSpecificMemberAccess is isSpecificMemberAccess with string names.
func isSpecificMemberAccess(node *ast.Node, objectName, propertyName string) bool {
	checkNode := skipChainExpression(node)
	if checkNode.Type != "MemberExpression" {
		return false
	}
	if objectName != "" && !(checkNode.Object.Type == "Identifier" && checkNode.Object.Name == objectName) {
		return false
	}
	if propertyName != "" {
		name, ok := getStaticPropertyName(checkNode)
		if !ok || name != propertyName {
			return false
		}
	}
	return true
}

// isArgumentOfGlobalMethodCall is isArgumentOfGlobalMethodCall.
func isArgumentOfGlobalMethodCall(node *ast.Node, sc *source.SourceCode, objectName, methodName string, index int) bool {
	callNode := node.Parent
	return callNode.Type == "CallExpression" &&
		index < len(callNode.Arguments) && callNode.Arguments[index] == node &&
		isSpecificMemberAccess(callNode.Callee, objectName, methodName) &&
		sc.IsGlobalReference(skipChainExpression(callNode.Callee).Object)
}

// isPropertyDescriptor is isPropertyDescriptor.
func isPropertyDescriptor(node *ast.Node, sc *source.SourceCode) bool {
	if isArgumentOfGlobalMethodCall(node, sc, "Object", "defineProperty", 2) ||
		isArgumentOfGlobalMethodCall(node, sc, "Reflect", "defineProperty", 2) {
		return true
	}
	parent := node.Parent
	if parent.Type == "Property" && parent.Value == node {
		grandparent := parent.Parent
		if grandparent.Type == "ObjectExpression" &&
			(isArgumentOfGlobalMethodCall(grandparent, sc, "Object", "create", 1) ||
				isArgumentOfGlobalMethodCall(grandparent, sc, "Object", "defineProperties", 1)) {
			return true
		}
	}
	return false
}

func isPunct(t *ast.Token, v string) bool {
	return t != nil && t.Type == "Punctuator" && t.Value == v
}

func isOpeningParenToken(t *ast.Token) bool { return isPunct(t, "(") }
func isClosingParenToken(t *ast.Token) bool { return isPunct(t, ")") }
func isArrowToken(t *ast.Token) bool        { return isPunct(t, "=>") }

// getOpeningParenOfParams is getOpeningParenOfParams.
func getOpeningParenOfParams(node *ast.Node, sc *source.SourceCode) *ast.Token {
	if node.Type == "ArrowFunctionExpression" && len(node.Params) == 1 {
		argToken := sc.GetFirstToken(node.Params[0])
		maybeParenToken := sc.GetTokenBefore(argToken)
		if isOpeningParenToken(maybeParenToken) {
			return maybeParenToken
		}
		return argToken
	}
	if node.ID != nil {
		return sc.GetTokenAfter(node.ID, source.Filter(isOpeningParenToken))
	}
	return sc.GetFirstToken(node, source.Filter(isOpeningParenToken))
}

// getFunctionHeadLoc is getFunctionHeadLoc.
func getFunctionHeadLoc(node *ast.Node, sc *source.SourceCode) ast.SourceLocation {
	parent := node.Parent
	var start, end ast.Position
	switch {
	case parent.Type == "Property" || parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition":
		start = parent.Loc.Start
		end = mustToken(getOpeningParenOfParams(node, sc)).Loc.Start
	case node.Type == "ArrowFunctionExpression":
		arrowToken := mustToken(sc.GetTokenBefore(node.Body, source.Filter(isArrowToken)))
		start = arrowToken.Loc.Start
		end = arrowToken.Loc.End
	default:
		start = node.Loc.Start
		end = mustToken(getOpeningParenOfParams(node, sc)).Loc.Start
	}
	return ast.SourceLocation{Start: start, End: end}
}

func mustToken(t *ast.Token) *ast.Token {
	if t == nil {
		rule.Bail("token not found (TypeError in the JavaScript)")
	}
	return t
}

// getFunctionNameWithKind is getFunctionNameWithKind.
func getFunctionNameWithKind(node *ast.Node) string {
	parent := node.Parent
	var tokens []string
	if parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition" {
		if parent.Static {
			tokens = append(tokens, "static")
		}
		if !parent.Computed && parent.Key != nil && parent.Key.Type == "PrivateIdentifier" {
			tokens = append(tokens, "private")
		}
	}
	if node.Async {
		tokens = append(tokens, "async")
	}
	if node.Generator {
		tokens = append(tokens, "generator")
	}
	if parent.Type == "Property" || parent.Type == "MethodDefinition" {
		if parent.Kind == "constructor" {
			return "constructor"
		}
		switch parent.Kind {
		case "get":
			tokens = append(tokens, "getter")
		case "set":
			tokens = append(tokens, "setter")
		default:
			tokens = append(tokens, "method")
		}
	} else if parent.Type == "PropertyDefinition" {
		tokens = append(tokens, "method")
	} else {
		if node.Type == "ArrowFunctionExpression" {
			tokens = append(tokens, "arrow")
		}
		tokens = append(tokens, "function")
	}
	if parent.Type == "Property" || parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition" {
		if !parent.Computed && parent.Key.Type == "PrivateIdentifier" {
			tokens = append(tokens, "#"+parent.Key.Name)
		} else if name, ok := getStaticPropertyName(parent); ok {
			tokens = append(tokens, "'"+name+"'")
		} else if node.ID != nil {
			tokens = append(tokens, "'"+node.ID.Name+"'")
		}
	} else if node.ID != nil {
		tokens = append(tokens, "'"+node.ID.Name+"'")
	}
	return strings.Join(tokens, " ")
}

// getPrecedence is getPrecedence.
func getPrecedence(node *ast.Node) int {
	switch node.Type {
	case "SequenceExpression":
		return 0
	case "AssignmentExpression", "ArrowFunctionExpression", "YieldExpression":
		return 1
	case "ConditionalExpression":
		return 3
	}
	if node.Type == "LogicalExpression" {
		switch node.Operator {
		case "||", "??":
			return 4
		case "&&":
			return 5
		}
	}
	if node.Type == "LogicalExpression" || node.Type == "BinaryExpression" {
		switch node.Operator {
		case "|":
			return 6
		case "^":
			return 7
		case "&":
			return 8
		case "==", "!=", "===", "!==":
			return 9
		case "<", "<=", ">", ">=", "in", "instanceof":
			return 10
		case "<<", ">>", ">>>":
			return 11
		case "+", "-":
			return 12
		case "*", "/", "%":
			return 13
		case "**":
			return 15
		}
		return 16
	}
	switch node.Type {
	case "UnaryExpression", "AwaitExpression":
		return 16
	case "UpdateExpression":
		return 17
	case "CallExpression", "ChainExpression", "ImportExpression":
		return 18
	case "NewExpression":
		return 19
	}
	if _, ok := ast.VisitorKeys[node.Type]; ok {
		return 20
	}
	return -1
}

func isLogicalExpression(node *ast.Node) bool {
	return node.Type == "LogicalExpression" && (node.Operator == "&&" || node.Operator == "||")
}

func isCoalesceExpression(node *ast.Node) bool {
	return node.Type == "LogicalExpression" && node.Operator == "??"
}

// isMixedLogicalAndCoalesceExpressions is isMixedLogicalAndCoalesceExpressions.
func isMixedLogicalAndCoalesceExpressions(left, right *ast.Node) bool {
	return (isLogicalExpression(left) && isCoalesceExpression(right)) ||
		(isCoalesceExpression(left) && isLogicalExpression(right))
}

// isLogicalAssignmentOperator is isLogicalAssignmentOperator.
func isLogicalAssignmentOperator(op string) bool {
	return op == "&&=" || op == "||=" || op == "??="
}

// canTokensBeAdjacent is canTokensBeAdjacent for two tokens (the string forms the rules here
// pass are given as tokens of the type espree gives them).
func canTokensBeAdjacent(leftToken, rightToken *ast.Token) bool {
	if leftToken.Type == "Shebang" || leftToken.Type == "Hashbang" {
		return false
	}
	if leftToken.Type == "Punctuator" || rightToken.Type == "Punctuator" {
		if leftToken.Type == "Punctuator" && rightToken.Type == "Punctuator" {
			plus := func(v string) bool { return v == "+" || v == "++" }
			minus := func(v string) bool { return v == "-" || v == "--" }
			return !((plus(leftToken.Value) && plus(rightToken.Value)) ||
				(minus(leftToken.Value) && minus(rightToken.Value)))
		}
		if leftToken.Type == "Punctuator" && leftToken.Value == "/" {
			return rightToken.Type != "Block" && rightToken.Type != "Line" && rightToken.Type != "RegularExpression"
		}
		return true
	}
	if leftToken.Type == "String" || rightToken.Type == "String" ||
		leftToken.Type == "Template" || rightToken.Type == "Template" {
		return true
	}
	if leftToken.Type != "Numeric" && rightToken.Type == "Numeric" && strings.HasPrefix(rightToken.Value, ".") {
		return true
	}
	if leftToken.Type == "Block" || rightToken.Type == "Block" || rightToken.Type == "Line" {
		return true
	}
	if rightToken.Type == "PrivateIdentifier" {
		return true
	}
	return false
}

// isReferenceToGlobalVariable is isReferenceToGlobalVariable.
func isReferenceToGlobalVariable(sc *scope.Scope, node *ast.Node) bool {
	for _, ref := range sc.References {
		if ref.Identifier == node {
			return ref.Resolved != nil && ref.Resolved.Scope.Type == "global" && len(ref.Resolved.Defs) == 0
		}
	}
	return false
}

// literalTruthy is !!node.value of a Literal (getBooleanValue's non-null branch and the
// rest); known is false when the value is null and not the null literal or a regex.
func literalTruthy(node *ast.Node) (truthy, known bool) {
	switch node.LitKind {
	case ast.LitString:
		return node.Str != "", true
	case ast.LitNumber:
		return node.Num != 0 && node.Num == node.Num, true
	case ast.LitBool:
		return node.Bool, true
	case ast.LitNull:
		return false, true
	case ast.LitRegExp:
		return true, true
	case ast.LitBigInt:
		b := node.Bigint
		if len(b) > 2 && b[0] == '0' && (b[1] == 'x' || b[1] == 'X' || b[1] == 'o' || b[1] == 'O' || b[1] == 'b' || b[1] == 'B') {
			b = b[2:]
		}
		return strings.Trim(b, "0_") != "", true
	}
	return false, false
}

// getBooleanValue is getBooleanValue: 1 truthy, 0 falsy, -1 null (unknown).
func getBooleanValue(node *ast.Node) int {
	switch node.LitKind {
	case ast.LitNull:
		if node.Raw == "null" {
			return 0
		}
		return -1
	case ast.LitRegExp:
		return 1
	}
	t, known := literalTruthy(node)
	if !known {
		return -1
	}
	if t {
		return 1
	}
	return 0
}

// isLogicalIdentity is isLogicalIdentity.
func isLogicalIdentity(node *ast.Node, operator string) bool {
	switch node.Type {
	case "Literal":
		return (operator == "||" && getBooleanValue(node) == 1) ||
			(operator == "&&" && getBooleanValue(node) == 0)
	case "UnaryExpression":
		return operator == "&&" && node.Operator == "void"
	case "LogicalExpression":
		return operator == node.Operator &&
			(isLogicalIdentity(node.Left, operator) || isLogicalIdentity(node.Right, operator))
	case "AssignmentExpression":
		return (node.Operator == "||=" || node.Operator == "&&=") &&
			operator == node.Operator[:len(node.Operator)-1] &&
			isLogicalIdentity(node.Right, operator)
	}
	return false
}

// isConstant is isConstant.
func isConstant(sc *scope.Scope, node *ast.Node, inBooleanPosition bool) bool {
	if node == nil {
		return true
	}
	switch node.Type {
	case "Literal", "ArrowFunctionExpression", "FunctionExpression":
		return true
	case "ClassExpression", "ObjectExpression":
		return true
	case "TemplateLiteral":
		if inBooleanPosition {
			for _, q := range node.Quasis {
				if q.CookedNull {
					rule.Bail("isConstant: template quasi with null cooked value")
				}
				if q.Cooked != "" {
					return true
				}
			}
		}
		for _, e := range node.Expressions {
			if !isConstant(sc, e, false) {
				return false
			}
		}
		return true
	case "ArrayExpression":
		if !inBooleanPosition {
			for _, e := range node.Elements {
				if !isConstant(sc, e, false) {
					return false
				}
			}
			return true
		}
		return true
	case "UnaryExpression":
		if node.Operator == "void" || (node.Operator == "typeof" && inBooleanPosition) {
			return true
		}
		if node.Operator == "!" {
			return isConstant(sc, node.Argument, true)
		}
		return isConstant(sc, node.Argument, false)
	case "BinaryExpression":
		return isConstant(sc, node.Left, false) && isConstant(sc, node.Right, false) && node.Operator != "in"
	case "LogicalExpression":
		isLeftConstant := isConstant(sc, node.Left, inBooleanPosition)
		isRightConstant := isConstant(sc, node.Right, inBooleanPosition)
		isLeftShortCircuit := isLeftConstant && isLogicalIdentity(node.Left, node.Operator)
		isRightShortCircuit := inBooleanPosition && isRightConstant && isLogicalIdentity(node.Right, node.Operator)
		return (isLeftConstant && isRightConstant) || isLeftShortCircuit || isRightShortCircuit
	case "NewExpression":
		return inBooleanPosition
	case "AssignmentExpression":
		if node.Operator == "=" {
			return isConstant(sc, node.Right, inBooleanPosition)
		}
		if (node.Operator == "||=" || node.Operator == "&&=") && inBooleanPosition {
			return isLogicalIdentity(node.Right, node.Operator[:len(node.Operator)-1])
		}
		return false
	case "SequenceExpression":
		return isConstant(sc, node.Expressions[len(node.Expressions)-1], inBooleanPosition)
	case "SpreadElement":
		return isConstant(sc, node.Argument, inBooleanPosition)
	case "CallExpression":
		if node.Callee.Type == "Identifier" && node.Callee.Name == "Boolean" {
			if len(node.Arguments) == 0 || isConstant(sc, node.Arguments[0], true) {
				return isReferenceToGlobalVariable(sc, node.Callee)
			}
		}
		return false
	case "Identifier":
		return node.Name == "undefined" && isReferenceToGlobalVariable(sc, node)
	}
	return false
}

// canContinueExpressionInClassBody is canContinueExpressionInClassBody.
func canContinueExpressionInClassBody(token *ast.Token) bool {
	return (token.Type == "Punctuator" && (token.Value == "[" || token.Value == "*")) ||
		((token.Type == "Identifier" || token.Type == "Keyword") && (token.Value == "in" || token.Value == "instanceof"))
}

// needsPrecedingSemicolon is needsPrecedingSemicolon (without the TypeScript node types,
// which espree never produces).
func needsPrecedingSemicolon(sc *source.SourceCode, node *ast.Node) bool {
	prevToken := sc.GetTokenBefore(node)
	if prevToken == nil {
		return false
	}
	if prevToken.Type == "Punctuator" {
		switch prevToken.Value {
		case ":", ";", "{", "=>", "++", "--":
			return false
		}
	}
	prevNode := sc.GetNodeByRangeIndex(prevToken.Range[0])
	if prevNode == nil {
		rule.Bail("needsPrecedingSemicolon: no node at the previous token")
	}
	if prevNode.Parent == nil {
		rule.Bail("needsPrecedingSemicolon: previous node is the Program")
	}
	if (prevNode.Parent.Type == "PropertyDefinition" && prevNode.Parent.Key == prevNode) ||
		(prevNode.Type == "PropertyDefinition" && isPunct(prevToken, "]")) {
		return false
	}
	if isClosingParenToken(prevToken) {
		switch prevNode.Type {
		case "DoWhileStatement", "ForInStatement", "ForOfStatement", "ForStatement", "IfStatement", "WhileStatement", "WithStatement":
			return false
		}
		return true
	}
	if isPunct(prevToken, "}") {
		return (prevNode.Type == "BlockStatement" && prevNode.Parent.Type == "FunctionExpression" &&
			prevNode.Parent.Parent.Type != "MethodDefinition") ||
			(prevNode.Type == "ClassBody" && prevNode.Parent.Type == "ClassExpression") ||
			prevNode.Type == "ObjectExpression"
	}
	if prevToken.Type == "Identifier" || prevToken.Type == "Keyword" {
		if prevNode.Parent.Type == "VariableDeclarator" && prevNode.Parent.Init == nil {
			return false
		}
		if prevNode.Parent.Type == "BreakStatement" || prevNode.Parent.Type == "ContinueStatement" {
			return false
		}
		nodeType := map[string]string{
			"break": "BreakStatement", "continue": "ContinueStatement", "debugger": "DebuggerStatement",
			"do": "DoWhileStatement", "else": "IfStatement", "return": "ReturnStatement", "yield": "YieldExpression",
		}[prevToken.Value]
		// NODE_TYPES_BY_KEYWORD[keyword] is undefined for other keywords: prevNode.type !== undefined.
		if nodeType == "" {
			return true
		}
		return prevNode.Type != nodeType
	}
	if prevToken.Type == "String" {
		switch prevNode.Parent.Type {
		case "ExportAllDeclaration", "ExportNamedDeclaration", "ImportDeclaration":
			return false
		}
		return true
	}
	return true
}

//------------------------------------------------------------------------------
// fix-tracker.js
//------------------------------------------------------------------------------

// fixTracker is FixTracker.
type fixTracker struct {
	fixer         *rule.Fixer
	sc            *source.SourceCode
	retainedRange *[2]int
}

func newFixTracker(fixer *rule.Fixer, sc *source.SourceCode) *fixTracker {
	return &fixTracker{fixer: fixer, sc: sc}
}

func (t *fixTracker) retainRange(r [2]int) *fixTracker {
	t.retainedRange = &r
	return t
}

func (t *fixTracker) retainEnclosingFunction(node *ast.Node) *fixTracker {
	if fn := getUpperFunction(node); fn != nil {
		return t.retainRange(fn.Range)
	}
	return t.retainRange(t.sc.AST.Range)
}

func (t *fixTracker) replaceTextRange(r [2]int, text string) rule.Fix {
	actual := r
	if t.retainedRange != nil {
		actual = [2]int{min(t.retainedRange[0], r[0]), max(t.retainedRange[1], r[1])}
	}
	return t.fixer.ReplaceTextRange(actual, t.sc.Slice(actual[0], r[0])+text+t.sc.Slice(r[1], actual[1]))
}

func (t *fixTracker) remove(n source.Ranged) rule.Fix {
	return t.replaceTextRange([2]int{n.Start(), n.End()}, "")
}

func numberToString(f float64) string { return jsval.NumberToString(f) }

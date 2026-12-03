// Ports the parts of eslint/lib/rules/utils/ast-utils.js (ESLint 10.15.0) the rules of this
// group use, as private copies under their JavaScript names until package astutils has them:
// isFunction, isNullLiteral, getStaticStringValue, getStaticPropertyName, skipChainExpression,
// isSpecificId, isSpecificMemberAccess, equalLiteralValue, isSameReference, isParenthesised,
// getOpeningParenOfParams, equalTokens, getBooleanValue, isLogicalIdentity,
// isReferenceToGlobalVariable, isConstant, getVariableByName, getPrecedence,
// getFunctionHeadLoc, isStaticTemplateLiteral.

package astrules

import (
	"math/big"
	"sort"
	"strings"

	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/jsval"
	"eslintgo/scope"
	"eslintgo/source"
)

// isFunction is astUtils.isFunction.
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

// isNullLiteral is astUtils.isNullLiteral.
func isNullLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNull
}

// isStaticTemplateLiteral is astUtils.isStaticTemplateLiteral.
func isStaticTemplateLiteral(node *ast.Node) bool {
	return node.Type == "TemplateLiteral" && len(node.Expressions) == 0
}

// literalValueIsNull is `node.value === null` for a Literal: null, or a regex the engine
// could not build.
func literalValueIsNull(node *ast.Node) bool {
	return node.LitKind == ast.LitNull || (node.LitKind == ast.LitRegExp && node.RegexValueNull)
}

// bigintValue is the value of a bigint literal's `bigint` text (decimal, 0x, 0o, 0b).
func bigintValue(s string) *big.Int {
	v := new(big.Int)
	base := 10
	if len(s) > 1 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			base, s = 16, s[2:]
		case 'o', 'O':
			base, s = 8, s[2:]
		case 'b', 'B':
			base, s = 2, s[2:]
		}
	}
	if _, ok := v.SetString(s, base); !ok {
		panic("astrules: bad bigint " + s)
	}
	return v
}

// regexpFlagsCanonical is RegExp.prototype.flags: the flags in the engine's order.
func regexpFlagsCanonical(flags string) string {
	b := []byte(flags)
	const order = "dgimsuvy"
	sort.SliceStable(b, func(i, j int) bool {
		return strings.IndexByte(order, b[i]) < strings.IndexByte(order, b[j])
	})
	return string(b)
}

// literalString is String(node.value) for a Literal whose value is not null.
func literalString(node *ast.Node) string {
	switch node.LitKind {
	case ast.LitString:
		return node.Str
	case ast.LitNumber:
		return jsval.NumberToString(node.Num)
	case ast.LitBool:
		if node.Bool {
			return "true"
		}
		return "false"
	case ast.LitBigInt:
		return bigintValue(node.Bigint).String()
	case ast.LitRegExp:
		// RegExp.prototype.toString: "/" + source + "/" + flags. A literal's source is its
		// pattern as written.
		return "/" + node.Regex.Pattern + "/" + regexpFlagsCanonical(node.Regex.Flags)
	}
	return "null"
}

// getStaticStringValue is getStaticStringValue: ok false for the JavaScript's null.
func getStaticStringValue(node *ast.Node) (string, bool) {
	switch node.Type {
	case "Literal":
		if literalValueIsNull(node) {
			if isNullLiteral(node) {
				return "null", true
			}
			if node.Regex != nil {
				return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true
			}
		} else {
			return literalString(node), true
		}
	case "TemplateLiteral":
		if len(node.Expressions) == 0 && len(node.Quasis) == 1 {
			q := node.Quasis[0]
			if q.CookedNull {
				// cooked is null: the JavaScript returns null.
				return "", false
			}
			return q.Cooked, true
		}
	}
	return "", false
}

// getStaticPropertyName is getStaticPropertyName: ok false for null.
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

// isSpecificId is isSpecificId with a string name.
func isSpecificId(node *ast.Node, name string) bool {
	return node.Type == "Identifier" && node.Name == name
}

// isSpecificMemberAccess is isSpecificMemberAccess with string names ("" = not checked).
func isSpecificMemberAccess(node *ast.Node, objectName, propertyName string) bool {
	checkNode := skipChainExpression(node)
	if checkNode.Type != "MemberExpression" {
		return false
	}
	if objectName != "" && !isSpecificId(checkNode.Object, objectName) {
		return false
	}
	if propertyName != "" {
		actual, ok := getStaticPropertyName(checkNode)
		if !ok || actual != propertyName {
			return false
		}
	}
	return true
}

// literalStrictEquals is `left.value === right.value` for two Literals.
func literalStrictEquals(left, right *ast.Node) bool {
	if left.LitKind == ast.LitRegExp || right.LitKind == ast.LitRegExp {
		// Two RegExp objects are never the same object; a null value (no engine support) is
		// null. Callers handle regexes before this.
		return literalValueIsNull(left) && literalValueIsNull(right)
	}
	if left.LitKind != right.LitKind {
		return false
	}
	switch left.LitKind {
	case ast.LitString:
		return left.Str == right.Str
	case ast.LitNumber:
		return left.Num == right.Num
	case ast.LitBool:
		return left.Bool == right.Bool
	case ast.LitNull:
		return true
	case ast.LitBigInt:
		return bigintValue(left.Bigint).Cmp(bigintValue(right.Bigint)) == 0
	}
	return false
}

// equalLiteralValue is equalLiteralValue.
func equalLiteralValue(left, right *ast.Node) bool {
	if left.Regex != nil || right.Regex != nil {
		return left.Regex != nil && right.Regex != nil &&
			left.Regex.Pattern == right.Regex.Pattern && left.Regex.Flags == right.Regex.Flags
	}
	lb, rb := left.LitKind == ast.LitBigInt && left.Bigint != "", right.LitKind == ast.LitBigInt && right.Bigint != ""
	if lb || rb {
		return lb && rb && left.Bigint == right.Bigint
	}
	return literalStrictEquals(left, right)
}

// isSameReference is isSameReference(left, right, disableStaticComputedKey).
func isSameReference(left, right *ast.Node, disableStaticComputedKey bool) bool {
	if left.Type != right.Type {
		if left.Type == "ChainExpression" {
			return isSameReference(left.Expression, right, disableStaticComputedKey)
		}
		if right.Type == "ChainExpression" {
			return isSameReference(left, right.Expression, disableStaticComputedKey)
		}
		return false
	}
	switch left.Type {
	case "Super", "ThisExpression":
		return true
	case "Identifier", "PrivateIdentifier":
		return left.Name == right.Name
	case "Literal":
		return equalLiteralValue(left, right)
	case "ChainExpression":
		return isSameReference(left.Expression, right.Expression, disableStaticComputedKey)
	case "MemberExpression":
		if !disableStaticComputedKey {
			nameA, ok := getStaticPropertyName(left)
			if ok {
				nameB, okB := getStaticPropertyName(right)
				return isSameReference(left.Object, right.Object, disableStaticComputedKey) && okB && nameA == nameB
			}
		}
		return left.Computed == right.Computed &&
			isSameReference(left.Object, right.Object, disableStaticComputedKey) &&
			isSameReference(left.Property, right.Property, disableStaticComputedKey)
	}
	return false
}

// isParenthesised is isParenthesised(sourceCode, node).
func isParenthesised(sc *source.SourceCode, node *ast.Node) bool {
	previousToken := sc.GetTokenBefore(node)
	nextToken := sc.GetTokenAfter(node)
	return previousToken != nil && nextToken != nil &&
		previousToken.Value == "(" && previousToken.Range[1] <= node.Range[0] &&
		nextToken.Value == ")" && nextToken.Range[0] >= node.Range[1]
}

// getOpeningParenOfParams is getOpeningParenOfParams.
func getOpeningParenOfParams(node *ast.Node, sc *source.SourceCode) *ast.Token {
	if node.Type == "ArrowFunctionExpression" && len(node.Params) == 1 {
		argToken := sc.GetFirstToken(node.Params[0])
		maybeParenToken := sc.GetTokenBefore(argToken)
		if eslintutils.IsOpeningParenToken(maybeParenToken) {
			return maybeParenToken
		}
		return argToken
	}
	if node.ID != nil {
		return sc.GetTokenAfter(node.ID, source.Filter(eslintutils.IsOpeningParenToken))
	}
	return sc.GetFirstToken(node, source.Filter(eslintutils.IsOpeningParenToken))
}

// equalTokens is equalTokens.
func equalTokens(left, right *ast.Node, sc *source.SourceCode) bool {
	tokensL := sc.GetTokens(left)
	tokensR := sc.GetTokens(right)
	if len(tokensL) != len(tokensR) {
		return false
	}
	for i := range tokensL {
		if tokensL[i].Type != tokensR[i].Type || tokensL[i].Value != tokensR[i].Value {
			return false
		}
	}
	return true
}

// boolOrNull is a boolean or null (getBooleanValue's result).
type boolOrNull int

const (
	boolNull boolOrNull = iota
	boolTrue
	boolFalse
)

// getBooleanValue is getBooleanValue for a Literal.
func getBooleanValue(node *ast.Node) boolOrNull {
	if literalValueIsNull(node) {
		if node.Raw == "null" {
			return boolFalse
		}
		if node.Regex != nil {
			return boolTrue
		}
		return boolNull
	}
	var t bool
	switch node.LitKind {
	case ast.LitString:
		t = node.Str != ""
	case ast.LitNumber:
		t = jsval.Truthy(node.Num)
	case ast.LitBool:
		t = node.Bool
	case ast.LitBigInt:
		t = bigintValue(node.Bigint).Sign() != 0
	case ast.LitRegExp:
		t = true
	}
	if t {
		return boolTrue
	}
	return boolFalse
}

// isLogicalIdentity is isLogicalIdentity.
func isLogicalIdentity(node *ast.Node, operator string) bool {
	switch node.Type {
	case "Literal":
		b := getBooleanValue(node)
		return (operator == "||" && b == boolTrue) || (operator == "&&" && b == boolFalse)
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

// isReferenceToGlobalVariable is isReferenceToGlobalVariable(scope, node).
func isReferenceToGlobalVariable(s *scope.Scope, node *ast.Node) bool {
	for _, ref := range s.References {
		if ref.Identifier == node {
			return ref.Resolved != nil && ref.Resolved.Scope.Type == "global" && len(ref.Resolved.Defs) == 0
		}
	}
	return false
}

// isConstant is isConstant(scope, node, inBooleanPosition).
func isConstant(s *scope.Scope, node *ast.Node, inBooleanPosition bool) bool {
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
				if q.Cooked != "" {
					return true
				}
			}
		}
		for _, e := range node.Expressions {
			if !isConstant(s, e, false) {
				return false
			}
		}
		return true
	case "ArrayExpression":
		if !inBooleanPosition {
			for _, e := range node.Elements {
				if !isConstant(s, e, false) {
					return false
				}
			}
		}
		return true
	case "UnaryExpression":
		if node.Operator == "void" || (node.Operator == "typeof" && inBooleanPosition) {
			return true
		}
		if node.Operator == "!" {
			return isConstant(s, node.Argument, true)
		}
		return isConstant(s, node.Argument, false)
	case "BinaryExpression":
		return isConstant(s, node.Left, false) && isConstant(s, node.Right, false) && node.Operator != "in"
	case "LogicalExpression":
		isLeftConstant := isConstant(s, node.Left, inBooleanPosition)
		isRightConstant := isConstant(s, node.Right, inBooleanPosition)
		isLeftShortCircuit := isLeftConstant && isLogicalIdentity(node.Left, node.Operator)
		isRightShortCircuit := inBooleanPosition && isRightConstant && isLogicalIdentity(node.Right, node.Operator)
		return (isLeftConstant && isRightConstant) || isLeftShortCircuit || isRightShortCircuit
	case "NewExpression":
		return inBooleanPosition
	case "AssignmentExpression":
		if node.Operator == "=" {
			return isConstant(s, node.Right, inBooleanPosition)
		}
		if (node.Operator == "||=" || node.Operator == "&&=") && inBooleanPosition {
			return isLogicalIdentity(node.Right, node.Operator[:len(node.Operator)-1])
		}
		return false
	case "SequenceExpression":
		return isConstant(s, node.Expressions[len(node.Expressions)-1], inBooleanPosition)
	case "SpreadElement":
		return isConstant(s, node.Argument, inBooleanPosition)
	case "CallExpression":
		if node.Callee.Type == "Identifier" && node.Callee.Name == "Boolean" {
			if len(node.Arguments) == 0 || isConstant(s, node.Arguments[0], true) {
				return isReferenceToGlobalVariable(s, node.Callee)
			}
		}
		return false
	case "Identifier":
		return node.Name == "undefined" && isReferenceToGlobalVariable(s, node)
	}
	return false
}

// getVariableByName is getVariableByName(initScope, name).
func getVariableByName(initScope *scope.Scope, name string) *scope.Variable {
	for s := initScope; s != nil; s = s.Upper {
		if v := s.Set[name]; v != nil {
			return v
		}
	}
	return nil
}

// getPrecedence is getPrecedence(node).
func getPrecedence(node *ast.Node) int {
	switch node.Type {
	case "SequenceExpression":
		return 0
	case "AssignmentExpression", "ArrowFunctionExpression", "YieldExpression":
		return 1
	case "ConditionalExpression":
		return 3
	case "LogicalExpression", "BinaryExpression":
		if node.Type == "LogicalExpression" {
			switch node.Operator {
			case "||", "??":
				return 4
			case "&&":
				return 5
			}
		}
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

// getFunctionHeadLoc is getFunctionHeadLoc(node, sourceCode).
func getFunctionHeadLoc(node *ast.Node, sc *source.SourceCode) ast.SourceLocation {
	parent := node.Parent
	var start, end ast.Position
	switch {
	case parent.Type == "Property" || parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition":
		start = parent.Loc.Start
		end = getOpeningParenOfParams(node, sc).Loc.Start
	case node.Type == "ArrowFunctionExpression":
		arrowToken := sc.GetTokenBefore(node.Body, source.Filter(eslintutils.IsArrowToken))
		start = arrowToken.Loc.Start
		end = arrowToken.Loc.End
	default:
		start = node.Loc.Start
		end = getOpeningParenOfParams(node, sc).Loc.Start
	}
	return ast.SourceLocation{Start: start, End: end}
}

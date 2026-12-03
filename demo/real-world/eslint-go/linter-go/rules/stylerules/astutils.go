// Ports the parts of eslint/lib/rules/utils/ast-utils.js, utils/keywords.js,
// utils/string-utils.js and utils/fix-tracker.js (ESLint 10.15.0) that the stylerules need.
// These are private copies under the JavaScript names until package astutils has them.

package stylerules

import (
	"math/big"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

// keywords is utils/keywords.js.
var keywords = map[string]bool{}

func init() {
	for _, k := range []string{
		"abstract", "boolean", "break", "byte", "case", "catch", "char", "class", "const",
		"continue", "debugger", "default", "delete", "do", "double", "else", "enum", "export",
		"extends", "false", "final", "finally", "float", "for", "function", "goto", "if",
		"implements", "import", "in", "instanceof", "int", "interface", "long", "native", "new",
		"null", "package", "private", "protected", "public", "return", "short", "static",
		"super", "switch", "synchronized", "this", "throw", "throws", "transient", "true", "try",
		"typeof", "var", "void", "volatile", "while", "with",
	} {
		keywords[k] = true
	}
}

// statementListParents is STATEMENT_LIST_PARENTS.
var statementListParents = map[string]bool{
	"Program": true, "BlockStatement": true, "StaticBlock": true, "SwitchCase": true,
}

func isPunct(t *ast.Token, v string) bool { return t.Value == v && t.Type == "Punctuator" }

func isArrowToken(t *ast.Token) bool          { return isPunct(t, "=>") }
func isSemicolonToken(t *ast.Token) bool      { return isPunct(t, ";") }
func isOpeningParenToken(t *ast.Token) bool   { return isPunct(t, "(") }
func isClosingParenToken(t *ast.Token) bool   { return isPunct(t, ")") }
func isOpeningBracketToken(t *ast.Token) bool { return isPunct(t, "[") }
func isClosingBracketToken(t *ast.Token) bool { return isPunct(t, "]") }
func isOpeningBraceToken(t *ast.Token) bool   { return isPunct(t, "{") }
func isClosingBraceToken(t *ast.Token) bool   { return isPunct(t, "}") }
func isKeywordToken(t *ast.Token) bool        { return t.Type == "Keyword" }
func isCommentToken(t *ast.Token) bool {
	return t.Type == "Line" || t.Type == "Block" || t.Type == "Shebang"
}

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

// getUpperFunction is astUtils.getUpperFunction.
func getUpperFunction(node *ast.Node) *ast.Node {
	for n := node; n != nil; n = n.Parent {
		if isFunction(n) {
			return n
		}
	}
	return nil
}

// isNullLiteral is astUtils.isNullLiteral.
func isNullLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNull
}

// isStringLiteral is astUtils.isStringLiteral (a string Literal or any TemplateLiteral).
func isStringLiteral(node *ast.Node) bool {
	return (node.Type == "Literal" && node.LitKind == ast.LitString) || node.Type == "TemplateLiteral"
}

// isStaticTemplateLiteral is astUtils.isStaticTemplateLiteral.
func isStaticTemplateLiteral(node *ast.Node) bool {
	return node.Type == "TemplateLiteral" && len(node.Expressions) == 0
}

// isNumericLiteral is astUtils.isNumericLiteral.
func isNumericLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && (node.LitKind == ast.LitNumber || node.LitKind == ast.LitBigInt)
}

// isCoalesceExpression is astUtils.isCoalesceExpression.
func isCoalesceExpression(node *ast.Node) bool {
	return node.Type == "LogicalExpression" && node.Operator == "??"
}

// isDecimalInteger is astUtils.isDecimalInteger:
// DECIMAL_INTEGER_PATTERN = /^(?:0|0[0-7]*[89]\d*|[1-9](?:_?\d)*)$/u on the raw.
func isDecimalInteger(node *ast.Node) bool {
	if node.Type != "Literal" || node.LitKind != ast.LitNumber {
		return false
	}
	raw := node.Raw
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	if raw == "0" {
		return true
	}
	if raw == "" {
		return false
	}
	if raw[0] == '0' {
		// 0[0-7]*[89]\d*
		i := 1
		for i < len(raw) && raw[i] >= '0' && raw[i] <= '7' {
			i++
		}
		if i >= len(raw) || (raw[i] != '8' && raw[i] != '9') {
			return false
		}
		for i++; i < len(raw); i++ {
			if !isDigit(raw[i]) {
				return false
			}
		}
		return true
	}
	if raw[0] < '1' || raw[0] > '9' {
		return false
	}
	// [1-9](?:_?\d)*
	for i := 1; i < len(raw); i++ {
		if raw[i] == '_' {
			i++
			if i >= len(raw) || !isDigit(raw[i]) {
				return false
			}
			continue
		}
		if !isDigit(raw[i]) {
			return false
		}
	}
	return true
}

// hasOctalOrNonOctalDecimalEscapeSequence is astUtils.hasOctalOrNonOctalDecimalEscapeSequence:
// OCTAL_OR_NON_OCTAL_DECIMAL_ESCAPE_PATTERN = /^(?:[^\\]|\\.)*\\(?:[1-9]|0\d)/su.
func hasOctalOrNonOctalDecimalEscapeSequence(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		if i+1 < len(raw) {
			c := raw[i+1]
			if c >= '1' && c <= '9' {
				return true
			}
			if c == '0' && i+2 < len(raw) && raw[i+2] >= '0' && raw[i+2] <= '9' {
				return true
			}
		}
		i++ // `\\.` takes the escaped character (with s, any character)
	}
	return false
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
		n, ok := new(big.Int).SetString(node.Bigint, 0)
		if !ok {
			rule.Bail("BigInt literal %q", node.Bigint)
		}
		return n.String()
	case ast.LitRegExp:
		return regExpToString(node.Regex)
	}
	return "null"
}

// regExpToString is RegExp.prototype.toString for a literal's regex: `/${source}/${flags}`.
// The source differs from the pattern only for an empty pattern, a `/` outside an escape or
// a line terminator; those bail.
func regExpToString(r *ast.Regex) string {
	if r.Pattern == "" {
		return "/(?:)/" + r.Flags
	}
	p := r.Pattern
	for i := 0; i < len(p); i++ {
		if p[i] == '\\' {
			i++
			if i < len(p) && (p[i] == '\n' || p[i] == '\r') {
				rule.Bail("RegExp source with a line terminator")
			}
			continue
		}
		if p[i] == '/' || p[i] == '\n' || p[i] == '\r' {
			rule.Bail("RegExp source escaping")
		}
	}
	if strings.Contains(p, " ") || strings.Contains(p, " ") {
		rule.Bail("RegExp source with a line terminator")
	}
	return "/" + p + "/" + r.Flags
}

// getStaticStringValue is getStaticStringValue: ok is false for null.
func getStaticStringValue(node *ast.Node) (string, bool) {
	switch node.Type {
	case "Literal":
		if node.LitKind == ast.LitNull {
			return "null", true
		}
		if node.LitKind == ast.LitRegExp && node.RegexValueNull {
			return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true
		}
		return literalString(node), true
	case "TemplateLiteral":
		if len(node.Expressions) == 0 && len(node.Quasis) == 1 {
			if node.Quasis[0].CookedNull {
				return "", false
			}
			return node.Quasis[0].Cooked, true
		}
	}
	return "", false
}

// getStaticPropertyName is getStaticPropertyName: ok is false for null.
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

// equalLiteralValue is equalLiteralValue.
func equalLiteralValue(left, right *ast.Node) bool {
	if left.LitKind == ast.LitRegExp || right.LitKind == ast.LitRegExp {
		return left.LitKind == ast.LitRegExp && right.LitKind == ast.LitRegExp &&
			left.Regex.Pattern == right.Regex.Pattern && left.Regex.Flags == right.Regex.Flags
	}
	if left.LitKind == ast.LitBigInt || right.LitKind == ast.LitBigInt {
		return left.LitKind == right.LitKind && left.Bigint == right.Bigint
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
	}
	return false
}

// isSameReference is isSameReference(left, right) (disableStaticComputedKey false).
func isSameReference(left, right *ast.Node) bool {
	if left.Type != right.Type {
		if left.Type == "ChainExpression" {
			return isSameReference(left.Expression, right)
		}
		if right.Type == "ChainExpression" {
			return isSameReference(left, right.Expression)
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
		return isSameReference(left.Expression, right.Expression)
	case "MemberExpression":
		if nameA, ok := getStaticPropertyName(left); ok {
			nameB, okB := getStaticPropertyName(right)
			return isSameReference(left.Object, right.Object) && okB && nameA == nameB
		}
		return left.Computed == right.Computed &&
			isSameReference(left.Object, right.Object) &&
			isSameReference(left.Property, right.Property)
	}
	return false
}

// isParenthesised is astUtils.isParenthesised.
func isParenthesised(sc *source.SourceCode, node *ast.Node) bool {
	prev := sc.GetTokenBefore(node)
	next := sc.GetTokenAfter(node)
	return prev != nil && next != nil &&
		prev.Value == "(" && prev.Range[1] <= node.Range[0] &&
		next.Value == ")" && next.Range[0] >= node.Range[1]
}

// getParenthesisedText is astUtils.getParenthesisedText.
func getParenthesisedText(sc *source.SourceCode, node *ast.Node) string {
	left := sc.GetFirstToken(node)
	right := sc.GetLastToken(node)
	for {
		b := sc.GetTokenBefore(left)
		a := sc.GetTokenAfter(right)
		if b == nil || b.Type != "Punctuator" || b.Value != "(" || a == nil || a.Type != "Punctuator" || a.Value != ")" {
			break
		}
		left, right = b, a
	}
	return sc.Slice(left.Range[0], right.Range[1])
}

// getPrecedence is astUtils.getPrecedence for a node of the given type and operator.
func getPrecedence(typ, operator string) int {
	switch typ {
	case "SequenceExpression":
		return 0
	case "AssignmentExpression", "ArrowFunctionExpression", "YieldExpression":
		return 1
	case "ConditionalExpression":
		return 3
	case "LogicalExpression", "BinaryExpression":
		if typ == "LogicalExpression" {
			switch operator {
			case "||", "??":
				return 4
			case "&&":
				return 5
			}
		}
		switch operator {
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
	if _, ok := ast.VisitorKeys[typ]; ok {
		return 20
	}
	return -1
}

func nodePrecedence(n *ast.Node) int { return getPrecedence(n.Type, n.Operator) }

// isStartOfExpressionStatement is isStartOfExpressionStatement.
func isStartOfExpressionStatement(node *ast.Node) bool {
	start := node.Range[0]
	for a := node.Parent; a != nil && a.Range[0] == start; a = a.Parent {
		if a.Type == "ExpressionStatement" {
			return true
		}
	}
	return false
}

// canContinueExpressionInClassBody is canContinueExpressionInClassBody.
func canContinueExpressionInClassBody(t *ast.Token) bool {
	return (t.Type == "Punctuator" && (t.Value == "[" || t.Value == "*")) ||
		((t.Type == "Identifier" || t.Type == "Keyword") && (t.Value == "in" || t.Value == "instanceof"))
}

// needsPrecedingSemicolon is needsPrecedingSemicolon (espree trees have no TypeScript nodes,
// so the TypeScript checks never match).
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
	if prevNode == nil || prevNode.Parent == nil {
		rule.Bail("needsPrecedingSemicolon: token outside a node")
	}
	if (prevNode.Parent.Type == "PropertyDefinition" && prevNode.Parent.Key == prevNode) ||
		(prevNode.Type == "PropertyDefinition" && isClosingBracketToken(prevToken)) {
		return false
	}
	if isClosingParenToken(prevToken) {
		switch prevNode.Type {
		case "DoWhileStatement", "ForInStatement", "ForOfStatement", "ForStatement", "IfStatement", "WhileStatement", "WithStatement":
			return false
		}
		return true
	}
	if isClosingBraceToken(prevToken) {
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
		nodeType := ""
		switch prevToken.Value {
		case "break":
			nodeType = "BreakStatement"
		case "continue":
			nodeType = "ContinueStatement"
		case "debugger":
			nodeType = "DebuggerStatement"
		case "do":
			nodeType = "DoWhileStatement"
		case "else":
			nodeType = "IfStatement"
		case "return":
			nodeType = "ReturnStatement"
		case "yield":
			nodeType = "YieldExpression"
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

// canTokensBeAdjacent is astUtils.canTokensBeAdjacent for two tokens.
func canTokensBeAdjacent(left, right *ast.Token) bool {
	if left.Type == "Shebang" || left.Type == "Hashbang" {
		return false
	}
	if left.Type == "Punctuator" || right.Type == "Punctuator" {
		if left.Type == "Punctuator" && right.Type == "Punctuator" {
			plus := func(v string) bool { return v == "+" || v == "++" }
			minus := func(v string) bool { return v == "-" || v == "--" }
			return !((plus(left.Value) && plus(right.Value)) || (minus(left.Value) && minus(right.Value)))
		}
		if left.Type == "Punctuator" && left.Value == "/" {
			return right.Type != "Block" && right.Type != "Line" && right.Type != "RegularExpression"
		}
		return true
	}
	if left.Type == "String" || right.Type == "String" || left.Type == "Template" || right.Type == "Template" {
		return true
	}
	if left.Type != "Numeric" && right.Type == "Numeric" && strings.HasPrefix(right.Value, ".") {
		return true
	}
	if left.Type == "Block" || right.Type == "Block" || right.Type == "Line" {
		return true
	}
	if right.Type == "PrivateIdentifier" {
		return true
	}
	return false
}

// wordToken stands for what espree.tokenize gives for a string that is one identifier-like
// word (`foo`, `true`, `null`, `this`): a token of none of the types canTokensBeAdjacent
// looks at, so "Identifier" answers for all of them.
func wordToken(s string) *ast.Token {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9')) {
			rule.Bail("canTokensBeAdjacent on %q", s)
		}
	}
	if s == "" {
		rule.Bail("canTokensBeAdjacent on an empty string")
	}
	return &ast.Token{Type: "Identifier", Value: s}
}

// couldBeError is astUtils.couldBeError.
func couldBeError(node *ast.Node) bool {
	switch node.Type {
	case "Identifier", "CallExpression", "NewExpression", "MemberExpression",
		"TaggedTemplateExpression", "YieldExpression", "AwaitExpression", "ChainExpression":
		return true
	case "AssignmentExpression":
		switch node.Operator {
		case "=", "&&=":
			return couldBeError(node.Right)
		case "||=", "??=":
			return couldBeError(node.Left) || couldBeError(node.Right)
		}
		return false
	case "SequenceExpression":
		e := node.Expressions
		return len(e) != 0 && couldBeError(e[len(e)-1])
	case "LogicalExpression":
		if node.Operator == "&&" {
			return couldBeError(node.Right)
		}
		return couldBeError(node.Left) || couldBeError(node.Right)
	case "ConditionalExpression":
		return couldBeError(node.Consequent) || couldBeError(node.Alternate)
	}
	return false
}

// getFunctionNameWithKind is astUtils.getFunctionNameWithKind (no TypeScript nodes).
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

// getVariableByName is astUtils.getVariableByName.
func getVariableByName(initScope *scope.Scope, name string) *scope.Variable {
	for s := initScope; s != nil; s = s.Upper {
		if v := s.Set[name]; v != nil {
			return v
		}
	}
	return nil
}

// areBracesNecessary is astUtils.areBracesNecessary.
func areBracesNecessary(node *ast.Node, sc *source.SourceCode) bool {
	isLexicalDeclaration := func(n *ast.Node) bool {
		if n.Type == "VariableDeclaration" {
			switch n.Kind {
			case "let", "const", "using", "await using":
				return true
			}
			return false
		}
		return n.Type == "FunctionDeclaration" || n.Type == "ClassDeclaration"
	}
	isFollowedByElseKeyword := func(n *ast.Node) bool {
		next := sc.GetTokenAfter(n)
		return next != nil && next.Value == "else" && next.Type == "Keyword"
	}
	var hasUnsafeIf func(n *ast.Node) bool
	hasUnsafeIf = func(n *ast.Node) bool {
		switch n.Type {
		case "IfStatement":
			if n.Alternate == nil {
				return true
			}
			return hasUnsafeIf(n.Alternate)
		case "ForStatement", "ForInStatement", "ForOfStatement", "LabeledStatement", "WithStatement", "WhileStatement":
			return hasUnsafeIf(n.Body)
		}
		return false
	}
	statement := node.BodyList[0]
	return isLexicalDeclaration(statement) || (hasUnsafeIf(statement) && isFollowedByElseKeyword(node))
}

// fixTrackerReplaceTextRange is `new FixTracker(fixer, sourceCode).retainRange(retained)
// .replaceTextRange(r, text)` (utils/fix-tracker.js).
func fixTrackerReplaceTextRange(f *rule.Fixer, sc *source.SourceCode, retained [2]int, r [2]int, text string) rule.Fix {
	actual := [2]int{min(retained[0], r[0]), max(retained[1], r[1])}
	return f.ReplaceTextRange(actual, sc.Slice(actual[0], r[0])+text+sc.Slice(r[1], actual[1]))
}

// retainEnclosingFunctionRange is the range FixTracker#retainEnclosingFunction retains.
func retainEnclosingFunctionRange(sc *source.SourceCode, node *ast.Node) [2]int {
	if fn := getUpperFunction(node); fn != nil {
		return fn.Range
	}
	return sc.AST.Range
}

// unitSlice slices a Go string the way JavaScript slices: by UTF-16 offsets (negative counts
// from the end), for strings taken from the source.
func unitSlice(s string, start, end int) string {
	u := ast.UTF16(s)
	if start < 0 {
		start += len(u)
	}
	if end < 0 {
		end += len(u)
	}
	start = max(0, min(start, len(u)))
	end = max(start, min(end, len(u)))
	return string(ast.WTF8(nil, u[start:end]))
}

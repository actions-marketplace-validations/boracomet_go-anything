// Ports eslint/lib/rules/utils/ast-utils.js (ESLint 10.15.0), first part: the constants, the
// helpers above `module.exports` and the exports defined with them, in the JavaScript's order.
// The functions defined inside `module.exports` are in exports.go.
//
// Names: astUtils.isParenthesised -> IsParenthesised; the constants LINEBREAK_MATCHER ->
// LinebreakMatcher and so on. A JavaScript `string|null` result is a Go (string, bool); a
// `string | RegExp` matcher argument is a Go `any` holding a string, a *regexp.Regexp or a
// func(string) bool (nil or "" means "not given", as the JavaScript's falsy check).

package astutils

import (
	"math"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

//------------------------------------------------------------------------------
// Helpers
//------------------------------------------------------------------------------

// jsSpaceClass is JavaScript's \s (WhiteSpace and LineTerminator) as a Go regexp class body.
const jsSpaceClass = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	arrayMethodWithThisArgPattern = regexp.MustCompile(`^(?:every|filter|find(?:Last)?(?:Index)?|flatMap|forEach|map|some)$`)
	arrayOrTypedArrayPattern      = regexp.MustCompile(`Array$`)
	bindOrCallOrApplyPattern      = regexp.MustCompile(`^(?:bind|call|apply)$`)
)

// CommentsIgnorePattern is COMMENTS_IGNORE_PATTERN.
var CommentsIgnorePattern = regexp.MustCompile(`^[` + jsSpaceClass + `]*(?:eslint|jshint[` + jsSpaceClass + `]+|jslint[` + jsSpaceClass + `]+|istanbul[` + jsSpaceClass + `]+|globals?[` + jsSpaceClass + `]+|exported[` + jsSpaceClass + `]+|jscs)`)

var eslintDirectivePattern = regexp.MustCompile(`^(?:eslint[- ]|(?:globals?|exported) )`)

// Linebreaks is LINEBREAKS.
var Linebreaks = map[string]bool{"\r\n": true, "\r": true, "\n": true, " ": true, " ": true}

// StatementListParents is STATEMENT_LIST_PARENTS: node types that can contain a list of
// statements.
var StatementListParents = map[string]bool{"Program": true, "BlockStatement": true, "StaticBlock": true, "SwitchCase": true}

var lexicalDeclarationKinds = map[string]bool{"let": true, "const": true, "using": true, "await using": true}

var decimalIntegerPattern = regexp.MustCompile(`^(?:0|0[0-7]*[89][0-9]*|[1-9](?:_?[0-9])*)$`)

// octalOrNonOctalDecimalEscapePattern: at least one LegacyOctalEscapeSequence or
// NonOctalDecimalEscapeSequence in a raw string.
var octalOrNonOctalDecimalEscapePattern = regexp.MustCompile(`(?s)^(?:[^\\]|\\.)*\\(?:[1-9]|0[0-9])`)

var logicalAssignmentOperators = map[string]bool{"&&=": true, "||=": true, "??=": true}

// isModifyingReference: a non-initializer write reference.
func isModifyingReference(reference *scope.Reference, index int, references []*scope.Reference) bool {
	identifier := reference.Identifier
	// Destructuring assignments can have multiple default value, so possibly there are
	// multiple writeable references for the same identifier.
	modifyingDifferentIdentifier := index == 0 || references[index-1].Identifier != identifier
	return identifier != nil && reference.InitSet && !reference.Init && reference.IsWrite() && modifyingDifferentIdentifier
}

// startsWithUpperCase: the first code point differs from its toLocaleLowerCase().
func startsWithUpperCase(s string) bool {
	if s == "" {
		rule.Bail("astUtils startsWithUpperCase of an empty string")
	}
	r, size := utf8.DecodeRuneInString(s)
	first := s[:size]
	if r == utf8.RuneError {
		return false // a lone surrogate lowercases to itself
	}
	return first != strings.ToLower(first)
}

// IsES5Constructor is isES5Constructor: the function has a name starting with uppercase.
func IsES5Constructor(node *ast.Node) bool {
	return node.ID != nil && startsWithUpperCase(node.ID.Name)
}

func isAnyFunctionType(t string) bool {
	return t == "FunctionDeclaration" || t == "FunctionExpression" || t == "ArrowFunctionExpression"
}

// GetUpperFunction is getUpperFunction: the node itself or its closest ancestor that is a
// function, or nil.
func GetUpperFunction(node *ast.Node) *ast.Node {
	for currentNode := node; currentNode != nil; currentNode = currentNode.Parent {
		if isAnyFunctionType(currentNode.Type) {
			return currentNode
		}
	}
	return nil
}

// IsFunction is isFunction: ArrowFunctionExpression, FunctionDeclaration or
// FunctionExpression (false for nil).
func IsFunction(node *ast.Node) bool {
	return node != nil && isAnyFunctionType(node.Type)
}

// IsLoop is isLoop: DoWhile, For, ForIn, ForOf or While statement (false for nil).
func IsLoop(node *ast.Node) bool {
	if node == nil {
		return false
	}
	switch node.Type {
	case "DoWhileStatement", "ForStatement", "ForInStatement", "ForOfStatement", "WhileStatement":
		return true
	}
	return false
}

// IsInLoop is isInLoop: the node or an ancestor below the closest function is a loop.
func IsInLoop(node *ast.Node) bool {
	for currentNode := node; currentNode != nil && !IsFunction(currentNode); currentNode = currentNode.Parent {
		if IsLoop(currentNode) {
			return true
		}
	}
	return false
}

// IsNullLiteral is isNullLiteral: a `null` literal (not a regex or bigint whose value is null).
func IsNullLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNull
}

// IsNullOrUndefined is isNullOrUndefined: `null`, the identifier `undefined` or a `void`
// expression.
func IsNullOrUndefined(node *ast.Node) bool {
	return IsNullLiteral(node) ||
		(node.Type == "Identifier" && node.Name == "undefined") ||
		(node.Type == "UnaryExpression" && node.Operator == "void")
}

// IsCallee is isCallee: the node is the callee of its parent CallExpression.
func IsCallee(node *ast.Node) bool {
	return node.Parent.Type == "CallExpression" && node.Parent.Callee == node
}

// regexpFlagOrder is the order RegExp.prototype.flags lists the flags in.
const regexpFlagOrder = "dgimsuvy"

// regexpToString is String(regexp) for a regular expression literal whose value is not null:
// "/" + source + "/" + flags. A literal's source is its pattern (the characters V8 escapes in
// `source`, an unescaped `/` outside a class and line terminators, cannot be in a literal);
// flags come in RegExp.prototype.flags order.
func regexpToString(re *ast.Regex) string {
	var flags strings.Builder
	for _, f := range regexpFlagOrder {
		if strings.ContainsRune(re.Flags, f) {
			flags.WriteRune(f)
		}
	}
	return "/" + re.Pattern + "/" + flags.String()
}

// bigintValue is the value of a bigint literal from espree's `bigint` (its digits, with a
// 0x/0o/0b prefix but without separators and `n`).
func bigintValue(digits string) *big.Int {
	base := 10
	s := digits
	if len(s) > 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			base, s = 16, s[2:]
		case 'o', 'O':
			base, s = 8, s[2:]
		case 'b', 'B':
			base, s = 2, s[2:]
		}
	}
	v, ok := new(big.Int).SetString(strings.ReplaceAll(s, "_", ""), base)
	if !ok {
		rule.Bail("astUtils: bigint literal %q", digits)
	}
	return v
}

// literalToString is String(node.value) for a Literal whose value is not null.
func literalToString(node *ast.Node) string {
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
	case ast.LitRegExp:
		return regexpToString(node.Regex)
	case ast.LitBigInt:
		return bigintValue(node.Bigint).String()
	}
	return "null"
}

// literalValueIsNull is `node.value === null` for a Literal.
func literalValueIsNull(node *ast.Node) bool {
	return node.LitKind == ast.LitNull || (node.LitKind == ast.LitRegExp && node.RegexValueNull)
}

// GetStaticStringValue is getStaticStringValue: String() of a Literal's value, or the cooked
// string of a TemplateLiteral without expressions; ("", false) for anything else (and for a
// template whose cooked value is null).
func GetStaticStringValue(node *ast.Node) (string, bool) {
	switch node.Type {
	case "Literal":
		if literalValueIsNull(node) {
			if IsNullLiteral(node) {
				return "null", true
			}
			if node.Regex != nil {
				return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true
			}
			if node.LitKind == ast.LitBigInt {
				return node.Bigint, true
			}
		} else {
			return literalToString(node), true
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

// GetStaticPropertyName is getStaticPropertyName: the static name of a MemberExpression's
// property, or of a Property's, PropertyDefinition's or MethodDefinition's key (through a
// ChainExpression); ("", false) when it is dynamic.
func GetStaticPropertyName(node *ast.Node) (string, bool) {
	var prop *ast.Node
	if node == nil {
		return "", false
	}
	switch node.Type {
	case "ChainExpression":
		return GetStaticPropertyName(node.Expression)
	case "Property", "PropertyDefinition", "MethodDefinition", "TSPropertySignature", "TSMethodSignature":
		prop = node.Key
	case "MemberExpression":
		prop = node.Property
	}
	if prop != nil {
		if prop.Type == "Identifier" && !node.Computed {
			return prop.Name, true
		}
		return GetStaticStringValue(prop)
	}
	return "", false
}

// SkipChainExpression is skipChainExpression: a ChainExpression's expression, otherwise the
// node.
func SkipChainExpression(node *ast.Node) *ast.Node {
	if node != nil && node.Type == "ChainExpression" {
		return node.Expression
	}
	return node
}

// skipTSAssertions is skipTSAssertions. espree has no TypeScript nodes: the node itself.
func skipTSAssertions(node *ast.Node) *ast.Node {
	return node
}

// skipTSWrappersUp is skipTSWrappersUp. espree has no TypeScript nodes: the node itself.
func skipTSWrappersUp(node *ast.Node) *ast.Node {
	return node
}

// checkText is checkText: expected is a string, a *regexp.Regexp or a func(string) bool.
func checkText(actual string, expected any) bool {
	switch e := expected.(type) {
	case string:
		return actual == e
	case *regexp.Regexp:
		return e.MatchString(actual)
	case func(string) bool:
		return e(actual)
	}
	rule.Bail("astUtils checkText: matcher of type %T", expected)
	return false
}

// given is the JavaScript's truthiness of a string|RegExp|null argument.
func given(m any) bool {
	switch e := m.(type) {
	case nil:
		return false
	case string:
		return e != ""
	case *regexp.Regexp:
		return e != nil
	case func(string) bool:
		return e != nil
	}
	return true
}

// IsSpecificId is isSpecificId: an Identifier whose name matches name (a string, a
// *regexp.Regexp or a func(string) bool).
func IsSpecificId(node *ast.Node, name any) bool {
	return node.Type == "Identifier" && checkText(node.Name, name)
}

// IsSpecificMemberAccess is isSpecificMemberAccess: a member access (optional or not, through
// a ChainExpression) whose object is an Identifier matching objectName and whose static
// property name matches propertyName. A nil (or "") matcher is not checked.
func IsSpecificMemberAccess(node *ast.Node, objectName, propertyName any) bool {
	checkNode := SkipChainExpression(node)
	if checkNode.Type != "MemberExpression" {
		return false
	}
	if given(objectName) && !IsSpecificId(checkNode.Object, objectName) {
		return false
	}
	if given(propertyName) {
		actualPropertyName, ok := GetStaticPropertyName(checkNode)
		if !ok || !checkText(actualPropertyName, propertyName) {
			return false
		}
	}
	return true
}

// EqualLiteralValue is equalLiteralValue: two Literal nodes have the same value.
func EqualLiteralValue(left, right *ast.Node) bool {
	// RegExp literal.
	if left.Regex != nil || right.Regex != nil {
		return left.Regex != nil && right.Regex != nil &&
			left.Regex.Pattern == right.Regex.Pattern && left.Regex.Flags == right.Regex.Flags
	}
	// BigInt literal.
	if left.Bigint != "" || right.Bigint != "" {
		return left.Bigint == right.Bigint
	}
	// left.value === right.value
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

// IsSameReference is isSameReference: both sides reference the same value (a = a, a.b = a.b,
// a[0] = a[0], a['b'] = a.b unless disableStaticComputedKey).
func IsSameReference(left, right *ast.Node, disableStaticComputedKey bool) bool {
	if left.Type != right.Type {
		// Handle `a.b` and `a?.b` are samely.
		if left.Type == "ChainExpression" {
			return IsSameReference(left.Expression, right, disableStaticComputedKey)
		}
		if right.Type == "ChainExpression" {
			return IsSameReference(left, right.Expression, disableStaticComputedKey)
		}
		return false
	}
	switch left.Type {
	case "Super", "ThisExpression":
		return true
	case "Identifier", "PrivateIdentifier":
		return left.Name == right.Name
	case "Literal":
		return EqualLiteralValue(left, right)
	case "ChainExpression":
		return IsSameReference(left.Expression, right.Expression, disableStaticComputedKey)
	case "MemberExpression":
		if !disableStaticComputedKey {
			nameA, ok := GetStaticPropertyName(left)
			// x.y = x["y"]
			if ok {
				if !IsSameReference(left.Object, right.Object, disableStaticComputedKey) {
					return false
				}
				nameB, okB := GetStaticPropertyName(right)
				return okB && nameA == nameB
			}
		}
		// x[0] = x[0], x[y] = x[y], x.y = x.y
		return left.Computed == right.Computed &&
			IsSameReference(left.Object, right.Object, disableStaticComputedKey) &&
			IsSameReference(left.Property, right.Property, disableStaticComputedKey)
	}
	return false
}

// isReflectApply: `Reflect.apply`.
func isReflectApply(node *ast.Node) bool {
	return IsSpecificMemberAccess(node, "Reflect", "apply")
}

// IsArrayFromMethod is isArrayFromMethod: `Array.from` (or a typed array's `from`).
func IsArrayFromMethod(node *ast.Node) bool {
	return IsSpecificMemberAccess(node, arrayOrTypedArrayPattern, "from")
}

// IsArrayFromAsyncMethod is isArrayFromAsyncMethod: `Array.fromAsync`.
func IsArrayFromAsyncMethod(node *ast.Node) bool {
	return IsSpecificMemberAccess(node, "Array", "fromAsync")
}

// isMethodWhichHasThisArg: a method that takes a function and then `thisArg`.
func isMethodWhichHasThisArg(node *ast.Node) bool {
	return IsSpecificMemberAccess(node, nil, arrayMethodWithThisArgPattern)
}

// isArgumentOfGlobalMethodCall: node is argument `index` of `objectName.methodName(...)` with
// a global objectName.
func isArgumentOfGlobalMethodCall(node *ast.Node, sc *source.SourceCode, objectName, methodName string, index int) bool {
	callNode := node.Parent
	return callNode.Type == "CallExpression" &&
		index < len(callNode.Arguments) && callNode.Arguments[index] == node &&
		IsSpecificMemberAccess(callNode.Callee, objectName, methodName) &&
		sc.IsGlobalReference(SkipChainExpression(callNode.Callee).Object)
}

// IsPropertyDescriptor is isPropertyDescriptor: the node is used as a property descriptor
// (Object.defineProperty, Reflect.defineProperty, Object.create, Object.defineProperties).
func IsPropertyDescriptor(node *ast.Node, sc *source.SourceCode) bool {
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

// IsParenthesised is isParenthesised: the node is surrounded by parentheses.
func IsParenthesised(sc *source.SourceCode, node *ast.Node) bool {
	previousToken := sc.GetTokenBefore(node)
	nextToken := sc.GetTokenAfter(node)
	return previousToken != nil && nextToken != nil &&
		previousToken.Value == "(" && previousToken.Range[1] <= node.Range[0] &&
		nextToken.Value == ")" && nextToken.Range[0] >= node.Range[1]
}

// IsEqToken is isEqToken: a `=` punctuator.
func IsEqToken(token *ast.Token) bool { return token.Value == "=" && token.Type == "Punctuator" }

// IsArrowToken is isArrowToken: a `=>` punctuator.
func IsArrowToken(token *ast.Token) bool { return token.Value == "=>" && token.Type == "Punctuator" }

// IsCommaToken is isCommaToken.
func IsCommaToken(token *ast.Token) bool { return token.Value == "," && token.Type == "Punctuator" }

// IsDotToken is isDotToken.
func IsDotToken(token *ast.Token) bool { return token.Value == "." && token.Type == "Punctuator" }

// IsQuestionDotToken is isQuestionDotToken.
func IsQuestionDotToken(token *ast.Token) bool {
	return token.Value == "?." && token.Type == "Punctuator"
}

// IsSemicolonToken is isSemicolonToken.
func IsSemicolonToken(token *ast.Token) bool {
	return token.Value == ";" && token.Type == "Punctuator"
}

// IsColonToken is isColonToken.
func IsColonToken(token *ast.Token) bool { return token.Value == ":" && token.Type == "Punctuator" }

// IsOpeningParenToken is isOpeningParenToken.
func IsOpeningParenToken(token *ast.Token) bool {
	return token.Value == "(" && token.Type == "Punctuator"
}

// IsClosingParenToken is isClosingParenToken.
func IsClosingParenToken(token *ast.Token) bool {
	return token.Value == ")" && token.Type == "Punctuator"
}

// IsOpeningBracketToken is isOpeningBracketToken.
func IsOpeningBracketToken(token *ast.Token) bool {
	return token.Value == "[" && token.Type == "Punctuator"
}

// IsClosingBracketToken is isClosingBracketToken.
func IsClosingBracketToken(token *ast.Token) bool {
	return token.Value == "]" && token.Type == "Punctuator"
}

// IsOpeningBraceToken is isOpeningBraceToken.
func IsOpeningBraceToken(token *ast.Token) bool {
	return token.Value == "{" && token.Type == "Punctuator"
}

// IsClosingBraceToken is isClosingBraceToken.
func IsClosingBraceToken(token *ast.Token) bool {
	return token.Value == "}" && token.Type == "Punctuator"
}

// IsCommentToken is isCommentToken: a Line, Block or Shebang comment.
func IsCommentToken(token *ast.Token) bool {
	return token.Type == "Line" || token.Type == "Block" || token.Type == "Shebang"
}

// IsKeywordToken is isKeywordToken.
func IsKeywordToken(token *ast.Token) bool { return token.Type == "Keyword" }

// The negations (module.exports' negate(...) entries).

// IsNotClosingBraceToken is isNotClosingBraceToken.
func IsNotClosingBraceToken(token *ast.Token) bool { return !IsClosingBraceToken(token) }

// IsNotClosingBracketToken is isNotClosingBracketToken.
func IsNotClosingBracketToken(token *ast.Token) bool { return !IsClosingBracketToken(token) }

// IsNotClosingParenToken is isNotClosingParenToken.
func IsNotClosingParenToken(token *ast.Token) bool { return !IsClosingParenToken(token) }

// IsNotColonToken is isNotColonToken.
func IsNotColonToken(token *ast.Token) bool { return !IsColonToken(token) }

// IsNotCommaToken is isNotCommaToken.
func IsNotCommaToken(token *ast.Token) bool { return !IsCommaToken(token) }

// IsNotDotToken is isNotDotToken.
func IsNotDotToken(token *ast.Token) bool { return !IsDotToken(token) }

// IsNotQuestionDotToken is isNotQuestionDotToken.
func IsNotQuestionDotToken(token *ast.Token) bool { return !IsQuestionDotToken(token) }

// IsNotOpeningBraceToken is isNotOpeningBraceToken.
func IsNotOpeningBraceToken(token *ast.Token) bool { return !IsOpeningBraceToken(token) }

// IsNotOpeningBracketToken is isNotOpeningBracketToken.
func IsNotOpeningBracketToken(token *ast.Token) bool { return !IsOpeningBracketToken(token) }

// IsNotOpeningParenToken is isNotOpeningParenToken.
func IsNotOpeningParenToken(token *ast.Token) bool { return !IsOpeningParenToken(token) }

// IsNotSemicolonToken is isNotSemicolonToken.
func IsNotSemicolonToken(token *ast.Token) bool { return !IsSemicolonToken(token) }

// isExportDeclaration: an ES6 export declaration.
func isExportDeclaration(node *ast.Node) bool {
	return node.Type == "ExportDefaultDeclaration" || node.Type == "ExportNamedDeclaration" ||
		node.Type == "ExportAllDeclaration"
}

// findJSDocComment: the Block comment starting with `*` right before the node (at most one
// line above), or nil.
func findJSDocComment(node *ast.Node, sc *source.SourceCode) *ast.Token {
	tokenBefore := sc.GetTokenBefore(node, source.IncludeComments)
	if tokenBefore != nil && tokenBefore.Type == "Block" && strings.HasPrefix(tokenBefore.Value, "*") &&
		node.Loc.Start.Line-tokenBefore.Loc.End.Line <= 1 {
		return tokenBefore
	}
	return nil
}

// getJSDocComment: the JSDoc comment of a node, or nil.
func getJSDocComment(node *ast.Node, sc *source.SourceCode) *ast.Token {
	parent := node.Parent
	switch node.Type {
	case "ClassDeclaration", "FunctionDeclaration":
		if isExportDeclaration(parent) {
			return findJSDocComment(parent, sc)
		}
		return findJSDocComment(node, sc)
	case "ClassExpression":
		return findJSDocComment(parent.Parent, sc)
	case "ArrowFunctionExpression", "FunctionExpression":
		if parent.Type != "CallExpression" && parent.Type != "NewExpression" {
			for len(sc.GetCommentsBefore(parent)) == 0 && !strings.Contains(parent.Type, "Function") &&
				parent.Type != "MethodDefinition" && parent.Type != "Property" {
				parent = parent.Parent
				if parent == nil {
					break
				}
			}
			if parent != nil && parent.Type != "FunctionDeclaration" && parent.Type != "Program" {
				return findJSDocComment(parent, sc)
			}
		}
		return findJSDocComment(node, sc)
	}
	return nil
}

// testThisTag is /^[\s*]*@this/mu.test(s): at the start of any line (JavaScript's line
// terminators), whitespace and `*` then `@this`.
func testThisTag(s string) bool {
	lineStart := true
	for i := 0; i < len(s); {
		if lineStart {
			j := i
			for j < len(s) {
				r, size := utf8.DecodeRuneInString(s[j:])
				if r != '*' && !jsval.IsJSSpace(r) {
					break
				}
				j += size
			}
			if strings.HasPrefix(s[j:], "@this") {
				return true
			}
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		lineStart = r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029
		i += size
	}
	return false
}

// hasJSDocThisTag: a `@this` tag in the node's JSDoc comment or in a comment right before it.
func hasJSDocThisTag(node *ast.Node, sc *source.SourceCode) bool {
	jsdocComment := getJSDocComment(node, sc)
	if jsdocComment != nil && testThisTag(jsdocComment.Value) {
		return true
	}
	// Checks `@this` in its leading comments for callbacks, because callbacks don't have
	// its JSDoc comment.
	for _, comment := range sc.GetCommentsBefore(node) {
		if testThisTag(comment.Value) {
			return true
		}
	}
	return false
}

// GetOpeningParenOfParams is getOpeningParenOfParams: the `(` token of a function's params
// (the only param's first token for an arrow function without parentheses).
func GetOpeningParenOfParams(node *ast.Node, sc *source.SourceCode) *ast.Token {
	// If the node is an arrow function and doesn't have parens, this returns the identifier
	// of the first param.
	if node.Type == "ArrowFunctionExpression" && len(node.Params) == 1 {
		argToken := sc.GetFirstToken(node.Params[0])
		maybeParenToken := sc.GetTokenBefore(argToken)
		if IsOpeningParenToken(maybeParenToken) {
			return maybeParenToken
		}
		return argToken
	}
	// Otherwise, returns paren.
	if node.ID != nil {
		return sc.GetTokenAfter(node.ID, source.Filter(IsOpeningParenToken))
	}
	return sc.GetFirstToken(node, source.Filter(IsOpeningParenToken))
}

// EqualTokens is equalTokens: the tokens of the two nodes have the same types and values.
func EqualTokens(left, right *ast.Node, sc *source.SourceCode) bool {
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

// IsLogicalExpression is isLogicalExpression: a LogicalExpression with `&&` or `||` (not `??`).
func IsLogicalExpression(node *ast.Node) bool {
	return node.Type == "LogicalExpression" && (node.Operator == "&&" || node.Operator == "||")
}

// IsCoalesceExpression is isCoalesceExpression: a LogicalExpression with `??`.
func IsCoalesceExpression(node *ast.Node) bool {
	return node.Type == "LogicalExpression" && node.Operator == "??"
}

// IsMixedLogicalAndCoalesceExpressions is isMixedLogicalAndCoalesceExpressions.
func IsMixedLogicalAndCoalesceExpressions(left, right *ast.Node) bool {
	return (IsLogicalExpression(left) && IsCoalesceExpression(right)) ||
		(IsCoalesceExpression(left) && IsLogicalExpression(right))
}

// IsLogicalAssignmentOperator is isLogicalAssignmentOperator: `&&=`, `||=` or `??=`.
func IsLogicalAssignmentOperator(operator string) bool {
	return logicalAssignmentOperators[operator]
}

// GetSwitchCaseColonToken is getSwitchCaseColonToken: the `:` token of a SwitchCase.
func GetSwitchCaseColonToken(node *ast.Node, sc *source.SourceCode) *ast.Token {
	if node.Test != nil {
		return sc.GetTokenAfter(node.Test, source.Filter(IsColonToken))
	}
	return sc.GetFirstToken(node, source.Skip(1))
}

// GetModuleExportName is getModuleExportName: an Identifier's name or a string Literal's
// value, for a node in a module export name position.
func GetModuleExportName(node *ast.Node) string {
	if node.Type == "Identifier" {
		return node.Name
	}
	// string literal
	return node.Str
}

// getBooleanValue is getBooleanValue: a Literal's value converted to boolean; known is false
// when it cannot be determined (the JavaScript's null).
func getBooleanValue(node *ast.Node) (value, known bool) {
	if literalValueIsNull(node) {
		if node.Raw == "null" {
			return false, true
		}
		// regex is always truthy
		if node.Regex != nil {
			return true, true
		}
		return false, false
	}
	switch node.LitKind {
	case ast.LitString:
		return node.Str != "", true
	case ast.LitNumber:
		return node.Num != 0 && !math.IsNaN(node.Num), true
	case ast.LitBool:
		return node.Bool, true
	case ast.LitRegExp:
		return true, true
	case ast.LitBigInt:
		return bigintValue(node.Bigint).Sign() != 0, true
	}
	return false, false
}

// isLogicalIdentity: a branch of a LogicalExpression that short circuits the whole condition.
func isLogicalIdentity(node *ast.Node, operator string) bool {
	switch node.Type {
	case "Literal":
		v, known := getBooleanValue(node)
		return (operator == "||" && known && v) || (operator == "&&" && known && !v)
	case "UnaryExpression":
		return operator == "&&" && node.Operator == "void"
	case "LogicalExpression":
		// handles `a && false || b`: `false` is an identity element of `&&` but not `||`
		return operator == node.Operator &&
			(isLogicalIdentity(node.Left, operator) || isLogicalIdentity(node.Right, operator))
	case "AssignmentExpression":
		return (node.Operator == "||=" || node.Operator == "&&=") &&
			operator == node.Operator[:len(node.Operator)-1] &&
			isLogicalIdentity(node.Right, operator)
	}
	return false
}

// IsReferenceToGlobalVariable is isReferenceToGlobalVariable: the identifier's reference in
// scope resolves to a global variable without definitions.
func IsReferenceToGlobalVariable(s *scope.Scope, node *ast.Node) bool {
	var reference *scope.Reference
	for _, ref := range s.References {
		if ref.Identifier == node {
			reference = ref
			break
		}
	}
	return reference != nil && reference.Resolved != nil &&
		reference.Resolved.Scope.Type == "global" && len(reference.Resolved.Defs) == 0
}

// IsConstant is isConstant: the node's truthiness is constant (inBooleanPosition), or, when
// not in a boolean position, its value coerced to string and number is constant. A nil node
// (a hole) is constant.
func IsConstant(s *scope.Scope, node *ast.Node, inBooleanPosition bool) bool {
	// node.elements can return null values in the case of sparse arrays ex. [,]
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
			for _, quasi := range node.Quasis {
				if quasi.CookedNull {
					rule.Bail("astUtils isConstant: template with a null cooked value")
				}
				if quasi.Cooked != "" {
					return true
				}
			}
		}
		for _, exp := range node.Expressions {
			if !IsConstant(s, exp, false) {
				return false
			}
		}
		return true
	case "ArrayExpression":
		if !inBooleanPosition {
			for _, element := range node.Elements {
				if !IsConstant(s, element, false) {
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
			return IsConstant(s, node.Argument, true)
		}
		return IsConstant(s, node.Argument, false)
	case "BinaryExpression":
		return IsConstant(s, node.Left, false) && IsConstant(s, node.Right, false) && node.Operator != "in"
	case "LogicalExpression":
		isLeftConstant := IsConstant(s, node.Left, inBooleanPosition)
		isRightConstant := IsConstant(s, node.Right, inBooleanPosition)
		isLeftShortCircuit := isLeftConstant && isLogicalIdentity(node.Left, node.Operator)
		isRightShortCircuit := inBooleanPosition && isRightConstant && isLogicalIdentity(node.Right, node.Operator)
		return (isLeftConstant && isRightConstant) || isLeftShortCircuit || isRightShortCircuit
	case "NewExpression":
		return inBooleanPosition
	case "AssignmentExpression":
		if node.Operator == "=" {
			return IsConstant(s, node.Right, inBooleanPosition)
		}
		if (node.Operator == "||=" || node.Operator == "&&=") && inBooleanPosition {
			return isLogicalIdentity(node.Right, node.Operator[:len(node.Operator)-1])
		}
		return false
	case "SequenceExpression":
		return IsConstant(s, node.Expressions[len(node.Expressions)-1], inBooleanPosition)
	case "SpreadElement":
		return IsConstant(s, node.Argument, inBooleanPosition)
	case "CallExpression":
		if node.Callee.Type == "Identifier" && node.Callee.Name == "Boolean" {
			if len(node.Arguments) == 0 || IsConstant(s, node.Arguments[0], true) {
				return IsReferenceToGlobalVariable(s, node.Callee)
			}
		}
		return false
	case "Identifier":
		return node.Name == "undefined" && IsReferenceToGlobalVariable(s, node)
	}
	return false
}

// IsTopLevelExpressionStatement is isTopLevelExpressionStatement: an ExpressionStatement at
// the top level of a file or function body.
func IsTopLevelExpressionStatement(node *ast.Node) bool {
	if node.Type != "ExpressionStatement" {
		return false
	}
	parent := node.Parent
	return parent.Type == "Program" || parent.Type == "TSModuleBlock" ||
		(parent.Type == "BlockStatement" && IsFunction(parent.Parent))
}

// IsDirective is isDirective: an ExpressionStatement with a `directive`.
func IsDirective(node *ast.Node) bool {
	return node.Type == "ExpressionStatement" && node.HasDirective
}

// IsStartOfExpressionStatement is isStartOfExpressionStatement: the node starts an ancestor
// ExpressionStatement.
func IsStartOfExpressionStatement(node *ast.Node) bool {
	start := node.Range[0]
	for ancestor := node.Parent; ancestor != nil && ancestor.Range[0] == start; ancestor = ancestor.Parent {
		if ancestor.Type == "ExpressionStatement" {
			return true
		}
	}
	return false
}

// CanContinueExpressionInClassBody is canContinueExpressionInClassBody: `[`, `*`, `in` or
// `instanceof`, tokens that continue a preceding expression at the start of a class member.
func CanContinueExpressionInClassBody(token *ast.Token) bool {
	return (token.Type == "Punctuator" && (token.Value == "[" || token.Value == "*")) ||
		((token.Type == "Identifier" || token.Type == "Keyword") &&
			(token.Value == "in" || token.Value == "instanceof"))
}

var (
	nspBreakOrContinue    = map[string]bool{"BreakStatement": true, "ContinueStatement": true}
	nspDeclarations       = map[string]bool{"ExportAllDeclaration": true, "ExportNamedDeclaration": true, "ImportDeclaration": true}
	nspIdentifierOrKeword = map[string]bool{"Identifier": true, "Keyword": true}
	nspNodeTypesByKeyword = map[string]string{
		"break": "BreakStatement", "continue": "ContinueStatement", "debugger": "DebuggerStatement",
		"do": "DoWhileStatement", "else": "IfStatement", "return": "ReturnStatement", "yield": "YieldExpression",
	}
	nspPunctuators = map[string]bool{":": true, ";": true, "{": true, "=>": true, "++": true, "--": true}
	nspStatements  = map[string]bool{
		"DoWhileStatement": true, "ForInStatement": true, "ForOfStatement": true, "ForStatement": true,
		"IfStatement": true, "WhileStatement": true, "WithStatement": true,
	}
	nspTSTypeNodeTypes = map[string]bool{"TSAsExpression": true, "TSSatisfiesExpression": true, "TSTypeAliasDeclaration": true, "TSTypeAnnotation": true}
)

// isInType: inside a TypeScript type context; espree trees have none.
func isInType(node *ast.Node) bool {
	return false
}

// parentType is node.parent.type; a missing parent would throw in JavaScript.
func parentType(node *ast.Node) string {
	if node.Parent == nil {
		rule.Bail("astUtils: parent of %s is undefined", node.Type)
	}
	return node.Parent.Type
}

// NeedsPrecedingSemicolon is needsPrecedingSemicolon: an opening parenthesis, bracket,
// asterisk or backtick inserted at node (the start of an ExpressionStatement, a
// MethodDefinition, a PropertyDefinition or an arrow function body) needs a semicolon before
// it.
func NeedsPrecedingSemicolon(sc *source.SourceCode, node *ast.Node) bool {
	prevToken := sc.GetTokenBefore(node)
	if prevToken == nil || (prevToken.Type == "Punctuator" && nspPunctuators[prevToken.Value]) {
		return false
	}
	prevNode := sc.GetNodeByRangeIndex(prevToken.Range[0])
	if prevNode == nil {
		rule.Bail("astUtils needsPrecedingSemicolon: no node at the previous token")
	}
	prevParentType := parentType(prevNode)

	// Uninitialized class fields don't need a semicolon
	if (prevParentType == "PropertyDefinition" && prevNode.Parent.Key == prevNode) ||
		(prevNode.Type == "PropertyDefinition" && IsClosingBracketToken(prevToken)) {
		return false
	}
	if prevNode.Type == "TSDeclareFunction" || prevParentType == "TSImportEqualsDeclaration" ||
		(prevNode.Parent.Parent != nil && prevNode.Parent.Parent.Type == "TSImportEqualsDeclaration") ||
		nspTSTypeNodeTypes[prevNode.Type] || isInType(prevNode) {
		return false
	}
	if IsClosingParenToken(prevToken) {
		return !nspStatements[prevNode.Type]
	}
	if IsClosingBraceToken(prevToken) {
		return (prevNode.Type == "BlockStatement" && prevParentType == "FunctionExpression" &&
			parentType(prevNode.Parent) != "MethodDefinition") ||
			(prevNode.Type == "ClassBody" && prevParentType == "ClassExpression") ||
			prevNode.Type == "ObjectExpression"
	}
	if nspIdentifierOrKeword[prevToken.Type] {
		if prevParentType == "VariableDeclarator" && prevNode.Parent.Init == nil {
			return false
		}
		if nspBreakOrContinue[prevParentType] {
			return false
		}
		keyword := prevToken.Value
		nodeType, ok := nspNodeTypesByKeyword[keyword]
		if !ok {
			return true // prevNode.type !== undefined
		}
		return prevNode.Type != nodeType
	}
	if prevToken.Type == "String" {
		return !nspDeclarations[prevParentType]
	}
	return true
}

// IsImportAttributeKey is isImportAttributeKey: the node is an import attribute key, in a
// static or a dynamic import.
func IsImportAttributeKey(node *ast.Node) bool {
	parent := node.Parent

	// static import/re-export
	if parent.Type == "ImportAttribute" && parent.Key == node {
		return true
	}
	// dynamic import
	if parent.Type == "Property" && !parent.Computed &&
		(parent.Key == node || (parent.Value == node && parent.Shorthand && !parent.Method)) &&
		parentType(parent) == "ObjectExpression" {
		objectExpression := parent.Parent
		objectExpressionParent := objectExpression.Parent
		if objectExpressionParent.Type == "ImportExpression" && objectExpressionParent.Options == objectExpression {
			return true
		}
		// nested key
		if objectExpressionParent.Type == "Property" && objectExpressionParent.Value == objectExpression {
			return IsImportAttributeKey(objectExpressionParent.Key)
		}
	}
	return false
}

// IsTokenOnSameLine is isTokenOnSameLine: left ends on the line right starts on. Each is a
// *ast.Token or a *ast.Node.
func IsTokenOnSameLine(left, right any) bool {
	return locOf(left).End.Line == locOf(right).Start.Line
}

func locOf(x any) ast.SourceLocation {
	switch v := x.(type) {
	case *ast.Token:
		return v.Loc
	case *ast.Node:
		return v.Loc
	}
	rule.Bail("astUtils: loc of %T", x)
	return ast.SourceLocation{}
}

// Ports eslint/lib/rules/utils/ast-utils.js (ESLint 10.15.0), second part: the functions
// defined inside `module.exports`, in the JavaScript's order, and the constants it re-exports
// from lib/shared/ast-utils.js (LINEBREAK_MATCHER, SHEBANG_MATCHER, createGlobalLinebreakMatcher,
// breakableTypePattern) and esutils (getTrailingStatement).

package astutils

import (
	"regexp"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/parser"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

// lineBreakPatternSource is lib/shared/ast-utils.js' lineBreakPattern (/\r\n|[\r\n  ]/u).
const lineBreakPatternSource = `\r\n|[\r\n\x{2028}\x{2029}]`

// LinebreakMatcher is LINEBREAK_MATCHER (lineBreakPattern). Go regexps work on UTF-8 bytes:
// match indexes are byte offsets, not UTF-16 ones.
var LinebreakMatcher = regexp.MustCompile(lineBreakPatternSource)

// ShebangMatcher is SHEBANG_MATCHER (/^#!([^\r\n  ]*)/u).
var ShebangMatcher = regexp.MustCompile(`^#!([^\r\n\x{2028}\x{2029}]*)`)

// CreateGlobalLinebreakMatcher is createGlobalLinebreakMatcher: lineBreakPattern with the
// global flag. Go regexps keep no lastIndex: use FindAll*/Split for the global behaviour.
func CreateGlobalLinebreakMatcher() *regexp.Regexp {
	return regexp.MustCompile(lineBreakPatternSource)
}

var breakableTypePattern = regexp.MustCompile(`^(?:(?:Do)?While|For(?:In|Of)?|Switch)Statement$`)

// IsStringLiteral is isStringLiteral: a string Literal or a TemplateLiteral.
func IsStringLiteral(node *ast.Node) bool {
	return (node.Type == "Literal" && node.LitKind == ast.LitString) || node.Type == "TemplateLiteral"
}

// IsBreakableStatement is isBreakableStatement: DoWhile, For, ForIn, ForOf, Switch or While
// statement.
func IsBreakableStatement(node *ast.Node) bool {
	return breakableTypePattern.MatchString(node.Type)
}

// GetModifyingReferences is getModifyingReferences: the references that are writes and not
// initializers.
func GetModifyingReferences(references []*scope.Reference) []*scope.Reference {
	out := []*scope.Reference{}
	for i, r := range references {
		if isModifyingReference(r, i, references) {
			out = append(out, r)
		}
	}
	return out
}

// IsSurroundedBy is isSurroundedBy: val's first and last UTF-16 code units are character.
func IsSurroundedBy(val, character string) bool {
	u := ast.UTF16(val)
	c := ast.UTF16(character)
	if len(u) == 0 || len(c) != 1 {
		return false
	}
	return u[0] == c[0] && u[len(u)-1] == c[0]
}

// IsDirectiveComment is isDirectiveComment: an ESLint directive comment.
func IsDirectiveComment(node *ast.Token) bool {
	comment := jsval.Trim(node.Value)
	return (node.Type == "Line" && strings.HasPrefix(comment, "eslint-")) ||
		(node.Type == "Block" && eslintDirectivePattern.MatchString(comment))
}

// GetTrailingStatement is getTrailingStatement (esutils.ast.trailingStatement): the statement
// an If, Labeled, For, ForIn, While or With statement ends with, or nil.
func GetTrailingStatement(node *ast.Node) *ast.Node {
	switch node.Type {
	case "IfStatement":
		if node.Alternate != nil {
			return node.Alternate
		}
		return node.Consequent
	case "LabeledStatement", "ForStatement", "ForInStatement", "WhileStatement", "WithStatement":
		return node.Body
	}
	return nil
}

// GetVariableByName is getVariableByName: the variable named name in initScope or its upper
// scopes, or nil.
func GetVariableByName(initScope *scope.Scope, name string) *scope.Variable {
	for s := initScope; s != nil; s = s.Upper {
		if v := s.Set[name]; v != nil {
			return v
		}
	}
	return nil
}

// IsDefaultThisBinding is isDefaultThisBinding(node, sourceCode, { capIsConstructor }): `this`
// in the function (or StaticBlock, or PropertyDefinition value) is the default binding.
// capIsConstructor is the option's value (true by default in JavaScript).
func IsDefaultThisBinding(node *ast.Node, sc *source.SourceCode, capIsConstructor bool) bool {
	// Class field initializers are implicit functions: `this` is always not default binding.
	if node.Parent.Type == "PropertyDefinition" && node.Parent.Value == node {
		return false
	}
	// Class static blocks are implicit functions.
	if node.Type == "StaticBlock" {
		return false
	}
	// Check if the function has a parameter named `this`.
	if node.Type == "FunctionDeclaration" || node.Type == "FunctionExpression" {
		for _, param := range node.Params {
			if param.Type == "Identifier" && param.Name == "this" {
				return false
			}
		}
	}
	if (capIsConstructor && IsES5Constructor(node)) || hasJSDocThisTag(node, sc) {
		return false
	}
	isAnonymous := node.ID == nil
	currentNode := node

	for currentNode != nil {
		parent := currentNode.Parent
		if parent == nil {
			rule.Bail("astUtils isDefaultThisBinding: parent of %s is undefined", currentNode.Type)
		}
		switch parent.Type {
		// Looks up the destination.
		case "LogicalExpression", "ConditionalExpression", "ChainExpression", "TSAsExpression",
			"TSSatisfiesExpression", "TSTypeAssertion", "TSNonNullExpression", "TSInstantiationExpression":
			currentNode = parent

		// If the upper function is IIFE, checks the destination of the return value.
		case "ReturnStatement":
			fn := GetUpperFunction(parent)
			if fn == nil {
				return true
			}
			calleeNode := skipTSWrappersUp(fn)
			if !IsCallee(calleeNode) {
				return true
			}
			currentNode = calleeNode.Parent
		case "ArrowFunctionExpression":
			if currentNode != parent.Body {
				return true
			}
			calleeNode := skipTSWrappersUp(parent)
			if !IsCallee(calleeNode) {
				return true
			}
			currentNode = calleeNode.Parent

		case "Property", "PropertyDefinition", "MethodDefinition":
			return parent.Value != currentNode

		case "AssignmentExpression", "AssignmentPattern":
			left := skipTSAssertions(parent.Left)
			if left.Type == "MemberExpression" {
				return false
			}
			if capIsConstructor && isAnonymous && left.Type == "Identifier" && startsWithUpperCase(left.Name) {
				return false
			}
			return true

		case "VariableDeclarator":
			return !(capIsConstructor && isAnonymous && parent.Init == currentNode &&
				parent.ID.Type == "Identifier" && startsWithUpperCase(parent.ID.Name))

		case "MemberExpression":
			if parent.Object == currentNode && IsSpecificMemberAccess(parent, nil, bindOrCallOrApplyPattern) {
				maybeCalleeNode := parent
				if parentType(parent) == "ChainExpression" {
					maybeCalleeNode = parent.Parent
				}
				return !(IsCallee(maybeCalleeNode) && len(maybeCalleeNode.Parent.Arguments) >= 1 &&
					!IsNullOrUndefined(skipTSAssertions(maybeCalleeNode.Parent.Arguments[0])))
			}
			return true

		case "CallExpression":
			if isReflectApply(parent.Callee) {
				return len(parent.Arguments) != 3 || parent.Arguments[0] != currentNode ||
					IsNullOrUndefined(skipTSAssertions(parent.Arguments[1]))
			}
			if IsArrayFromMethod(parent.Callee) || IsArrayFromAsyncMethod(parent.Callee) {
				return len(parent.Arguments) != 3 || parent.Arguments[1] != currentNode ||
					IsNullOrUndefined(skipTSAssertions(parent.Arguments[2]))
			}
			if isMethodWhichHasThisArg(parent.Callee) {
				return len(parent.Arguments) != 2 || parent.Arguments[0] != currentNode ||
					IsNullOrUndefined(skipTSAssertions(parent.Arguments[1]))
			}
			return true

		// Otherwise `this` is default.
		default:
			return true
		}
	}
	return true
}

// GetPrecedence is getPrecedence: the precedence level of an expression node (-1 for a type
// eslint-visitor-keys does not know).
func GetPrecedence(node *ast.Node) int {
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
		// falls through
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
		// falls through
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
	// An unknown node: the lowest precedence, so rules wrap it in parentheses.
	return -1
}

// IsEmptyBlock is isEmptyBlock: a BlockStatement without statements (false for nil).
func IsEmptyBlock(node *ast.Node) bool {
	return node != nil && node.Type == "BlockStatement" && len(node.BodyList) == 0
}

// IsEmptyFunction is isEmptyFunction: a function whose body is an empty block.
func IsEmptyFunction(node *ast.Node) bool {
	return IsFunction(node) && IsEmptyBlock(node.Body)
}

// GetDirectivePrologue is getDirectivePrologue: the ExpressionStatements with a Literal
// expression at the start of a Program or function body.
func GetDirectivePrologue(node *ast.Node) []*ast.Node {
	directives := []*ast.Node{}
	// Directive prologues only occur at the top of files or functions.
	if node.Type == "Program" || node.Type == "FunctionDeclaration" || node.Type == "FunctionExpression" ||
		// `() => "use strict";` returns the string `"use strict"`.
		(node.Type == "ArrowFunctionExpression" && node.Body.Type == "BlockStatement") {
		statements := node.BodyList
		if node.Type != "Program" {
			statements = node.Body.BodyList
		}
		for _, statement := range statements {
			if statement.Type == "ExpressionStatement" && statement.Expression.Type == "Literal" {
				directives = append(directives, statement)
			} else {
				break
			}
		}
	}
	return directives
}

// IsDecimalInteger is isDecimalInteger: a number Literal written as a decimal integer (a dot
// after it would be a decimal point).
func IsDecimalInteger(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNumber && decimalIntegerPattern.MatchString(node.Raw)
}

// IsDecimalIntegerNumericToken is isDecimalIntegerNumericToken.
func IsDecimalIntegerNumericToken(token *ast.Token) bool {
	return token.Type == "Numeric" && decimalIntegerPattern.MatchString(token.Value)
}

// GetFunctionNameWithKind is getFunctionNameWithKind: the name and kind of a function node
// ("function 'foo'", "async arrow function", "static private method #foo", ...).
func GetFunctionNameWithKind(node *ast.Node) string {
	parent := node.Parent
	tokens := []string{}

	if parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition" ||
		node.Type == "TSPropertySignature" || node.Type == "TSMethodSignature" {
		// `static` comes before visibility words.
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
		if parent.Kind == "get" {
			tokens = append(tokens, "getter")
		} else if parent.Kind == "set" {
			tokens = append(tokens, "setter")
		} else {
			tokens = append(tokens, "method")
		}
	} else if node.Type == "TSMethodSignature" {
		rule.Bail("astUtils getFunctionNameWithKind: TSMethodSignature")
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
		} else {
			if name, ok := GetStaticPropertyName(parent); ok {
				tokens = append(tokens, "'"+name+"'")
			} else if node.ID != nil {
				tokens = append(tokens, "'"+node.ID.Name+"'")
			}
		}
	} else if node.ID != nil {
		tokens = append(tokens, "'"+node.ID.Name+"'")
	}
	return strings.Join(tokens, " ")
}

// GetFunctionHeadLoc is getFunctionHeadLoc: the location of a function's head for reporting.
func GetFunctionHeadLoc(node *ast.Node, sc *source.SourceCode) ast.SourceLocation {
	parent := node.Parent
	var start, end ast.Position

	switch {
	case parent.Type == "Property" || parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition" ||
		parent.Type == "TSPropertySignature" || parent.Type == "TSMethodSignature":
		start = parent.Loc.Start
		end = GetOpeningParenOfParams(node, sc).Loc.Start
	case node.Type == "ArrowFunctionExpression":
		arrowToken := sc.GetTokenBefore(node.Body, source.Filter(IsArrowToken))
		start = arrowToken.Loc.Start
		end = arrowToken.Loc.End
	case node.Type == "TSFunctionType":
		rule.Bail("astUtils getFunctionHeadLoc: TSFunctionType")
	default:
		start = node.Loc.Start
		end = GetOpeningParenOfParams(node, sc).Loc.Start
	}
	return ast.SourceLocation{Start: start, End: end}
}

// utf16Len is a string's length in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// GetNextLocation is getNextLocation: the location after loc, or false when it would be out
// of bounds.
func GetNextLocation(sc *source.SourceCode, loc ast.Position) (ast.Position, bool) {
	line, column := loc.Line, loc.Column
	if column < utf16Len(sc.Lines[line-1]) {
		return ast.Position{Line: line, Column: column + 1}, true
	}
	if line < len(sc.Lines) {
		return ast.Position{Line: line + 1, Column: 0}, true
	}
	return ast.Position{}, false
}

// GetParenthesisedText is getParenthesisedText: the node's text with all the parentheses
// around it.
func GetParenthesisedText(sc *source.SourceCode, node *ast.Node) string {
	leftToken := sc.GetFirstToken(node)
	rightToken := sc.GetLastToken(node)
	for {
		before := sc.GetTokenBefore(leftToken)
		after := sc.GetTokenAfter(rightToken)
		if before == nil || before.Type != "Punctuator" || before.Value != "(" ||
			after == nil || after.Type != "Punctuator" || after.Value != ")" {
			break
		}
		leftToken = before
		rightToken = after
	}
	return sc.Slice(leftToken.Range[0], rightToken.Range[1])
}

// CouldBeError is couldBeError: the node may evaluate to an Error object.
func CouldBeError(node *ast.Node) bool {
	switch node.Type {
	case "Identifier", "CallExpression", "NewExpression", "MemberExpression", "TaggedTemplateExpression",
		"YieldExpression", "AwaitExpression", "ChainExpression":
		return true // possibly an error object.
	case "AssignmentExpression":
		if node.Operator == "=" || node.Operator == "&&=" {
			return CouldBeError(node.Right)
		}
		if node.Operator == "||=" || node.Operator == "??=" {
			return CouldBeError(node.Left) || CouldBeError(node.Right)
		}
		// Arithmetic or bitwise assignments evaluate to a primitive or throw.
		return false
	case "SequenceExpression":
		exprs := node.Expressions
		return len(exprs) != 0 && CouldBeError(exprs[len(exprs)-1])
	case "LogicalExpression":
		if node.Operator == "&&" {
			return CouldBeError(node.Right)
		}
		return CouldBeError(node.Left) || CouldBeError(node.Right)
	case "ConditionalExpression":
		return CouldBeError(node.Consequent) || CouldBeError(node.Alternate)
	}
	return false
}

// IsNumericLiteral is isNumericLiteral: a number or bigint Literal.
func IsNumericLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && (node.LitKind == ast.LitNumber || node.Bigint != "")
}

// tokenizeForAdjacency is espree.tokenize(text, { ecmaVersion: latest, comment: true, range:
// true }) as canTokensBeAdjacent uses it: the tokens and comments, ok false when tokenizing
// throws. The parser package has no tokenize entry: the text is parsed as a script (the
// tokens of a program that parses are the tokenizer's); a single IdentifierName (which
// dot-notation passes and may be a keyword that does not parse alone) is one word token.
// Anything else bails.
func tokenizeForAdjacency(text string) (tokens, comments []*ast.Token, ok bool) {
	prog, err := parser.Parse(text, parser.Options{EcmaVersion: parser.LatestEcmaVersion, SourceType: "script"})
	if err == nil {
		return prog.Tokens, prog.Comments, true
	}
	if isIdentifierName(text) {
		return []*ast.Token{{Type: "Identifier", Value: text, Range: [2]int{0, utf16Len(text)}}}, nil, true
	}
	rule.Bail("astUtils canTokensBeAdjacent: tokenizing %q (no tokenizer in the parser package)", text)
	return nil, nil, false
}

// isIdentifierName: text is one IdentifierName without escapes (ID_Start then ID_Continue,
// `$`, `_`, ZWNJ, ZWJ), ASCII only so Unicode tables cannot differ from V8's.
func isIdentifierName(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '$' || c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// CanTokensBeAdjacent is canTokensBeAdjacent: the two tokens can be placed next to each other
// without merging into one. Each side is a *ast.Token or a string (tokenized: the left side's
// last token or comment, the right side's first).
func CanTokensBeAdjacent(leftValue, rightValue any) bool {
	var leftToken *ast.Token
	switch v := leftValue.(type) {
	case string:
		tokens, comments, ok := tokenizeForAdjacency(v)
		if !ok {
			return false
		}
		if len(tokens) > 0 {
			leftToken = tokens[len(tokens)-1]
		}
		if len(comments) > 0 {
			lastComment := comments[len(comments)-1]
			if leftToken == nil || lastComment.Range[0] > leftToken.Range[0] {
				leftToken = lastComment
			}
		}
	case *ast.Token:
		leftToken = v
	default:
		rule.Bail("astUtils canTokensBeAdjacent: left value of type %T", leftValue)
	}
	if leftToken == nil {
		rule.Bail("astUtils canTokensBeAdjacent: no left token (TypeError in JavaScript)")
	}

	// A hashbang is "Shebang" from SourceCode, "Hashbang" from espree.tokenize.
	if leftToken.Type == "Shebang" || leftToken.Type == "Hashbang" {
		return false
	}

	var rightToken *ast.Token
	switch v := rightValue.(type) {
	case string:
		tokens, comments, ok := tokenizeForAdjacency(v)
		if !ok {
			return false
		}
		if len(tokens) > 0 {
			rightToken = tokens[0]
		}
		if len(comments) > 0 {
			firstComment := comments[0]
			if rightToken == nil || firstComment.Range[0] < rightToken.Range[0] {
				rightToken = firstComment
			}
		}
	case *ast.Token:
		rightToken = v
	default:
		rule.Bail("astUtils canTokensBeAdjacent: right value of type %T", rightValue)
	}
	if rightToken == nil {
		rule.Bail("astUtils canTokensBeAdjacent: no right token (TypeError in JavaScript)")
	}

	if leftToken.Type == "Punctuator" || rightToken.Type == "Punctuator" {
		if leftToken.Type == "Punctuator" && rightToken.Type == "Punctuator" {
			isPlus := func(v string) bool { return v == "+" || v == "++" }
			isMinus := func(v string) bool { return v == "-" || v == "--" }
			return !((isPlus(leftToken.Value) && isPlus(rightToken.Value)) ||
				(isMinus(leftToken.Value) && isMinus(rightToken.Value)))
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

// GetNameLocationInGlobalDirectiveComment is getNameLocationInGlobalDirectiveComment: the
// location of name in a `/*globals` directive comment (the comment's first character when it
// is not found).
func GetNameLocationInGlobalDirectiveComment(sc *source.SourceCode, comment *ast.Token, name string) ast.SourceLocation {
	value := ast.UTF16(comment.Value)
	nameUnits := ast.UTF16(name)

	// namePattern = /[\s,]${escapeRegExp(name)}(?:$|[\s,:])/gu, lastIndex after "global".
	lastIndex := indexOfUnits(value, ast.UTF16("global")) + 6
	matchIndex := -1
	isSpaceOrComma := func(u uint16) bool { return u == ',' || (u < 0xD800 || u > 0xDFFF) && jsval.IsJSSpace(rune(u)) }
	for i := lastIndex; i < len(value); i++ {
		if !isSpaceOrComma(value[i]) {
			continue
		}
		j := i + 1
		if j+len(nameUnits) > len(value) || !equalUnits(value[j:j+len(nameUnits)], nameUnits) {
			continue
		}
		k := j + len(nameUnits)
		if k == len(value) || isSpaceOrComma(value[k]) || value[k] == ':' {
			matchIndex = i
			break
		}
	}

	// Convert the index to loc.
	offset := 0
	if matchIndex >= 0 {
		offset = matchIndex + 1
	}
	start := sc.GetLocFromIndex(comment.Range[0] + 2 + offset)
	width := 1
	if matchIndex >= 0 {
		width = len(nameUnits)
	}
	end := ast.Position{Line: start.Line, Column: start.Column + width}
	return ast.SourceLocation{Start: start, End: end}
}

func indexOfUnits(s, sub []uint16) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if equalUnits(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func equalUnits(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// HasOctalOrNonOctalDecimalEscapeSequence is hasOctalOrNonOctalDecimalEscapeSequence: the raw
// string has an octal escape ("\1".."\7", "\00".."\07") or a non-octal decimal escape ("\8",
// "\9", "\08", "\09").
func HasOctalOrNonOctalDecimalEscapeSequence(rawString string) bool {
	return octalOrNonOctalDecimalEscapePattern.MatchString(rawString)
}

// IsStaticTemplateLiteral is isStaticTemplateLiteral: a template literal without expressions.
func IsStaticTemplateLiteral(node *ast.Node) bool {
	return node.Type == "TemplateLiteral" && len(node.Expressions) == 0
}

// AreBracesNecessary is areBracesNecessary: the braces of a BlockStatement with exactly one
// statement are needed (a lexical declaration, or an `if` that would take an `else` after
// the block).
func AreBracesNecessary(node *ast.Node, sc *source.SourceCode) bool {
	isLexicalDeclaration := func(nodeToCheck *ast.Node) bool {
		if nodeToCheck.Type == "VariableDeclaration" {
			return lexicalDeclarationKinds[nodeToCheck.Kind]
		}
		return nodeToCheck.Type == "FunctionDeclaration" || nodeToCheck.Type == "ClassDeclaration"
	}
	isFollowedByElseKeyword := func(nodeToCheck *ast.Node) bool {
		nextToken := sc.GetTokenAfter(nodeToCheck)
		return nextToken != nil && nextToken.Value == "else" && nextToken.Type == "Keyword"
	}
	var hasUnsafeIf func(nodeToCheck *ast.Node) bool
	hasUnsafeIf = func(nodeToCheck *ast.Node) bool {
		switch nodeToCheck.Type {
		case "IfStatement":
			if nodeToCheck.Alternate == nil {
				return true
			}
			return hasUnsafeIf(nodeToCheck.Alternate)
		case "ForStatement", "ForInStatement", "ForOfStatement", "LabeledStatement", "WithStatement", "WhileStatement":
			return hasUnsafeIf(nodeToCheck.Body)
		}
		return false
	}
	statement := node.BodyList[0]
	return isLexicalDeclaration(statement) || (hasUnsafeIf(statement) && isFollowedByElseKeyword(node))
}

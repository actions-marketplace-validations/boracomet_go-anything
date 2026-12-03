// Private copies of the helpers of eslint/lib/rules/utils/ast-utils.js (ESLint 10.15.0) and
// eslint/lib/rules/utils/fix-tracker.js that this group's rules use, kept under their
// JavaScript names until the astutils package has them.

package globalrules

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

// statementListParents is STATEMENT_LIST_PARENTS.
var statementListParents = map[string]bool{
	"Program":        true,
	"BlockStatement": true,
	"StaticBlock":    true,
	"SwitchCase":     true,
}

// isAnyFunctionType is anyFunctionPattern.
func isAnyFunctionType(t string) bool {
	return t == "FunctionDeclaration" || t == "FunctionExpression" || t == "ArrowFunctionExpression"
}

// isFunction is isFunction(node).
func isFunction(node *ast.Node) bool { return node != nil && isAnyFunctionType(node.Type) }

// isLoop is isLoop(node) (anyLoopPattern).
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

// isInLoop is isInLoop(node).
func isInLoop(node *ast.Node) bool {
	for cur := node; cur != nil && !isFunction(cur); cur = cur.Parent {
		if isLoop(cur) {
			return true
		}
	}
	return false
}

// getUpperFunction is getUpperFunction(node).
func getUpperFunction(node *ast.Node) *ast.Node {
	for cur := node; cur != nil; cur = cur.Parent {
		if isAnyFunctionType(cur.Type) {
			return cur
		}
	}
	return nil
}

// isNullLiteral is isNullLiteral(node).
func isNullLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitNull
}

// isNullOrUndefined is isNullOrUndefined(node).
func isNullOrUndefined(node *ast.Node) bool {
	return isNullLiteral(node) ||
		(node.Type == "Identifier" && node.Name == "undefined") ||
		(node.Type == "UnaryExpression" && node.Operator == "void")
}

// isCallee is isCallee(node).
func isCallee(node *ast.Node) bool {
	return node.Parent.Type == "CallExpression" && node.Parent.Callee == node
}

// getStaticStringValue is getStaticStringValue(node); ok is false for null.
func getStaticStringValue(node *ast.Node) (string, bool) {
	switch node.Type {
	case "Literal":
		switch node.LitKind {
		case ast.LitNull:
			return "null", true
		case ast.LitRegExp:
			if node.RegexValueNull {
				return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true
			}
			// String(regexp): source (a literal's pattern needs no escaping) and the flags
			// getter, which lists the flags in the order "dgimsuvy".
			flags := ""
			for _, c := range "dgimsuvy" {
				if strings.ContainsRune(node.Regex.Flags, c) {
					flags += string(c)
				}
			}
			return "/" + node.Regex.Pattern + "/" + flags, true
		case ast.LitBigInt:
			return node.Bigint, true
		case ast.LitString:
			return node.Str, true
		case ast.LitNumber:
			return jsval.NumberToString(node.Num), true
		case ast.LitBool:
			if node.Bool {
				return "true", true
			}
			return "false", true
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

// getStaticPropertyName is getStaticPropertyName(node); ok is false for null.
func getStaticPropertyName(node *ast.Node) (string, bool) {
	if node == nil {
		return "", false
	}
	var prop *ast.Node
	switch node.Type {
	case "ChainExpression":
		return getStaticPropertyName(node.Expression)
	case "Property", "PropertyDefinition", "MethodDefinition", "TSPropertySignature", "TSMethodSignature":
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

// skipChainExpression is skipChainExpression(node).
func skipChainExpression(node *ast.Node) *ast.Node {
	if node != nil && node.Type == "ChainExpression" {
		return node.Expression
	}
	return node
}

// skipTSAssertions is skipTSAssertions(node).
func skipTSAssertions(node *ast.Node) *ast.Node {
	result := node
	for result.Type == "TSAsExpression" || result.Type == "TSSatisfiesExpression" ||
		result.Type == "TSTypeAssertion" || result.Type == "TSNonNullExpression" {
		result = result.Expression
	}
	return result
}

// skipTSWrappersUp is skipTSWrappersUp(node).
func skipTSWrappersUp(node *ast.Node) *ast.Node {
	result := node
	for {
		p := result.Parent
		if (p.Type == "TSAsExpression" || p.Type == "TSSatisfiesExpression" || p.Type == "TSTypeAssertion" ||
			p.Type == "TSNonNullExpression" || p.Type == "TSInstantiationExpression") && p.Expression == result {
			result = p
			continue
		}
		return result
	}
}

// textCheck is checkText's `expected`: a string or a pattern (a Go predicate standing for a
// fixed JavaScript regular expression).
type textCheck func(actual string) bool

// is is the string form of checkText's expected.
func is(s string) textCheck { return func(a string) bool { return a == s } }

// isSpecificId is isSpecificId(node, name).
func isSpecificId(node *ast.Node, name textCheck) bool {
	return node.Type == "Identifier" && name(node.Name)
}

// isSpecificMemberAccess is isSpecificMemberAccess(node, objectName, propertyName); nil
// stands for a nullish name.
func isSpecificMemberAccess(node *ast.Node, objectName, propertyName textCheck) bool {
	checkNode := skipChainExpression(node)
	if checkNode.Type != "MemberExpression" {
		return false
	}
	if objectName != nil && !isSpecificId(checkNode.Object, objectName) {
		return false
	}
	if propertyName != nil {
		actual, ok := getStaticPropertyName(checkNode)
		if !ok || !propertyName(actual) {
			return false
		}
	}
	return true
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

// startsWithUpperCase is startsWithUpperCase(s): the first code point differs from its
// lower case.
func startsWithUpperCase(s string) bool {
	if s == "" {
		rule.Bail("startsWithUpperCase of an empty string throws")
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return false
	}
	if r == 0x130 { // İ lowers to i + combining dot
		return true
	}
	return unicode.ToLower(r) != r
}

// isES5Constructor is isES5Constructor(node).
func isES5Constructor(node *ast.Node) bool {
	return node.ID != nil && startsWithUpperCase(node.ID.Name)
}

// isArrayMethodWithThisArg is arrayMethodWithThisArgPattern.
func isArrayMethodWithThisArg(s string) bool {
	switch s {
	case "every", "filter", "find", "findLast", "findIndex", "findLastIndex", "flatMap", "forEach", "map", "some":
		return true
	}
	return false
}

// isArrayOrTypedArray is arrayOrTypedArrayPattern (/Array$/u).
func isArrayOrTypedArray(s string) bool { return len(s) >= 5 && s[len(s)-5:] == "Array" }

// isBindOrCallOrApply is bindOrCallOrApplyPattern.
func isBindOrCallOrApply(s string) bool { return s == "bind" || s == "call" || s == "apply" }

func isReflectApply(node *ast.Node) bool {
	return isSpecificMemberAccess(node, is("Reflect"), is("apply"))
}
func isArrayFromMethod(node *ast.Node) bool {
	return isSpecificMemberAccess(node, isArrayOrTypedArray, is("from"))
}
func isArrayFromAsyncMethod(node *ast.Node) bool {
	return isSpecificMemberAccess(node, is("Array"), is("fromAsync"))
}
func isMethodWhichHasThisArg(node *ast.Node) bool {
	return isSpecificMemberAccess(node, nil, isArrayMethodWithThisArg)
}

// isExportDeclaration is isExportDeclaration(node).
func isExportDeclaration(node *ast.Node) bool {
	return node.Type == "ExportDefaultDeclaration" || node.Type == "ExportNamedDeclaration" ||
		node.Type == "ExportAllDeclaration"
}

// findJSDocComment is findJSDocComment(node, sourceCode).
func findJSDocComment(node *ast.Node, sc *source.SourceCode) *ast.Token {
	tokenBefore := sc.GetTokenBefore(node, source.IncludeComments)
	if tokenBefore != nil && tokenBefore.Type == "Block" && len(tokenBefore.Value) > 0 && tokenBefore.Value[0] == '*' &&
		node.Loc.Start.Line-tokenBefore.Loc.End.Line <= 1 {
		return tokenBefore
	}
	return nil
}

// containsFunction is /Function/u.test(type).
func containsFunction(t string) bool {
	for i := 0; i+8 <= len(t); i++ {
		if t[i:i+8] == "Function" {
			return true
		}
	}
	return false
}

// getJSDocComment is getJSDocComment(node, sourceCode).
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
			for len(sc.GetCommentsBefore(parent)) == 0 && !containsFunction(parent.Type) &&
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

// thisTagPattern is /^[\s*]*@this/mu: at the start of the value or of any line (JavaScript
// line terminators), white space and asterisks, then "@this".
func thisTagPattern(value string) bool {
	u := ast.UTF16(value)
	lineStart := true
	for i := 0; i < len(u); i++ {
		if lineStart {
			j := i
			for j < len(u) && (u[j] == '*' || jsval.IsJSSpace(rune(u[j]))) {
				j++
			}
			if j+5 <= len(u) && u[j] == '@' && u[j+1] == 't' && u[j+2] == 'h' && u[j+3] == 'i' && u[j+4] == 's' {
				return true
			}
		}
		c := u[i]
		lineStart = c == '\n' || c == '\r' || c == 0x2028 || c == 0x2029
	}
	return false
}

// hasJSDocThisTag is hasJSDocThisTag(node, sourceCode).
func hasJSDocThisTag(node *ast.Node, sc *source.SourceCode) bool {
	if c := getJSDocComment(node, sc); c != nil && thisTagPattern(c.Value) {
		return true
	}
	for _, c := range sc.GetCommentsBefore(node) {
		if thisTagPattern(c.Value) {
			return true
		}
	}
	return false
}

// isDefaultThisBinding is isDefaultThisBinding(node, sourceCode) with capIsConstructor true.
func isDefaultThisBinding(node *ast.Node, sc *source.SourceCode) bool {
	const capIsConstructor = true
	if node.Parent.Type == "PropertyDefinition" && node.Parent.Value == node {
		return false
	}
	if node.Type == "StaticBlock" {
		return false
	}
	if node.Type == "FunctionDeclaration" || node.Type == "FunctionExpression" {
		for _, p := range node.Params {
			if p.Type == "Identifier" && p.Name == "this" {
				return false
			}
		}
	}
	if (capIsConstructor && isES5Constructor(node)) || hasJSDocThisTag(node, sc) {
		return false
	}
	isAnonymous := node.ID == nil
	currentNode := node
	for currentNode != nil {
		parent := currentNode.Parent
		switch parent.Type {
		case "LogicalExpression", "ConditionalExpression", "ChainExpression", "TSAsExpression",
			"TSSatisfiesExpression", "TSTypeAssertion", "TSNonNullExpression", "TSInstantiationExpression":
			currentNode = parent
		case "ReturnStatement":
			fn := getUpperFunction(parent)
			if fn == nil {
				return true
			}
			calleeNode := skipTSWrappersUp(fn)
			if !isCallee(calleeNode) {
				return true
			}
			currentNode = calleeNode.Parent
		case "ArrowFunctionExpression":
			if currentNode != parent.Body {
				return true
			}
			calleeNode := skipTSWrappersUp(parent)
			if !isCallee(calleeNode) {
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
			if parent.Object == currentNode && isSpecificMemberAccess(parent, nil, isBindOrCallOrApply) {
				maybeCalleeNode := parent
				if parent.Parent.Type == "ChainExpression" {
					maybeCalleeNode = parent.Parent
				}
				return !(isCallee(maybeCalleeNode) && len(maybeCalleeNode.Parent.Arguments) >= 1 &&
					!isNullOrUndefined(skipTSAssertions(maybeCalleeNode.Parent.Arguments[0])))
			}
			return true
		case "CallExpression":
			args := parent.Arguments
			if isReflectApply(parent.Callee) {
				return len(args) != 3 || args[0] != currentNode || isNullOrUndefined(skipTSAssertions(args[1]))
			}
			if isArrayFromMethod(parent.Callee) || isArrayFromAsyncMethod(parent.Callee) {
				return len(args) != 3 || args[1] != currentNode || isNullOrUndefined(skipTSAssertions(args[2]))
			}
			if isMethodWhichHasThisArg(parent.Callee) {
				return len(args) != 2 || args[0] != currentNode || isNullOrUndefined(skipTSAssertions(args[1]))
			}
			return true
		default:
			return true
		}
	}
	return true
}

// fixTrackerReplaceTextRange is `new FixTracker(fixer, sourceCode).retainRange(retained)
// .replaceTextRange(r, text)`.
func fixTrackerReplaceTextRange(f *rule.Fixer, sc *source.SourceCode, retained, r [2]int, text string) rule.Fix {
	actual := [2]int{min(retained[0], r[0]), max(retained[1], r[1])}
	return f.ReplaceTextRange(actual, sc.Slice(actual[0], r[0])+text+sc.Slice(r[1], actual[1]))
}

// filterValue is the token filter `t => t.value === value`.
func filterValue(value string) *source.Opts {
	return source.Filter(func(t *ast.Token) bool { return t.Value == value })
}

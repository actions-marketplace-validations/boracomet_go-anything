// Ports @eslint-community/eslint-utils 4.10.1 index.js: the token predicates, isParenthesized
// (with getParentSyntaxParen), getFunctionHeadLocation (with getOpeningParenOfParams).

package eslintutils

import (
	"eslintgo/ast"
	"eslintgo/source"
)

// TokenSource is the part of ESLint's SourceCode these functions read: *source.SourceCode
// satisfies it.
type TokenSource interface {
	GetTokenBefore(n source.Ranged, o ...*source.Opts) *ast.Token
	GetTokenAfter(n source.Ranged, o ...*source.Opts) *ast.Token
	GetFirstToken(n source.Ranged, o ...*source.Opts) *ast.Token
}

// TextSource is the part of ESLint's SourceCode getFunctionNameWithKind reads.
type TextSource interface {
	GetText(node source.Ranged, counts ...int) string
}

func isPunctuatorTokenWithValue(t *ast.Token, value string) bool {
	return t.Type == "Punctuator" && t.Value == value
}

// The token predicates.
func IsArrowToken(t *ast.Token) bool          { return isPunctuatorTokenWithValue(t, "=>") }
func IsCommaToken(t *ast.Token) bool          { return isPunctuatorTokenWithValue(t, ",") }
func IsSemicolonToken(t *ast.Token) bool      { return isPunctuatorTokenWithValue(t, ";") }
func IsColonToken(t *ast.Token) bool          { return isPunctuatorTokenWithValue(t, ":") }
func IsOpeningParenToken(t *ast.Token) bool   { return isPunctuatorTokenWithValue(t, "(") }
func IsClosingParenToken(t *ast.Token) bool   { return isPunctuatorTokenWithValue(t, ")") }
func IsOpeningBracketToken(t *ast.Token) bool { return isPunctuatorTokenWithValue(t, "[") }
func IsClosingBracketToken(t *ast.Token) bool { return isPunctuatorTokenWithValue(t, "]") }
func IsOpeningBraceToken(t *ast.Token) bool   { return isPunctuatorTokenWithValue(t, "{") }
func IsClosingBraceToken(t *ast.Token) bool   { return isPunctuatorTokenWithValue(t, "}") }
func IsCommentToken(t *ast.Token) bool {
	return t.Type == "Block" || t.Type == "Line" || t.Type == "Shebang"
}

// The negated token predicates.
func IsNotArrowToken(t *ast.Token) bool          { return !IsArrowToken(t) }
func IsNotCommaToken(t *ast.Token) bool          { return !IsCommaToken(t) }
func IsNotSemicolonToken(t *ast.Token) bool      { return !IsSemicolonToken(t) }
func IsNotColonToken(t *ast.Token) bool          { return !IsColonToken(t) }
func IsNotOpeningParenToken(t *ast.Token) bool   { return !IsOpeningParenToken(t) }
func IsNotClosingParenToken(t *ast.Token) bool   { return !IsClosingParenToken(t) }
func IsNotOpeningBracketToken(t *ast.Token) bool { return !IsOpeningBracketToken(t) }
func IsNotClosingBracketToken(t *ast.Token) bool { return !IsClosingBracketToken(t) }
func IsNotOpeningBraceToken(t *ast.Token) bool   { return !IsOpeningBraceToken(t) }
func IsNotClosingBraceToken(t *ast.Token) bool   { return !IsClosingBraceToken(t) }
func IsNotCommentToken(t *ast.Token) bool        { return !IsCommentToken(t) }

// getParentSyntaxParen gets the left parenthesis of the parent node syntax if it exists
// (`if (a) {}` -> the `(`).
func getParentSyntaxParen(node *ast.Node, sc TokenSource) *ast.Token {
	parent := node.Parent
	if parent == nil {
		return nil
	}
	switch parent.Type {
	case "CallExpression", "NewExpression":
		if len(parent.Arguments) == 1 && parent.Arguments[0] == node {
			return sc.GetTokenAfter(parent.Callee, source.Filter(IsOpeningParenToken))
		}
	case "DoWhileStatement":
		if parent.Test == node {
			return sc.GetTokenAfter(parent.Body, source.Filter(IsOpeningParenToken))
		}
	case "IfStatement", "WhileStatement":
		if parent.Test == node {
			return sc.GetFirstToken(parent, source.Skip(1))
		}
	case "ImportExpression":
		if parent.Source == node {
			return sc.GetFirstToken(parent, source.Skip(1))
		}
	case "SwitchStatement":
		if parent.Discriminant == node {
			return sc.GetFirstToken(parent, source.Skip(1))
		}
	case "WithStatement":
		if parent.Object == node {
			return sc.GetFirstToken(parent, source.Skip(1))
		}
	}
	return nil
}

// IsParenthesized is isParenthesized(node, sourceCode): whether the node is parenthesized.
func IsParenthesized(node *ast.Node, sc TokenSource) bool {
	return IsParenthesizedTimes(1, node, sc)
}

// IsParenthesizedTimes is isParenthesized(times, node, sourceCode): whether the node is
// parenthesized at least the given number of times. times must be at least 1.
func IsParenthesizedTimes(times int, node *ast.Node, sc TokenSource) bool {
	if times < 1 {
		panic("eslintutils: 'times' should be a positive integer.")
	}
	if node == nil || node.Parent == nil || (node.Parent.Type == "CatchClause" && node.Parent.Param == node) {
		return false
	}
	var left, right source.Ranged = node, node
	for {
		l := sc.GetTokenBefore(left)
		r := sc.GetTokenAfter(right)
		if l == nil || r == nil || !IsOpeningParenToken(l) || !IsClosingParenToken(r) ||
			l == getParentSyntaxParen(node, sc) {
			break
		}
		left, right = l, r
		times--
		if times <= 0 {
			break
		}
	}
	return times == 0
}

// getOpeningParenOfParams gets the `(` token of the given function node.
func getOpeningParenOfParams(node *ast.Node, sc TokenSource) *ast.Token {
	if node.ID != nil {
		return sc.GetTokenAfter(node.ID, source.Filter(IsOpeningParenToken))
	}
	return sc.GetFirstToken(node, source.Filter(IsOpeningParenToken))
}

// GetFunctionHeadLocation gets the location of the given function node for reporting.
func GetFunctionHeadLocation(node *ast.Node, sc TokenSource) ast.SourceLocation {
	parent := node.Parent
	var start, end ast.Position
	if node.Type == "ArrowFunctionExpression" {
		arrowToken := sc.GetTokenBefore(node.Body, source.Filter(IsArrowToken))
		start = arrowToken.Loc.Start
		end = arrowToken.Loc.End
	} else if parent != nil && (parent.Type == "Property" || parent.Type == "MethodDefinition" || parent.Type == "PropertyDefinition") {
		start = parent.Loc.Start
		end = getOpeningParenOfParams(node, sc).Loc.Start
	} else {
		start = node.Loc.Start
		end = getOpeningParenOfParams(node, sc).Loc.Start
	}
	return ast.SourceLocation{Start: start, End: end}
}

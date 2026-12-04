// Ports the parts of eslint/lib/rules/utils/ast-utils.js (ESLint 10.15.0) the scoperules need:
// private copies under the JavaScript names, kept until package astutils has them.

package scoperules

import (
	"strings"

	"eslintgo/ast"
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

// isLoop is astUtils.isLoop.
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

// isInLoop is astUtils.isInLoop.
func isInLoop(node *ast.Node) bool {
	for n := node; n != nil && !isFunction(n); n = n.Parent {
		if isLoop(n) {
			return true
		}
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

// isLogicalAssignmentOperator is astUtils.isLogicalAssignmentOperator.
func isLogicalAssignmentOperator(op string) bool {
	return op == "&&=" || op == "||=" || op == "??="
}

// skipChainExpression is astUtils.skipChainExpression.
func skipChainExpression(node *ast.Node) *ast.Node {
	if node != nil && node.Type == "ChainExpression" {
		return node.Expression
	}
	return node
}

// isModifyingReference is ast-utils' isModifyingReference(reference, index, references).
func isModifyingReference(refs []*scope.Reference, index int) bool {
	ref := refs[index]
	identifier := ref.Identifier
	modifyingDifferentIdentifier := index == 0 || refs[index-1].Identifier != identifier
	return identifier != nil && ref.InitSet && !ref.Init && ref.IsWrite() && modifyingDifferentIdentifier
}

// getModifyingReferences is astUtils.getModifyingReferences.
func getModifyingReferences(refs []*scope.Reference) []*scope.Reference {
	var out []*scope.Reference
	for i := range refs {
		if isModifyingReference(refs, i) {
			out = append(out, refs[i])
		}
	}
	return out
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

// isSemicolonToken, isOpeningBraceToken, isClosingBraceToken are the astUtils token
// predicates (value and type Punctuator).
func isSemicolonToken(t *ast.Token) bool {
	return t.Value == ";" && t.Type == "Punctuator"
}
func isOpeningBraceToken(t *ast.Token) bool {
	return t.Value == "{" && t.Type == "Punctuator"
}
func isClosingBraceToken(t *ast.Token) bool {
	return t.Value == "}" && t.Type == "Punctuator"
}

// getNameLocationInGlobalDirectiveComment is astUtils.getNameLocationInGlobalDirectiveComment:
// the loc of name in a `/*global*/` comment, found with /[\s,]name(?:$|[\s,:])/gu from just
// after the first "global".
func getNameLocationInGlobalDirectiveComment(sc *source.SourceCode, comment *ast.Token, name string) ast.SourceLocation {
	value := ast.UTF16(comment.Value)
	nameUnits := ast.UTF16(name)
	from := indexUnits(value, ast.UTF16("global")) + 6
	matchIndex := -1
	for i := from; i >= 0 && i+1+len(nameUnits) <= len(value); i++ {
		if !isSpaceOrComma(value[i]) {
			continue
		}
		if !equalUnits(value[i+1:i+1+len(nameUnits)], nameUnits) {
			continue
		}
		j := i + 1 + len(nameUnits)
		if j == len(value) || isSpaceOrComma(value[j]) || value[j] == ':' {
			matchIndex = i
			break
		}
	}
	offset := 0
	if matchIndex >= 0 {
		offset = matchIndex + 1
	}
	start := sc.GetLocFromIndex(comment.Range[0] + 2 + offset)
	width := 1
	if matchIndex >= 0 {
		width = len(nameUnits)
	}
	return ast.SourceLocation{Start: start, End: ast.Position{Line: start.Line, Column: start.Column + width}}
}

// isSpaceOrComma is [\s,] with the u flag on one UTF-16 unit (every JavaScript \s character
// is in the BMP).
func isSpaceOrComma(u uint16) bool {
	if u == ',' {
		return true
	}
	return isJSWhiteSpaceUnit(u)
}

// isJSWhiteSpaceUnit is JavaScript's \s: WhiteSpace and LineTerminator.
func isJSWhiteSpaceUnit(u uint16) bool {
	switch u {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return u >= 0x2000 && u <= 0x200a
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

// indexUnits is String#indexOf on UTF-16 units (-1 when absent).
func indexUnits(s, sub []uint16) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if equalUnits(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// hasPrefixType is `type.indexOf(prefix) === 0`.
func hasPrefixType(t, prefix string) bool { return strings.HasPrefix(t, prefix) }

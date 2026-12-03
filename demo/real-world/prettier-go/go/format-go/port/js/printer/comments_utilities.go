// Port of Prettier 3.10.1 src/language-js/utilities/comments.js, is-prettier-ignore-comment.js,
// has-node-ignore-comment.js, is-type-cast-comment.js, indentable-block-comment.js,
// has-leading-own-line-comment.js, is-meaningful-jsx-text.js, has-jsx-ignore-comment.js,
// is-iife-callee-or-tagged-template-expression-tag.js, is-meaningful-empty-statement.js,
// is-shorthand-specifier.js, is-as-const-expression.js, union-type-print.js,
// starts-with-no-lookahead-token.js, has-node.js, strip-chain-element-wrappers.js and
// src/main/comments/utilities.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"regexp"
	"strings"

	"format_go/port/js/ast"
)

// CommentCheckFlags.
const (
	cfLeading        = 1 << 1
	cfTrailing       = 1 << 2
	cfDangling       = 1 << 3
	cfBlock          = 1 << 4
	cfLine           = 1 << 5
	cfPrettierIgnore = 1 << 6
	cfFirst          = 1 << 7
	cfLast           = 1 << 8
)

func commentTest(flags int, fn func(*ast.Node) bool) func(c *ast.Node, i int, all []*ast.Node) bool {
	return func(c *ast.Node, i int, all []*ast.Node) bool {
		return !((flags&cfLeading != 0 && !c.Leading) ||
			(flags&cfTrailing != 0 && !c.Trailing) ||
			(flags&cfDangling != 0 && (c.Leading || c.Trailing)) ||
			(flags&cfBlock != 0 && !isBlockCommentNode(c)) ||
			(flags&cfLine != 0 && !isLineCommentNode(c)) ||
			(flags&cfFirst != 0 && i != 0) ||
			(flags&cfLast != 0 && i != len(all)-1) ||
			(flags&cfPrettierIgnore != 0 && !isPrettierIgnoreComment(c)) ||
			(fn != nil && !fn(c)))
	}
}

// hasComment is hasComment(node, flags, fn).
func hasComment(n *ast.Node, flags int, fn ...func(*ast.Node) bool) bool {
	if n == nil || len(n.Comments) == 0 {
		return false
	}
	var f func(*ast.Node) bool
	if len(fn) > 0 {
		f = fn[0]
	}
	if flags == 0 && f == nil {
		return true
	}
	t := commentTest(flags, f)
	for i, c := range n.Comments {
		if t(c, i, n.Comments) {
			return true
		}
	}
	return false
}

// getComments is getComments(node, flags, fn).
func getComments(n *ast.Node, flags int, fn ...func(*ast.Node) bool) []*ast.Node {
	if n == nil {
		return nil
	}
	var f func(*ast.Node) bool
	if len(fn) > 0 {
		f = fn[0]
	}
	if flags == 0 && f == nil {
		return n.Comments
	}
	t := commentTest(flags, f)
	var out []*ast.Node
	for i, c := range n.Comments {
		if t(c, i, n.Comments) {
			out = append(out, c)
		}
	}
	return out
}

func isPrettierIgnoreComment(c *ast.Node) bool {
	return strings.TrimSpace(c.Value) == "prettier-ignore" && !c.Unignore
}

func hasNodeIgnoreComment(n *ast.Node) bool {
	return n != nil && (n.B("prettierIgnore") || hasComment(n, cfPrettierIgnore))
}

var typeCastRe = regexp.MustCompile(`@(?:type|satisfies)\b`)

func isTypeCastComment(c *ast.Node) bool {
	return isBlockCommentNode(c) && len(c.Value) > 0 && c.Value[0] == '*' && typeCastRe.MatchString(c.Value)
}

func getIndentableBlockCommentLines(c *ast.Node) []string {
	if !isBlockCommentNode(c) || !strings.Contains(c.Value, "\n") {
		return nil
	}
	var out []string
	for _, line := range strings.Split("*"+c.Value+"*", "\n") {
		line = trimStartJS(line)
		if !strings.HasPrefix(line, "*") {
			return nil
		}
		out = append(out, line)
	}
	return out
}

func isIndentableBlockComment(c *ast.Node) bool { return len(getIndentableBlockCommentLines(c)) > 0 }

// trimStartJS is String.prototype.trimStart (ASCII whitespace and the common Unicode spaces).
func trimStartJS(s string) string {
	return strings.TrimLeftFunc(s, isJSWhitespaceRune)
}

func trimEndJS(s string) string { return strings.TrimRightFunc(s, isJSWhitespaceRune) }

func trimJS(s string) string { return trimEndJS(trimStartJS(s)) }

func isJSWhitespaceRune(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func (p *printer) hasLeadingOwnLineComment(n *ast.Node) bool {
	if isJsxElement(n) {
		return hasNodeIgnoreComment(n)
	}
	return hasComment(n, cfLeading, func(c *ast.Node) bool { return hasNewline(p.text, locEnd(c), false) })
}

func hasNonJsxWhitespace(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\n', '\r', '\t':
		default:
			return true
		}
	}
	return false
}

func isMeaningfulJsxText(n *ast.Node) bool {
	raw := getRaw(n)
	return n.Type == "JSXText" && (hasNonJsxWhitespace(raw) || !strings.Contains(raw, "\n"))
}

func hasJsxIgnoreComment(path *AstPath) bool {
	n, parent := path.Node(), path.Parent()
	if !isJsxElement(n) || !isJsxElement(parent) {
		return false
	}
	idx, sib := path.Index(), path.Siblings()
	var prev *ast.Node
	for i := idx; i > 0; i-- {
		c := sib[i-1]
		if c.Type == "JSXText" && !isMeaningfulJsxText(c) {
			continue
		}
		prev = c
		break
	}
	return prev != nil && prev.Type == "JSXExpressionContainer" && prev.N("expression").Type == "JSXEmptyExpression" && hasNodeIgnoreComment(prev.N("expression"))
}

func isIgnored(path *AstPath) bool {
	return hasNodeIgnoreComment(path.Node()) || hasJsxIgnoreComment(path)
}

func isIifeCalleeOrTaggedTemplateExpressionTag(path *AstPath) bool {
	n := path.Node()
	return (n.Type == "FunctionExpression" || n.Type == "ArrowFunctionExpression") &&
		((path.Key() == "callee" && isCallExpression(path.Parent())) ||
			(path.Key() == "tag" && path.Parent().Type == "TaggedTemplateExpression"))
}

func isMeaningfulEmptyStatement(n, parent *ast.Node) bool {
	if n == nil || n.Type != "EmptyStatement" {
		return false
	}
	switch parent.Type {
	case "IfStatement":
		return parent.N("consequent") == n || parent.N("alternate") == n
	case "DoWhileStatement", "ForInStatement", "ForOfStatement", "ForStatement", "LabeledStatement", "WithStatement", "WhileStatement":
		return parent.N("body") == n
	}
	return false
}

func isShorthandSpecifier(s *ast.Node) bool {
	if s.Type != "ImportSpecifier" && s.Type != "ExportSpecifier" {
		return false
	}
	local := s.N("local")
	other := s.N("exported")
	if s.Type == "ImportSpecifier" {
		other = s.N("imported")
	}
	if local == nil || other == nil || local.Type != other.Type || !hasSameLoc(local, other) {
		return false
	}
	if isStringLiteral(local) {
		return local.S("value") == other.S("value") && getRaw(local) == getRaw(other)
	}
	if local.Type == "Identifier" {
		return local.S("name") == other.S("name")
	}
	return false
}

func isTsAsConstExpression(n *ast.Node) bool {
	if n == nil || n.Type != "TSAsExpression" {
		return false
	}
	t := n.N("typeAnnotation")
	return t.Type == "TSTypeReference" && t.N("typeName").Type == "Identifier" && t.N("typeName").S("name") == "const"
}

var (
	isVoidType       = typeCheck("VoidTypeAnnotation", "TSVoidKeyword", "NullLiteralTypeAnnotation", "TSNullKeyword")
	isObjectLikeType = typeCheck("ObjectTypeAnnotation", "TSTypeLiteral", "GenericTypeAnnotation", "TSTypeReference")
)

func isMultipleTupleTypeElement(path *AstPath) bool {
	return path.Key() == "elementTypes" && isTupleType(path.Parent()) && len(path.Parent().L("elementTypes")) > 1
}

func shouldHugUnionType(n *ast.Node) bool {
	types := n.L("types")
	for _, t := range types {
		if hasComment(t, 0) {
			return false
		}
	}
	var obj *ast.Node
	for _, t := range types {
		if isObjectLikeType(t) {
			obj = t
			break
		}
	}
	if obj == nil {
		return false
	}
	for _, t := range types {
		if t != obj && !isVoidType(t) {
			return false
		}
	}
	return true
}

func shouldUnionTypePrintOwnComments(path *AstPath) bool {
	key, n, parent := path.Key(), path.Node(), path.Parent()
	if shouldHugUnionType(n) || (key == "types" && isUnionType(parent)) || (key == "types" && isIntersectionType(parent)) || isMultipleTupleTypeElement(path) {
		return false
	}
	return true
}

func startsWithNoLookaheadToken(n *ast.Node, pred func(*ast.Node) bool) bool {
	switch n.Type {
	case "BinaryExpression", "LogicalExpression", "AssignmentExpression", "NGPipeExpression":
		return startsWithNoLookaheadToken(n.N("left"), pred)
	case "MemberExpression", "OptionalMemberExpression":
		return startsWithNoLookaheadToken(n.N("object"), pred)
	case "TaggedTemplateExpression":
		if n.N("tag").Type == "FunctionExpression" {
			return false
		}
		return startsWithNoLookaheadToken(n.N("tag"), pred)
	case "CallExpression", "OptionalCallExpression":
		if n.N("callee").Type == "FunctionExpression" {
			return false
		}
		return startsWithNoLookaheadToken(n.N("callee"), pred)
	case "ConditionalExpression":
		return startsWithNoLookaheadToken(n.N("test"), pred)
	case "UpdateExpression":
		return !n.B("prefix") && startsWithNoLookaheadToken(n.N("argument"), pred)
	case "BindExpression":
		return n.N("object") != nil && startsWithNoLookaheadToken(n.N("object"), pred)
	case "SequenceExpression":
		return startsWithNoLookaheadToken(n.L("expressions")[0], pred)
	case "ChainExpression", "TSNonNullExpression", "NonNullExpression", "TSSatisfiesExpression",
		"TSAsExpression", "AsExpression", "AsConstExpression", "SatisfiesExpression":
		return startsWithNoLookaheadToken(n.N("expression"), pred)
	}
	return pred(n)
}

// getVisitorChildren yields the child nodes in visitor-key order (utilities/ast.js getChildren).
func getVisitorChildren(n *ast.Node) []*ast.Node {
	keys, ok := visitorKeys[n.Type]
	var out []*ast.Node
	if !ok {
		n.Children(func(_ string, _ int, c *ast.Node) {
			if c.Type != "" {
				out = append(out, c)
			}
		})
		return out
	}
	for _, k := range keys {
		v, _ := n.Get(k)
		switch v := v.(type) {
		case *ast.Node:
			if v != nil {
				out = append(out, v)
			}
		case []*ast.Node:
			for _, c := range v {
				if c != nil {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

// hasNode is has-node.js.
func hasNode(n *ast.Node, pred func(*ast.Node) bool) bool {
	if pred(n) {
		return true
	}
	queue := []*ast.Node{n}
	for i := 0; i < len(queue); i++ {
		for _, c := range getVisitorChildren(queue[i]) {
			if pred(c) {
				return true
			}
			queue = append(queue, c)
		}
	}
	return false
}

func stripChainElementWrappers(n *ast.Node) *ast.Node {
	for isChainElementWrapper(n) {
		n = n.N("expression")
	}
	return n
}

// addLeadingComment etc. are src/main/comments/utilities.js.
func addLeadingComment(n, c *ast.Node) bool {
	c.Leading, c.Trailing = true, false
	return addCommentHelper(n, c)
}

func addDanglingComment(n, c *ast.Node, marker string) bool {
	c.Leading, c.Trailing = false, false
	if marker != "" {
		c.Set("$marker", marker)
	}
	return addCommentHelper(n, c)
}

func addTrailingComment(n, c *ast.Node) bool {
	c.Leading, c.Trailing = false, true
	return addCommentHelper(n, c)
}

func addCommentHelper(n, c *ast.Node) bool {
	n.Comments = append(n.Comments, c)
	c.Printed = false
	return true
}

func commentMarker(c *ast.Node) string { return c.S("$marker") }

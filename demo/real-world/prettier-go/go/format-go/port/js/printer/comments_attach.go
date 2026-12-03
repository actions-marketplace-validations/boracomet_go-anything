// Port of Prettier 3.10.1 src/main/comments/attach.js and
// src/main/utilities/get-sorted-child-nodes.js, with the estree printer's canAttachComment
// (src/language-js/comments/can-attach-comment.js) and isGap (comments/is-gap.js).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"sort"

	"format_go/port/js/ast"
)

// commentContext is the decorated comment Prettier passes to the handlers.
type commentContext struct {
	comment                                     *ast.Node
	precedingNode, enclosingNode, followingNode *ast.Node
	ancestors                                   []*ast.Node
	text                                        string
	ast                                         *ast.Node
	isLastComment                               bool
	placement                                   string
}

func (p *printer) getSortedChildNodes(n *ast.Node, ancestors []*ast.Node) []*ast.Node {
	if c, ok := p.childCache[n]; ok {
		return c
	}
	var out []*ast.Node
	var childAnc []*ast.Node
	for _, child := range getVisitorChildren(n) {
		if childAnc == nil {
			childAnc = append([]*ast.Node{n}, ancestors...)
		}
		if canAttachComment(child, childAnc) {
			out = append(out, child)
		} else {
			out = append(out, p.getSortedChildNodes(child, childAnc)...)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if locStart(a) != locStart(b) {
			return locStart(a) < locStart(b)
		}
		return locEnd(a) < locEnd(b)
	})
	p.childCache[n] = out
	return out
}

func (p *printer) decorateComment(n, comment, enclosing *ast.Node, ancestors []*ast.Node) commentContext {
	cs, ce := locStart(comment), locEnd(comment)
	children := p.getSortedChildNodes(n, ancestors)
	var preceding, following *ast.Node
	left, right := 0, len(children)
	for left < right {
		mid := (left + right) >> 1
		child := children[mid]
		s, e := locStart(child), locEnd(child)
		if s <= cs && ce <= e {
			return p.decorateComment(child, comment, child, append([]*ast.Node{child}, ancestors...))
		}
		if e <= cs {
			preceding = child
			left = mid + 1
			continue
		}
		if ce <= s {
			following = child
			right = mid
			continue
		}
		p.unsupported("comment location overlaps with node location")
	}
	if enclosing != nil && enclosing.Type == "TemplateLiteral" {
		quasis := enclosing.L("quasis")
		idx := findExpressionIndexForComment(quasis, comment)
		if preceding != nil && findExpressionIndexForComment(quasis, preceding) != idx {
			preceding = nil
		}
		if following != nil && findExpressionIndexForComment(quasis, following) != idx {
			following = nil
		}
	}
	return commentContext{enclosingNode: enclosing, precedingNode: preceding, followingNode: following, ancestors: ancestors}
}

func findExpressionIndexForComment(quasis []*ast.Node, c *ast.Node) int {
	start := locStart(c) - 1
	for i := 1; i < len(quasis); i++ {
		if start < locStart(quasis[i]) {
			return i - 1
		}
	}
	return 0
}

func isAllEmptyAndNoLineBreak(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\v', '\f', '\r':
		default:
			return false
		}
	}
	return true
}

func (p *printer) attachComments(root *ast.Node, comments []*ast.Node) {
	if len(comments) == 0 {
		return
	}
	text := p.text
	ctxs := make([]*commentContext, len(comments))
	for i, c := range comments {
		d := p.decorateComment(root, c, nil, nil)
		d.comment, d.text, d.ast, d.isLastComment = c, text, root, i == len(comments)-1
		ctxs[i] = &d
	}
	var ties []*commentContext
	for i, ctx := range ctxs {
		c := ctx.comment
		placement := "remaining"
		if p.isOwnLineComment(ctxs, i) {
			placement = "ownLine"
		} else if p.isEndOfLineComment(ctxs, i) {
			placement = "endOfLine"
		}
		ctx.placement = placement
		c.Placement = placement
		c.Enclosing, c.Preceding, c.Following = ctx.enclosingNode, ctx.precedingNode, ctx.followingNode
		pre, enc, fol := ctx.precedingNode, ctx.enclosingNode, ctx.followingNode
		switch placement {
		case "ownLine":
			switch {
			case p.handleOwnLineComment(ctx):
			case fol != nil:
				addLeadingComment(fol, c)
			case pre != nil:
				addTrailingComment(pre, c)
			case enc != nil:
				addDanglingComment(enc, c, "")
			default:
				addDanglingComment(root, c, "")
			}
		case "endOfLine":
			switch {
			case p.handleEndOfLineComment(ctx):
			case pre != nil:
				addTrailingComment(pre, c)
			case fol != nil:
				addLeadingComment(fol, c)
			case enc != nil:
				addDanglingComment(enc, c, "")
			default:
				addDanglingComment(root, c, "")
			}
		default:
			switch {
			case p.handleRemainingComment(ctx):
			case pre != nil && fol != nil:
				if len(ties) > 0 && ties[len(ties)-1].followingNode != fol {
					p.breakTies(ties)
					ties = ties[:0]
				}
				ties = append(ties, ctx)
			case pre != nil:
				addTrailingComment(pre, c)
			case fol != nil:
				addLeadingComment(fol, c)
			case enc != nil:
				addDanglingComment(enc, c, "")
			default:
				addDanglingComment(root, c, "")
			}
		}
	}
	p.breakTies(ties)
}

func (p *printer) isOwnLineComment(ctxs []*commentContext, idx int) bool {
	c, pre := ctxs[idx].comment, ctxs[idx].precedingNode
	start := locStart(c)
	if pre != nil {
		for i := idx - 1; i >= 0; i-- {
			if ctxs[i].precedingNode != pre || !isAllEmptyAndNoLineBreak(p.text[locEnd(ctxs[i].comment):start]) {
				break
			}
			start = locStart(ctxs[i].comment)
		}
	}
	return hasNewline(p.text, start, true)
}

func (p *printer) isEndOfLineComment(ctxs []*commentContext, idx int) bool {
	c, fol := ctxs[idx].comment, ctxs[idx].followingNode
	end := locEnd(c)
	if fol != nil {
		for i := idx + 1; i < len(ctxs); i++ {
			if ctxs[i].followingNode != fol || !isAllEmptyAndNoLineBreak(p.text[end:locStart(ctxs[i].comment)]) {
				break
			}
			end = locEnd(ctxs[i].comment)
		}
	}
	return hasNewline(p.text, end, false)
}

func isGapText(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isJSSpace(s[i]) && s[i] != '(' {
			return false
		}
	}
	return true
}

func (p *printer) breakTies(ties []*commentContext) {
	n := len(ties)
	if n == 0 {
		return
	}
	pre, fol := ties[0].precedingNode, ties[0].followingNode
	gapEnd := locStart(fol)
	first := n
	for ; first > 0; first-- {
		t := ties[first-1]
		gap := p.text[locEnd(t.comment):gapEnd]
		if isGapText(gap) {
			gapEnd = locStart(t.comment)
		} else {
			break
		}
	}
	for i, t := range ties {
		if i < first {
			addTrailingComment(pre, t.comment)
		} else {
			addLeadingComment(fol, t.comment)
		}
	}
	for _, nd := range []*ast.Node{pre, fol} {
		if len(nd.Comments) > 1 {
			sort.SliceStable(nd.Comments, func(i, j int) bool { return locStart(nd.Comments[i]) < locStart(nd.Comments[j]) })
		}
	}
}

// canAttachComment is language-js/comments/can-attach-comment.js.
func canAttachComment(n *ast.Node, ancestors []*ast.Node) bool {
	if n.Type == "" || n.IsComment() {
		return false
	}
	switch n.Type {
	case "File", "TemplateElement", "TSEmptyBodyFunctionExpression", "ChainExpression":
		return false
	}
	var parent *ast.Node
	if len(ancestors) > 0 {
		parent = ancestors[0]
	}
	if isChildWontPrint(n, parent) || isClassMethodCantAttachComment(n, parent) {
		return false
	}
	if n.Type == "EmptyStatement" {
		return isMeaningfulEmptyStatement(n, parent)
	}
	if isTsAsConst(n, ancestors) {
		return false
	}
	if n.Type == "TSTypeAnnotation" && parent != nil && parent.Type == "TSPropertySignature" {
		return false
	}
	return true
}

func isChildWontPrint(n, parent *ast.Node) bool {
	if parent == nil {
		return false
	}
	switch parent.Type {
	case "Property":
		return parent.B("shorthand") && parent.N("key") == n && !isMethod(parent) && parent.N("value") != parent.N("key")
	case "ObjectProperty":
		return parent.B("shorthand") && parent.N("key") == n && parent.N("value") != parent.N("key")
	case "ImportSpecifier":
		return isShorthandSpecifier(parent) && parent.N("local") == n && parent.N("local") != parent.N("imported")
	case "ExportSpecifier":
		return isShorthandSpecifier(parent) && parent.N("exported") == n && parent.N("local") != parent.N("exported")
	}
	return false
}

func isClassMethodCantAttachComment(n, parent *ast.Node) bool {
	return n.Type == "FunctionExpression" && parent != nil && parent.Type == "MethodDefinition" &&
		parent.N("value") == n && len(getFunctionParameters(n)) == 0 && n.N("returnType") == nil &&
		len(n.L("typeParameters")) == 0 && n.N("body") != nil
}

func isTsAsConstTypeReference(n, parent *ast.Node) bool {
	return parent != nil && parent.N("typeAnnotation") == n && isTsAsConstExpression(parent)
}

func isTsAsConst(n *ast.Node, ancestors []*ast.Node) bool {
	if len(ancestors) == 0 {
		return false
	}
	parent := ancestors[0]
	if isTsAsConstTypeReference(n, parent) {
		return true
	}
	return parent.N("typeName") == n && len(ancestors) > 1 && isTsAsConstTypeReference(parent, ancestors[1])
}

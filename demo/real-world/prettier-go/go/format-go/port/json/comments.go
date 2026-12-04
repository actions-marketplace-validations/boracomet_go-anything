// Ports Prettier 3.10.1's GENERIC comment algorithm, src/main/comments/attach.js (attachComments,
// decorateComment, breakTies, isOwnLineComment, isEndOfLineComment), src/main/comments/print.js
// (printComments, printLeadingComment, printTrailingComment, printDanglingComments,
// ensureAllCommentsPrinted), src/main/comments/utilities.js and
// src/main/utilities/get-sorted-child-nodes.js, specialised to this package's Node. Nothing
// here is JSON-specific: the language hooks (canAttachComment, handleComments, printComment,
// isBlockComment) are in estree_comments.go.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package json

import (
	"sort"

	"format_go/port/doc"
)

type placement int

const (
	ownLine placement = iota
	endOfLine
	remaining
)

type commentContext struct {
	comment                                 *Comment
	precedingNode, enclosingNode, following *Node
	placement                               placement
}

func addLeading(n *Node, c *Comment) bool {
	c.Leading, c.Trailing = true, false
	n.Comments = append(n.Comments, c)
	return true
}

func addTrailing(n *Node, c *Comment) bool {
	c.Leading, c.Trailing = false, true
	n.Comments = append(n.Comments, c)
	return true
}

func addDangling(n *Node, c *Comment) bool {
	c.Leading, c.Trailing = false, false
	n.Comments = append(n.Comments, c)
	return true
}

// childNodes is getSortedChildNodes with the estree visitor keys (JsonRoot: node,
// ObjectExpression: properties, ObjectProperty: key/value, ArrayExpression: elements,
// UnaryExpression: argument, TemplateLiteral: quasis/expressions — the TemplateElement quasis
// cannot attach comments and have no children).
func childNodes(n *Node) []*Node {
	var out []*Node
	switch n.Type {
	case "JsonRoot":
		if n.Value != nil {
			out = append(out, n.Value)
		}
	case "ObjectExpression":
		out = append(out, n.Properties...)
	case "ObjectProperty":
		out = append(out, n.Key, n.Value)
	case "ArrayExpression":
		for _, e := range n.Elements {
			if e != nil {
				out = append(out, e)
			}
		}
	case "UnaryExpression":
		out = append(out, n.Argument)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].End < out[j].End
	})
	return out
}

func decorateComment(n *Node, c *Comment, enclosing *Node) commentContext {
	children := childNodes(n)
	var preceding, following *Node
	left, right := 0, len(children)
	for left < right {
		middle := (left + right) >> 1
		child := children[middle]
		if child.Start <= c.Start && c.End <= child.End {
			return decorateComment(child, c, child)
		}
		if child.End <= c.Start {
			preceding = child
			left = middle + 1
			continue
		}
		if c.End <= child.Start {
			following = child
			right = middle
			continue
		}
		panic("comment location overlaps with node location")
	}
	return commentContext{comment: c, precedingNode: preceding, enclosingNode: enclosing, following: following}
}

func isAllEmptyAndNoLineBreak(text []rune) bool {
	for _, r := range text {
		if r == '\n' || r == 0x2028 || r == 0x2029 || !isJSSpace(r) {
			return false
		}
	}
	return true
}

func isOwnLineComment(text []rune, ctxs []commentContext, i int) bool {
	start := ctxs[i].comment.Start
	if pn := ctxs[i].precedingNode; pn != nil {
		for j := i - 1; j >= 0; j-- {
			if ctxs[j].precedingNode != pn || !isAllEmptyAndNoLineBreak(text[ctxs[j].comment.End:start]) {
				break
			}
			start = ctxs[j].comment.Start
		}
	}
	return hasNewline(text, start, true)
}

func isEndOfLineComment(text []rune, ctxs []commentContext, i int) bool {
	end := ctxs[i].comment.End
	if fn := ctxs[i].following; fn != nil {
		for j := i + 1; j < len(ctxs); j++ {
			if ctxs[j].following != fn || !isAllEmptyAndNoLineBreak(text[end:ctxs[j].comment.Start]) {
				break
			}
			end = ctxs[j].comment.End
		}
	}
	return hasNewline(text, end, false)
}

// attachComments is attachComments(ast, options) with the estree handlers.
func attachComments(root *Node, comments []*Comment, text []rune) {
	if len(comments) == 0 {
		return
	}
	ctxs := make([]commentContext, len(comments))
	for i, c := range comments {
		ctxs[i] = decorateComment(root, c, nil)
	}
	var ties []commentContext
	for i := range ctxs {
		ctx := &ctxs[i]
		c := ctx.comment
		switch {
		case isOwnLineComment(text, ctxs, i):
			ctx.placement = ownLine
		case isEndOfLineComment(text, ctxs, i):
			ctx.placement = endOfLine
		default:
			ctx.placement = remaining
		}
		switch ctx.placement {
		case ownLine:
			switch {
			case handleOwnLineComment(ctx):
			case ctx.following != nil:
				addLeading(ctx.following, c)
			case ctx.precedingNode != nil:
				addTrailing(ctx.precedingNode, c)
			case ctx.enclosingNode != nil:
				addDangling(ctx.enclosingNode, c)
			default:
				addDangling(root, c)
			}
		case endOfLine:
			switch {
			case handleEndOfLineComment(ctx):
			case ctx.precedingNode != nil:
				addTrailing(ctx.precedingNode, c)
			case ctx.following != nil:
				addLeading(ctx.following, c)
			case ctx.enclosingNode != nil:
				addDangling(ctx.enclosingNode, c)
			default:
				addDangling(root, c)
			}
		default:
			switch {
			case handleRemainingComment(ctx):
			case ctx.precedingNode != nil && ctx.following != nil:
				if n := len(ties); n > 0 && ties[n-1].following != ctx.following {
					breakTies(&ties, text)
				}
				ties = append(ties, *ctx)
			case ctx.precedingNode != nil:
				addTrailing(ctx.precedingNode, c)
			case ctx.following != nil:
				addLeading(ctx.following, c)
			case ctx.enclosingNode != nil:
				addDangling(ctx.enclosingNode, c)
			default:
				addDangling(root, c)
			}
		}
	}
	breakTies(&ties, text)
}

// isGapText is the default gap test /^[\s(]*$/ (the estree isGap only differs for Flow).
func isGapText(text []rune) bool {
	for _, r := range text {
		if r != '(' && !isJSSpace(r) {
			return false
		}
	}
	return true
}

func breakTies(tiesp *[]commentContext, text []rune) {
	ties := *tiesp
	if len(ties) == 0 {
		return
	}
	preceding, following := ties[0].precedingNode, ties[0].following
	gapEnd := following.Start
	first := len(ties)
	for ; first > 0; first-- {
		c := ties[first-1].comment
		if isGapText(text[c.End:gapEnd]) {
			gapEnd = c.Start
		} else {
			break
		}
	}
	for i, t := range ties {
		if i < first {
			addTrailing(preceding, t.comment)
		} else {
			addLeading(following, t.comment)
		}
	}
	for _, n := range []*Node{preceding, following} {
		if len(n.Comments) > 1 {
			sort.SliceStable(n.Comments, func(i, j int) bool { return n.Comments[i].Start < n.Comments[j].Start })
		}
	}
	*tiesp = ties[:0]
}

// ---- print.js ----

func (p *printer) printOneComment(c *Comment) doc.Doc {
	c.Printed = true
	return p.printCommentContents(c)
}

func (p *printer) printLeadingComment(c *Comment) doc.Doc {
	parts := []doc.Doc{p.printOneComment(c)}
	if c.Block {
		var lineBreak doc.Doc = " "
		if hasNewline(p.text, c.End, false) {
			if hasNewline(p.text, c.Start, true) {
				lineBreak = doc.Hardline
			} else {
				lineBreak = doc.LineD
			}
		}
		parts = append(parts, lineBreak)
	} else {
		parts = append(parts, doc.Hardline)
	}
	idx := skipNewline(p.text, skipSpaces(p.text, c.End, false), false)
	if idx != noIndex && hasNewline(p.text, idx, false) {
		parts = append(parts, doc.Hardline)
	}
	return parts
}

type trailingPrinted struct {
	doc           doc.Doc
	isBlock       bool
	hasLineSuffix bool
}

func (p *printer) printTrailingComment(c *Comment, prev *trailingPrinted) *trailingPrinted {
	printed := p.printOneComment(c)
	if (prev != nil && prev.hasLineSuffix && !prev.isBlock) || hasNewline(p.text, c.Start, true) {
		var empty doc.Doc = ""
		if isPreviousLineEmpty(p.text, c.Start) {
			empty = doc.Hardline
		}
		return &trailingPrinted{doc: doc.LineSuffixB([]doc.Doc{doc.Hardline, empty, printed}), isBlock: c.Block, hasLineSuffix: true}
	}
	if !c.Block || (prev != nil && prev.hasLineSuffix) {
		return &trailingPrinted{doc: []doc.Doc{doc.LineSuffixB([]doc.Doc{" ", printed}), doc.BreakParent}, isBlock: c.Block, hasLineSuffix: true}
	}
	return &trailingPrinted{doc: []doc.Doc{" ", printed}, isBlock: c.Block}
}

func (p *printer) printDanglingComments(n *Node) doc.Doc {
	var parts []doc.Doc
	first := true
	for _, c := range n.Comments {
		if c.Leading || c.Trailing {
			continue
		}
		if !first {
			if isPreviousLineEmpty(p.text, c.Start) {
				parts = append(parts, []doc.Doc{doc.Hardline, doc.Hardline})
			} else {
				parts = append(parts, doc.Hardline)
			}
		}
		first = false
		parts = append(parts, p.printOneComment(c))
	}
	if len(parts) == 0 {
		return ""
	}
	return parts
}

func (p *printer) printComments(n *Node, d doc.Doc) doc.Doc {
	var leading []doc.Doc
	for _, c := range n.Comments {
		if c.Leading && !p.ignoredPrinted[c] {
			leading = append(leading, p.printLeadingComment(c))
		}
	}
	var trailing []doc.Doc
	var prev *trailingPrinted
	for _, c := range n.Comments {
		if !c.Trailing {
			continue
		}
		prev = p.printTrailingComment(c, prev)
		if !p.ignoredPrinted[c] {
			trailing = append(trailing, prev.doc)
		}
	}
	if len(leading) == 0 && len(trailing) == 0 {
		return d
	}
	var l, t doc.Doc = "", ""
	if len(leading) > 0 {
		l = leading
	}
	if len(trailing) > 0 {
		t = trailing
	}
	return doc.InheritLabel(d, func(x doc.Doc) doc.Doc { return []doc.Doc{l, x, t} })
}

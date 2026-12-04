// GENERIC (not GraphQL-specific): port of Prettier 3.10.1 src/main/comments/attach.js,
// src/main/comments/utilities.js, src/main/comments/print.js,
// src/main/utilities/get-sorted-child-nodes.js, the comment parts of src/main/ast-to-doc.js
// (prepareToPrint, printComments in callPluginPrintFunction, ensureAllCommentsPrinted) and
// src/main/print-ignored.js (the printedComments bookkeeping). A language fills a CommentHost
// with its printer's hooks; nodes are any comparable values (pointers).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package graphql

import (
	"errors"
	"sort"

	"format_go/port/doc"
)

// Comment is a comment of the AST (one of ast.comments) and what attach.js adds to it.
type Comment struct {
	Start, End int    // locStart, locEnd
	Value      string // comment.value
	Data       any    // the language's own comment node, for its hooks

	Leading, Trailing bool
	Marker            string
	Placement         string // "ownLine", "endOfLine" or "remaining"
	printed           bool
}

// CommentContext is the decorated comment the handleComments hooks receive (the
// experimental_avoidAstMutation form).
type CommentContext struct {
	Comment                                     *Comment
	PrecedingNode, EnclosingNode, FollowingNode any
	Ancestors                                   []any
	Text                                        string
	IsLastComment                               bool
	Placement                                   string
}

// CommentHost is what the comment algorithm needs from a language: options.locStart /
// locEnd, getVisitorKeys (as Children), and the printer's hooks. Nil hooks are absent hooks.
type CommentHost struct {
	Text             string
	LocStart, LocEnd func(node any) int
	// Children are getChildren(node, {getVisitorKeys}): child nodes in visitor-key order.
	Children func(node any) []any
	// CanAttachComment is printer.canAttachComment; nil attaches nothing.
	CanAttachComment func(node any, ancestors []any) bool
	// GetCommentChildNodes is printer.getCommentChildNodes; ok=false means undefined.
	GetCommentChildNodes func(node any) (children []any, ok bool)
	// TemplateLiteralQuasis returns the quasis' starts when node is a TemplateLiteral.
	TemplateLiteralQuasis func(node any) (quasiStarts []int, ok bool)

	HandleOwnLine, HandleEndOfLine, HandleRemaining func(c *CommentContext) bool
	// IsGap is printer.isGap; ok=false means it returned undefined.
	IsGap          func(gap string) (gapOK bool, ok bool)
	IsBlockComment func(c *Comment) bool
	PrintComment   func(c *Comment) doc.Doc
}

// Comments is the comment state of one print: the attached comments and
// options[Symbol.for("printedComments")].
type Comments struct {
	h               *CommentHost
	all             []*Comment
	byNode          map[any][]*Comment
	childNodesCache map[any][]any
	PrintedComments map[*Comment]bool
}

// AttachComments is prepareToPrint's attachComments(ast, options).
func AttachComments(h *CommentHost, ast any, comments []*Comment) *Comments {
	cs := &Comments{h: h, all: comments, byNode: map[any][]*Comment{}, childNodesCache: map[any][]any{}, PrintedComments: map[*Comment]bool{}}
	if len(comments) == 0 || h.CanAttachComment == nil {
		return cs
	}
	text := h.Text
	decorated := make([]*CommentContext, len(comments))
	for i, c := range comments {
		ctx := cs.decorateComment(ast, c, nil, nil)
		ctx.Comment = c
		ctx.Text = text
		ctx.IsLastComment = i == len(comments)-1
		decorated[i] = ctx
	}
	var ties []*CommentContext
	for i, ctx := range decorated {
		c := ctx.Comment
		var placement string
		switch {
		case cs.isOwnLineComment(decorated, i):
			placement = "ownLine"
		case cs.isEndOfLineComment(decorated, i):
			placement = "endOfLine"
		default:
			placement = "remaining"
		}
		ctx.Placement = placement
		c.Placement = placement
		pre, enc, fol := ctx.PrecedingNode, ctx.EnclosingNode, ctx.FollowingNode
		handled := func(fn func(*CommentContext) bool) bool { return fn != nil && fn(ctx) }
		switch placement {
		case "ownLine":
			switch {
			case handled(h.HandleOwnLine):
			case fol != nil:
				cs.addLeading(fol, c)
			case pre != nil:
				cs.addTrailing(pre, c)
			case enc != nil:
				cs.addDangling(enc, c, "")
			default:
				cs.addDangling(ast, c, "")
			}
		case "endOfLine":
			switch {
			case handled(h.HandleEndOfLine):
			case pre != nil:
				cs.addTrailing(pre, c)
			case fol != nil:
				cs.addLeading(fol, c)
			case enc != nil:
				cs.addDangling(enc, c, "")
			default:
				cs.addDangling(ast, c, "")
			}
		default:
			switch {
			case handled(h.HandleRemaining):
			case pre != nil && fol != nil:
				if n := len(ties); n > 0 && ties[n-1].FollowingNode != fol {
					cs.breakTies(ties)
					ties = ties[:0]
				}
				ties = append(ties, ctx)
			case pre != nil:
				cs.addTrailing(pre, c)
			case fol != nil:
				cs.addLeading(fol, c)
			case enc != nil:
				cs.addDangling(enc, c, "")
			default:
				cs.addDangling(ast, c, "")
			}
		}
	}
	cs.breakTies(ties)
	return cs
}

func (cs *Comments) sortedChildNodes(node any, ancestors []any) []any {
	if got, ok := cs.childNodesCache[node]; ok {
		return got
	}
	h := cs.h
	var children []any
	if h.GetCommentChildNodes != nil {
		if c, ok := h.GetCommentChildNodes(node); ok {
			children = c
		} else {
			children = h.Children(node)
		}
	} else {
		children = h.Children(node)
	}
	var childAncestors []any
	var out []any
	for _, child := range children {
		if childAncestors == nil {
			childAncestors = append([]any{node}, ancestors...)
		}
		if h.CanAttachComment(child, childAncestors) {
			out = append(out, child)
		} else {
			out = append(out, cs.sortedChildNodes(child, childAncestors)...)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := h.LocStart(out[i]), h.LocStart(out[j])
		if si != sj {
			return si < sj
		}
		return h.LocEnd(out[i]) < h.LocEnd(out[j])
	})
	cs.childNodesCache[node] = out
	return out
}

func (cs *Comments) decorateComment(node any, c *Comment, enclosing any, ancestors []any) *CommentContext {
	h := cs.h
	childNodes := cs.sortedChildNodes(node, ancestors)
	var preceding, following any
	left, right := 0, len(childNodes)
	for left < right {
		middle := (left + right) >> 1
		child := childNodes[middle]
		start, end := h.LocStart(child), h.LocEnd(child)
		if start <= c.Start && c.End <= end {
			return cs.decorateComment(child, c, child, append([]any{child}, ancestors...))
		}
		if end <= c.Start {
			preceding = child
			left = middle + 1
			continue
		}
		if c.End <= start {
			following = child
			right = middle
			continue
		}
		panic(errOverlap)
	}
	if enclosing != nil && h.TemplateLiteralQuasis != nil {
		if quasis, ok := h.TemplateLiteralQuasis(enclosing); ok {
			idx := expressionIndexForComment(quasis, c.Start)
			if preceding != nil && expressionIndexForComment(quasis, h.LocStart(preceding)) != idx {
				preceding = nil
			}
			if following != nil && expressionIndexForComment(quasis, h.LocStart(following)) != idx {
				following = nil
			}
		}
	}
	return &CommentContext{EnclosingNode: enclosing, PrecedingNode: preceding, FollowingNode: following, Ancestors: ancestors}
}

var errOverlap = errors.New("Comment location overlaps with node location")

func expressionIndexForComment(quasiStarts []int, start int) int {
	startPos := start - 1
	for i := 1; i < len(quasiStarts); i++ {
		if startPos < quasiStarts[i] {
			return i - 1
		}
	}
	return 0
}

// isAllEmptyAndNoLineBreak is !/[\S\n  ]/.test(text).
func isAllEmptyAndNoLineBreak(text string) bool {
	for _, r := range text {
		if r == '\n' || r == 0x2028 || r == 0x2029 || !jsIsWhitespace(r) {
			return false
		}
	}
	return true
}

func (cs *Comments) isOwnLineComment(dec []*CommentContext, i int) bool {
	text := cs.h.Text
	c, pre := dec[i].Comment, dec[i].PrecedingNode
	start := c.Start
	if pre != nil {
		for j := i - 1; j >= 0; j-- {
			if dec[j].PrecedingNode != pre || !isAllEmptyAndNoLineBreak(text[dec[j].Comment.End:start]) {
				break
			}
			start = dec[j].Comment.Start
		}
	}
	return hasNewline(text, start, true)
}

func (cs *Comments) isEndOfLineComment(dec []*CommentContext, i int) bool {
	text := cs.h.Text
	c, fol := dec[i].Comment, dec[i].FollowingNode
	end := c.End
	if fol != nil {
		for j := i + 1; j < len(dec); j++ {
			if dec[j].FollowingNode != fol || !isAllEmptyAndNoLineBreak(text[end:dec[j].Comment.Start]) {
				break
			}
			end = dec[j].Comment.End
		}
	}
	return hasNewline(text, end, false)
}

// isDefaultGap is /^[\s(]*$/.test(gap).
func isDefaultGap(gap string) bool {
	for _, r := range gap {
		if r != '(' && !jsIsWhitespace(r) {
			return false
		}
	}
	return true
}

func (cs *Comments) breakTies(ties []*CommentContext) {
	n := len(ties)
	if n == 0 {
		return
	}
	h := cs.h
	pre, fol := ties[0].PrecedingNode, ties[0].FollowingNode
	gapEnd := h.LocStart(fol)
	first := n
	for ; first > 0; first-- {
		c := ties[first-1].Comment
		gap := h.Text[c.End:gapEnd]
		ok := false
		if h.IsGap != nil {
			var defined bool
			ok, defined = h.IsGap(gap)
			if !defined {
				ok = isDefaultGap(gap)
			}
		} else {
			ok = isDefaultGap(gap)
		}
		if !ok {
			break
		}
		gapEnd = c.Start
	}
	for i, t := range ties {
		if i < first {
			cs.addTrailing(pre, t.Comment)
		} else {
			cs.addLeading(fol, t.Comment)
		}
	}
	for _, node := range []any{pre, fol} {
		if list := cs.byNode[node]; len(list) > 1 {
			sort.SliceStable(list, func(i, j int) bool { return list[i].Start < list[j].Start })
		}
	}
}

func (cs *Comments) add(node any, c *Comment) {
	cs.byNode[node] = append(cs.byNode[node], c)
	c.printed = false
}

func (cs *Comments) addLeading(node any, c *Comment) {
	c.Leading, c.Trailing = true, false
	cs.add(node, c)
}

func (cs *Comments) addTrailing(node any, c *Comment) {
	c.Leading, c.Trailing = false, true
	cs.add(node, c)
}

func (cs *Comments) addDangling(node any, c *Comment, marker string) {
	c.Leading, c.Trailing = false, false
	if marker != "" {
		c.Marker = marker
	}
	cs.add(node, c)
}

// Of is node.comments.
func (cs *Comments) Of(node any) []*Comment { return cs.byNode[node] }

// MarkPrintedInRange is printIgnored's bookkeeping: every comment inside [start, end) counts
// as printed.
func (cs *Comments) MarkPrintedInRange(start, end int) {
	for _, c := range cs.all {
		if c.Start >= start && c.End <= end {
			cs.PrintedComments[c] = true
		}
	}
}

func (cs *Comments) printComment(c *Comment) doc.Doc {
	c.printed = true
	return cs.h.PrintComment(c)
}

func (cs *Comments) isBlock(c *Comment) bool {
	return cs.h.IsBlockComment != nil && cs.h.IsBlockComment(c)
}

func (cs *Comments) printLeadingComment(c *Comment) doc.Doc {
	text := cs.h.Text
	parts := []doc.Doc{cs.printComment(c)}
	if cs.isBlock(c) {
		var lineBreak doc.Doc = " "
		if hasNewline(text, c.End, false) {
			if hasNewline(text, c.Start, true) {
				lineBreak = doc.Hardline
			} else {
				lineBreak = doc.LineD
			}
		}
		parts = append(parts, lineBreak)
	} else {
		parts = append(parts, doc.Hardline)
	}
	index := skipNewline(text, skipSpaces(text, c.End, false), false)
	if index != noIndex && hasNewline(text, index, false) {
		parts = append(parts, doc.Hardline)
	}
	return parts
}

type printedTrailing struct {
	doc           doc.Doc
	isBlock       bool
	hasLineSuffix bool
}

func (cs *Comments) printTrailingComment(c *Comment, prev *printedTrailing) *printedTrailing {
	text := cs.h.Text
	printed := cs.printComment(c)
	isBlock := cs.isBlock(c)
	if (prev != nil && prev.hasLineSuffix && !prev.isBlock) || hasNewline(text, c.Start, true) {
		var blank doc.Doc = ""
		if isPreviousLineEmpty(text, c.Start) {
			blank = doc.Hardline
		}
		return &printedTrailing{doc: doc.LineSuffixB([]doc.Doc{doc.Hardline, blank, printed}), isBlock: isBlock, hasLineSuffix: true}
	}
	if !isBlock || (prev != nil && prev.hasLineSuffix) {
		return &printedTrailing{doc: []doc.Doc{doc.LineSuffixB([]doc.Doc{" ", printed}), doc.BreakParent}, isBlock: isBlock, hasLineSuffix: true}
	}
	return &printedTrailing{doc: []doc.Doc{" ", printed}, isBlock: isBlock}
}

// DanglingOptions are printDanglingComments' options.
type DanglingOptions struct {
	Indent    bool
	Marker    string
	Filter    func(*Comment) bool
	Separator func(previous, comment *Comment) doc.Doc
}

// PrintDanglingComments is printDanglingComments(path, options, opts); nil is "".
func (cs *Comments) PrintDanglingComments(node any, o DanglingOptions) doc.Doc {
	text := cs.h.Text
	sep := o.Separator
	if sep == nil {
		sep = func(_, c *Comment) doc.Doc {
			if isPreviousLineEmpty(text, c.Start) {
				return []doc.Doc{doc.Hardline, doc.Hardline}
			}
			return doc.Hardline
		}
	}
	var parts []doc.Doc
	var prev *Comment
	for _, c := range cs.byNode[node] {
		if c.Leading || c.Trailing || c.Marker != o.Marker || (o.Filter != nil && !o.Filter(c)) {
			continue
		}
		if prev != nil {
			parts = append(parts, sep(prev, c))
		}
		parts = append(parts, cs.printComment(c))
		prev = c
	}
	if prev == nil {
		return nil
	}
	if o.Indent {
		return doc.IndentB([]doc.Doc{doc.Hardline, parts})
	}
	return parts
}

// PrintLeadingComments is printLeadingComments; nil is "".
func (cs *Comments) PrintLeadingComments(node any, filter func(*Comment) bool) doc.Doc {
	var out []doc.Doc
	for _, c := range cs.byNode[node] {
		if cs.PrintedComments[c] || !c.Leading || (filter != nil && !filter(c)) {
			continue
		}
		out = append(out, cs.printLeadingComment(c))
	}
	if out == nil {
		return nil
	}
	return out
}

// PrintTrailingComments is printTrailingComments; nil is "".
func (cs *Comments) PrintTrailingComments(node any, filter func(*Comment) bool) doc.Doc {
	list := cs.byNode[node]
	any_ := false
	for _, c := range list {
		if c.Trailing && !cs.PrintedComments[c] && (filter == nil || filter(c)) {
			any_ = true
		}
	}
	if !any_ {
		return nil
	}
	var docs []doc.Doc
	var prev *printedTrailing
	for _, c := range list {
		if !c.Trailing {
			continue
		}
		prev = cs.printTrailingComment(c, prev)
		if !cs.PrintedComments[c] && (filter == nil || filter(c)) {
			docs = append(docs, prev.doc)
		}
	}
	return docs
}

// PrintComments is printComments(path, doc, options).
func (cs *Comments) PrintComments(node any, d doc.Doc) doc.Doc {
	leading := cs.PrintLeadingComments(node, nil)
	trailing := cs.PrintTrailingComments(node, nil)
	if leading == nil && trailing == nil {
		return d
	}
	if leading == nil {
		leading = ""
	}
	if trailing == nil {
		trailing = ""
	}
	return doc.InheritLabel(d, func(d doc.Doc) doc.Doc { return []doc.Doc{leading, d, trailing} })
}

// EnsureAllPrinted is ensureAllCommentsPrinted: Prettier throws when a comment was not
// printed; the error says which.
func (cs *Comments) EnsureAllPrinted() error {
	for _, c := range cs.all {
		if !c.printed && !cs.PrintedComments[c] {
			return errors.New(`Comment "` + jsTrim(c.Value) + `" was not printed. Please report this error!`)
		}
	}
	return nil
}

// Port of Prettier 3.10.1 src/language-markdown/print/{mdast,children,code,heading,list,
// paragraph,sentence,table,whitespace,word,ignored}.js and the parts of utilities.js and
// src/main/ast-to-doc.js the printer uses (parser markdown).
//
// collapse-white-space 1.0.6 (printLinkReference) too.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// collapse-white-space is MIT licensed, Copyright (c) 2015 Titus Wormer
// <tituswormer@gmail.com> (LICENSE-collapse-white-space).
package markdown

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"format_go/port/doc"
	"format_go/port/options"
)

type printer struct {
	o    *options.Options
	text string
	// path: nodes[0] is the root; idx[i] is nodes[i]'s index in nodes[i-1].Children.
	nodes []*Node
	idx   []int
	err   error
}

func (p *printer) node() *Node { return p.nodes[len(p.nodes)-1] }

func (p *printer) parent() *Node {
	if len(p.nodes) < 2 {
		return nil
	}
	return p.nodes[len(p.nodes)-2]
}

func (p *printer) grandparent() *Node {
	if len(p.nodes) < 3 {
		return nil
	}
	return p.nodes[len(p.nodes)-3]
}

func (p *printer) index() int { return p.idx[len(p.idx)-1] }

func (p *printer) siblings() []*Node {
	if pa := p.parent(); pa != nil {
		return pa.Children
	}
	return nil
}

func (p *printer) previous() *Node {
	i := p.index()
	if i <= 0 {
		return nil
	}
	return p.siblings()[i-1]
}

func (p *printer) next() *Node {
	i := p.index()
	s := p.siblings()
	if i < 0 || i+1 >= len(s) {
		return nil
	}
	return s[i+1]
}

func (p *printer) isFirst() bool { return p.index() == 0 }

func (p *printer) isLast() bool {
	s := p.siblings()
	return p.index() == len(s)-1
}

// ancestors are the parent first, up to the root.
func (p *printer) ancestors() []*Node {
	var out []*Node
	for i := len(p.nodes) - 2; i >= 0; i-- {
		out = append(out, p.nodes[i])
	}
	return out
}

func (p *printer) findAncestor(fn func(*Node) bool) *Node {
	for i := len(p.nodes) - 2; i >= 0; i-- {
		if fn(p.nodes[i]) {
			return p.nodes[i]
		}
	}
	return nil
}

func (p *printer) hasAncestor(fn func(*Node) bool) bool { return p.findAncestor(fn) != nil }

// callParent runs fn with the path at the parent.
func (p *printer) callParent(fn func() bool) bool {
	n, i := p.nodes[len(p.nodes)-1], p.idx[len(p.idx)-1]
	p.nodes = p.nodes[:len(p.nodes)-1]
	p.idx = p.idx[:len(p.idx)-1]
	r := fn()
	p.nodes = append(p.nodes, n)
	p.idx = append(p.idx, i)
	return r
}

func (p *printer) push(n *Node, i int) {
	p.nodes = append(p.nodes, n)
	p.idx = append(p.idx, i)
}

func (p *printer) pop() {
	p.nodes = p.nodes[:len(p.nodes)-1]
	p.idx = p.idx[:len(p.idx)-1]
}

// each runs fn for every child of the current node, with the path at the child.
func (p *printer) each(fn func(i int)) {
	n := p.node()
	for i, c := range n.Children {
		p.push(c, i)
		fn(i)
		p.pop()
	}
}

func (p *printer) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

func (p *printer) slice(n *Node) string { return p.text[n.Pos.start.offset:n.Pos.end.offset] }

// print is mainPrint/callPluginPrintFunction for the current node.
func (p *printer) print() doc.Doc {
	if p.hasPrettierIgnore() {
		return p.printPrettierIgnored()
	}
	if d, ok := p.embed(); ok {
		return d
	}
	return p.printMdast()
}

func (p *printer) hasPrettierIgnore() bool {
	return len(p.idx) > 1 && p.index() > 0 && isPrettierIgnore(p.previous()) == "next"
}

func (p *printer) printPrettierIgnored() doc.Doc {
	n := p.node()
	original := p.slice(n)
	if n.Type == "list" && p.hasAncestor(func(x *Node) bool { return x.Type == "blockquote" }) && p.o.ProseWrap != "always" {
		return reListInQuoteEnd.ReplaceAllString(original, "")
	}
	return original
}

var reListInQuoteEnd = regexp.MustCompile(`\n>[\t\n\f\r ]*$`)

func isJSSpaceRune(r rune) bool {
	return r <= 0xFFFF && isJSWhitespace(int(r)) || r == '\u2028' || r == '\u2029'
}

// isPrettierIgnore returns "", "next", "start" or "end".
func isPrettierIgnore(n *Node) string {
	if n == nil || n.Type != "html" {
		return ""
	}
	v := n.Value
	if !strings.HasPrefix(v, "<!--") || !strings.HasSuffix(v, "-->") || len(v) < 7 {
		return ""
	}
	inner := v[4 : len(v)-3]
	inner = strings.TrimLeftFunc(inner, isJSSpaceRune)
	if !strings.HasPrefix(inner, "prettier-ignore") {
		return ""
	}
	inner = inner[len("prettier-ignore"):]
	kind := "next"
	if strings.HasPrefix(inner, "-start") {
		kind, inner = "start", inner[6:]
	} else if strings.HasPrefix(inner, "-end") {
		kind, inner = "end", inner[4:]
	}
	if strings.TrimLeftFunc(inner, isJSSpaceRune) != "" {
		return ""
	}
	return kind
}

var inlineNodeTypes = map[string]bool{"liquidNode": true, "inlineCode": true, "emphasis": true, "esComment": true,
	"strong": true, "delete": true, "wikiLink": true, "link": true, "linkReference": true, "image": true,
	"imageReference": true, "footnote": true, "footnoteReference": true, "sentence": true, "whitespace": true,
	"word": true, "break": true, "inlineMath": true}

func isInlineWrapper(t string) bool {
	return inlineNodeTypes[t] || t == "tableCell" || t == "paragraph" || t == "heading"
}

func isSetextHeading(n *Node) bool {
	return n.Type == "heading" && n.Pos.start.line < n.Pos.end.line
}

// printChildren: processor returns (doc, false) to skip a child.
func (p *printer) printChildren(processor func() (doc.Doc, bool)) []doc.Doc {
	if processor == nil {
		processor = func() (doc.Doc, bool) { return p.print(), true }
	}
	parts := []doc.Doc{}
	p.each(func(int) {
		result, ok := processor()
		if !ok {
			return
		}
		if len(parts) > 0 && p.shouldPrePrintHardline() {
			parts = append(parts, doc.Hardline)
			if p.shouldPrePrintDoubleHardline() {
				parts = append(parts, doc.Hardline)
			}
		}
		parts = append(parts, result)
	})
	return parts
}

func (p *printer) shouldPrePrintHardline() bool {
	n, parent := p.node(), p.parent()
	isInlineNode := inlineNodeTypes[n.Type] && !(n.Type == "liquidNode" && !isInlineWrapper(parent.Type))
	isInlineHTML := n.Type == "html" && isInlineWrapper(parent.Type)
	return !isInlineNode && !isInlineHTML
}

func (p *printer) isLooseListItemAt() bool {
	n, parent, next := p.node(), p.parent(), p.next()
	return isLooseListItem(n, parent, next)
}

func isLooseListItem(n, parent, next *Node) bool {
	return n.Type == "listItem" && (n.Spread ||
		(parent != nil && parent.Type == "list" && next != nil && next.Type == "listItem" && n.Pos.end.line+1 < next.Pos.start.line))
}

func (p *printer) shouldPrePrintDoubleHardline() bool {
	n, previous, parent := p.node(), p.previous(), p.parent()
	if isSetextHeading(n) && n.Pos.start.line < previous.Pos.end.line {
		return false
	}
	isPrevLoose := p.index() != 0 && isLooseListItem(previous, parent, n)
	if isPrevLoose || (n.Type == "list" && parent.Type == "listItem" &&
		(previous.Type == "code" || previous.Type == "paragraph" || previous.Type == "html") &&
		previous.Pos.end.line+1 < n.Pos.start.line) {
		return true
	}
	isSequence := previous.Type == n.Type
	isSiblingNode := isSequence && (n.Type == "listItem" || n.Type == "definition")
	isInTightListItem := parent.Type == "listItem" && (n.Type == "list" || !p.callParent(p.isLooseListItemAt))
	isPrevNodePrettierIgnore := isPrettierIgnore(previous) == "next"
	isBlockHtmlWithoutBlankLineBetweenPrevHtml := n.Type == "html" && previous.Type == "html" && previous.Pos.end.line+1 == n.Pos.start.line
	isBlockHtmlWithoutBlankLineBetweenPrevParagraph := n.Type == "html" && previous.Type == "paragraph" && previous.Pos.end.line+1 == n.Pos.start.line
	isHtmlDirectAfterListItem := n.Type == "html" && parent.Type == "listItem" && previous.Type == "paragraph" && previous.Pos.end.line+1 == n.Pos.start.line
	isBlockLiquidWithoutBlankLine := (n.Type == "liquidNode" || previous.Type == "liquidNode") && previous.Pos.end.line+1 == n.Pos.start.line
	return !(isSiblingNode || isInTightListItem || isPrevNodePrettierIgnore || isBlockHtmlWithoutBlankLineBetweenPrevHtml ||
		isBlockHtmlWithoutBlankLineBetweenPrevParagraph || isHtmlDirectAfterListItem || isBlockLiquidWithoutBlankLine)
}

func isAutolink(n *Node) bool {
	if n == nil || n.Type != "link" || len(n.Children) != 1 {
		return false
	}
	c := n.Children[0]
	return n.Pos.start.offset == c.Pos.start.offset && n.Pos.end.offset == c.Pos.end.offset
}

func endsWithSpaceSep(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || inTable(spaceSepTable, r)
}

func startsWithSpaceSep(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || inTable(spaceSepTable, r)
}

func (p *printer) prevOrNextWord() bool {
	previous, next := p.previous(), p.next()
	if previous != nil && previous.Type == "sentence" && len(previous.Children) > 0 {
		l := previous.Children[len(previous.Children)-1]
		if l.Type == "word" && !l.TrailingPunct && !endsWithSpaceSep(l.Value) {
			return true
		}
	}
	if next != nil && next.Type == "sentence" && len(next.Children) > 0 {
		f := next.Children[0]
		if f.Type == "word" && !f.LeadingPunct && !startsWithSpaceSep(f.Value) {
			return true
		}
	}
	return false
}

func (p *printer) shouldRemainTheSameContent() bool {
	n := p.findAncestor(func(n *Node) bool { return n.Type == "linkReference" || n.Type == "imageReference" })
	return n != nil && (n.Type != "linkReference" || n.ReferenceType != "full")
}

func isStringDoc(d doc.Doc) bool { _, ok := d.(string); return ok }

func (p *printer) printMdast() doc.Doc {
	n := p.node()
	if p.shouldRemainTheSameContent() {
		parts := []doc.Doc{""}
		for _, tn := range splitText(p.slice(n)) {
			if tn.Type == "word" {
				parts[len(parts)-1] = []doc.Doc{parts[len(parts)-1], tn.Value}
				continue
			}
			d := p.printWhitespace(tn.Value, p.o.ProseWrap, true)
			if isStringDoc(d) {
				parts[len(parts)-1] = []doc.Doc{parts[len(parts)-1], d}
				continue
			}
			parts = append(parts, d, "")
		}
		return doc.FillB(parts)
	}
	switch n.Type {
	case "frontMatter":
		return n.fm.raw
	case "root":
		if len(n.Children) == 0 {
			return ""
		}
		return []doc.Doc{p.printRoot(), doc.Hardline}
	case "paragraph":
		var docs []doc.Doc
		p.each(func(int) { docs = append(docs, p.print()) })
		return flattenFill(docs)
	case "sentence":
		parts := []doc.Doc{""}
		p.each(func(int) {
			c := p.node()
			d := p.print()
			if c.Type == "whitespace" && !isStringDoc(d) {
				parts = append(parts, d, "")
				return
			}
			parts[len(parts)-1] = []doc.Doc{parts[len(parts)-1], d}
		})
		return doc.FillB(parts)
	case "word":
		return p.printWord()
	case "whitespace":
		pw := p.o.ProseWrap
		if p.shouldPreventBreak() {
			pw = "never"
		}
		return p.printWhitespace(n.Value, pw, false)
	case "emphasis":
		var style string
		if len(n.Children) > 0 && isAutolink(n.Children[0]) {
			style = p.text[n.Pos.start.offset : n.Pos.start.offset+1]
		} else {
			hasPrevOrNextWord := p.prevOrNextWord()
			inStrong := p.callParent(func() bool { return p.node().Type == "strong" && p.prevOrNextWord() })
			if hasPrevOrNextWord || inStrong || p.hasAncestor(func(x *Node) bool { return x.Type == "emphasis" }) {
				style = "*"
			} else {
				style = "_"
			}
		}
		return []doc.Doc{style, p.printChildren(nil), style}
	case "strong":
		return []doc.Doc{"**", p.printChildren(nil), "**"}
	case "delete":
		return []doc.Doc{"~~", p.printChildren(nil), "~~"}
	case "inlineCode":
		code := n.Value
		if p.o.ProseWrap != "preserve" {
			code = strings.ReplaceAll(code, "\n", " ")
		}
		if p.hasAncestor(func(x *Node) bool { return x.Type == "tableCell" }) {
			code = strings.ReplaceAll(code, "|", "\\|")
		}
		bt := strings.Repeat("`", getMinNotPresentContinuousCount(code, '`'))
		padding := ""
		if strings.HasPrefix(code, "`") || strings.HasSuffix(code, "`") ||
			(len(code) > 0 && (code[0] == '\n' || code[0] == ' ') && (code[len(code)-1] == '\n' || code[len(code)-1] == ' ') &&
				strings.Trim(code, "\n ") != "") {
			padding = " "
		}
		return []doc.Doc{bt, padding, code, padding, bt}
	case "wikiLink":
		contents := n.Value
		if p.o.ProseWrap != "preserve" {
			contents = reTabsNewlines.ReplaceAllString(contents, " ")
		}
		return []doc.Doc{"[[", contents, "]]"}
	case "link":
		switch p.text[n.Pos.start.offset] {
		case '<':
			const mailto = "mailto:"
			url := n.URL
			start := n.Pos.start.offset + 1
			if strings.HasPrefix(url, mailto) && !(start+len(mailto) <= len(p.text) && p.text[start:start+len(mailto)] == mailto) {
				url = url[len(mailto):]
			}
			return []doc.Doc{"<", url, ">"}
		case '[':
			var url doc.Doc = "<>"
			if n.URL != "" {
				url = printURL(n.URL, false)
			}
			return []doc.Doc{"[", p.printChildren(nil), "](", url, p.printTitle(n.Title, true), ")"}
		default:
			return p.slice(n)
		}
	case "image":
		var url doc.Doc = "<>"
		if n.URL != "" {
			url = printURL(n.URL, false)
		}
		return []doc.Doc{"![", printImageAlt(n), "](", url, p.printTitle(n.Title, true), ")"}
	case "blockquote":
		return []doc.Doc{"> ", doc.AlignS("> ", p.printChildren(nil))}
	case "heading":
		if isSetextHeading(n) {
			end := n.Pos.end.offset
			lineStart := strings.LastIndex(p.text[:end], "\n") + 1
			lastLine := p.text[lineStart:end]
			start := max(strings.Index(lastLine, "="), strings.Index(lastLine, "-"))
			underline := lastLine
			if start >= 0 {
				underline = lastLine[start:]
			} else {
				underline = jsSliceNeg(lastLine, start)
			}
			return []doc.Doc{p.printChildren(nil), doc.Hardline, underline}
		}
		return []doc.Doc{strings.Repeat("#", n.Depth) + " ", p.printChildren(nil)}
	case "code":
		if n.IsIndented {
			alignment := "    "
			return doc.AlignS(alignment, []doc.Doc{alignment, replaceEndOfLine(n.Value, doc.Hardline)})
		}
		style := printCodeFences(n.Value)
		meta := ""
		if n.Meta != nil && *n.Meta != "" {
			meta = " " + *n.Meta
		}
		lang := ""
		if n.Lang != nil {
			lang = *n.Lang
		}
		return []doc.Doc{style, lang, meta, doc.Hardline, replaceEndOfLine(n.Value, doc.Hardline), doc.Hardline, style}
	case "html":
		parent := p.parent()
		value := n.Value
		if parent.Type == "root" && p.isLast() {
			value = strings.TrimRightFunc(value, isJSSpaceRune)
		}
		if strings.HasPrefix(value, "<!--") && strings.HasSuffix(value, "-->") && len(value) >= 7 {
			return replaceEndOfLine(value, doc.Hardline)
		}
		return replaceEndOfLine(value, doc.MarkAsRoot(doc.Literalline))
	case "list":
		return p.printList()
	case "thematicBreak":
		anc := p.ancestors()
		counter := -1
		for i, a := range anc {
			if a.Type == "list" {
				counter = i
				break
			}
		}
		if counter == -1 {
			if p.isFirst() && p.parent().Type == "root" {
				return "***"
			}
			return "---"
		}
		if getNthListSiblingIndex(anc[counter], anc[counter+1])%2 == 0 {
			return "***"
		}
		return "---"
	case "linkReference":
		var tail doc.Doc = ""
		if n.ReferenceType == "full" {
			tail = printLinkReference(n)
		} else if n.ReferenceType == "collapsed" {
			tail = "[]"
		}
		return []doc.Doc{"[", p.printChildren(nil), "]", tail}
	case "imageReference":
		alt := printImageAlt(n)
		if n.ReferenceType == "full" {
			return []doc.Doc{"![", alt, "]", printLinkReference(n)}
		}
		var c doc.Doc = ""
		if n.ReferenceType == "collapsed" {
			c = "[]"
		}
		return []doc.Doc{"!", printLinkReference(n), c}
	case "definition":
		var lineOrSpace doc.Doc = " "
		if p.o.ProseWrap == "always" {
			lineOrSpace = doc.LineD
		}
		var url doc.Doc = "<>"
		if n.URL != "" {
			url = printURL(n.URL, true)
		}
		var title doc.Doc = ""
		if n.Title != nil {
			title = []doc.Doc{lineOrSpace, p.printTitle(n.Title, false)}
		}
		return doc.GroupB([]doc.Doc{printLinkReference(n), ":", doc.IndentB([]doc.Doc{lineOrSpace, url, title})})
	case "footnoteReference":
		return "[^" + *n.Label + "]"
	case "footnoteDefinition":
		inline := len(n.Children) == 1 && n.Children[0].Type == "paragraph" &&
			(p.o.ProseWrap == "never" || (p.o.ProseWrap == "preserve" && n.Children[0].Pos.start.line == n.Children[0].Pos.end.line))
		var body doc.Doc
		if inline {
			body = p.printChildren(nil)
		} else {
			body = doc.GroupB([]doc.Doc{doc.AlignS("    ", p.printChildren(func() (doc.Doc, bool) {
				if p.isFirst() {
					return doc.GroupB([]doc.Doc{doc.Softline, p.print()}), true
				}
				return p.print(), true
			}))})
		}
		return []doc.Doc{"[^" + *n.Label + "]", ": ", body}
	case "table":
		return p.printTable()
	case "tableCell":
		return p.printChildren(nil)
	case "break":
		c := p.text[n.Pos.start.offset]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			return []doc.Doc{"  ", doc.MarkAsRoot(doc.Literalline)}
		}
		return []doc.Doc{"\\", doc.Hardline}
	case "liquidNode":
		return replaceEndOfLine(n.Value, doc.Hardline)
	case "math":
		meta := ""
		if n.Meta != nil && *n.Meta != "" {
			meta = " " + *n.Meta
		}
		var val doc.Doc = ""
		if n.Value != "" {
			val = []doc.Doc{replaceEndOfLine(n.Value, doc.Hardline), doc.Hardline}
		}
		return []doc.Doc{"$$", meta, doc.Hardline, val, "$$"}
	case "inlineMath":
		return p.slice(n)
	case "text":
		return replaceEndOfLine(n.Value, doc.Hardline)
	}
	p.fail(unsupported("node type %s", n.Type))
	return ""
}

var reTabsNewlines = regexp.MustCompile(`[\t\n]+`)

func jsSliceNeg(s string, start int) string {
	// lastLine.slice(-1): the last UTF-16 unit.
	if start < 0 {
		_, n := utf8.DecodeLastRuneInString(s)
		return s[len(s)-n:]
	}
	return s[start:]
}

// replaceEndOfLine is Prettier's replaceEndOfLine on a string.
func replaceEndOfLine(s string, replacement doc.Doc) doc.Doc {
	parts := strings.Split(s, "\n")
	docs := make([]doc.Doc, len(parts))
	for i, x := range parts {
		docs[i] = x
	}
	return doc.Join(replacement, docs)
}

func flattenFill(docs []doc.Doc) doc.Doc {
	parts := []doc.Doc{""}
	var rec func([]doc.Doc)
	rec = func(arr []doc.Doc) {
		for _, d := range arr {
			if a, ok := d.([]doc.Doc); ok {
				rec(a)
				continue
			}
			if f, ok := d.(*doc.Fill); ok {
				if len(f.Parts) == 0 {
					parts[len(parts)-1] = []doc.Doc{parts[len(parts)-1], nil}
					continue
				}
				parts[len(parts)-1] = []doc.Doc{parts[len(parts)-1], f.Parts[0]}
				parts = append(parts, f.Parts[1:]...)
				continue
			}
			parts[len(parts)-1] = []doc.Doc{parts[len(parts)-1], d}
		}
	}
	rec(docs)
	return doc.FillB(parts)
}

func getMinNotPresentContinuousCount(text string, c byte) int {
	present := map[int]bool{}
	maxN := 0
	for i := 0; i < len(text); {
		if text[i] != c {
			i++
			continue
		}
		j := i
		for j < len(text) && text[j] == c {
			j++
		}
		n := j - i
		present[n] = true
		if n > maxN {
			maxN = n
		}
		i = j
	}
	if maxN == 0 {
		return 1
	}
	for i := 1; i < maxN; i++ {
		if !present[i] {
			return i
		}
	}
	return maxN + 1
}

func getMaxContinuousCount(text string, c byte) int {
	maxN := 0
	for i := 0; i < len(text); {
		if text[i] != c {
			i++
			continue
		}
		j := i
		for j < len(text) && text[j] == c {
			j++
		}
		if j-i > maxN {
			maxN = j - i
		}
		i = j
	}
	return maxN
}

func printCodeFences(value string) string {
	return strings.Repeat("`", max(3, getMaxContinuousCount(value, '`')+1))
}

func getNthListSiblingIndex(n, parent *Node) int {
	index := -1
	for _, c := range parent.Children {
		if c.Type == n.Type && c.Ordered == n.Ordered {
			index++
		} else {
			index = -1
		}
		if c == n {
			return index
		}
	}
	return index
}

func printImageAlt(n *Node) string {
	if n.OriginalAltText != nil && *n.OriginalAltText != "" {
		return *n.OriginalAltText
	}
	if n.Alt != nil {
		return *n.Alt
	}
	return ""
}

func collapseWhiteSpace(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		if isJSSpaceRune(r) {
			if !in {
				b.WriteByte(' ')
			}
			in = true
			continue
		}
		in = false
		b.WriteRune(r)
	}
	return b.String()
}

func printLinkReference(n *Node) string {
	label := ""
	if n.Label != nil {
		label = collapseWhiteSpace(*n.Label)
	}
	var b strings.Builder
	b.WriteByte('[')
	for i := 0; i < len(label); i++ {
		if label[i] == '\\' || label[i] == '[' || label[i] == ']' {
			b.WriteByte('\\')
		}
		b.WriteByte(label[i])
	}
	b.WriteByte(']')
	return b.String()
}

// characterReferenceRegex: /&(?=(?:#\d{1,7}|#x[\da-f]{1,6}|[\da-z]{1,31});)/gi
func escapeCharacterReferences(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '&' && isReferenceAhead(s[i+1:]) {
			b.WriteString("\\&")
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isReferenceAhead(s string) bool {
	if strings.HasPrefix(s, "#") {
		k := 1
		for k < len(s) && k-1 < 7 && asciiDigit(int(s[k])) {
			k++
		}
		if k > 1 && k < len(s) && s[k] == ';' {
			return true
		}
		if len(s) > 1 && (s[1] == 'x' || s[1] == 'X') {
			k = 2
			for k < len(s) && k-2 < 6 && asciiHexDigit(int(s[k])) {
				k++
			}
			if k > 2 && k < len(s) && s[k] == ';' {
				return true
			}
		}
	}
	k := 0
	for k < len(s) && k < 31 && asciiAlphanumeric(int(s[k])) {
		k++
	}
	return k > 0 && k < len(s) && s[k] == ';'
}

var reBalancedParens = regexp.MustCompile(`^(?:[^()]|\((?:[^()]|\((?:[^()]|\([^()]*\))*\))*\))*$`)

func printURL(url string, unwrapBalancedParens bool) string {
	// \\(?![^!"#$%&'()*+,\-./:;<=>?@[\\\]^_`{|}~]) -> \\\\
	var b strings.Builder
	for i := 0; i < len(url); i++ {
		if url[i] == '\\' {
			if i+1 >= len(url) || asciiPunctuation(int(url[i+1])) {
				b.WriteString("\\\\")
				continue
			}
		}
		b.WriteByte(url[i])
	}
	url = escapeCharacterReferences(b.String())
	needs := strings.HasPrefix(url, "<")
	for i := 0; i < len(url) && !needs; i++ {
		if url[i] <= 0x1f || url[i] == 0x7f || url[i] == ' ' {
			needs = true
		}
	}
	if !needs {
		if unwrapBalancedParens {
			needs = !reBalancedParens.MatchString(url)
		} else {
			needs = strings.ContainsAny(url, "()")
		}
	}
	if needs {
		url = "<" + strings.NewReplacer("<", "\\<", ">", "\\>").Replace(url) + ">"
	}
	return url
}

func getPreferredQuote(text string, preferSingle bool) byte {
	preferred, alternate := byte('"'), byte('\'')
	if preferSingle {
		preferred, alternate = '\'', '"'
	}
	pc, ac := 0, 0
	for i := 0; i < len(text); i++ {
		if text[i] == preferred {
			pc++
		} else if text[i] == alternate {
			ac++
		}
	}
	if pc > ac {
		return alternate
	}
	return preferred
}

func (p *printer) printTitle(title *string, printSpace bool) doc.Doc {
	if title == nil || *title == "" {
		return ""
	}
	if printSpace {
		return " " + p.printTitle(title, false).(string)
	}
	t := *title
	var quote byte
	if !(strings.Contains(t, "\"") && strings.Contains(t, "'") && !strings.Contains(t, "(") && !strings.Contains(t, ")")) {
		quote = getPreferredQuote(t, p.o.SingleQuote)
	}
	t = strings.ReplaceAll(t, "\\", "\\\\")
	if quote != 0 {
		t = strings.ReplaceAll(t, string(quote), "\\"+string(quote))
	}
	t = escapeCharacterReferences(t)
	if quote != 0 {
		return string(quote) + t + string(quote)
	}
	return "(" + t + ")"
}

// ---- root ----

func (p *printer) printRoot() doc.Doc {
	type ignorePos struct{ index, offset int }
	type ignoreRange struct{ start, end ignorePos }
	var ranges []ignoreRange
	var ignoreStart *ignorePos
	children := p.node().Children
	for index, c := range children {
		switch isPrettierIgnore(c) {
		case "start":
			if ignoreStart == nil {
				ignoreStart = &ignorePos{index, c.Pos.end.offset}
			}
		case "end":
			if ignoreStart != nil {
				ranges = append(ranges, ignoreRange{*ignoreStart, ignorePos{index, c.Pos.start.offset}})
				ignoreStart = nil
			}
		}
	}
	return p.printChildren(func() (doc.Doc, bool) {
		index := p.index()
		if len(ranges) > 0 {
			r := ranges[0]
			if index == r.start.index {
				return []doc.Doc{children[r.start.index].Value, p.text[r.start.offset:r.end.offset], children[r.end.index].Value}, true
			}
			if r.start.index < index && index < r.end.index {
				return nil, false
			}
			if index == r.end.index {
				ranges = ranges[1:]
				return nil, false
			}
		}
		return p.print(), true
	})
}

// ---- list ----

func (p *printer) hasGitDiffFriendlyOrderedList(n *Node) bool {
	if !n.Ordered || len(n.Children) < 2 {
		return false
	}
	second := p.getOrderedListItemInfo(n.Children[1]).number
	if second != 1 {
		return false
	}
	first := p.getOrderedListItemInfo(n.Children[0]).number
	if first != 0 {
		return true
	}
	return len(n.Children) > 2 && p.getOrderedListItemInfo(n.Children[2]).number == 1
}

func (p *printer) printList() doc.Doc {
	n := p.node()
	nth := getNthListSiblingIndex(n, p.parent())
	isGitDiff := p.hasGitDiffFriendlyOrderedList(n)
	minIndent := p.requiredIndent()
	return p.printChildren(func() (doc.Doc, bool) {
		prefix := func() string {
			var raw string
			if n.Ordered {
				var num int
				if p.isFirst() {
					num = n.Start
				} else if isGitDiff {
					num = 1
				} else {
					num = min(n.Start+p.index(), 999999999)
				}
				raw = strconv.Itoa(num)
				if nth%2 == 0 {
					raw += ". "
				} else {
					raw += ") "
				}
			} else if nth%2 == 0 {
				raw = "- "
			} else {
				raw = "* "
			}
			prefix := raw
			if n.IsAligned && n.Ordered {
				prefix = p.alignListPrefix(raw)
			}
			if len(prefix) >= minIndent {
				return prefix
			}
			prefix = strings.TrimRight(prefix, " \t\n")
			if t := min(minIndent-len(prefix), 4); t > 0 {
				prefix += strings.Repeat(" ", t)
			}
			if l := min(minIndent-len(prefix), 3); l > 0 {
				prefix = strings.Repeat(" ", l) + prefix
			}
			return prefix
		}()
		child := p.node()
		if len(child.Children) == 2 && child.Children[1].Type == "html" && child.Children[0].Pos.start.column != child.Children[1].Pos.start.column {
			return []doc.Doc{prefix, p.printListItem(prefix)}, true
		}
		return []doc.Doc{prefix, doc.AlignS(strings.Repeat(" ", len(prefix)), p.printListItem(prefix))}, true
	})
}

func (p *printer) printListItem(listPrefix string) doc.Doc {
	n := p.node()
	prefix := ""
	switch n.Checked {
	case 2:
		prefix = "[x] "
	case 1:
		prefix = "[ ] "
	}
	return []doc.Doc{prefix, p.printChildren(func() (doc.Doc, bool) {
		c := p.node()
		if (p.isFirst() && c.Type != "list") || c.Type == "html" {
			return doc.AlignS(strings.Repeat(" ", len(prefix)), p.print()), true
		}
		if c.Type == "code" && c.IsIndented {
			return p.print(), true
		}
		alignment := strings.Repeat(" ", clamp(p.o.TabWidth-len(listPrefix), 0, 3))
		return []doc.Doc{alignment, doc.AlignS(alignment, p.print())}, true
	})}
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

func (p *printer) requiredIndent() int {
	n, next := p.node(), p.next()
	_ = n
	// node.checked is undefined on a list (only list items have it): `undefined === null` is false.
	if !(next != nil && next.Type == "code" && next.IsIndented) {
		return 0
	}
	count := 0
	for _, r := range next.Value {
		if r == '\t' {
			count += 4
		} else if r == ' ' {
			count++
		} else {
			break
		}
	}
	return 4 + count + 1
}

func (p *printer) alignListPrefix(prefix string) string {
	rest := len(prefix) % p.o.TabWidth
	additional := 0
	if rest != 0 {
		additional = p.o.TabWidth - rest
	}
	if additional >= 4 {
		additional = 0
	}
	return prefix + strings.Repeat(" ", additional)
}

// ---- table ----

func (p *printer) printTable() doc.Doc {
	n := p.node()
	type cell struct {
		text  string
		width int
	}
	var columnMaxWidths []int
	var contents [][]cell
	opts := p.o.DocOptions()
	opts.PrintWidth = math.MaxInt32
	opts.EndOfLine = "\n"
	p.each(func(int) {
		var row []cell
		p.each(func(ci int) {
			text := doc.PrintDocToString(p.print(), opts)
			width := doc.StringWidth(text)
			for len(columnMaxWidths) <= ci {
				columnMaxWidths = append(columnMaxWidths, 3)
			}
			columnMaxWidths[ci] = max(columnMaxWidths[ci], width)
			row = append(row, cell{text, width})
		})
		contents = append(contents, row)
	})
	align := func(i int) string {
		if i < len(n.Align) {
			return n.Align[i]
		}
		return ""
	}
	printRow := func(row []cell, compact bool) string {
		cols := make([]string, len(row))
		for ci, c := range row {
			if compact {
				cols[ci] = c.text
				continue
			}
			spaces := columnMaxWidths[ci] - c.width
			before := 0
			switch align(ci) {
			case "right":
				before = spaces
			case "center":
				before = spaces / 2
			}
			cols[ci] = strings.Repeat(" ", before) + c.text + strings.Repeat(" ", spaces-before)
		}
		return "| " + strings.Join(cols, " | ") + " |"
	}
	printAlign := func(compact bool) string {
		var cols []string
		for i, w := range columnMaxWidths {
			if i >= len(contents[0]) {
				continue
			}
			a := align(i)
			first, last := "-", "-"
			if a == "center" || a == "left" {
				first = ":"
			}
			if a == "center" || a == "right" {
				last = ":"
			}
			middle := "-"
			if !compact {
				middle = strings.Repeat("-", w-2)
			}
			cols = append(cols, first+middle+last)
		}
		return "| " + strings.Join(cols, " | ") + " |"
	}
	printContents := func(compact bool) doc.Doc {
		rows := []doc.Doc{printRow(contents[0], compact), printAlign(compact)}
		for _, r := range contents[1:] {
			rows = append(rows, printRow(r, compact))
		}
		return doc.Join(doc.HardlineWithoutBreakParent, rows)
	}
	aligned := printContents(false)
	if p.o.ProseWrap != "never" {
		return []doc.Doc{doc.BreakParent, aligned}
	}
	compact := printContents(true)
	return []doc.Doc{doc.BreakParent, doc.GroupB(doc.IfBreakB(compact, aligned))}
}

// ---- whitespace ----

func (p *printer) shouldPreventBreak() bool {
	if p.o.ProseWrap == "never" {
		return true
	}
	if p.isLast() {
		return false
	}
	next := p.next()
	if isRiskyLeading(next.Value) && !p.hasFakeWhitespaceAfterNextToken() && !(p.o.ProseWrap == "preserve" && p.isNextTokenFakeSetextH2Line()) {
		return true
	}
	return false
}

// /^>|^(?:[*+-]|#{1,6}|\d+[).])$/
func isRiskyLeading(v string) bool {
	if strings.HasPrefix(v, ">") {
		return true
	}
	if v == "*" || v == "+" || v == "-" {
		return true
	}
	if len(v) >= 1 && len(v) <= 6 && strings.Trim(v, "#") == "" {
		return true
	}
	if len(v) >= 2 && (v[len(v)-1] == ')' || v[len(v)-1] == '.') {
		d := v[:len(v)-1]
		for i := 0; i < len(d); i++ {
			if !asciiDigit(int(d[i])) {
				return false
			}
		}
		return true
	}
	return false
}

func (p *printer) hasFakeWhitespaceAfterNextToken() bool {
	s := p.siblings()
	i := p.index() + 2
	return i < len(s) && s[i].Type == "whitespace" && s[i].Value == ""
}

func isNewLine(n *Node) bool { return n != nil && n.Type == "whitespace" && n.Value == "\n" }

func (p *printer) isNextTokenFakeSetextH2Line() bool {
	if !isNewLine(p.node()) || p.next().Value != "-" {
		return false
	}
	s := p.siblings()
	i := p.index() + 2
	return i >= len(s) || isNewLine(s[i])
}

func (p *printer) isInSentenceWithCJSpaces() bool {
	sentence := p.parent()
	if sentence.usesCJSpaces == 0 {
		stats := map[string]int{}
		ch := sentence.Children
		for i := 1; i < len(ch)-1; i++ {
			nd := ch[i]
			if nd.Type == "whitespace" && (nd.Value == " " || nd.Value == "") {
				pk, nk := ch[i-1].Kind, ch[i+1].Kind
				if (pk == kindCJLetter && nk == kindNonCJK) || (pk == kindNonCJK && nk == kindCJLetter) {
					stats[nd.Value]++
				}
			}
		}
		if stats[" "] > stats[""] {
			sentence.usesCJSpaces = 2
		} else {
			sentence.usesCJSpaces = 1
		}
	}
	return sentence.usesCJSpaces == 2
}

func isNonCJKOrKoreanLetter(k string) bool { return k == kindNonCJK || k == kindKLetter }

const asciiPunctSet = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

func (p *printer) lineBreakCanBeConvertedToSpace(isLink bool) bool {
	if isLink {
		return true
	}
	previous, next := p.previous(), p.next()
	if previous == nil || next == nil {
		return true
	}
	pk, nk := previous.Kind, next.Kind
	if (isNonCJKOrKoreanLetter(pk) && isNonCJKOrKoreanLetter(nk)) ||
		(pk == kindKLetter && nk == kindCJLetter) || (nk == kindKLetter && pk == kindCJLetter) {
		return true
	}
	if pk == kindCJKPunctuation || nk == kindCJKPunctuation || (pk == kindCJLetter && nk == kindCJLetter) {
		return false
	}
	if f := firstUnit(next.Value); f >= 0 && f < 0x80 && strings.ContainsRune(asciiPunctSet, f) {
		return true
	}
	if l := lastUnit(previous.Value); l >= 0 && l < 0x80 && strings.ContainsRune(asciiPunctSet, l) {
		return true
	}
	if previous.TrailingPunct || next.LeadingPunct {
		return false
	}
	return p.isInSentenceWithCJSpaces()
}

func (p *printer) isBreakable(value, proseWrap string, isLink bool) bool {
	if proseWrap != "always" || p.hasAncestor(func(n *Node) bool {
		return n.Type == "tableCell" || n.Type == "link" || n.Type == "wikiLink" || (n.Type == "heading" && !isSetextHeading(n))
	}) {
		return false
	}
	if isLink {
		return value != ""
	}
	previous, next := p.previous(), p.next()
	if previous == nil || next == nil {
		return true
	}
	if value == "" {
		return false
	}
	if (previous.Kind == kindKLetter && next.Kind == kindCJLetter) || (next.Kind == kindKLetter && previous.Kind == kindCJLetter) {
		return true
	}
	if previous.IsCJ || next.IsCJ {
		return false
	}
	return true
}

func (p *printer) isLineBreakAmbiguous() bool {
	previous, next := p.previous(), p.next()
	pCJ := previous != nil && previous.IsCJ
	nCJ := next != nil && next.IsCJ
	pk, nk := "", ""
	if previous != nil {
		pk = previous.Kind
	}
	if next != nil {
		nk = next.Kind
	}
	return (pCJ || nCJ) && !((pk == kindKLetter && nk == kindCJLetter) || (nk == kindKLetter && pk == kindCJLetter))
}

func (p *printer) printWhitespace(value, proseWrap string, isLink bool) doc.Doc {
	if (proseWrap == "preserve" || p.isLineBreakAmbiguous()) && value == "\n" {
		return doc.Hardline
	}
	canBeSpace := value == " " || (value == "\n" && p.lineBreakCanBeConvertedToSpace(isLink))
	if p.isBreakable(value, proseWrap, isLink) {
		if canBeSpace {
			return doc.LineD
		}
		return doc.Softline
	}
	if canBeSpace {
		return " "
	}
	return ""
}

// ---- word ----

func isFakeSetext(s string) bool {
	if s == "" {
		return false
	}
	return strings.Trim(s, "=") == "" || strings.Trim(s, "-") == ""
}

func (p *printer) printWord() doc.Doc {
	n := p.node()
	eos := p.findAncestor(func(x *Node) bool { return x.Type == "emphasis" || x.Type == "strong" })
	text := n.Value
	if eos == nil {
		if p.o.ProseWrap == "preserve" && p.parent().Type == "sentence" && isFakeSetext(text) &&
			isNewLine(p.previous()) && (p.isLast() || isNewLine(p.next())) {
			return "\\" + text
		}
		return text
	}
	if p.isFirst() && (strings.HasPrefix(text, "*") || strings.HasPrefix(text, "_")) &&
		p.callParent(p.isFirst) && p.grandparent() == eos {
		text = "\\" + text
	}
	var prevUnit, nextUnit rune = -1, -1
	if pv := p.previous(); pv != nil {
		prevUnit = lastUnit(pv.Value)
	}
	if nx := p.next(); nx != nil {
		nextUnit = firstUnit(nx.Value)
	}
	return escapeDelimiterRuns(text, prevUnit, nextUnit)
}

// escapeDelimiterRuns is the replace of /(\\+|^|.)(\*+|_+)($|.)/g in printWord, on UTF-16 units.
func escapeDelimiterRuns(text string, prevUnit, nextUnit rune) string {
	if !strings.ContainsAny(text, "*_") {
		return text
	}
	if strings.ContainsAny(text, "\r\u2028\u2029") {
		panic(errParse("line terminator in a word"))
	}
	u := utf16.Encode([]rune(text))
	var out []uint16
	pos := 0
	n := len(u)
	matchAt := func(i int) (g1s, g1e, g2e, g3e int, ok bool) {
		run := func(j int) int {
			if j >= n || (u[j] != '*' && u[j] != '_') {
				return j
			}
			c := u[j]
			k := j
			for k < n && u[k] == c {
				k++
			}
			return k
		}
		g3 := func(j int) int {
			if j >= n {
				return j
			}
			return j + 1
		}
		// \\+ (greedy, then backtrack)
		if i < n && u[i] == '\\' {
			k := i
			for k < n && u[k] == '\\' {
				k++
			}
			for e := k; e > i; e-- {
				if r := run(e); r > e {
					return i, e, r, g3(r), true
				}
			}
		}
		// ^
		if i == 0 {
			if r := run(0); r > 0 {
				return 0, 0, r, g3(r), true
			}
		}
		// .
		if i < n {
			if r := run(i + 1); r > i+1 {
				return i, i + 1, r, g3(r), true
			}
		}
		return 0, 0, 0, 0, false
	}
	for i := 0; i <= n; i++ {
		s, e1, e2, e3, ok := matchAt(i)
		if !ok {
			continue
		}
		out = append(out, u[pos:s]...)
		preceding := u[s:e1]
		run := u[e1:e2]
		following := u[e2:e3]
		allBS := true
		for _, c := range preceding {
			if c != '\\' {
				allBS = false
			}
		}
		if allBS && len(preceding)%2 == 1 {
			out = append(out, u[s:e3]...)
		} else {
			var pc, fc rune = -1, -1
			if len(preceding) > 0 {
				pc = rune(preceding[len(preceding)-1])
			} else {
				pc = prevUnit
			}
			if len(following) > 0 {
				fc = rune(following[0])
			} else {
				fc = nextUnit
			}
			if canOpenOrCloseStrongOrEmphasis(pc, rune(run[0]), fc) {
				out = append(out, preceding...)
				out = append(out, '\\')
				out = append(out, run...)
				out = append(out, following...)
			} else {
				out = append(out, u[s:e3]...)
			}
		}
		pos = e3
		i = e3 - 1
	}
	out = append(out, u[pos:]...)
	return string(utf16.Decode(out))
}

func isSpaceSepUnit(r rune) bool {
	if r < 0 || (r >= 0xD800 && r <= 0xDFFF) {
		return false
	}
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || inTable(spaceSepTable, r)
}

func canOpenOrCloseStrongOrEmphasis(preceding, indicator, following rune) bool {
	if preceding < 0 || following < 0 {
		return false
	}
	followedByWhitespace := isSpaceSepUnit(following)
	precededByWhitespace := isSpaceSepUnit(preceding)
	followedByPunctuation := isPunctuationUnit(following)
	precededByPunctuation := isPunctuationUnit(preceding)
	isLeftFlanking := !followedByWhitespace && (!followedByPunctuation || (followedByPunctuation && (precededByWhitespace || precededByPunctuation)))
	isRightFlanking := !precededByWhitespace && (!precededByPunctuation || (precededByPunctuation && (followedByWhitespace || followedByPunctuation)))
	if indicator == '*' {
		return isLeftFlanking || isRightFlanking
	}
	if isLeftFlanking {
		return !isRightFlanking || precededByPunctuation
	}
	if isRightFlanking {
		return !isLeftFlanking || followedByPunctuation
	}
	return false
}

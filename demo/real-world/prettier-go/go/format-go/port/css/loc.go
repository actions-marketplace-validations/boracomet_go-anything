// This file ports Prettier 3.10.1 src/language-css/loc.js (calculateLoc, locStart, locEnd) and
// src/utilities/{line-column-to-index,skip,has-newline,is-next-line-empty,
// get-next-non-space-non-comment-character(-index),skip-inline-comment,skip-trailing-comment,
// skip-newline}.js. Selector and media nodes get no locations: the printer never reads them.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

import (
	"regexp"
	"strings"
)

func calculateLoc(root *node, text string) {
	calcNodeLoc(root, text, 0, false)
}

func lineColumnToIndex(lc *lineCol, text string) int {
	index := 0
	for i := 0; i < lc.line-1; i++ {
		j := strings.IndexByte(text[min(index, len(text)):], '\n')
		if j < 0 {
			index = 0
		} else {
			index = index + j + 1
		}
	}
	return index + lc.column
}

func fixValueWordLoc(n *node, idx int) int {
	v := n.value
	if v == "-" || v == "--" || !strings.HasPrefix(v, "-") {
		return idx
	}
	if len(v) > 1 && v[1] == '-' {
		return idx - 2
	}
	return idx - 1
}

func isCSSNode(n *node) bool { return strings.HasPrefix(n.typ, "css-") }

func calcLocStart(n *node, text string) int {
	if isCSSNode(n) && n.srcStart >= 0 {
		return n.srcStart
	}
	if n.hasSourceIndex {
		if n.typ == "value-word" {
			return fixValueWordLoc(n, n.sourceIndex)
		}
		return n.sourceIndex
	}
	panic(unsupportedPanic("Can not locate node."))
}

// calcLocEnd returns the end, or ok=false for null.
func calcLocEnd(n *node, text string) (int, bool) {
	if n.typ == "value-func" && n.group != nil && n.group.close != nil {
		return calcLocEnd(n.group.close, text)
	}
	if n.typ == "css-comment" && n.inline {
		e := skipEverythingButNewLine(text, n.startOffset)
		if e < 0 {
			return 0, false
		}
		return e, true
	}
	if n.typ == "value-paren" && n.hasSourceIndex {
		if n.value == ")" {
			return n.sourceIndex + 1, true
		}
		return n.sourceIndex, true
	}
	if isCSSNode(n) && n.srcEnd >= 0 {
		return n.srcEnd, true
	}
	if n.hasSource {
		if n.lcEnd != nil {
			idx := lineColumnToIndex(n.lcEnd, text)
			if n.typ == "value-word" {
				return fixValueWordLoc(n, idx), true
			}
			return idx, true
		}
		if len(n.nodes) > 0 {
			return calcLocEnd(n.nodes[len(n.nodes)-1], text)
		}
		if n.typ == "css-atrule" {
			if !n.raws.hasParams {
				panic(unsupportedPanic("atrule end without raws.params"))
			}
			return calcLocStart(n, text) + 1 + len(n.name) + len(n.raws.afterName) + len(n.raws.params), true
		}
	}
	if n.hasSourceIndex && n.hasValue {
		return n.sourceIndex + len(n.value), true
	}
	return 0, false
}

func locChildren(n *node) []*node {
	var out []*node
	add := func(c *node) {
		if c != nil && !c.isStr {
			out = append(out, c)
		}
	}
	if isCSSNode(n) {
		add(n.valueNode)
		add(n.selectorNode)
		add(n.paramsNode)
		for _, c := range n.nodes {
			add(c)
		}
		return out
	}
	add(n.group)
	for _, g := range n.groups {
		add(g)
	}
	add(n.open)
	add(n.close)
	return out
}

var reAfterNameColon = regexp.MustCompile(`^\s*:?\s*`)

func valueRootOffset(n *node) int {
	r := n.startOffset
	if n.typ == "css-decl" {
		r += len(n.prop)
	}
	if n.typ == "css-atrule" {
		r += 1 + len(n.name) + len(reAfterNameColon.FindString(n.raws.afterName))
	}
	if n.typ != "css-atrule" && n.raws.hasBetween {
		r += len(n.raws.between)
	}
	return r
}

func calcNodeLoc(n *node, text string, rootOffset int, isRootOfText bool) {
	if strings.HasPrefix(n.typ, "selector-") || strings.HasPrefix(n.typ, "media-") {
		return
	}
	if isRootOfText {
		n.startOffset, n.hasStart = rootOffset, true
		n.endOffset, n.hasEnd = rootOffset+len(text), true
	} else if n.hasStart && n.hasEnd {
		// already calculated
	} else if n.hasSource || n.hasSourceIndex {
		maxEnd := rootOffset + len(text)
		n.startOffset = min(calcLocStart(n, text)+rootOffset, maxEnd)
		n.hasStart = true
		if e, ok := calcLocEnd(n, text); ok {
			n.endOffset = min(e+rootOffset, maxEnd)
			n.hasEnd = true
		} else {
			n.hasEnd = false
		}
	}
	for _, c := range locChildren(n) {
		if c.typ == "value-root" || c.typ == "value-unknown" {
			t := c.rootText
			if !c.hasRootText || t == "" {
				t = c.value
			}
			calcNodeLoc(c, t, valueRootOffset(n), true)
		} else {
			calcNodeLoc(c, text, rootOffset, false)
		}
		fillEmptyLocFromParent(c, n)
	}
	fillLocFromChildren(n)
	fillEmptyChildLocs(n)
}

func hasLineColumn(n *node) bool {
	if isCSSNode(n) {
		return n.srcStart >= 0 && n.srcEnd >= 0
	}
	return n.lcStart != nil && n.lcEnd != nil
}

func fillLocFromChildren(n *node) {
	if n.typ == "" {
		return
	}
	hasOffsets := n.hasStart && n.hasEnd
	if hasOffsets && hasLineColumn(n) {
		return
	}
	found := false
	start, end := 0, 0
	var lcS, lcE *lineCol
	for _, c := range locChildren(n) {
		if !c.hasStart || !c.hasEnd {
			continue
		}
		if !found || c.startOffset < start {
			start = c.startOffset
			lcS = c.lcStart
		}
		if !found || c.endOffset > end {
			end = c.endOffset
			lcE = c.lcEnd
		}
		found = true
	}
	if found {
		if !hasOffsets {
			n.startOffset, n.endOffset = start, end
			n.hasStart, n.hasEnd = true, true
		}
		n.hasSource = true
		if !isCSSNode(n) {
			if n.lcStart == nil {
				n.lcStart = lcS
			}
			if n.lcEnd == nil {
				n.lcEnd = lcE
			}
		}
	}
}

func isEmptyLocNode(n *node) bool {
	return (n.hasNodes && len(n.nodes) == 0) || ((n.typ == "value-paren_group" || n.typ == "value-comma_group") && len(n.groups) == 0)
}

func fillEmptyLocFromParent(c, parent *node) {
	if c.typ == "" || c.hasSource || c.hasStart || !parent.hasStart || !parent.hasEnd || !isEmptyLocNode(c) {
		return
	}
	c.startOffset, c.endOffset = parent.startOffset, parent.startOffset
	c.hasStart, c.hasEnd = true, true
	c.hasSource = true
}

func fillEmptyChildLocs(n *node) {
	if !n.hasStart || !n.hasEnd {
		return
	}
	for _, c := range locChildren(n) {
		fillEmptyLocFromParent(c, n)
	}
}

func locStart(n *node) int {
	if !n.hasStart {
		panic(unsupportedPanic("node without location"))
	}
	return n.startOffset
}

func locEnd(n *node) int {
	if !n.hasEnd {
		panic(unsupportedPanic("node without end location"))
	}
	return n.endOffset
}

// ---- src/utilities skip helpers (false is -1) ----

func skipChars(text string, start int, backwards bool, pred func(byte) bool) int {
	if start == skipFalse {
		return skipFalse
	}
	cursor := start
	for cursor >= 0 && cursor < len(text) {
		if !pred(text[cursor]) {
			return cursor
		}
		if backwards {
			cursor--
		} else {
			cursor++
		}
	}
	if cursor == -1 || cursor == len(text) {
		return cursor
	}
	return -2
}

// The skip functions return -2 for false.
const skipFalse = -2

func skipSpaces(text string, i int, backwards bool) int {
	if i == skipFalse {
		return skipFalse
	}
	return skipChars(text, i, backwards, func(c byte) bool { return c == ' ' || c == '\t' })
}

func skipToLineEnd(text string, i int) int {
	if i == skipFalse {
		return skipFalse
	}
	return skipChars(text, i, false, func(c byte) bool { return c == ',' || c == ';' || c == ' ' || c == '\t' })
}

func skipEverythingButNewLine(text string, i int) int {
	if i == skipFalse {
		return skipFalse
	}
	return skipChars(text, i, false, func(c byte) bool { return c != '\n' && c != '\r' })
}

func charAt(text string, i int) byte {
	if i < 0 || i >= len(text) {
		return 0
	}
	return text[i]
}

func skipInlineComment(text string, i int) int {
	if i == skipFalse {
		return skipFalse
	}
	if charAt(text, i) == '/' && charAt(text, i+1) == '*' {
		for j := i + 2; j < len(text); j++ {
			if text[j] == '*' && charAt(text, j+1) == '/' {
				return j + 2
			}
		}
	}
	return i
}

func skipTrailingComment(text string, i int) int {
	if i == skipFalse {
		return skipFalse
	}
	if charAt(text, i) == '/' && charAt(text, i+1) == '/' {
		return skipEverythingButNewLine(text, i)
	}
	return i
}

func skipNewline(text string, i int, backwards bool) int {
	if i == skipFalse {
		return skipFalse
	}
	c := charAt(text, i)
	if backwards {
		if charAt(text, i-1) == '\r' && c == '\n' {
			return i - 2
		}
		if c == '\n' || c == '\r' {
			return i - 1
		}
	} else {
		if c == '\r' && charAt(text, i+1) == '\n' {
			return i + 2
		}
		if c == '\n' || c == '\r' {
			return i + 1
		}
	}
	return i
}

func hasNewline(text string, i int, backwards bool) bool {
	start := i
	if backwards {
		start = i - 1
	}
	idx := skipSpaces(text, start, backwards)
	idx2 := skipNewline(text, idx, backwards)
	return idx != idx2
}

func isNextLineEmpty(text string, start int) bool {
	old := -3
	idx := start
	for idx != old {
		old = idx
		idx = skipToLineEnd(text, idx)
		idx = skipInlineComment(text, idx)
		idx = skipSpaces(text, idx, false)
	}
	idx = skipTrailingComment(text, idx)
	idx = skipNewline(text, idx, false)
	return idx != skipFalse && hasNewline(text, idx, false)
}

func getNextNonSpaceNonCommentCharacter(text string, start int) string {
	old := -3
	idx := start
	for idx != old {
		old = idx
		idx = skipSpaces(text, idx, false)
		idx = skipInlineComment(text, idx)
		idx = skipTrailingComment(text, idx)
		idx = skipNewline(text, idx, false)
	}
	if idx == skipFalse || idx < 0 || idx >= len(text) {
		return ""
	}
	return text[idx : idx+1]
}

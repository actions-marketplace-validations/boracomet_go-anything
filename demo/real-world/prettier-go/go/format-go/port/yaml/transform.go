// Port of yaml-unist-parser 3.2.1 (dist/parse.mjs, dist/transforms/*.mjs, dist/factories/*.mjs,
// dist/utils/*.mjs, dist/attach.mjs): the composed YAML documents and their CST tokens become
// the unist tree Prettier prints, with comments attached.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// yaml-unist-parser is MIT licensed, Copyright (c) Ika (LICENSE-yaml-unist-parser).

package yaml

import (
	"fmt"
	"sort"
	"strings"
)

// Point is a unist point: 1-indexed line and column (UTF-16 units), byte offset.
type Point struct {
	Line, Column, Offset int
}

// Position is a unist position.
type Position struct {
	Start, End Point
}

// Node is a node of the yaml-unist-parser tree.
type Node struct {
	Type     string
	Position Position
	Children []*Node

	LeadingComments  []*Node
	MiddleComments   []*Node
	IndicatorComment *Node
	TrailingComment  *Node
	EndComments      []*Node
	Tag              *Node
	Anchor           *Node

	Value      string
	Parameters []string
	Chomping   string
	Indent     int // block value indent, -1 for null

	DirectivesEndMarker bool
	DocumentEndMarker   bool

	Comments  []*Node // root
	parent    *Node
	sharedPos *Node // a node whose position object is this node's (transformItemValue)
	attached  bool
}

func hasChildrenField(t string) bool {
	switch t {
	case "root", "document", "documentHead", "documentBody", "mapping", "mappingItem", "mappingKey", "mappingValue",
		"sequence", "sequenceItem", "flowMapping", "flowMappingItem", "flowSequence", "flowSequenceItem":
		return true
	}
	return false
}

func hasLeadingField(t string) bool {
	switch t {
	case "alias", "blockFolded", "blockLiteral", "directive", "flowMapping", "flowSequence", "flowMappingItem",
		"mappingItem", "mappingValue", "mapping", "plain", "quoteDouble", "quoteSingle", "sequenceItem", "sequence":
		return true
	}
	return false
}

func hasTrailingField(t string) bool {
	switch t {
	case "alias", "directive", "documentHead", "document", "flowMapping", "flowSequence", "mappingKey", "mappingValue",
		"plain", "quoteDouble", "quoteSingle", "sequenceItem":
		return true
	}
	return false
}

type unsupported struct{ msg string }

func fail(format string, args ...any) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := unsupported{fmt.Sprintf(format, args...)}
	panic(err)
}

type tctx struct {
	text     string
	lc       *lineCounter
	comments []*Node
	seen     map[*Token]bool
}

func (c *tctx) point(offset int) Point {
	line, col := c.lc.linePos(offset)
	return Point{Line: line, Column: col, Offset: offset}
}

func (c *tctx) rng(a, b int) Position { return Position{c.point(a), c.point(b)} }

func (c *tctx) comment(t *Token) *Node {
	if c.seen[t] {
		fail("comment transformed twice")
	}
	c.seen[t] = true
	n := &Node{Type: "comment", Position: c.rng(t.Offset, t.Offset+len(t.Source)), Value: t.Source[1:]}
	c.comments = append(c.comments, n)
	return n
}

func nonSpace(list ...[]*Token) []*Token {
	var out []*Token
	for _, l := range list {
		for _, t := range l {
			if t.Type == "space" || t.Type == "newline" {
				continue
			}
			out = append(out, t)
		}
	}
	return out
}

func (c *tctx) extractComments(tokens []*Token) []*Token {
	var rest []*Token
	for _, t := range nonSpace(tokens) {
		if t.Type == "comment" {
			c.comment(t)
		} else {
			rest = append(rest, t)
		}
	}
	return rest
}

func isPropToken(t *Token) bool { return t.Type == "comment" || t.Type == "tag" || t.Type == "anchor" }

func parseYAML(text string) *Node {
	lc := &lineCounter{text: text}
	cst := parseCST(text, lc)
	docs := compose(cst, len(text))
	ctx := &tctx{text: text, lc: lc, seen: map[*Token]bool{}}
	documents := ctx.transformDocuments(docs, cst)
	comments := ctx.comments
	sort.SliceStable(comments, func(i, j int) bool { return comments[i].Position.Start.Offset < comments[j].Position.Start.Offset })
	root := &Node{Type: "root", Position: ctx.rng(0, len(text)), Children: documents, Comments: comments}
	attachComments(root)
	updatePositions(root)
	return root
}

type docData struct {
	tokensBeforeBody []*Token
	cstNode          *Token
	node             *ydoc
	tokensAfterBody  []*Token
	documentEnd      *Token
}

func (c *tctx) transformDocuments(parsed []*ydoc, cst []*Token) []*Node {
	if len(parsed) == 0 {
		return nil
	}
	var documents []*docData
	var bufferComments, tokensBeforeBody []*Token
	var current *docData
	create := func(cstNode *Token) *docData {
		d := &docData{cstNode: cstNode, node: parsed[len(documents)]}
		d.tokensBeforeBody = append(append([]*Token{}, tokensBeforeBody...), bufferComments...)
		documents = append(documents, d)
		tokensBeforeBody = nil
		bufferComments = nil
		return d
	}
	for _, t := range nonSpace(cst) {
		switch t.Type {
		case "document":
			if len(documents) >= len(parsed) {
				fail("Unexpected 'document' token")
			}
			current = create(t)
		case "comment":
			bufferComments = append(bufferComments, t)
		case "directive":
			tokensBeforeBody = append(tokensBeforeBody, bufferComments...)
			tokensBeforeBody = append(tokensBeforeBody, t)
			bufferComments = nil
		case "doc-end":
			if current == nil || current.documentEnd != nil {
				fail("Unexpected 'doc-end' token")
			}
			current.tokensAfterBody = append([]*Token{}, bufferComments...)
			bufferComments = nil
			current.documentEnd = t
		}
	}
	if len(tokensBeforeBody) > 0 {
		fail("Unexpected token before body")
	}
	if len(bufferComments) > 0 {
		if current == nil {
			current = create(nil)
		}
		current.tokensAfterBody = append(current.tokensAfterBody, bufferComments...)
	}
	out := make([]*Node, len(documents))
	for i, d := range documents {
		out[i] = c.transformDocument(d)
	}
	return out
}

func (c *tctx) transformDocument(d *docData) *Node {
	head, tokensBeforeBody, docStart := c.transformDocumentHead(d.tokensBeforeBody, d.cstNode, d.node)
	body, endPoint, trailing := c.transformDocumentBody(docStart, tokensBeforeBody, d.cstNode, d.node, d.tokensAfterBody, d.documentEnd)
	return &Node{Type: "document", Position: Position{head.Position.Start, endPoint}, TrailingComment: trailing,
		DirectivesEndMarker: docStart != nil, DocumentEndMarker: d.documentEnd != nil, Children: []*Node{head, body}}
}

func (c *tctx) transformDirective(t *Token) *Node {
	parts := reWS.Split(jsTrim(t.Source), -1)
	name := strings.TrimPrefix(parts[0], "%")
	return &Node{Type: "directive", Position: c.rng(t.Offset, t.Offset+len(t.Source)), Value: name, Parameters: parts[1:]}
}

func (c *tctx) transformDocumentHead(tokensBeforeBody []*Token, cstNode *Token, document *ydoc) (*Node, []*Token, *Token) {
	var directives, endCommentCandidates []*Node
	var lastDirective *Node
	for _, t := range tokensBeforeBody {
		if t.Type == "comment" {
			n := c.comment(t)
			if lastDirective != nil && lastDirective.Position.End.Line == n.Position.Start.Line && lastDirective.TrailingComment == nil {
				lastDirective.TrailingComment = n
				lastDirective.Position.End = n.Position.End
			} else {
				endCommentCandidates = append(endCommentCandidates, n)
			}
		} else {
			n := c.transformDirective(t)
			directives = append(directives, n)
			lastDirective = n
			endCommentCandidates = nil
		}
	}
	var betweenTokens []*Token
	var docStart *Token
	if cstNode != nil {
		for _, t := range nonSpace(cstNode.Start) {
			betweenTokens = append(betweenTokens, t)
			if docStart == nil && t.Type == "doc-start" {
				for _, bt := range betweenTokens {
					if bt.Type == "comment" {
						endCommentCandidates = append(endCommentCandidates, c.comment(bt))
					}
				}
				betweenTokens = nil
				docStart = t
			}
		}
	}
	var r [2]int
	switch {
	case docStart != nil:
		r = [2]int{docStart.Offset, docStart.Offset + len(docStart.Source)}
	case document.contents != nil:
		r = [2]int{document.contents.rng[0], document.contents.rng[0]}
	default:
		r = [2]int{document.rng[0], document.rng[0]}
	}
	if len(directives) != 0 {
		r[0] = directives[0].Position.Start.Offset
	}
	position := c.rng(r[0], r[1])
	var trailing *Node
	if docStart != nil && len(betweenTokens) > 0 {
		last := betweenTokens[0]
		if last.Type == "comment" {
			if line, _ := c.lc.linePos(last.Offset); line == position.End.Line {
				trailing = c.comment(last)
				betweenTokens = betweenTokens[1:]
			}
		}
	}
	ec := endCommentCandidates
	if docStart == nil {
		ec = nil
	}
	if ec == nil {
		ec = []*Node{}
	}
	head := &Node{Type: "documentHead", Position: position, EndComments: ec, TrailingComment: trailing, Children: directives}
	if head.Children == nil {
		head.Children = []*Node{}
	}
	return head, betweenTokens, docStart
}

func findCharIndexNonSpace(text string, from int) int {
	for i, r := range text[min(from, len(text)):] {
		if !isJSSpace(r) {
			return from + i
		}
	}
	return -1
}

func (c *tctx) transformDocumentBody(docStart *Token, tokensBeforeBody []*Token, cstNode *Token, document *ydoc, tokensAfterBody []*Token, docEnd *Token) (*Node, Point, *Node) {
	var endComments, trailingComments []*Node
	var propTokens []*Token
	for _, t := range tokensBeforeBody {
		if isPropToken(t) {
			propTokens = append(propTokens, t)
			continue
		}
		fail("Unexpected token type: %s", t.Type)
	}
	if len(c.extractComments(tokensAfterBody)) > 0 {
		fail("Unexpected token after body")
	}
	var docEndPoint *Point
	if docEnd != nil {
		p := c.point(docEnd.Offset)
		docEndPoint = &p
	}
	if cstNode != nil {
		var docEndEnd []*Token
		if docEnd != nil {
			docEndEnd = docEnd.End
		}
		for _, t := range nonSpace(cstNode.End, docEndEnd) {
			if t.Type == "comment" {
				cm := c.comment(t)
				if docEndPoint != nil {
					if docEndPoint.Line == cm.Position.Start.Line {
						trailingComments = append(trailingComments, cm)
					} else if cm.Position.Start.Line < docEndPoint.Line {
						endComments = append(endComments, cm)
					}
				} else {
					endComments = append(endComments, cm)
				}
				continue
			}
			fail("Unexpected token type: %s", t.Type)
		}
	}
	if len(trailingComments) > 1 {
		fail("Unexpected multiple document trailing comments")
	}
	var trailing *Node
	if len(trailingComments) == 1 {
		trailing = trailingComments[0]
	}
	hasContent := false
	if document.contents != nil {
		if document.contents.rng[0] < document.contents.rng[1] {
			hasContent = true
		}
		for _, t := range propTokens {
			if t.Type == "tag" || t.Type == "anchor" {
				hasContent = true
			}
		}
	}
	var content *Node
	if hasContent {
		content = c.transformNode(document.contents, propTokens)
	} else if len(c.extractComments(propTokens)) > 0 {
		fail("Unexpected token type in empty document body")
	}
	// getPosition
	origEnd := 0
	if docEnd != nil {
		origEnd = max(0, docEnd.Offset-1)
	} else {
		origEnd = findCharIndexNonSpace(c.text, document.rng[2])
		if origEnd == -1 {
			origEnd = len(c.text)
		}
	}
	if origEnd > 0 && origEnd <= len(c.text) && c.text[origEnd-1] == '\r' {
		origEnd--
	}
	origStart := origEnd
	if content != nil {
		origStart = content.Position.Start.Offset
	}
	if docStart != nil {
		docStartEnd := docStart.Offset + len(docStart.Source) + 1
		if origStart < docStartEnd && docStartEnd <= origEnd {
			origStart = docStartEnd
		}
	}
	position := c.rng(origStart, origEnd)
	endPoint := position.End
	if docEnd != nil {
		endPoint = c.point(docEnd.Offset + len(docEnd.Source))
	}
	if endComments == nil {
		endComments = []*Node{}
	}
	body := &Node{Type: "documentBody", Position: position, EndComments: endComments, Children: []*Node{}}
	if content != nil {
		body.Children = []*Node{content}
	}
	return body, endPoint, trailing
}

func isEmptyYNode(n *ynode, props []*Token) bool {
	if n == nil {
		return true
	}
	if n.rng[0] != n.rng[1] {
		return false
	}
	for _, t := range props {
		if t.Type != "comment" {
			return false
		}
	}
	return true
}

func (c *tctx) transformNode(n *ynode, props []*Token) *Node {
	if n == nil {
		return nil
	}
	switch n.kind {
	case nAlias:
		if len(c.extractComments(n.src.End)) > 0 {
			fail("Unexpected token type in alias end")
		}
		node := &Node{Type: "alias", Position: c.rng(n.rng[0], n.rng[1]), Value: n.source}
		c.contentProperties(node, n, props)
		return node
	case nMap:
		if n.flow {
			return c.transformFlowMap(n, props)
		}
		return c.transformMap(n, props)
	case nSeq:
		if n.flow {
			return c.transformFlowSeq(n, props)
		}
		return c.transformSeq(n, props)
	}
	switch n.stype {
	case "BLOCK_FOLDED", "BLOCK_LITERAL":
		src := n.src
		if src == nil || src.Type != "block-scalar" {
			fail("Expected block scalar srcToken")
		}
		var indicator *Node
		var header *Token
		for _, t := range nonSpace(src.Props) {
			if t.Type == "comment" {
				indicator = c.comment(t)
			} else if t.Type == "block-scalar-header" {
				header = t
			} else {
				fail("Unexpected token type in block value end")
			}
		}
		if header == nil {
			fail("Expected block scalar header token")
		}
		chomping, indent := parseBlockHeader(header.Source)
		typ := "blockLiteral"
		if n.stype == "BLOCK_FOLDED" {
			typ = "blockFolded"
		}
		node := &Node{Type: typ, Position: c.rng(n.rng[0], n.rng[1]), Chomping: chomping, Indent: indent, Value: n.source, IndicatorComment: indicator}
		c.contentProperties(node, n, props)
		return node
	case "PLAIN":
		if n.rng[0] == n.rng[1] {
			i := n.rng[0] - 1
			for i >= 0 && isJSSpaceByteAt(c.text, i) {
				i--
			}
			index := lastRuneStartPlusOne(c.text, i)
			node := &Node{Type: "plain", Position: c.rng(index, index), Value: ""}
			c.contentProperties(node, n, props)
			return node
		}
		if n.src == nil || n.src.Type != "scalar" {
			fail("Expected plain scalar srcToken")
		}
		if len(c.extractComments(n.src.End)) > 0 {
			fail("Unexpected token type in plain scalar end")
		}
		node := &Node{Type: "plain", Position: c.rng(n.rng[0], n.rng[1]), Value: n.source}
		c.contentProperties(node, n, props)
		return node
	case "QUOTE_DOUBLE", "QUOTE_SINGLE":
		want := "double-quoted-scalar"
		typ := "quoteDouble"
		if n.stype == "QUOTE_SINGLE" {
			want, typ = "single-quoted-scalar", "quoteSingle"
		}
		if n.src == nil || n.src.Type != want {
			fail("Expected quoted scalar srcToken")
		}
		if len(c.extractComments(n.src.End)) > 0 {
			fail("Unexpected token type in quote value end")
		}
		node := &Node{Type: typ, Position: c.rng(n.rng[0], n.rng[1]), Value: n.source}
		c.contentProperties(node, n, props)
		return node
	}
	fail("Unexpected scalar type: %s", n.stype)
	return nil
}

// isJSSpaceByteAt reports whether the character ending at byte i is JS whitespace
// (findLastCharIndex(text, i, /\S/) walks back over whitespace).
func isJSSpaceByteAt(text string, i int) bool {
	b := text[i]
	if b < 0x80 {
		return isJSSpace(rune(b))
	}
	// find the rune that contains byte i
	j := i
	for j > 0 && text[j]&0xC0 == 0x80 {
		j--
	}
	r := []rune(text[j : i+1])
	if len(r) == 0 {
		return false
	}
	return isJSSpace(r[0])
}

// lastRuneStartPlusOne returns the offset after the character that contains byte i.
func lastRuneStartPlusOne(text string, i int) int {
	if i < 0 {
		return 0
	}
	j := i + 1
	for j < len(text) && text[j]&0xC0 == 0x80 {
		j++
	}
	return j
}

func parseBlockHeader(header string) (string, int) {
	// /([+-]?)(\d*)([+-]?)$/
	s := header
	tail := ""
	if strings.HasSuffix(s, "+") || strings.HasSuffix(s, "-") {
		tail = s[len(s)-1:]
		s = s[:len(s)-1]
	}
	d := len(s)
	for d > 0 && s[d-1] >= '0' && s[d-1] <= '9' {
		d--
	}
	digits := s[d:]
	s = s[:d]
	lead := ""
	if strings.HasSuffix(s, "+") || strings.HasSuffix(s, "-") {
		lead = s[len(s)-1:]
	}
	indent := -1
	if digits != "" {
		n := 0
		for _, ch := range digits {
			n = n*10 + int(ch-'0')
		}
		indent = n
	}
	ch := tail
	if ch == "" {
		ch = lead
	}
	chomping := "clip"
	if ch == "+" {
		chomping = "keep"
	} else if ch == "-" {
		chomping = "strip"
	}
	return chomping, indent
}

func (c *tctx) contentProperties(node *Node, n *ynode, tokens []*Token) {
	var firstRange *[2]int
	for _, t := range tokens {
		tr := [2]int{t.Offset, t.Offset + len(t.Source)}
		switch t.Type {
		case "tag":
			if firstRange == nil {
				firstRange = &tr
			}
			resolved := n.tag
			if resolved == "" {
				if strings.HasPrefix(t.Source, "!!") {
					resolved = t.Source[2:]
				} else {
					resolved = t.Source[1:]
				}
			}
			if resolved == "!" {
				resolved = "tag:yaml.org,2002:str"
			}
			node.Tag = &Node{Type: "tag", Position: c.rng(tr[0], tr[1]), Value: resolved}
		case "anchor":
			if firstRange == nil {
				firstRange = &tr
			}
			node.Anchor = &Node{Type: "anchor", Position: c.rng(tr[0], tr[1]), Value: n.anchor}
		case "comment":
			cm := c.comment(t)
			if firstRange != nil && firstRange[0] <= tr[0] && tr[1] <= n.rng[0] {
				node.MiddleComments = append(node.MiddleComments, cm)
			}
		default:
			fail("Unexpected content property token type: %s", t.Type)
		}
	}
}

func (c *tctx) transformMap(m *ynode, props []*Token) *Node {
	src := m.src
	if src == nil || src.Type != "block-map" {
		fail("Expected block mapping srcToken")
	}
	var items []*Node
	for i, p := range m.pairs {
		items = append(items, c.transformPair(p, src.Items[i], "mappingItem"))
	}
	for i := len(m.pairs); i < len(src.Items); i++ {
		if len(c.extractComments(src.Items[i].Start)) > 0 {
			fail("Unexpected token type in collection item start")
		}
	}
	if len(items) == 0 {
		fail("empty block mapping")
	}
	node := &Node{Type: "mapping", Position: Position{items[0].Position.Start, items[len(items)-1].Position.End}, Children: items}
	c.contentProperties(node, m, props)
	return node
}

func (c *tctx) transformSeq(s *ynode, props []*Token) *Node {
	src := s.src
	if src == nil || src.Type != "block-seq" {
		fail("Expected block sequence srcToken")
	}
	var items []*Node
	for i, itemNode := range s.items {
		srcItem := src.Items[i]
		var propTokens []*Token
		var ind *Token
		for _, t := range nonSpace(srcItem.Start) {
			if isPropToken(t) {
				propTokens = append(propTokens, t)
				continue
			}
			if t.Type == "seq-item-ind" {
				ind = t
				continue
			}
			fail("Unexpected token type in sequence item start: %s", t.Type)
		}
		var item *Node
		if itemNode.kind == nPair {
			mi := c.transformPair(itemNode.pair, itemNode.pair.src, "mappingItem")
			item = &Node{Type: "mapping", Position: mi.Position, Children: []*Node{mi}, sharedPos: mi}
			c.contentProperties(item, itemNode.pair.key, propTokens)
		} else if isEmptyYNode(itemNode, propTokens) {
			c.extractComments(propTokens)
		} else {
			item = c.transformNode(itemNode, propTokens)
		}
		var start, end Point
		if ind != nil {
			start = c.point(ind.Offset)
		} else if item != nil {
			start = item.Position.Start
		} else {
			fail("sequence item without indicator")
		}
		if item != nil {
			end = item.Position.End
		} else {
			end = c.point(ind.Offset + len(ind.Source))
		}
		si := &Node{Type: "sequenceItem", Position: Position{start, end}, Children: []*Node{}}
		if item != nil {
			si.Children = []*Node{item}
		}
		items = append(items, si)
	}
	for i := len(s.items); i < len(src.Items); i++ {
		if len(c.extractComments(src.Items[i].Start)) > 0 {
			fail("Unexpected token type in collection item start")
		}
	}
	if len(items) == 0 {
		fail("empty block sequence")
	}
	node := &Node{Type: "sequence", Position: Position{items[0].Position.Start, items[len(items)-1].Position.End}, Children: items}
	c.contentProperties(node, s, props)
	return node
}

func (c *tctx) transformFlowMap(m *ynode, props []*Token) *Node {
	src := m.src
	if src == nil || src.Type != "flow-collection" {
		fail("Expected flow-collection CST node for flow map")
	}
	items := []*Node{}
	for i, p := range m.pairs {
		items = append(items, c.transformPair(p, src.Items[i], "flowMappingItem"))
	}
	c.flowRest(len(m.pairs), src)
	var endTok *Token
	for _, t := range c.extractComments(src.End) {
		if t.Type == "flow-map-end" {
			endTok = t
			continue
		}
		fail("Unexpected token type in flow map end: %s", t.Type)
	}
	if endTok == nil {
		fail("Expected flow-map-end token")
	}
	node := &Node{Type: "flowMapping", Position: c.rng(src.FStart.Offset, endTok.Offset+len(endTok.Source)), Children: items}
	c.contentProperties(node, m, props)
	return node
}

func (c *tctx) flowRest(n int, src *Token) {
	for i := n; i < len(src.Items); i++ {
		for _, t := range c.extractComments(src.Items[i].Start) {
			if t.Type == "comma" {
				continue
			}
			fail("Unexpected token type in collection item start: %s", t.Type)
		}
	}
}

func (c *tctx) transformFlowSeq(s *ynode, props []*Token) *Node {
	src := s.src
	if src == nil || src.Type != "flow-collection" {
		fail("Expected flow-collection CST node for flow sequence")
	}
	items := []*Node{}
	for i, item := range s.items {
		srcItem := src.Items[i]
		if item.src == nil && item.kind == nMap && len(item.pairs) == 1 && item.pairs[0].src == srcItem {
			items = append(items, c.transformPair(item.pairs[0], srcItem, "flowMappingItem"))
			continue
		}
		var propTokens []*Token
		for _, t := range nonSpace(srcItem.Start) {
			if isPropToken(t) {
				propTokens = append(propTokens, t)
				continue
			}
			if t.Type == "comma" {
				continue
			}
			fail("Unexpected token type in sequence item start: %s", t.Type)
		}
		node := c.transformNode(item, propTokens)
		items = append(items, &Node{Type: "flowSequenceItem", Position: node.Position, Children: []*Node{node}})
	}
	c.flowRest(len(s.items), src)
	var endTok *Token
	for _, t := range nonSpace(src.End) {
		if t.Type == "comment" {
			c.comment(t)
			continue
		}
		if t.Type == "flow-seq-end" {
			endTok = t
			continue
		}
		fail("Unexpected token type in flow seq end: %s", t.Type)
	}
	if endTok == nil {
		fail("Expected flow-seq-end token")
	}
	node := &Node{Type: "flowSequence", Position: c.rng(src.FStart.Offset, endTok.Offset+len(endTok.Source)), Children: items}
	c.contentProperties(node, s, props)
	return node
}

func (c *tctx) transformPair(pair *ypair, srcItem *Item, typ string) *Node {
	var keyProps []*Token
	var explicitKeyInd *Token
	for _, t := range nonSpace(srcItem.Start) {
		if isPropToken(t) {
			keyProps = append(keyProps, t)
			continue
		}
		if t.Type == "explicit-key-ind" {
			explicitKeyInd = t
			continue
		}
		if t.Type == "comma" {
			continue
		}
		fail("Unexpected token type in collection item start: %s", t.Type)
	}
	var valueProps []*Token
	var mapValueInd *Token
	for _, t := range nonSpace(srcItem.Sep) {
		if isPropToken(t) {
			valueProps = append(valueProps, t)
			continue
		}
		if t.Type == "map-value-ind" {
			mapValueInd = t
			continue
		}
		fail("Unexpected token type in collection item sep: %s", t.Type)
	}
	var keyStart int
	switch {
	case explicitKeyInd != nil:
		keyStart = explicitKeyInd.Offset
	case srcItem.Key != nil:
		keyStart = srcItem.Key.Offset
	case mapValueInd != nil:
		keyStart = mapValueInd.Offset
	default:
		keyStart = srcItem.Value.Offset
	}
	var keyEnd int
	switch {
	case srcItem.Key != nil:
		keyEnd = pair.key.rng[1]
	case explicitKeyInd != nil:
		keyEnd = explicitKeyInd.Offset + len(explicitKeyInd.Source)
	default:
		keyEnd = keyStart
	}
	var valueRange *[2]int
	if pair.value != nil {
		var vs int
		switch {
		case mapValueInd != nil:
			vs = mapValueInd.Offset
		case srcItem.Value != nil:
			vs = srcItem.Value.Offset
		default:
			vs = pair.value.rng[0]
		}
		var ve int
		switch {
		case srcItem.Value != nil:
			ve = pair.value.rng[1]
		case mapValueInd != nil:
			ve = mapValueInd.Offset + len(mapValueInd.Source)
		default:
			ve = vs
		}
		valueRange = &[2]int{vs, ve}
	}
	var keyContent, valueContent *Node
	if !isEmptyYNode(pair.key, keyProps) {
		keyContent = c.transformNode(pair.key, keyProps)
	} else {
		c.extractComments(keyProps)
	}
	if !isEmptyYNode(pair.value, valueProps) {
		valueContent = c.transformNode(pair.value, valueProps)
	} else {
		c.extractComments(valueProps)
	}
	kEnd := keyEnd
	if keyContent != nil {
		kEnd = keyContent.Position.End.Offset
	}
	key := &Node{Type: "mappingKey", Position: c.rng(keyStart, kEnd), Children: []*Node{}, EndComments: []*Node{}}
	if keyContent != nil {
		key.Children = []*Node{keyContent}
	}
	var value *Node
	if valueContent != nil || valueRange != nil {
		var vs, ve int
		if valueRange != nil {
			vs = valueRange[0]
		} else {
			vs = valueContent.Position.Start.Offset
		}
		if valueContent != nil {
			ve = valueContent.Position.End.Offset
		} else {
			ve = valueRange[0] + 1
		}
		value = &Node{Type: "mappingValue", Position: c.rng(vs, ve), Children: []*Node{}, EndComments: []*Node{}}
		if valueContent != nil {
			value.Children = []*Node{valueContent}
		}
	}
	end := key.Position.End
	if value != nil {
		end = value.Position.End
	} else {
		value = &Node{Type: "mappingValue", Position: Position{key.Position.End, key.Position.End}, Children: []*Node{}, EndComments: []*Node{}}
	}
	return &Node{Type: typ, Position: Position{key.Position.Start, end}, Children: []*Node{key, value}}
}

// ---- attach.mjs ----

type tableRow struct {
	comment                *Node
	leadingAttachableNode  *Node
	trailingAttachableNode *Node
	trailingNode           *Node
}

func defineParents(node, parent *Node) {
	for _, ch := range node.Children {
		defineParents(ch, node)
	}
	if node.Anchor != nil {
		defineParents(node.Anchor, node)
	}
	if node.Tag != nil {
		defineParents(node.Tag, node)
	}
	for _, cm := range node.LeadingComments {
		defineParents(cm, node)
	}
	for _, cm := range node.MiddleComments {
		defineParents(cm, node)
	}
	if node.IndicatorComment != nil {
		defineParents(node.IndicatorComment, node)
	}
	if node.TrailingComment != nil {
		defineParents(node.TrailingComment, node)
	}
	for _, cm := range node.EndComments {
		defineParents(cm, node)
	}
	node.parent = parent
	node.attached = true
}

func attachComments(root *Node) {
	defineParents(root, nil)
	table := make([]tableRow, root.Position.End.Line)
	for _, cm := range root.Comments {
		table[cm.Position.Start.Line-1].comment = cm
	}
	initNodeTable(table, root)
	rest := append([]*Node{}, root.Children...)
	var pending []*Node
	for _, cm := range root.Comments {
		if !cm.attached {
			pending = append(pending, cm)
		}
	}
	for _, cm := range pending {
		for len(rest) > 1 && cm.Position.Start.Line > rest[0].Position.End.Line {
			rest = rest[1:]
		}
		attachComment(cm, table, rest[0])
	}
}

func initNodeTable(table []tableRow, node *Node) {
	if node.Position.Start.Offset == node.Position.End.Offset {
		return
	}
	if hasLeadingField(node.Type) {
		start := node.Position.Start
		la := table[start.Line-1].leadingAttachableNode
		if la == nil || start.Column < la.Position.Start.Column {
			table[start.Line-1].leadingAttachableNode = node
		}
	}
	if hasTrailingField(node.Type) && node.Position.End.Column > 1 && node.Type != "document" && node.Type != "documentHead" {
		end := node.Position.End
		ta := table[end.Line-1].trailingAttachableNode
		if ta == nil || end.Column >= ta.Position.End.Column {
			table[end.Line-1].trailingAttachableNode = node
		}
	}
	if node.Type != "root" && node.Type != "document" && node.Type != "documentHead" && node.Type != "documentBody" {
		start, end := node.Position.Start, node.Position.End
		lines := []int{end.Line}
		if start.Line != end.Line {
			lines = append(lines, start.Line)
		}
		for _, line := range lines {
			cur := table[line-1].trailingNode
			if cur == nil || end.Column >= cur.Position.End.Column {
				table[line-1].trailingNode = node
			}
		}
	}
	for _, ch := range node.Children {
		initNodeTable(table, ch)
	}
}

func setParent(cm, parent *Node) {
	cm.parent = parent
	cm.attached = true
}

func attachComment(cm *Node, table []tableRow, document *Node) {
	commentLine := cm.Position.Start.Line
	if ta := table[commentLine-1].trailingAttachableNode; ta != nil {
		if ta.TrailingComment != nil {
			fail("Unexpected multiple trailing comment")
		}
		setParent(cm, ta)
		ta.TrailingComment = cm
		return
	}
	for line := commentLine; line >= document.Position.Start.Line; line-- {
		tn := table[line-1].trailingNode
		var cur *Node
		if tn == nil {
			if line != commentLine && table[line-1].comment != nil {
				cur = table[line-1].comment.parent
			} else {
				continue
			}
		} else {
			cur = tn
		}
		if cur == nil {
			fail("comment without parent")
		}
		if cur.Type == "sequence" || cur.Type == "mapping" {
			cur = cur.Children[0]
		}
		if cur.Type == "mappingItem" {
			k, v := cur.Children[0], cur.Children[1]
			if isExplicitMappingKey(k) {
				cur = k
			} else {
				cur = v
			}
		}
		for {
			if shouldOwnEndComment(cur, cm) {
				setParent(cm, cur)
				cur.EndComments = append(cur.EndComments, cm)
				return
			}
			if cur.parent == nil {
				break
			}
			cur = cur.parent
		}
		break
	}
	for line := commentLine + 1; line <= document.Position.End.Line; line++ {
		if la := table[line-1].leadingAttachableNode; la != nil {
			setParent(cm, la)
			la.LeadingComments = append(la.LeadingComments, cm)
			return
		}
	}
	body := document.Children[1]
	setParent(cm, body)
	body.EndComments = append(body.EndComments, cm)
}

func shouldOwnEndComment(node, cm *Node) bool {
	if node.Position.Start.Offset < cm.Position.Start.Offset && node.Position.End.Offset > cm.Position.End.Offset {
		switch node.Type {
		case "flowMapping", "flowSequence":
			return len(node.Children) == 0 || cm.Position.Start.Line > node.Children[len(node.Children)-1].Position.End.Line
		}
	}
	if cm.Position.End.Offset < node.Position.End.Offset {
		return false
	}
	switch node.Type {
	case "sequenceItem":
		return cm.Position.Start.Column > node.Position.Start.Column
	case "mappingKey", "mappingValue":
		return cm.Position.Start.Column > node.parent.Position.Start.Column &&
			(len(node.Children) == 0 || (len(node.Children) == 1 && node.Children[0].Type != "blockFolded" && node.Children[0].Type != "blockLiteral")) &&
			(node.Type == "mappingValue" || isExplicitMappingKey(node))
	}
	return false
}

// isExplicitMappingKey: position.start !== position.end always holds for a mapping key here
// (its points come from separate transformRange calls).
func isExplicitMappingKey(node *Node) bool {
	return len(node.Children) == 0 || node.Position.Start.Offset != node.Children[0].Position.Start.Offset
}

// ---- update-positions.mjs ----

func updatePositions(node *Node) {
	if node == nil || !hasChildrenField(node.Type) {
		return
	}
	for _, ch := range node.Children {
		updatePositions(ch)
	}
	if node.Type == "document" {
		head, body := node.Children[0], node.Children[1]
		if head.Position.Start.Offset == head.Position.End.Offset {
			head.Position.Start = body.Position.Start
			head.Position.End = body.Position.Start
		} else if body.Position.Start.Offset == body.Position.End.Offset {
			body.Position.Start = head.Position.End
			body.Position.End = head.Position.End
		}
	}
	upStart := func(p Point) {
		if p.Offset < node.Position.Start.Offset {
			node.Position.Start = p
		}
	}
	upEnd := func(p Point) {
		if p.Offset > node.Position.End.Offset {
			node.Position.End = p
		}
	}
	if len(node.EndComments) != 0 {
		upStart(node.EndComments[0].Position.Start)
		upEnd(node.EndComments[len(node.EndComments)-1].Position.End)
	}
	if len(node.Children) != 0 {
		first, last := node.Children[0], node.Children[len(node.Children)-1]
		upStart(first.Position.Start)
		upEnd(last.Position.End)
		if len(first.LeadingComments) != 0 {
			upStart(first.LeadingComments[0].Position.Start)
		}
		if first.Tag != nil {
			upStart(first.Tag.Position.Start)
		}
		if first.Anchor != nil {
			upStart(first.Anchor.Position.Start)
		}
		if last.TrailingComment != nil {
			upEnd(last.TrailingComment.Position.End)
		}
	}
	if node.sharedPos != nil {
		node.sharedPos.Position = node.Position
	}
}

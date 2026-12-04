// Port of mdast-util-from-markdown 2.1.0 (dev/lib/index.js), mdast-util-to-string 4.0.0 and the
// fromMarkdown parts of mdast-util-gfm 3.1.0 (-autolink-literal 2.0.1 without its transform,
// as Prettier removes it; -footnote 2.1.0, -strikethrough 2.0.1, -table 2.0.1,
// -task-list-item 2.0.0), mdast-util-math 3.0.0, @braindb/mdast-util-wiki-link 0.2.0 and
// Prettier's liquid extension.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// mdast-util-* are MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-mdast-util-from-markdown). @braindb/mdast-util-wiki-link is MIT licensed
// (LICENSE-braindb-wiki-link).
package markdown

import (
	"regexp"
	"strconv"
	"strings"
)

type pt struct{ line, column, offset int }

type position struct{ start, end pt }

// Node is an mdast node with the fields Prettier's printer reads.
type Node struct {
	Type     string
	Children []*Node
	Value    string
	Pos      position

	Depth         int
	Ordered       bool
	Start         int
	HasStart      bool
	Spread        bool
	Checked       int // 0 null, 1 false, 2 true
	Lang, Meta    *string
	URL           string
	Title         *string
	Alt           *string
	Label         *string
	Identifier    string
	ReferenceType string
	Align         []string

	// Prettier additions.
	Raw             string
	HasRaw          bool
	IsIndented      bool
	IsAligned       bool
	OriginalAltText *string
	Kind            string
	IsCJ            bool
	LeadingPunct    bool
	TrailingPunct   bool
	usesCJSpaces    int // 0 unknown, 1 false, 2 true

	fm *frontMatter
}

func (n *Node) hasValueField() bool {
	switch n.Type {
	case "text", "inlineCode", "code", "html", "math", "inlineMath", "wikiLink", "liquidNode":
		return true
	}
	return false
}

func (n *Node) hasChildrenField() bool {
	switch n.Type {
	case "root", "fragment", "paragraph", "heading", "blockquote", "list", "listItem", "emphasis", "strong",
		"delete", "link", "linkReference", "table", "tableRow", "tableCell", "footnoteDefinition":
		return true
	}
	return false
}

func nodeToString(n *Node) string {
	if n.hasValueField() {
		return n.Value
	}
	if n.Alt != nil && *n.Alt != "" {
		return *n.Alt
	}
	if n.hasChildrenField() {
		var b strings.Builder
		for _, c := range n.Children {
			b.WriteString(nodeToString(c))
		}
		return b.String()
	}
	return ""
}

type compiler struct {
	stack      []*Node
	tokenStack []*token
	cur        *tokenizer

	expectingFirstListItemValue  bool
	flowCodeInside               bool
	setextHeadingSlurpLineEnding bool
	atHardBreak                  bool
	inReference                  bool
	referenceType                string
	characterReferenceType       string
	inTable                      bool
	mathFlowInside               bool
}

func toPt(p point) pt { return pt{p.line, p.column, p.offset} }

func strp(s string) *string { return &s }

func (c *compiler) top() *Node { return c.stack[len(c.stack)-1] }

func (c *compiler) slice(tok *token) string { return c.cur.sliceSerialize(tok, false) }

func (c *compiler) buffer() {
	c.stack = append(c.stack, &Node{Type: "fragment"})
}

func (c *compiler) resume() string {
	n := c.top()
	c.stack = c.stack[:len(c.stack)-1]
	return nodeToString(n)
}

func (c *compiler) enter(n *Node, tok *token) {
	parent := c.top()
	parent.Children = append(parent.Children, n)
	c.stack = append(c.stack, n)
	c.tokenStack = append(c.tokenStack, tok)
	n.Pos.start = toPt(tok.start)
}

func (c *compiler) exit(tok *token) {
	n := c.top()
	c.stack = c.stack[:len(c.stack)-1]
	if len(c.tokenStack) == 0 {
		panic(errParse("cannot close " + tok.typ))
	}
	open := c.tokenStack[len(c.tokenStack)-1]
	c.tokenStack = c.tokenStack[:len(c.tokenStack)-1]
	if open.typ != tok.typ {
		panic(errParse("cannot close " + tok.typ + ": a different token is open"))
	}
	n.Pos.end = toPt(tok.end)
}

func (c *compiler) onenterdata(tok *token) {
	n := c.top()
	var tail *Node
	if len(n.Children) > 0 {
		tail = n.Children[len(n.Children)-1]
	}
	if tail == nil || tail.Type != "text" {
		tail = &Node{Type: "text"}
		tail.Pos.start = toPt(tok.start)
		n.Children = append(n.Children, tail)
	}
	c.stack = append(c.stack, tail)
}

func (c *compiler) onexitdata(tok *token) {
	tail := c.top()
	c.stack = c.stack[:len(c.stack)-1]
	tail.Value += c.slice(tok)
	tail.Pos.end = toPt(tok.end)
}

var canContainEols = map[string]bool{"emphasis": true, "fragment": true, "heading": true, "paragraph": true, "strong": true, "delete": true, "liquidNode": true}

var reCodeFencedTrim = regexp.MustCompile(`^(\r?\n|\r)|(\r?\n|\r)$`)
var reCodeIndentedTrim = regexp.MustCompile(`(\r?\n|\r)$`)

func (c *compiler) handleEnter(tok *token) {
	switch tok.typ {
	case tAutolink, tLink, "literalAutolink":
		c.enter(&Node{Type: "link"}, tok)
	case tAutolinkProtocol, tAutolinkEmail, tCharacterEscape, tCharacterReference, tCodeTextData, tData,
		tCodeFlowValue, tHtmlFlowData, tHtmlTextData, "literalAutolinkEmail", "literalAutolinkHttp", "literalAutolinkWww":
		c.onenterdata(tok)
	case tAtxHeading, tSetextHeading:
		c.enter(&Node{Type: "heading"}, tok)
	case tBlockQuote:
		c.enter(&Node{Type: "blockquote"}, tok)
	case tCodeFenced:
		c.enter(&Node{Type: "code"}, tok)
	case tCodeFencedFenceInfo, tCodeFencedFenceMeta, tDefinitionDestinationString, tDefinitionLabelString,
		tDefinitionTitleString, tLabel, tReferenceString, tResourceDestinationString, tResourceTitleString,
		"gfmFootnoteCallString", "gfmFootnoteDefinitionLabelString", "mathFlowFenceMeta":
		c.buffer()
	case tCodeIndented:
		c.enter(&Node{Type: "code"}, tok)
		c.buffer()
	case tCodeText:
		c.enter(&Node{Type: "inlineCode"}, tok)
		c.buffer()
	case tDefinition:
		c.enter(&Node{Type: "definition"}, tok)
	case tEmphasis:
		c.enter(&Node{Type: "emphasis"}, tok)
	case tHardBreakEscape, tHardBreakTrailing:
		c.enter(&Node{Type: "break"}, tok)
	case tHtmlFlow, tHtmlText:
		c.enter(&Node{Type: "html"}, tok)
		c.buffer()
	case tImage:
		c.enter(&Node{Type: "image"}, tok)
	case "listItem":
		c.enter(&Node{Type: "listItem", Spread: tok.spread}, tok)
	case tListItemValue:
		if c.expectingFirstListItemValue {
			anc := c.stack[len(c.stack)-2]
			v, _ := strconv.Atoi(c.slice(tok))
			anc.Start = v
			anc.HasStart = true
			c.expectingFirstListItemValue = false
		}
	case tListOrdered:
		c.enter(&Node{Type: "list", Ordered: true, Spread: tok.spread}, tok)
		c.expectingFirstListItemValue = true
	case tListUnordered:
		c.enter(&Node{Type: "list", Spread: tok.spread}, tok)
	case tParagraph:
		c.enter(&Node{Type: "paragraph"}, tok)
	case tReference:
		c.referenceType = "collapsed"
	case tStrong:
		c.enter(&Node{Type: "strong"}, tok)
	case tThematicBreak:
		c.enter(&Node{Type: "thematicBreak"}, tok)
	// gfm footnote
	case "gfmFootnoteCall":
		c.enter(&Node{Type: "footnoteReference", Label: strp("")}, tok)
	case "gfmFootnoteDefinition":
		c.enter(&Node{Type: "footnoteDefinition", Label: strp("")}, tok)
	case "strikethrough":
		c.enter(&Node{Type: "delete"}, tok)
	case "table":
		align := make([]string, len(tok.align))
		for i, a := range tok.align {
			if a != "none" {
				align[i] = a
			}
		}
		c.enter(&Node{Type: "table", Align: align}, tok)
		c.inTable = true
	case "tableData", "tableHeader":
		c.enter(&Node{Type: "tableCell"}, tok)
	case "tableRow":
		c.enter(&Node{Type: "tableRow"}, tok)
	case "mathFlow":
		c.enter(&Node{Type: "math"}, tok)
	case "mathText":
		c.enter(&Node{Type: "inlineMath"}, tok)
		c.buffer()
	case "wikiLink":
		c.enter(&Node{Type: "wikiLink"}, tok)
	case "liquidNode":
		c.enter(&Node{Type: "liquidNode"}, tok)
		c.buffer()
	}
}

func (c *compiler) handleExit(tok *token) {
	switch tok.typ {
	case tAtxHeading, tAutolink, tBlockQuote, tDefinition, tEmphasis, "listItem", tListOrdered, tListUnordered,
		tStrong, tThematicBreak, "literalAutolink", "gfmFootnoteCall", "gfmFootnoteDefinition", "strikethrough",
		"tableData", "tableHeader", "tableRow":
		c.exit(tok)
	case "table":
		c.exit(tok)
		c.inTable = false
	case tAtxHeadingSequence:
		n := c.top()
		if n.Depth == 0 {
			n.Depth = len(c.slice(tok))
		}
	case tAutolinkEmail, "literalAutolinkEmail":
		c.onexitdata(tok)
		c.top().URL = "mailto:" + c.slice(tok)
	case tAutolinkProtocol, "literalAutolinkHttp":
		c.onexitdata(tok)
		c.top().URL = c.slice(tok)
	case "literalAutolinkWww":
		c.onexitdata(tok)
		c.top().URL = "http://" + c.slice(tok)
	case tCharacterEscapeValue, tCodeFlowValue, tData, tHtmlFlowData, tHtmlTextData, tCodeTextData:
		c.onexitdata(tok)
	case tCharacterReferenceMarkerHexadecimal, tCharacterReferenceMarkerNumeric:
		c.characterReferenceType = tok.typ
	case tCharacterReferenceValue:
		data := c.slice(tok)
		var value string
		if c.characterReferenceType != "" {
			base := 16
			if c.characterReferenceType == tCharacterReferenceMarkerNumeric {
				base = 10
			}
			value = decodeNumericCharacterReference(data, base)
			c.characterReferenceType = ""
		} else {
			value, _ = decodeNamedCharacterReference(data)
		}
		c.top().Value += value
	case tCharacterReference:
		tail := c.top()
		c.stack = c.stack[:len(c.stack)-1]
		tail.Pos.end = toPt(tok.end)
	case tCodeFenced:
		data := c.resume()
		n := c.top()
		n.Value = reCodeFencedTrim.ReplaceAllString(data, "")
		c.flowCodeInside = false
		c.exit(tok)
	case tCodeFencedFence:
		if !c.flowCodeInside {
			c.buffer()
			c.flowCodeInside = true
		}
	case tCodeFencedFenceInfo:
		data := c.resume()
		c.top().Lang = strp(data)
	case tCodeFencedFenceMeta:
		data := c.resume()
		c.top().Meta = strp(data)
	case tCodeIndented:
		data := c.resume()
		c.top().Value = reCodeIndentedTrim.ReplaceAllString(data, "")
		c.exit(tok)
	case tCodeText:
		value := c.resume()
		if c.inTable {
			value = unescapeTablePipes(value)
		}
		c.top().Value = value
		c.exit(tok)
	case tDefinitionDestinationString:
		data := c.resume()
		c.top().URL = data
	case tDefinitionLabelString:
		label := c.resume()
		n := c.top()
		n.Label = strp(label)
		n.Identifier = strings.ToLower(normalizeIdentifier(c.slice(tok)))
	case tDefinitionTitleString:
		data := c.resume()
		c.top().Title = strp(data)
	case tHardBreakEscape, tHardBreakTrailing:
		c.atHardBreak = true
		c.exit(tok)
	case tHtmlFlow, tHtmlText:
		data := c.resume()
		c.top().Value = data
		c.exit(tok)
	case tImage, tLink:
		n := c.top()
		if c.inReference {
			rt := c.referenceType
			if rt == "" {
				rt = "shortcut"
			}
			n.Type += "Reference"
			n.ReferenceType = rt
			n.URL = ""
			n.Title = nil
		} else {
			n.Identifier = ""
			n.Label = nil
		}
		c.referenceType = ""
		c.exit(tok)
	case tLabel:
		fragment := c.top()
		value := c.resume()
		n := c.top()
		c.inReference = true
		if n.Type == "link" {
			n.Children = fragment.Children
		} else {
			n.Alt = strp(value)
		}
	case tLabelText:
		s := c.slice(tok)
		anc := c.stack[len(c.stack)-2]
		anc.Label = strp(decodeString(s))
		anc.Identifier = strings.ToLower(normalizeIdentifier(s))
	case tLineEnding:
		ctx := c.top()
		if c.atHardBreak {
			tail := ctx.Children[len(ctx.Children)-1]
			tail.Pos.end = toPt(tok.end)
			c.atHardBreak = false
			return
		}
		if !c.setextHeadingSlurpLineEnding && canContainEols[ctx.Type] {
			c.onenterdata(tok)
			c.onexitdata(tok)
		}
	case tParagraph:
		c.exitParagraphWithTaskListItem(tok)
	case tReferenceString:
		label := c.resume()
		n := c.top()
		n.Label = strp(label)
		n.Identifier = strings.ToLower(normalizeIdentifier(c.slice(tok)))
		c.referenceType = "full"
	case tResourceDestinationString:
		data := c.resume()
		c.top().URL = data
	case tResourceTitleString:
		data := c.resume()
		c.top().Title = strp(data)
	case tResource:
		c.inReference = false
	case tSetextHeading:
		c.setextHeadingSlurpLineEnding = false
		c.exit(tok)
	case tSetextHeadingLineSequence:
		s := c.slice(tok)
		if strings.HasPrefix(s, "=") {
			c.top().Depth = 1
		} else {
			c.top().Depth = 2
		}
	case tSetextHeadingText:
		c.setextHeadingSlurpLineEnding = true
	// gfm footnote
	case "gfmFootnoteCallString", "gfmFootnoteDefinitionLabelString":
		label := c.resume()
		n := c.top()
		n.Identifier = strings.ToLower(normalizeIdentifier(c.slice(tok)))
		n.Label = strp(label)
	// task list
	case "taskListCheckValueChecked", "taskListCheckValueUnchecked":
		n := c.stack[len(c.stack)-2]
		if tok.typ == "taskListCheckValueChecked" {
			n.Checked = 2
		} else {
			n.Checked = 1
		}
	// math
	case "mathFlow":
		data := reCodeFencedTrim.ReplaceAllString(c.resume(), "")
		n := c.top()
		c.exit(tok)
		n.Value = data
		c.mathFlowInside = false
	case "mathFlowFence":
		if !c.mathFlowInside {
			c.buffer()
			c.mathFlowInside = true
		}
	case "mathFlowFenceMeta":
		data := c.resume()
		c.top().Meta = strp(data)
	case "mathFlowValue", "mathTextData":
		c.onenterdata(tok)
		c.onexitdata(tok)
	case "mathText":
		data := c.resume()
		n := c.top()
		c.exit(tok)
		n.Value = data
	// wiki link
	case "wikiLinkTarget":
		c.top().Value = c.slice(tok)
	case "wikiLink":
		c.exit(tok)
	// liquid
	case "liquidNode":
		c.resume()
		n := c.top()
		n.Value = c.slice(tok)
		c.exit(tok)
	}
}

func unescapeTablePipes(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\\' || s[i+1] == '|') {
			if s[i+1] == '|' {
				b.WriteByte('|')
			} else {
				b.WriteString("\\\\")
			}
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (c *compiler) exitParagraphWithTaskListItem(tok *token) {
	if len(c.stack) >= 2 {
		parent := c.stack[len(c.stack)-2]
		if parent.Type == "listItem" && parent.Checked != 0 {
			n := c.top()
			if len(n.Children) > 0 && n.Children[0].Type == "text" {
				head := n.Children[0]
				var first *Node
				for _, s := range parent.Children {
					if s.Type == "paragraph" {
						first = s
						break
					}
				}
				if first == n {
					_, size := firstRuneSize(head.Value)
					head.Value = head.Value[size:]
					if head.Value == "" {
						n.Children = n.Children[1:]
					} else {
						head.Pos.start.column++
						head.Pos.start.offset++
						n.Pos.start = head.Pos.start
					}
				}
			}
		}
	}
	c.exit(tok)
}

func firstRuneSize(s string) (rune, int) {
	for i, r := range s {
		_ = i
		return r, len(string(r))
	}
	return 0, 0
}

// compile is mdast-util-from-markdown's compile (with Prettier's extensions).
func compile(events []event) *Node {
	tree := &Node{Type: "root"}
	c := &compiler{stack: []*Node{tree}}
	var listStack []int
	var prepared []event
	for i := range events {
		prepared = append(prepared, events[i])
		if events[i].tok.typ == tListOrdered || events[i].tok.typ == tListUnordered {
			if events[i].enter {
				listStack = append(listStack, len(prepared)-1)
			} else {
				tail := listStack[len(listStack)-1]
				listStack = listStack[:len(listStack)-1]
				prepared = prepareList(prepared, tail)
			}
		}
	}
	events = prepared
	for _, e := range events {
		c.cur = e.ctx
		if e.enter {
			c.handleEnter(e.tok)
		} else {
			c.handleExit(e.tok)
		}
	}
	if len(c.tokenStack) > 0 {
		panic(errParse("a token is still open"))
	}
	if len(events) > 0 {
		tree.Pos = position{toPt(events[0].tok.start), toPt(events[len(events)-2].tok.end)}
	} else {
		tree.Pos = position{pt{1, 1, 0}, pt{1, 1, 0}}
	}
	return tree
}

func prepareList(events []event, start int) []event {
	end := len(events) - 1
	containerBalance := -1
	listSpread := false
	var listItem *token
	lineIndex := 0
	firstBlankLineIndex := 0
	atMarker := false
	type insertion struct {
		at int
		ev event
	}
	var insertions []insertion
	for index := start; index <= end; index++ {
		e := events[index]
		switch e.tok.typ {
		case tListUnordered, tListOrdered, tBlockQuote:
			if e.enter {
				containerBalance++
			} else {
				containerBalance--
			}
			atMarker = false
		case tLineEndingBlank:
			if e.enter {
				if listItem != nil && !atMarker && containerBalance == 0 && firstBlankLineIndex == 0 {
					firstBlankLineIndex = index
				}
				atMarker = false
			}
		case tLinePrefix, tListItemValue, tListItemMarker, tListItemPrefix, tListItemPrefixWhitespace:
		default:
			atMarker = false
		}
		if (containerBalance == 0 && e.enter && e.tok.typ == tListItemPrefix) ||
			(containerBalance == -1 && !e.enter && (e.tok.typ == tListUnordered || e.tok.typ == tListOrdered)) {
			if listItem != nil {
				tailIndex := index
				lineIndex = 0
				for tailIndex > 0 {
					tailIndex--
					te := events[tailIndex]
					if te.tok.typ == tLineEnding || te.tok.typ == tLineEndingBlank {
						if !te.enter {
							continue
						}
						if lineIndex != 0 {
							events[lineIndex].tok.typ = tLineEndingBlank
							listSpread = true
						}
						te.tok.typ = tLineEnding
						lineIndex = tailIndex
					} else if te.tok.typ == tLinePrefix || te.tok.typ == tBlockQuotePrefix || te.tok.typ == tBlockQuotePrefixWhitespace ||
						te.tok.typ == tBlockQuoteMarker || te.tok.typ == tListItemIndent {
						// empty
					} else {
						break
					}
				}
				if firstBlankLineIndex != 0 && (lineIndex == 0 || firstBlankLineIndex < lineIndex) {
					listItem.spread = true
				}
				if lineIndex != 0 {
					listItem.end = events[lineIndex].tok.start
				} else {
					listItem.end = e.tok.end
				}
				at := index
				if lineIndex != 0 {
					at = lineIndex
				}
				insertions = append(insertions, insertion{at, event{enter: false, tok: listItem, ctx: e.ctx}})
			}
			if e.tok.typ == tListItemPrefix {
				item := &token{typ: "listItem", start: e.tok.start}
				listItem = item
				insertions = append(insertions, insertion{index, event{enter: true, tok: item, ctx: e.ctx}})
				firstBlankLineIndex = 0
				atMarker = true
			}
		}
	}
	listEvents := append([]event(nil), events[start:]...)
	events = events[:start]
	ins := 0
	for index := range listEvents {
		for ins < len(insertions) && insertions[ins].at == start+index {
			events = append(events, insertions[ins].ev)
			ins++
		}
		events = append(events, listEvents[index])
	}
	events[start].tok.spread = listSpread
	return events
}

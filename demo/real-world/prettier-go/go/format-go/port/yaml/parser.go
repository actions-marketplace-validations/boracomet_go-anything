// Port of yaml 2.9.1 dist/parse/parser.js (the CST parser) and dist/parse/line-counter.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// yaml is ISC licensed, Copyright Eemeli Aro (LICENSE-yaml).

package yaml

import (
	"strings"
	"unicode/utf8"
)

// Token is a CST token: a source token (type, offset, indent, source) or a structure
// (document, block-map, block-seq, flow-collection, block-scalar, doc-end).
type Token struct {
	Type     string
	Offset   int
	Indent   int
	Source   string
	Message  string
	noIndent bool // tokens the original builds without an indent property

	Start  []*Token // document start props
	Value  *Token   // document value
	End    []*Token // nil: undefined
	FStart *Token   // flow-collection start
	Items  []*Item
	Props  []*Token // block-scalar props
}

// Item is a collection item {start, key, sep, value, explicitKey}.
type Item struct {
	Start       []*Token
	Key         *Token
	Sep         []*Token // nil: undefined
	Value       *Token
	ExplicitKey bool
}

type lineCounter struct {
	text       string
	lineStarts []int
}

func (lc *lineCounter) addNewLine(offset int) { lc.lineStarts = append(lc.lineStarts, offset) }

// linePos returns the 1-indexed line and column (in UTF-16 units, as the original) of offset.
func (lc *lineCounter) linePos(offset int) (int, int) {
	low, high := 0, len(lc.lineStarts)
	for low < high {
		mid := (low + high) >> 1
		if lc.lineStarts[mid] < offset {
			low = mid + 1
		} else {
			high = mid
		}
	}
	if low < len(lc.lineStarts) && lc.lineStarts[low] == offset {
		return low + 1, 1
	}
	if low == 0 {
		return 0, utf16Count(lc.text, 0, offset)
	}
	start := lc.lineStarts[low-1]
	return low, utf16Count(lc.text, start, offset) + 1
}

func utf16Count(s string, from, to int) int {
	if from < 0 {
		from = 0
	}
	if to > len(s) {
		n := to - len(s)
		return utf16Count(s, from, len(s)) + n
	}
	if from >= to {
		return -(utf16Count(s, to, from))
	}
	n := 0
	for _, r := range s[from:to] {
		if r >= 0x10000 && r != utf8.RuneError {
			n += 2
		} else {
			n++
		}
	}
	return n
}

type parser struct {
	atNewLine bool
	atScalar  bool
	indent    int
	offset    int
	onKeyLine bool
	stack     []*Token
	source    string
	typ       string
	lc        *lineCounter
	out       []*Token
}

func parseCST(text string, lc *lineCounter) []*Token {
	p := &parser{atNewLine: true, lc: lc}
	lc.addNewLine(0)
	for _, lexeme := range lex(text) {
		p.next(lexeme)
	}
	p.end()
	return p.out
}

func (p *parser) yield(t *Token) {
	if t.Type == "error" {
		fail("YAML syntax error: %s", t.Message)
	}
	p.out = append(p.out, t)
}

func (p *parser) next(source string) {
	p.source = source
	if p.atScalar {
		p.atScalar = false
		p.step()
		p.offset += len(source)
		return
	}
	typ := tokenType(source)
	if typ == "" {
		p.pop(&Token{Type: "error", Offset: p.offset, Message: "Not a YAML token: " + source, Source: source})
		p.offset += len(source)
	} else if typ == "scalar" {
		p.atNewLine = false
		p.atScalar = true
		p.typ = "scalar"
	} else {
		p.typ = typ
		p.step()
		switch typ {
		case "newline":
			p.atNewLine = true
			p.indent = 0
			p.lc.addNewLine(p.offset + len(source))
		case "space":
			if p.atNewLine && source[0] == ' ' {
				p.indent += len(source)
			}
		case "explicit-key-ind", "map-value-ind", "seq-item-ind":
			if p.atNewLine {
				p.indent += len(source)
			}
		case "doc-mode", "flow-error-end":
			return
		default:
			p.atNewLine = false
		}
		p.offset += len(source)
	}
}

func (p *parser) end() {
	for len(p.stack) > 0 {
		p.pop(nil)
	}
}

func (p *parser) sourceToken() *Token {
	return &Token{Type: p.typ, Offset: p.offset, Indent: p.indent, Source: p.source}
}

func (p *parser) peek(n int) *Token {
	if len(p.stack)-n < 0 {
		return nil
	}
	return p.stack[len(p.stack)-n]
}

func (p *parser) step() {
	top := p.peek(1)
	if p.typ == "doc-end" && (top == nil || top.Type != "doc-end") {
		for len(p.stack) > 0 {
			p.pop(nil)
		}
		p.stack = append(p.stack, &Token{Type: "doc-end", Offset: p.offset, Source: p.source, noIndent: true})
		return
	}
	if top == nil {
		p.stream()
		return
	}
	switch top.Type {
	case "document":
		p.document(top)
		return
	case "alias", "scalar", "single-quoted-scalar", "double-quoted-scalar":
		p.scalar(top)
		return
	case "block-scalar":
		p.blockScalar(top)
		return
	case "block-map":
		p.blockMap(top)
		return
	case "block-seq":
		p.blockSequence(top)
		return
	case "flow-collection":
		p.flowCollection(top)
		return
	case "doc-end":
		p.documentEnd(top)
		return
	}
	p.pop(nil)
}

func includesToken(list []*Token, typ string) bool {
	for _, t := range list {
		if t.Type == typ {
			return true
		}
	}
	return false
}

func findNonEmptyIndex(list []*Token) int {
	for i, t := range list {
		switch t.Type {
		case "space", "comment", "newline":
		default:
			return i
		}
	}
	return -1
}

func isFlowToken(t *Token) bool {
	if t == nil {
		return false
	}
	switch t.Type {
	case "alias", "scalar", "single-quoted-scalar", "double-quoted-scalar", "flow-collection":
		return true
	}
	return false
}

// getPrevProps returns a pointer to the props array (it is spliced by getFirstKeyStartProps).
func getPrevProps(parent *Token) *[]*Token {
	switch parent.Type {
	case "document":
		return &parent.Start
	case "block-map":
		it := parent.Items[len(parent.Items)-1]
		if it.Sep != nil {
			return &it.Sep
		}
		return &it.Start
	case "block-seq":
		return &parent.Items[len(parent.Items)-1].Start
	}
	empty := []*Token{}
	return &empty
}

func getFirstKeyStartProps(prev *[]*Token) []*Token {
	list := *prev
	if len(list) == 0 {
		return []*Token{}
	}
	i := len(list)
loop:
	for i--; i >= 0; i-- {
		switch list[i].Type {
		case "doc-start", "explicit-key-ind", "map-value-ind", "seq-item-ind", "newline":
			break loop
		}
	}
	for {
		i++
		if i < len(list) && list[i].Type == "space" {
			continue
		}
		break
	}
	if i > len(list) {
		i = len(list)
	}
	res := append([]*Token{}, list[i:]...)
	*prev = list[:i:i]
	return res
}

func fixFlowSeqItems(fc *Token) {
	if fc.FStart.Type == "flow-seq-start" {
		for _, it := range fc.Items {
			if it.Sep != nil && it.Value == nil && !includesToken(it.Start, "explicit-key-ind") && !includesToken(it.Sep, "map-value-ind") {
				if it.Key != nil {
					it.Value = it.Key
				}
				it.Key = nil
				if isFlowToken(it.Value) {
					if it.Value.End != nil {
						it.Value.End = append(it.Value.End, it.Sep...)
					} else {
						it.Value.End = it.Sep
					}
				} else {
					it.Start = append(it.Start, it.Sep...)
				}
				it.Sep = nil
			}
		}
	}
}

func hasIndentProp(t *Token) bool {
	return t.Type != "document" && !t.noIndent
}

func (p *parser) pop(errTok *Token) {
	token := errTok
	if token == nil {
		if len(p.stack) == 0 {
			fail("Tried to pop an empty stack")
		}
		token = p.stack[len(p.stack)-1]
		p.stack = p.stack[:len(p.stack)-1]
	}
	if len(p.stack) == 0 {
		p.yield(token)
		return
	}
	if token.Type == "error" {
		fail("YAML syntax error: %s", token.Message)
	}
	top := p.peek(1)
	if token.Type == "block-scalar" {
		if hasIndentProp(top) {
			token.Indent = top.Indent
		} else {
			token.Indent = 0
		}
	} else if token.Type == "flow-collection" && top.Type == "document" {
		token.Indent = 0
	}
	if token.Type == "flow-collection" {
		fixFlowSeqItems(token)
	}
	switch top.Type {
	case "document":
		top.Value = token
	case "block-scalar":
		top.Props = append(top.Props, token)
	case "block-map":
		it := top.Items[len(top.Items)-1]
		if it.Value != nil {
			top.Items = append(top.Items, &Item{Start: []*Token{}, Key: token, Sep: []*Token{}})
			p.onKeyLine = true
			return
		} else if it.Sep != nil {
			it.Value = token
		} else {
			it.Key = token
			it.Sep = []*Token{}
			p.onKeyLine = !it.ExplicitKey
			return
		}
	case "block-seq":
		it := top.Items[len(top.Items)-1]
		if it.Value != nil {
			top.Items = append(top.Items, &Item{Start: []*Token{}, Value: token})
		} else {
			it.Value = token
		}
	case "flow-collection":
		var it *Item
		if len(top.Items) > 0 {
			it = top.Items[len(top.Items)-1]
		}
		if it == nil || it.Value != nil {
			top.Items = append(top.Items, &Item{Start: []*Token{}, Key: token, Sep: []*Token{}})
		} else if it.Sep != nil {
			it.Value = token
		} else {
			it.Key = token
			it.Sep = []*Token{}
		}
		return
	default:
		p.pop(nil)
		p.pop(token)
	}
	if (top.Type == "document" || top.Type == "block-map" || top.Type == "block-seq") &&
		(token.Type == "block-map" || token.Type == "block-seq") {
		if len(token.Items) > 0 {
			last := token.Items[len(token.Items)-1]
			if last.Sep == nil && last.Value == nil && len(last.Start) > 0 && findNonEmptyIndex(last.Start) == -1 {
				ok := token.Indent == 0
				if !ok {
					ok = true
					for _, st := range last.Start {
						if !(st.Type != "comment" || st.Indent < token.Indent) {
							ok = false
							break
						}
					}
				}
				if ok {
					if top.Type == "document" {
						top.End = last.Start
					} else {
						top.Items = append(top.Items, &Item{Start: last.Start})
					}
					token.Items = token.Items[:len(token.Items)-1]
				}
			}
		}
	}
}

func (p *parser) stream() {
	switch p.typ {
	case "directive-line":
		p.yield(&Token{Type: "directive", Offset: p.offset, Source: p.source, noIndent: true})
		return
	case "byte-order-mark", "space", "comment", "newline":
		p.yield(p.sourceToken())
		return
	case "doc-mode", "doc-start":
		doc := &Token{Type: "document", Offset: p.offset, Start: []*Token{}}
		if p.typ == "doc-start" {
			doc.Start = append(doc.Start, p.sourceToken())
		}
		p.stack = append(p.stack, doc)
		return
	}
	p.yield(&Token{Type: "error", Offset: p.offset, Message: "Unexpected " + p.typ + " token in YAML stream", Source: p.source})
}

func (p *parser) document(doc *Token) {
	if doc.Value != nil {
		p.lineEnd(doc)
		return
	}
	switch p.typ {
	case "doc-start":
		if findNonEmptyIndex(doc.Start) != -1 {
			p.pop(nil)
			p.step()
		} else {
			doc.Start = append(doc.Start, p.sourceToken())
		}
		return
	case "anchor", "tag", "space", "comment", "newline":
		doc.Start = append(doc.Start, p.sourceToken())
		return
	}
	bv := p.startBlockValue(doc)
	if bv != nil {
		p.stack = append(p.stack, bv)
	} else {
		p.yield(&Token{Type: "error", Offset: p.offset, Message: "Unexpected " + p.typ + " token in YAML document", Source: p.source})
	}
}

func (p *parser) scalar(scalar *Token) {
	if p.typ == "map-value-ind" {
		prev := getPrevProps(p.peek(2))
		start := getFirstKeyStartProps(prev)
		var sep []*Token
		if scalar.End != nil {
			sep = append(scalar.End, p.sourceToken())
			scalar.End = nil
		} else {
			sep = []*Token{p.sourceToken()}
		}
		m := &Token{Type: "block-map", Offset: scalar.Offset, Indent: scalar.Indent,
			Items: []*Item{{Start: start, Key: scalar, Sep: sep}}}
		p.onKeyLine = true
		p.stack[len(p.stack)-1] = m
	} else {
		p.lineEnd(scalar)
	}
}

func (p *parser) newLinesIn(source string) {
	nl := strings.IndexByte(source, '\n') + 1
	for nl != 0 {
		p.lc.addNewLine(p.offset + nl)
		nl = indexFrom(source, '\n', nl) + 1
	}
}

func (p *parser) blockScalar(scalar *Token) {
	switch p.typ {
	case "space", "comment", "newline":
		scalar.Props = append(scalar.Props, p.sourceToken())
		return
	case "scalar":
		scalar.Source = p.source
		p.atNewLine = true
		p.indent = 0
		p.newLinesIn(p.source)
		p.pop(nil)
	default:
		p.pop(nil)
		p.step()
	}
}

func valueEnd(v *Token) []*Token {
	if v == nil {
		return nil
	}
	switch v.Type {
	case "block-map", "block-seq", "block-scalar", "document":
		return nil
	}
	return v.End
}

func (p *parser) blockMap(m *Token) {
	it := m.Items[len(m.Items)-1]
	switch p.typ {
	case "newline":
		p.onKeyLine = false
		if it.Value != nil {
			end := valueEnd(it.Value)
			if len(end) > 0 && end[len(end)-1].Type == "comment" {
				it.Value.End = append(it.Value.End, p.sourceToken())
			} else {
				m.Items = append(m.Items, &Item{Start: []*Token{p.sourceToken()}})
			}
		} else if it.Sep != nil {
			it.Sep = append(it.Sep, p.sourceToken())
		} else {
			it.Start = append(it.Start, p.sourceToken())
		}
		return
	case "space", "comment":
		if it.Value != nil {
			m.Items = append(m.Items, &Item{Start: []*Token{p.sourceToken()}})
		} else if it.Sep != nil {
			it.Sep = append(it.Sep, p.sourceToken())
		} else {
			if p.atIndentedComment(it.Start, m.Indent) {
				if len(m.Items) >= 2 {
					prev := m.Items[len(m.Items)-2]
					if prev.Value != nil && valueEnd(prev.Value) != nil {
						prev.Value.End = append(prev.Value.End, it.Start...)
						prev.Value.End = append(prev.Value.End, p.sourceToken())
						m.Items = m.Items[:len(m.Items)-1]
						return
					}
				}
			}
			it.Start = append(it.Start, p.sourceToken())
		}
		return
	}
	if p.indent >= m.Indent {
		atMapIndent := !p.onKeyLine && p.indent == m.Indent
		atNextItem := atMapIndent && (it.Sep != nil || it.ExplicitKey) && p.typ != "seq-item-ind"
		start := []*Token{}
		if atNextItem && it.Sep != nil && it.Value == nil {
			nl := []int{}
			for i, st := range it.Sep {
				switch st.Type {
				case "newline":
					nl = append(nl, i)
				case "space":
				case "comment":
					if st.Indent > m.Indent {
						nl = nl[:0]
					}
				default:
					nl = nl[:0]
				}
			}
			if len(nl) >= 2 {
				start = append([]*Token{}, it.Sep[nl[1]:]...)
				it.Sep = it.Sep[:nl[1]:nl[1]]
			}
		}
		switch p.typ {
		case "anchor", "tag":
			if atNextItem || it.Value != nil {
				start = append(start, p.sourceToken())
				m.Items = append(m.Items, &Item{Start: start})
				p.onKeyLine = true
			} else if it.Sep != nil {
				it.Sep = append(it.Sep, p.sourceToken())
			} else {
				it.Start = append(it.Start, p.sourceToken())
			}
			return
		case "explicit-key-ind":
			if it.Sep == nil && !it.ExplicitKey {
				it.Start = append(it.Start, p.sourceToken())
				it.ExplicitKey = true
			} else if atNextItem || it.Value != nil {
				start = append(start, p.sourceToken())
				m.Items = append(m.Items, &Item{Start: start, ExplicitKey: true})
			} else {
				p.stack = append(p.stack, &Token{Type: "block-map", Offset: p.offset, Indent: p.indent,
					Items: []*Item{{Start: []*Token{p.sourceToken()}, ExplicitKey: true}}})
			}
			p.onKeyLine = true
			return
		case "map-value-ind":
			if it.ExplicitKey {
				if it.Sep == nil {
					if includesToken(it.Start, "newline") {
						it.Key = nil
						it.Sep = []*Token{p.sourceToken()}
					} else {
						start := getFirstKeyStartProps(&it.Start)
						p.stack = append(p.stack, &Token{Type: "block-map", Offset: p.offset, Indent: p.indent,
							Items: []*Item{{Start: start, Sep: []*Token{p.sourceToken()}}}})
					}
				} else if it.Value != nil {
					m.Items = append(m.Items, &Item{Start: []*Token{}, Sep: []*Token{p.sourceToken()}})
				} else if includesToken(it.Sep, "map-value-ind") {
					p.stack = append(p.stack, &Token{Type: "block-map", Offset: p.offset, Indent: p.indent,
						Items: []*Item{{Start: start, Sep: []*Token{p.sourceToken()}}}})
				} else if isFlowToken(it.Key) && !includesToken(it.Sep, "newline") {
					start := getFirstKeyStartProps(&it.Start)
					key := it.Key
					sep := append(it.Sep, p.sourceToken())
					it.Key = nil
					it.Sep = nil
					p.stack = append(p.stack, &Token{Type: "block-map", Offset: p.offset, Indent: p.indent,
						Items: []*Item{{Start: start, Key: key, Sep: sep}}})
				} else if len(start) > 0 {
					ns := append([]*Token{}, it.Sep...)
					ns = append(ns, start...)
					it.Sep = append(ns, p.sourceToken())
				} else {
					it.Sep = append(it.Sep, p.sourceToken())
				}
			} else {
				if it.Sep == nil {
					it.Key = nil
					it.Sep = []*Token{p.sourceToken()}
				} else if it.Value != nil || atNextItem {
					m.Items = append(m.Items, &Item{Start: start, Sep: []*Token{p.sourceToken()}})
				} else if includesToken(it.Sep, "map-value-ind") {
					p.stack = append(p.stack, &Token{Type: "block-map", Offset: p.offset, Indent: p.indent,
						Items: []*Item{{Start: []*Token{}, Sep: []*Token{p.sourceToken()}}}})
				} else {
					it.Sep = append(it.Sep, p.sourceToken())
				}
			}
			p.onKeyLine = true
			return
		case "alias", "scalar", "single-quoted-scalar", "double-quoted-scalar":
			fs := p.flowScalar(p.typ)
			if atNextItem || it.Value != nil {
				m.Items = append(m.Items, &Item{Start: start, Key: fs, Sep: []*Token{}})
				p.onKeyLine = true
			} else if it.Sep != nil {
				p.stack = append(p.stack, fs)
			} else {
				it.Key = fs
				it.Sep = []*Token{}
				p.onKeyLine = true
			}
			return
		default:
			bv := p.startBlockValue(m)
			if bv != nil {
				if bv.Type == "block-seq" {
					if !it.ExplicitKey && it.Sep != nil && !includesToken(it.Sep, "newline") {
						p.pop(&Token{Type: "error", Offset: p.offset, Message: "Unexpected block-seq-ind on same line with key", Source: p.source})
						return
					}
				} else if atMapIndent {
					m.Items = append(m.Items, &Item{Start: start})
				}
				p.stack = append(p.stack, bv)
				return
			}
		}
	}
	p.pop(nil)
	p.step()
}

func (p *parser) blockSequence(seq *Token) {
	it := seq.Items[len(seq.Items)-1]
	switch p.typ {
	case "newline":
		if it.Value != nil {
			end := valueEnd(it.Value)
			if len(end) > 0 && end[len(end)-1].Type == "comment" {
				it.Value.End = append(it.Value.End, p.sourceToken())
			} else {
				seq.Items = append(seq.Items, &Item{Start: []*Token{p.sourceToken()}})
			}
		} else {
			it.Start = append(it.Start, p.sourceToken())
		}
		return
	case "space", "comment":
		if it.Value != nil {
			seq.Items = append(seq.Items, &Item{Start: []*Token{p.sourceToken()}})
		} else {
			if p.atIndentedComment(it.Start, seq.Indent) {
				if len(seq.Items) >= 2 {
					prev := seq.Items[len(seq.Items)-2]
					if prev.Value != nil && valueEnd(prev.Value) != nil {
						prev.Value.End = append(prev.Value.End, it.Start...)
						prev.Value.End = append(prev.Value.End, p.sourceToken())
						seq.Items = seq.Items[:len(seq.Items)-1]
						return
					}
				}
			}
			it.Start = append(it.Start, p.sourceToken())
		}
		return
	case "anchor", "tag":
		if it.Value != nil || p.indent <= seq.Indent {
			break
		}
		it.Start = append(it.Start, p.sourceToken())
		return
	case "seq-item-ind":
		if p.indent != seq.Indent {
			break
		}
		if it.Value != nil || includesToken(it.Start, "seq-item-ind") {
			seq.Items = append(seq.Items, &Item{Start: []*Token{p.sourceToken()}})
		} else {
			it.Start = append(it.Start, p.sourceToken())
		}
		return
	}
	if p.indent > seq.Indent {
		bv := p.startBlockValue(seq)
		if bv != nil {
			p.stack = append(p.stack, bv)
			return
		}
	}
	p.pop(nil)
	p.step()
}

func (p *parser) flowCollection(fc *Token) {
	var it *Item
	if len(fc.Items) > 0 {
		it = fc.Items[len(fc.Items)-1]
	}
	if p.typ == "flow-error-end" {
		for {
			p.pop(nil)
			top := p.peek(1)
			if top == nil || top.Type != "flow-collection" {
				break
			}
		}
	} else if len(fc.End) == 0 {
		switch p.typ {
		case "comma", "explicit-key-ind":
			if it == nil || it.Sep != nil {
				fc.Items = append(fc.Items, &Item{Start: []*Token{p.sourceToken()}})
			} else {
				it.Start = append(it.Start, p.sourceToken())
			}
			return
		case "map-value-ind":
			if it == nil || it.Value != nil {
				fc.Items = append(fc.Items, &Item{Start: []*Token{}, Sep: []*Token{p.sourceToken()}})
			} else if it.Sep != nil {
				it.Sep = append(it.Sep, p.sourceToken())
			} else {
				it.Key = nil
				it.Sep = []*Token{p.sourceToken()}
			}
			return
		case "space", "comment", "newline", "anchor", "tag":
			if it == nil || it.Value != nil {
				fc.Items = append(fc.Items, &Item{Start: []*Token{p.sourceToken()}})
			} else if it.Sep != nil {
				it.Sep = append(it.Sep, p.sourceToken())
			} else {
				it.Start = append(it.Start, p.sourceToken())
			}
			return
		case "alias", "scalar", "single-quoted-scalar", "double-quoted-scalar":
			fs := p.flowScalar(p.typ)
			if it == nil || it.Value != nil {
				fc.Items = append(fc.Items, &Item{Start: []*Token{}, Key: fs, Sep: []*Token{}})
			} else if it.Sep != nil {
				p.stack = append(p.stack, fs)
			} else {
				it.Key = fs
				it.Sep = []*Token{}
			}
			return
		case "flow-map-end", "flow-seq-end":
			fc.End = append(fc.End, p.sourceToken())
			return
		}
		bv := p.startBlockValue(fc)
		if bv != nil {
			p.stack = append(p.stack, bv)
		} else {
			p.pop(nil)
			p.step()
		}
	} else {
		parent := p.peek(2)
		if parent.Type == "block-map" &&
			((p.typ == "map-value-ind" && parent.Indent == fc.Indent) ||
				(p.typ == "newline" && parent.Items[len(parent.Items)-1].Sep == nil)) {
			p.pop(nil)
			p.step()
		} else if p.typ == "map-value-ind" && parent.Type != "flow-collection" {
			prev := getPrevProps(parent)
			start := getFirstKeyStartProps(prev)
			fixFlowSeqItems(fc)
			sep := append([]*Token{}, fc.End[1:]...)
			fc.End = fc.End[:1:1]
			sep = append(sep, p.sourceToken())
			m := &Token{Type: "block-map", Offset: fc.Offset, Indent: fc.Indent,
				Items: []*Item{{Start: start, Key: fc, Sep: sep}}}
			p.onKeyLine = true
			p.stack[len(p.stack)-1] = m
		} else {
			p.lineEnd(fc)
		}
	}
}

func (p *parser) flowScalar(typ string) *Token {
	p.newLinesIn(p.source)
	return &Token{Type: typ, Offset: p.offset, Indent: p.indent, Source: p.source}
}

func (p *parser) startBlockValue(parent *Token) *Token {
	switch p.typ {
	case "alias", "scalar", "single-quoted-scalar", "double-quoted-scalar":
		return p.flowScalar(p.typ)
	case "block-scalar-header":
		return &Token{Type: "block-scalar", Offset: p.offset, Indent: p.indent, Props: []*Token{p.sourceToken()}}
	case "flow-map-start", "flow-seq-start":
		return &Token{Type: "flow-collection", Offset: p.offset, Indent: p.indent, FStart: p.sourceToken(), Items: []*Item{}, End: []*Token{}}
	case "seq-item-ind":
		return &Token{Type: "block-seq", Offset: p.offset, Indent: p.indent, Items: []*Item{{Start: []*Token{p.sourceToken()}}}}
	case "explicit-key-ind":
		p.onKeyLine = true
		prev := getPrevProps(parent)
		start := getFirstKeyStartProps(prev)
		start = append(start, p.sourceToken())
		return &Token{Type: "block-map", Offset: p.offset, Indent: p.indent, Items: []*Item{{Start: start, ExplicitKey: true}}}
	case "map-value-ind":
		p.onKeyLine = true
		prev := getPrevProps(parent)
		start := getFirstKeyStartProps(prev)
		return &Token{Type: "block-map", Offset: p.offset, Indent: p.indent, Items: []*Item{{Start: start, Sep: []*Token{p.sourceToken()}}}}
	}
	return nil
}

func (p *parser) atIndentedComment(start []*Token, indent int) bool {
	if p.typ != "comment" {
		return false
	}
	if p.indent <= indent {
		return false
	}
	for _, st := range start {
		if st.Type != "newline" && st.Type != "space" {
			return false
		}
	}
	return true
}

func (p *parser) documentEnd(docEnd *Token) {
	if p.typ != "doc-mode" {
		docEnd.End = append(docEnd.End, p.sourceToken())
		if p.typ == "newline" {
			p.pop(nil)
		}
	}
}

func (p *parser) lineEnd(token *Token) {
	switch p.typ {
	case "comma", "doc-start", "doc-end", "flow-seq-end", "flow-map-end", "map-value-ind":
		p.pop(nil)
		p.step()
	default:
		if p.typ == "newline" {
			p.onKeyLine = false
		}
		token.End = append(token.End, p.sourceToken())
		if p.typ == "newline" {
			p.pop(nil)
		}
	}
}

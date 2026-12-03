// Port of Prettier 3.10.1 src/language-markdown/print/preprocess.js (parser markdown),
// src/language-markdown/utilities.js (splitText, getOrderedListItemInfo, ...),
// src/language-markdown/utilities/get-blockquote-raw-text.js and
// src/utilities/html-whitespace.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package markdown

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	kindNonCJK         = "non-cjk"
	kindCJLetter       = "cj-letter"
	kindKLetter        = "k-letter"
	kindCJKPunctuation = "cjk-punctuation"
)

// isPunctuationUnit is PUNCTUATION_REGEXP.test for one UTF-16 code unit given as a rune
// (an astral rune is a surrogate in JS: no match).
func isPunctuationUnit(r rune) bool {
	if r < 0 || r > 0xFFFF {
		return false
	}
	if r < 0x80 {
		return asciiPunctuation(int(r))
	}
	return r == 0x3000 || r == 0xff5e || inTable(punctPTable, r)
}

// isPunctuationRune is PUNCTUATION_REGEXP.test on a code point (u flag).
func isPunctuationRune(r rune) bool {
	if r < 0x80 {
		return asciiPunctuation(int(r))
	}
	return r == 0x3000 || r == 0xff5e || inTable(punctPTable, r)
}

func isVariationSelector(r rune) bool {
	return (r >= 0xfe00 && r <= 0xfe0f) || (r >= 0xe0100 && r <= 0xe01ef)
}

func isCJK(r rune) bool { return inTable(cjkTable, r) }

func firstUnit(s string) rune {
	if s == "" {
		return -1
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r > 0xFFFF {
		return 0xD800 // a high surrogate
	}
	return r
}

func lastUnit(s string) rune {
	if s == "" {
		return -1
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	if r > 0xFFFF {
		return 0xDC00 // a low surrogate
	}
	return r
}

func isMdWhitespaceByte(c byte) bool { return c == '\t' || c == '\n' || c == ' ' }

// splitText splits text into whitespace and word nodes.
func splitText(text string) []*Node {
	var nodes []*Node
	appendNode := func(n *Node) {
		if len(nodes) > 0 {
			last := nodes[len(nodes)-1]
			if last.Type == "word" {
				isBetween := func(k1, k2 string) bool {
					return (last.Kind == k1 && n.Kind == k2) || (last.Kind == k2 && n.Kind == k1)
				}
				if !isBetween(kindNonCJK, kindCJKPunctuation) && !strings.ContainsRune(last.Value, 0x3000) && !strings.ContainsRune(n.Value, 0x3000) {
					nodes = append(nodes, &Node{Type: "whitespace", Value: ""})
				}
			}
		}
		nodes = append(nodes, n)
	}
	// text.split(/([\t\n ]+)/)
	var tokens []string
	start := 0
	for i := 0; i < len(text); {
		if isMdWhitespaceByte(text[i]) {
			j := i
			for j < len(text) && isMdWhitespaceByte(text[j]) {
				j++
			}
			tokens = append(tokens, text[start:i], text[i:j])
			start = j
			i = j
			continue
		}
		i++
	}
	tokens = append(tokens, text[start:])
	for index, tok := range tokens {
		if index%2 == 1 {
			v := " "
			if strings.Contains(tok, "\n") {
				v = "\n"
			}
			nodes = append(nodes, &Node{Type: "whitespace", Value: v})
			continue
		}
		if (index == 0 || index == len(tokens)-1) && tok == "" {
			continue
		}
		// tok.split(/(CJK VS?)/u)
		var inner []string
		s := 0
		for i := 0; i < len(tok); {
			r, n := utf8.DecodeRuneInString(tok[i:])
			if isCJK(r) {
				j := i + n
				if j < len(tok) {
					r2, n2 := utf8.DecodeRuneInString(tok[j:])
					if isVariationSelector(r2) {
						j += n2
					}
				}
				inner = append(inner, tok[s:i], tok[i:j])
				s = j
				i = j
				continue
			}
			i += n
		}
		inner = append(inner, tok[s:])
		for innerIndex, it := range inner {
			if (innerIndex == 0 || innerIndex == len(inner)-1) && it == "" {
				continue
			}
			if innerIndex%2 == 0 {
				if it != "" {
					appendNode(&Node{Type: "word", Value: it, Kind: kindNonCJK,
						LeadingPunct: isPunctuationUnit(firstUnit(it)), TrailingPunct: isPunctuationUnit(lastUnit(it))})
				}
				continue
			}
			hasPunct, hasK := false, false
			for _, r := range it {
				if isPunctuationRune(r) {
					hasPunct = true
				}
				if inTable(hangulScxTable, r) {
					hasK = true
				}
			}
			if hasPunct {
				appendNode(&Node{Type: "word", Value: it, Kind: kindCJKPunctuation, IsCJ: true, LeadingPunct: true, TrailingPunct: true})
				continue
			}
			if hasK {
				appendNode(&Node{Type: "word", Value: it, Kind: kindKLetter})
				continue
			}
			appendNode(&Node{Type: "word", Value: it, Kind: kindCJLetter, IsCJ: true})
		}
	}
	return nodes
}

var reOrderedListItem = regexp.MustCompile(`^\s*(\d+)(\.|\))(\s*)`)

type orderedInfo struct {
	number        int
	leadingSpaces string
}

func (pr *printer) getOrderedListItemInfo(item *Node) orderedInfo {
	text := pr.text[item.Pos.start.offset:item.Pos.end.offset]
	if len(item.Children) > 0 {
		text = pr.text[item.Pos.start.offset:item.Children[0].Pos.start.offset]
	}
	m := reOrderedListItem.FindStringSubmatch(text)
	if m == nil {
		panic(errParse("ordered list item without a number"))
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		panic(errParse("list number"))
	}
	return orderedInfo{n, m[3]}
}

func isHTMLWhitespace(c byte) bool {
	return c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func htmlTrimStart(s string) string {
	i := 0
	for i < len(s) && isHTMLWhitespace(s[i]) {
		i++
	}
	return s[i:]
}

func htmlTrimEnd(s string) string {
	i := len(s)
	for i > 0 && isHTMLWhitespace(s[i-1]) {
		i--
	}
	return s[:i]
}

// ---- preprocess ----

func walkNodes(n *Node, parents []*Node, fn func(n *Node, index int, parents []*Node)) {
	var rec func(n *Node, index int, parents []*Node)
	rec = func(n *Node, index int, parents []*Node) {
		fn(n, index, parents)
		if len(n.Children) > 0 {
			ps := append([]*Node{n}, parents...)
			for i, c := range n.Children {
				rec(c, i, ps)
			}
		}
	}
	rec(n, -1, parents)
}

func (pr *printer) preprocess(root *Node) error {
	// addRawToText
	walkNodes(root, nil, func(n *Node, _ int, _ []*Node) {
		if n.Type == "text" {
			n.Raw = pr.text[n.Pos.start.offset:n.Pos.end.offset]
			n.HasRaw = true
		}
	})
	// mergeContinuousTexts: a merged text has no `raw`, which makes Prettier throw later.
	merged := false
	walkNodes(root, nil, func(n *Node, _ int, _ []*Node) {
		for i := 1; i < len(n.Children); i++ {
			if n.Children[i-1].Type == "text" && n.Children[i].Type == "text" {
				merged = true
			}
		}
	})
	if merged {
		return unsupported("adjacent text nodes")
	}
	// transformIndentedCodeblock
	walkNodes(root, nil, func(n *Node, _ int, _ []*Node) {
		if n.Type == "code" {
			s := pr.text[n.Pos.start.offset:n.Pos.end.offset]
			s = strings.TrimPrefix(s, "\n")
			n.IsIndented = strings.HasPrefix(s, "    ") || strings.HasPrefix(s, "\t")
		}
	})
	// markOriginalImageAndLinkAlt
	walkNodes(root, nil, func(n *Node, _ int, _ []*Node) {
		if n.Type == "image" || n.Type == "imageReference" {
			n.OriginalAltText = getBracketContent(pr.text, n.Pos.start.offset, n.Pos.end.offset)
		}
	})
	// markAlignedList
	walkNodes(root, nil, func(n *Node, index int, parents []*Node) {
		if n.Type != "list" || len(n.Children) == 0 {
			return
		}
		for _, p := range parents {
			if p.Type == "list" && !p.IsAligned {
				n.IsAligned = false
				return
			}
		}
		if len(parents) > 0 && index+1 < len(parents[0].Children) {
			next := parents[0].Children[index+1]
			if next.Type == "code" && next.IsIndented {
				n.IsAligned = false
				return
			}
		}
		n.IsAligned = pr.isAligned(n)
	})
	pr.splitTextIntoSentences(root)
	return nil
}

func getBracketContent(text string, startOffset, endOffset int) *string {
	first := indexFrom(text, "[", startOffset)
	if first == -1 || first >= endOffset {
		return nil
	}
	depth := 1
	index := first + 1
	for index < endOffset {
		c := text[index]
		if c == '\\' {
			index += 2
			continue
		}
		if c == '[' {
			depth++
		} else if c == ']' {
			depth--
			if depth == 0 {
				s := text[first+1 : index]
				return &s
			}
		}
		index++
	}
	return nil
}

func listItemStart(item *Node) int {
	if len(item.Children) == 0 {
		return -1
	}
	return item.Children[0].Pos.start.column - 1
}

func (pr *printer) isAligned(list *Node) bool {
	if !list.Ordered {
		return true
	}
	first := list.Children[0]
	firstInfo := pr.getOrderedListItemInfo(first)
	if utf16Len(firstInfo.leadingSpaces) > 1 {
		return true
	}
	firstStart := listItemStart(first)
	if firstStart == -1 {
		return false
	}
	if len(list.Children) == 1 {
		return firstStart%pr.o.TabWidth == 0
	}
	second := list.Children[1]
	secondStart := listItemStart(second)
	if firstStart != secondStart {
		return false
	}
	if firstStart%pr.o.TabWidth == 0 {
		return true
	}
	return utf16Len(pr.getOrderedListItemInfo(second).leadingSpaces) > 1
}

func (pr *printer) splitTextIntoSentences(root *Node) {
	canOpen := map[*Node]bool{}
	risky := map[*Node]bool{}
	markAncestors := func(parents []*Node) {
		for _, a := range parents {
			if a.Type == "paragraph" && canOpen[a] {
				risky[a] = true
			}
		}
	}
	walkNodes(root, nil, func(n *Node, _ int, parents []*Node) {
		if n.Type == "wikiLink" {
			markAncestors(parents)
			return
		}
		if n.Type != "text" {
			return
		}
		if strings.Contains(n.Raw, "[[") {
			for _, a := range parents {
				if a.Type == "paragraph" {
					canOpen[a] = true
				}
			}
		}
		if strings.Contains(n.Raw, "]]") {
			markAncestors(parents)
		}
	})
	walkNodes(root, nil, func(n *Node, _ int, parents []*Node) {
		for i, c := range n.Children {
			if c.Type != "text" {
				continue
			}
			ps := append([]*Node{n}, parents...)
			text := c.Raw
			pIdx := -1
			for k, a := range ps {
				if a.Type == "paragraph" || a.Type == "heading" {
					pIdx = k
					break
				}
			}
			var paragraph *Node
			if pIdx != -1 {
				paragraph = ps[pIdx]
				inQuote := false
				for _, a := range ps[pIdx+1:] {
					if a.Type == "blockquote" {
						inQuote = true
					}
				}
				if inQuote {
					text = getBlockquoteRawText(text, c)
				}
				if n.Type == "paragraph" {
					if i == 0 {
						text = htmlTrimStart(text)
					}
					if i == len(n.Children)-1 {
						text = htmlTrimEnd(text)
					}
				}
			}
			if paragraph != nil && risky[paragraph] {
				n.Children[i] = &Node{Type: "text", Pos: c.Pos, Value: text}
				continue
			}
			n.Children[i] = &Node{Type: "sentence", Pos: c.Pos, Children: splitText(text)}
		}
	})
}

func countValueLeadingGreaterThan(line string) int {
	count := 0
	for _, r := range line {
		if r == '>' {
			count++
		} else if r != ' ' && r != '\t' {
			break
		}
	}
	return count
}

// rawBlockquoteMarker matches /[ \t]*(?:>|\\>|&gt;|&GT;|&#0*62;|&#[xX]0*3[eE];)[ \t]*/y at i.
func rawBlockquoteMarker(line string, i int) (int, bool) {
	j := i
	for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	rest := line[j:]
	n := 0
	switch {
	case strings.HasPrefix(rest, ">"):
		n = 1
	case strings.HasPrefix(rest, "\\>"):
		n = 2
	case strings.HasPrefix(rest, "&gt;"), strings.HasPrefix(rest, "&GT;"):
		n = 4
	case strings.HasPrefix(rest, "&#"):
		k := 2
		if k < len(rest) && (rest[k] == 'x' || rest[k] == 'X') {
			k++
			for k < len(rest) && rest[k] == '0' {
				k++
			}
			if strings.HasPrefix(rest[k:], "3e;") || strings.HasPrefix(rest[k:], "3E;") {
				n = k + 3
			}
		} else {
			for k < len(rest) && rest[k] == '0' {
				k++
			}
			if strings.HasPrefix(rest[k:], "62;") {
				n = k + 3
			}
		}
	}
	if n == 0 {
		return 0, false
	}
	j += n
	for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	return j, true
}

func removeBlockquoteMarkers(line string, greaterThanToKeep int) string {
	var idx []int
	last := 0
	for {
		e, ok := rawBlockquoteMarker(line, last)
		if !ok {
			break
		}
		idx = append(idx, last)
		if e == last {
			break
		}
		last = e
	}
	if greaterThanToKeep == 0 {
		return line[last:]
	}
	if greaterThanToKeep > len(idx) {
		// greaterThanIndexes.at(-n) is undefined: line.slice(undefined) is the line.
		return line
	}
	return line[idx[len(idx)-greaterThanToKeep]:]
}

// newLineRegexp: /(?<!\\)(?:\\\\)*(?:&NewLine;|&#0*10;|&#[Xx]0*[Aa];)/g
func countDecodedNewlines(line string) int {
	count := 0
	i := 0
	for i < len(line) {
		if line[i] != '\\' && line[i] != '&' {
			i++
			continue
		}
		// a match starts at i when not preceded by a backslash
		if i > 0 && line[i-1] == '\\' {
			i++
			continue
		}
		j := i
		for j+1 < len(line) && line[j] == '\\' && line[j+1] == '\\' {
			j += 2
		}
		if n := matchNewlineRef(line[j:]); n > 0 {
			count++
			i = j + n
			continue
		}
		i++
	}
	return count
}

func matchNewlineRef(s string) int {
	if strings.HasPrefix(s, "&NewLine;") {
		return 9
	}
	if !strings.HasPrefix(s, "&#") {
		return 0
	}
	k := 2
	if k < len(s) && (s[k] == 'x' || s[k] == 'X') {
		k++
		for k < len(s) && s[k] == '0' {
			k++
		}
		if k+1 < len(s) && (s[k] == 'a' || s[k] == 'A') && s[k+1] == ';' {
			return k + 2
		}
		return 0
	}
	for k < len(s) && s[k] == '0' {
		k++
	}
	if strings.HasPrefix(s[k:], "10;") {
		return k + 3
	}
	return 0
}

func getBlockquoteRawText(text string, n *Node) string {
	rawLines := strings.Split(text, "\n")
	valueLines := strings.Split(n.Value, "\n")
	valueIndex := 0
	for index, rawLine := range rawLines {
		valueLine := ""
		missing := valueIndex >= len(valueLines)
		if !missing {
			valueLine = valueLines[valueIndex]
		}
		valueIndex++
		valueIndex += countDecodedNewlines(rawLine)
		if index == 0 {
			continue
		}
		if missing {
			// countValueLeadingGreaterThan(undefined) throws in Prettier.
			panic(errParse("blockquote raw text: no value line"))
		}
		rawLines[index] = removeBlockquoteMarkers(rawLine, countValueLeadingGreaterThan(valueLine))
	}
	return strings.Join(rawLines, "\n")
}

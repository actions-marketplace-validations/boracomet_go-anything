// Port of Prettier 3.10.1 src/language-yaml/printer-yaml.js, print/block.js,
// print/flow-mapping-sequence.js, print/mapping-item.js, print/misc.js, utilities.js and
// src/utilities/is-previous-line-empty.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package yaml

import (
	"regexp"
	"sort"
	"strings"

	"format_go/port/doc"
	"format_go/port/options"
)

type printer struct {
	text    string
	o       *options.Options
	printed map[int]bool
}

// path is the AstPath: the node, its parent path, and its place in an array if any.
type path struct {
	node     *Node
	parent   *path
	siblings []*Node
	index    int
	allLast  bool // every array index on the stack is the last one (isLastDescendantNode)
}

func (f *path) child(n *Node) *path { return &path{node: n, parent: f, allLast: f.allLast} }

func (f *path) childAt(arr []*Node, i int) *path {
	return &path{node: arr[i], parent: f, siblings: arr, index: i, allLast: f.allLast && i == len(arr)-1}
}

func (f *path) isLast() bool { return f.siblings != nil && f.index == len(f.siblings)-1 }

// parentNode is getParentNode(level): level 0 is the parent.
func (f *path) parentNode(level int) *Node {
	p := f.parent
	for ; level > 0 && p != nil; level-- {
		p = p.parent
	}
	if p == nil {
		return nil
	}
	return p.node
}

func (p *printer) print(f *path) doc.Doc { return p.genericPrint(f) }

func (p *printer) printArr(f *path, arr []*Node) []doc.Doc {
	out := make([]doc.Doc, len(arr))
	for i := range arr {
		out[i] = p.print(f.childAt(arr, i))
	}
	return out
}

func isNodeType(n *Node, types ...string) bool {
	if n == nil {
		return false
	}
	for _, t := range types {
		if n.Type == t {
			return true
		}
	}
	return false
}

func alignWithSpaces(width int, d doc.Doc) doc.Doc { return doc.AlignS(strings.Repeat(" ", width), d) }

func hasLeadingComments(n *Node) bool { return n != nil && len(n.LeadingComments) > 0 }
func hasMiddleComments(n *Node) bool  { return n != nil && len(n.MiddleComments) > 0 }
func hasTrailingComment(n *Node) bool { return n != nil && n.TrailingComment != nil }
func hasEndComments(n *Node) bool     { return n != nil && len(n.EndComments) > 0 }

func hasComments(n *Node) bool {
	return hasLeadingComments(n) || hasMiddleComments(n) || (n != nil && n.IndicatorComment != nil) || hasTrailingComment(n) || hasEndComments(n)
}

func isEmptyNode(n *Node) bool { return len(n.Children) == 0 && !hasComments(n) }

func content(n *Node) *Node {
	if n == nil || len(n.Children) == 0 {
		return nil
	}
	return n.Children[0]
}

func getLastDescendantNode(n *Node) *Node {
	if len(n.Children) > 0 {
		return getLastDescendantNode(n.Children[len(n.Children)-1])
	}
	return n
}

func isBlockValue(n *Node) bool { return isNodeType(n, "blockLiteral", "blockFolded") }

var reTrailingContentWS = regexp.MustCompile(`[ \t]+\n*$`)

func hasTrailingContentWhitespace(n *Node) bool { return reTrailingContentWS.MatchString(n.Value) }

func endsWithBlockWithTrailingWhitespace(n *Node) bool {
	l := getLastDescendantNode(n)
	return isBlockValue(l) && hasTrailingContentWhitespace(l)
}

func isInlineNode(n *Node) bool {
	if n == nil {
		return true
	}
	switch n.Type {
	case "plain", "quoteDouble", "quoteSingle", "alias", "flowMapping", "flowSequence":
		return true
	}
	return false
}

func isLastDescendantNode(f *path) bool {
	switch f.node.Type {
	case "tag", "anchor", "comment":
		return false
	}
	return f.allLast
}

func isPrettierIgnore(c *Node) bool { return jsTrim(c.Value) == "prettier-ignore" }

func hasPrettierIgnore(f *path) bool {
	n := f.node
	if n.Type == "documentBody" {
		head := f.parent.node.Children[0]
		return hasEndComments(head) && isPrettierIgnore(head.EndComments[len(head.EndComments)-1])
	}
	return hasLeadingComments(n) && isPrettierIgnore(n.LeadingComments[len(n.LeadingComments)-1])
}

func shouldPrintEndComments(n *Node) bool {
	return hasEndComments(n) && !isNodeType(n, "documentHead", "documentBody", "flowMapping", "flowSequence")
}

func (p *printer) isNextLineEmpty(n *Node) bool {
	text := p.text
	newlineCount := 0
	i := n.Position.End.Offset - 1
	for i > 0 && i < len(text) && text[i]&0xC0 == 0x80 {
		i--
	}
	if i < 0 {
		i = 0
	}
	for _, r := range text[min(i, len(text)):] {
		if r == '\n' {
			newlineCount++
		}
		if newlineCount == 1 && !isJSSpace(r) {
			return false
		}
		if newlineCount == 2 {
			return true
		}
	}
	return false
}

func (p *printer) printNextEmptyLine(f *path) doc.Doc {
	off := f.node.Position.End.Offset
	if !p.printed[off] {
		p.printed[off] = true
		var parent *Node
		if f.parent != nil {
			parent = f.parent.node
		}
		if p.isNextLineEmpty(f.node) && !shouldPrintEndComments(parent) {
			return doc.Softline
		}
	}
	return ""
}

// isPreviousLineEmpty is src/utilities/is-previous-line-empty.js.
func isPreviousLineEmpty(text string, start int) bool {
	idx := start - 1
	idx = skipSpacesBack(text, idx)
	idx = skipNewlineBack(text, idx)
	idx = skipSpacesBack(text, idx)
	idx2 := skipNewlineBack(text, idx)
	return idx != idx2
}

func skipSpacesBack(text string, i int) int {
	for i >= 0 && i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i--
	}
	return i
}

func skipNewlineBack(text string, i int) int {
	if i < 0 || i >= len(text) {
		return i
	}
	switch text[i] {
	case '\n':
		if i >= 1 && text[i-1] == '\r' {
			return i - 2
		}
		return i - 1
	case '\r':
		return i - 1
	}
	if i >= 2 && (text[i-2:i+1] == "\u2028" || text[i-2:i+1] == "\u2029") {
		return i - 3
	}
	return i
}

func (p *printer) genericPrint(f *path) doc.Doc {
	node := f.node
	var parts []doc.Doc
	if node.Type != "mappingValue" && hasLeadingComments(node) {
		parts = append(parts, []doc.Doc{doc.Join(doc.Hardline, p.printArr(f, node.LeadingComments)), doc.Hardline})
	}
	var props []*Node
	if node.Tag != nil {
		props = append(props, node.Tag)
	}
	if node.Anchor != nil {
		props = append(props, node.Anchor)
	}
	if len(props) > 1 {
		sort.SliceStable(props, func(i, j int) bool { return props[i].Position.Start.Offset < props[j].Position.Start.Offset })
	}
	for i, pr := range props {
		if i > 0 {
			parts = append(parts, " ")
		}
		parts = append(parts, p.print(f.child(pr)))
	}
	var nextEmptyLine doc.Doc = ""
	if isNodeType(node, "mapping", "sequence", "comment", "directive", "mappingItem", "sequenceItem") && !isLastDescendantNode(f) {
		nextEmptyLine = p.printNextEmptyLine(f)
	}
	if len(props) > 0 {
		if isNodeType(node, "sequence", "mapping") && !hasMiddleComments(node) {
			parts = append(parts, doc.Hardline)
		} else {
			parts = append(parts, " ")
		}
	}
	if hasMiddleComments(node) {
		var first doc.Doc = ""
		if len(node.MiddleComments) != 1 {
			first = doc.Hardline
		}
		parts = append(parts, []doc.Doc{first, doc.Join(doc.Hardline, p.printArr(f, node.MiddleComments)), doc.Hardline})
	}
	if hasPrettierIgnore(f) {
		parts = append(parts, doc.ReplaceEndOfLine(jsTrimEnd(p.text[node.Position.Start.Offset:node.Position.End.Offset]), nil))
	} else {
		parts = append(parts, doc.GroupB(p.printNode(f)))
	}
	if hasTrailingComment(node) && !isNodeType(node, "document", "documentHead") {
		var sp doc.Doc = " "
		if node.Type == "mappingValue" && content(node) == nil {
			sp = ""
		}
		var bp doc.Doc = doc.BreakParent
		if f.parent != nil && f.parent.node.Type == "mappingKey" && isNodeType(f.parentNode(2), "mapping") && isInlineNode(node) {
			bp = ""
		}
		parts = append(parts, doc.LineSuffixB([]doc.Doc{sp, bp, p.print(f.child(node.TrailingComment))}))
	}
	if shouldPrintEndComments(node) {
		w := 0
		if node.Type == "sequenceItem" {
			w = 2
		}
		var first doc.Doc = doc.Hardline
		if endsWithBlockWithTrailingWhitespace(node) {
			first = doc.MarkAsRoot(doc.Literalline)
		}
		ecs := make([]doc.Doc, len(node.EndComments))
		for i, ec := range node.EndComments {
			var pre doc.Doc = ""
			if isPreviousLineEmpty(p.text, ec.Position.Start.Offset) {
				pre = doc.Hardline
			}
			ecs[i] = []doc.Doc{pre, p.print(f.childAt(node.EndComments, i))}
		}
		parts = append(parts, alignWithSpaces(w, []doc.Doc{first, doc.Join(doc.Hardline, ecs)}))
	}
	if isNodeType(node, "mappingItem", "sequenceItem") && !f.isLast() && endsWithBlockWithTrailingWhitespace(node) {
		parts = append(parts, doc.MarkAsRoot(doc.Literalline))
	}
	parts = append(parts, nextEmptyLine)
	return parts
}

func (p *printer) shouldPrintDocumentEndMarker(document *Node, isLast bool, next *Node) bool {
	if document.DocumentEndMarker {
		return true
	}
	if hasTrailingComment(document) {
		return true
	}
	if isLast {
		return false
	}
	head := next.Children[0]
	return len(head.Children) > 0 || hasEndComments(head)
}

func (p *printer) printNode(f *path) doc.Doc {
	node := f.node
	switch node.Type {
	case "root":
		last := getLastDescendantNode(node)
		lastBlockUsesKeep := isBlockValue(last) && last.Chomping == "keep"
		lastBlockPrintsTrailingLine := lastBlockUsesKeep || (isBlockValue(last) && hasTrailingContentWhitespace(last))
		shouldPrintHardline := !lastBlockPrintsTrailingLine
		var parts []doc.Doc
		lastEndMarker := false
		prevTrailing := false
		for i, document := range node.Children {
			df := f.childAt(node.Children, i)
			isFirst, isLast := i == 0, i == len(node.Children)-1
			if !isFirst && !prevTrailing {
				parts = append(parts, doc.Hardline)
			}
			parts = append(parts, p.print(df))
			dl := getLastDescendantNode(document)
			blockTrailing := isBlockValue(dl) && (hasTrailingContentWhitespace(dl) || (isLast && dl.Chomping == "keep"))
			if blockTrailing && !isLast {
				parts = append(parts, doc.Literalline)
			}
			var next *Node
			if !isLast {
				next = node.Children[i+1]
			}
			endMarker := p.shouldPrintDocumentEndMarker(document, isLast, next)
			lastEndMarker = endMarker
			if endMarker {
				if !blockTrailing {
					parts = append(parts, doc.Hardline)
				}
				parts = append(parts, "...")
				if hasTrailingComment(document) {
					parts = append(parts, " ", p.print(df.child(document.TrailingComment)))
				}
			}
			prevTrailing = blockTrailing && !endMarker
		}
		if shouldPrintHardline || (lastEndMarker && !lastBlockUsesKeep) {
			parts = append(parts, doc.Hardline)
		}
		return parts
	case "document":
		head, body := node.Children[0], node.Children[1]
		var parts []doc.Doc
		if node.DirectivesEndMarker || len(head.Children) > 0 || hasEndComments(head) || hasTrailingComment(head) {
			if len(head.Children) > 0 || len(head.EndComments) > 0 {
				parts = append(parts, p.print(f.child(head)))
			}
			if hasTrailingComment(head) {
				hf := f.child(head)
				parts = append(parts, []doc.Doc{"---", " ", p.print(hf.child(head.TrailingComment))})
			} else {
				parts = append(parts, "---")
			}
		}
		if len(body.Children) > 0 || hasEndComments(body) {
			parts = append(parts, p.print(f.child(body)))
		}
		return doc.Join(doc.Hardline, parts)
	case "documentHead":
		all := append(p.printArr(f, node.Children), p.printArr(f, node.EndComments)...)
		return doc.Join(doc.Hardline, all)
	case "documentBody":
		var sep doc.Doc = ""
		if len(node.Children) > 0 && len(node.EndComments) > 0 {
			last := getLastDescendantNode(node)
			if isBlockValue(last) {
				if last.Chomping != "keep" {
					sep = []doc.Doc{doc.Hardline, doc.Hardline}
				}
			} else {
				lastChild := node.Children[len(node.Children)-1]
				preserve := isNodeType(lastChild, "mapping") && isPreviousLineEmpty(p.text, node.EndComments[0].Position.Start.Offset)
				if preserve {
					p.printed[lastChild.Position.End.Offset] = true
					sep = []doc.Doc{doc.Hardline, doc.Hardline}
				} else {
					sep = doc.Hardline
				}
			}
		}
		return []doc.Doc{doc.Join(doc.Hardline, p.printArr(f, node.Children)), sep, doc.Join(doc.Hardline, p.printArr(f, node.EndComments))}
	case "directive":
		words := append([]doc.Doc{node.Value}, toDocs(node.Parameters)...)
		return []doc.Doc{"%", doc.Join(" ", words)}
	case "comment":
		return []doc.Doc{"#", node.Value}
	case "alias":
		return []doc.Doc{"*", node.Value}
	case "tag":
		return p.text[node.Position.Start.Offset:node.Position.End.Offset]
	case "anchor":
		return []doc.Doc{"&", node.Value}
	case "plain":
		return p.printFlowScalarContent(node.Type, p.text[node.Position.Start.Offset:node.Position.End.Offset])
	case "quoteDouble", "quoteSingle":
		raw := p.text[node.Position.Start.Offset+1 : node.Position.End.Offset-1]
		if (node.Type == "quoteSingle" && strings.Contains(raw, "\\")) || (node.Type == "quoteDouble" && reBackslashNotQuote.MatchString(raw)) {
			q := "\""
			if node.Type == "quoteSingle" {
				q = "'"
			}
			return []doc.Doc{q, p.printFlowScalarContent(node.Type, raw), q}
		}
		if strings.Contains(raw, "\"") {
			s := raw
			if node.Type == "quoteDouble" {
				s = strings.ReplaceAll(strings.ReplaceAll(raw, "\\\"", "\""), "'", "''")
			}
			return []doc.Doc{"'", p.printFlowScalarContent(node.Type, s), "'"}
		}
		if strings.Contains(raw, "'") {
			s := raw
			if node.Type == "quoteSingle" {
				s = strings.ReplaceAll(raw, "''", "'")
			}
			return []doc.Doc{"\"", p.printFlowScalarContent(node.Type, s), "\""}
		}
		q := "\""
		if p.o.SingleQuote {
			q = "'"
		}
		return []doc.Doc{q, p.printFlowScalarContent(node.Type, raw), q}
	case "blockFolded", "blockLiteral":
		return p.printBlock(f)
	case "mapping", "sequence":
		out := make([]doc.Doc, len(node.Children))
		for i, ch := range node.Children {
			cf := f.childAt(node.Children, i)
			var hl doc.Doc = ""
			if !cf.isLast() && !endsWithBlockWithTrailingWhitespace(ch) {
				hl = doc.Hardline
			}
			out[i] = []doc.Doc{p.print(cf), hl}
		}
		return out
	case "sequenceItem":
		var c doc.Doc = ""
		if cn := content(node); cn != nil {
			c = p.print(f.child(cn))
		}
		return []doc.Doc{"- ", alignWithSpaces(2, c)}
	case "mappingKey", "mappingValue":
		if cn := content(node); cn != nil {
			return p.print(f.child(cn))
		}
		return ""
	case "mappingItem", "flowMappingItem":
		return p.printMappingItem(f)
	case "flowMapping", "flowSequence":
		return p.printFlowMapping(f)
	case "flowSequenceItem":
		return p.print(f.child(content(node)))
	}
	fail("Unexpected node type %s", node.Type)
	return nil
}

var reBackslashNotQuote = regexp.MustCompile(`\\[^"]`)

func toDocs(ss []string) []doc.Doc {
	out := make([]doc.Doc, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func fillWords(words []string) doc.Doc { return doc.FillB(doc.Join(doc.LineD, toDocs(words))) }

func (p *printer) printFlowScalarContent(nodeType, text string) doc.Doc {
	lines := p.getFlowScalarLineContents(nodeType, text)
	docs := make([]doc.Doc, len(lines))
	for i, words := range lines {
		docs[i] = fillWords(words)
	}
	return doc.Join(doc.Hardline, docs)
}

// splitWithSingleSpace is text.split(/(?<!^| ) (?! |$)/).
func splitWithSingleSpace(text string) []string {
	if text == "" {
		return nil
	}
	var out []string
	last := 0
	for i := 0; i < len(text); i++ {
		if text[i] == ' ' && i > 0 && text[i-1] != ' ' && i+1 < len(text) && text[i+1] != ' ' {
			out = append(out, text[last:i])
			last = i + 1
		}
	}
	return append(out, text[last:])
}

func (p *printer) getFlowScalarLineContents(nodeType, text string) [][]string {
	split := strings.Split(text, "\n")
	raw := make([]string, len(split))
	for i, l := range split {
		switch {
		case i == 0 && i == len(split)-1:
			raw[i] = l
		case i != 0 && i != len(split)-1:
			raw[i] = jsTrim(l)
		case i == 0:
			raw[i] = jsTrimEnd(l)
		default:
			raw[i] = jsTrimStart(l)
		}
	}
	if p.o.ProseWrap == "preserve" {
		out := make([][]string, len(raw))
		for i, l := range raw {
			if l != "" {
				out[i] = []string{l}
			} else {
				out[i] = []string{}
			}
		}
		return out
	}
	var lines [][]string
	for i, l := range raw {
		words := splitWithSingleSpace(l)
		if i > 0 && len(raw[i-1]) > 0 && len(words) > 0 && !(nodeType == "quoteDouble" && strings.HasSuffix(lastWord(lines), "\\")) {
			lines[len(lines)-1] = append(append([]string{}, lines[len(lines)-1]...), words...)
		} else {
			lines = append(lines, words)
		}
	}
	if p.o.ProseWrap == "never" {
		for i, w := range lines {
			lines[i] = []string{strings.Join(w, " ")}
		}
	}
	return lines
}

func lastWord(lines [][]string) string {
	if len(lines) == 0 {
		return ""
	}
	l := lines[len(lines)-1]
	if len(l) == 0 {
		fail("lines.at(-1).at(-1) is undefined")
	}
	return l[len(l)-1]
}

func (p *printer) getBlockValueLineContents(node *Node, parentIndent int, isLastDescendant bool) [][]string {
	text := ""
	if node.Position.Start.Line != node.Position.End.Line {
		s := p.text[node.Position.Start.Offset:node.Position.End.Offset]
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			fail("block value without a newline")
		}
		text = s[i+1:]
	}
	if text == "" {
		return [][]string{}
	}
	var leadingSpaceCount int
	if node.Indent == -1 {
		leadingSpaceCount = 1 << 30
		lineStart := true
		for i := 0; i < len(text); i++ {
			if lineStart {
				j := i
				for j < len(text) && text[j] == ' ' {
					j++
				}
				if j < len(text) && text[j] != '\n' && text[j] != '\r' {
					leadingSpaceCount = j - i
					break
				}
			}
			lineStart = text[i] == '\n' || text[i] == '\r' ||
				(i >= 2 && (text[i-2:i+1] == " " || text[i-2:i+1] == " "))
		}
	} else {
		leadingSpaceCount = node.Indent - 1 + parentIndent
	}
	rawLines := strings.Split(text, "\n")
	for i, l := range rawLines {
		rawLines[i] = jsSliceFrom(l, leadingSpaceCount)
	}
	removeTrailing := func(lc [][]string) [][]string {
		if node.Chomping == "keep" {
			if strings.HasSuffix(text, "\n") && len(lc[len(lc)-1]) == 0 {
				return lc[:len(lc)-1]
			}
			return lc
		}
		n := 0
		for i := len(lc) - 1; i >= 0; i-- {
			if len(lc[i]) == 0 {
				n++
			} else {
				break
			}
		}
		if n == 0 {
			return lc
		}
		if n >= 2 && !isLastDescendant {
			return lc[:len(lc)-(n-1)]
		}
		return lc[:len(lc)-n]
	}
	if p.o.ProseWrap == "preserve" || node.Type == "blockLiteral" {
		out := make([][]string, len(rawLines))
		for i, l := range rawLines {
			if l != "" {
				out[i] = []string{l}
			} else {
				out[i] = []string{}
			}
		}
		return removeTrailing(out)
	}
	var lines [][]string
	for i, l := range rawLines {
		words := splitWithSingleSpace(l)
		if i > 0 && len(words) > 0 && len(rawLines[i-1]) > 0 && !startsWithJSSpace(words[0]) {
			lastStr := strings.Join(lines[len(lines)-1], ",")
			if !(startsWithJSSpace(lastStr) || endsWithJSSpace(lastStr)) {
				lines[len(lines)-1] = append(append([]string{}, lines[len(lines)-1]...), words...)
				continue
			}
		}
		lines = append(lines, words)
	}
	for i, orig := range lines {
		var words []string
		for _, w := range orig {
			if len(words) > 0 && endsWithJSSpace(words[len(words)-1]) {
				words[len(words)-1] += " " + w
			} else {
				words = append(words, w)
			}
		}
		if words == nil {
			words = []string{}
		}
		lines[i] = words
	}
	if p.o.ProseWrap == "never" {
		for i, w := range lines {
			if len(w) != 0 {
				lines[i] = []string{strings.Join(w, " ")}
			}
		}
	}
	return removeTrailing(lines)
}

func (p *printer) printBlock(f *path) doc.Doc {
	node := f.node
	parentIndent := 0
	for a := f.parent; a != nil; a = a.parent {
		if a.node.Type == "sequence" || a.node.Type == "mapping" {
			parentIndent++
		}
	}
	isLastDescendant := isLastDescendantNode(f)
	parts := []doc.Doc{"|"}
	if node.Type == "blockFolded" {
		parts[0] = ">"
	}
	if node.Indent != -1 {
		parts = append(parts, itoa(node.Indent))
	}
	if node.Chomping != "clip" {
		if node.Chomping == "keep" {
			parts = append(parts, "+")
		} else {
			parts = append(parts, "-")
		}
	}
	if node.IndicatorComment != nil {
		parts = append(parts, " ", p.print(f.child(node.IndicatorComment)))
	}
	lineContents := p.getBlockValueLineContents(node, parentIndent, isLastDescendant)
	var cp []doc.Doc
	for i, words := range lineContents {
		if i == 0 {
			cp = append(cp, doc.Hardline)
		}
		cp = append(cp, fillWords(words))
		if i != len(lineContents)-1 {
			if len(words) == 0 {
				cp = append(cp, doc.Hardline)
			} else {
				cp = append(cp, doc.MarkAsRoot(doc.Literalline))
			}
		} else if isLastDescendant && (node.Chomping == "keep" || hasTrailingContentWhitespace(node)) {
			if len(words) == 0 {
				cp = append(cp, doc.DedentToRoot(doc.Hardline))
			} else {
				cp = append(cp, doc.DedentToRoot(doc.Literalline))
			}
		} else if len(words) == 0 && hasTrailingContentWhitespace(node) {
			cp = append(cp, doc.Trim)
		}
	}
	if node.Indent == -1 {
		parts = append(parts, doc.Dedent(alignWithSpaces(p.o.TabWidth, cp)))
	} else {
		parts = append(parts, doc.DedentToRoot(alignWithSpaces(node.Indent-1+parentIndent, cp)))
	}
	return parts
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func (p *printer) printFlowMapping(f *path) doc.Doc {
	node := f.node
	isMapping := node.Type == "flowMapping"
	open, closeM := "[", "]"
	if isMapping {
		open, closeM = "{", "}"
	}
	var bracketSpacing doc.Doc = doc.Softline
	if isMapping && len(node.Children) > 0 && p.o.BracketSpacing {
		bracketSpacing = doc.LineD
	}
	isLastItemEmptyMappingItem := false
	if len(node.Children) > 0 {
		last := node.Children[len(node.Children)-1]
		isLastItemEmptyMappingItem = last.Type == "flowMappingItem" && isEmptyNode(last.Children[0]) && isEmptyNode(last.Children[1])
	}
	children := make([]doc.Doc, len(node.Children))
	for i, ch := range node.Children {
		cf := f.childAt(node.Children, i)
		printed := p.print(cf)
		if cf.isLast() {
			children[i] = []doc.Doc{printed, ""}
			continue
		}
		next := node.Children[i+1]
		var nel doc.Doc = ""
		if ch.Position.Start.Line != next.Position.Start.Line {
			nel = p.printNextEmptyLine(cf)
		}
		children[i] = []doc.Doc{printed, []doc.Doc{",", doc.LineD, nel}}
	}
	var tc doc.Doc = doc.IfBreakB(",", "")
	if p.o.TrailingComma == "none" {
		tc = ""
	}
	var ec doc.Doc = ""
	if hasEndComments(node) {
		ec = []doc.Doc{doc.Hardline, doc.Join(doc.Hardline, p.printArr(f, node.EndComments))}
	}
	var closeSpacing doc.Doc = bracketSpacing
	if isLastItemEmptyMappingItem {
		closeSpacing = ""
	}
	return []doc.Doc{open, alignWithSpaces(p.o.TabWidth, []doc.Doc{bracketSpacing, children, tc, ec}), closeSpacing, closeM}
}

var reBackslashEOL = regexp.MustCompile(`(?m)\\$`)

func (p *printer) isAbsolutelyPrintedAsSingleLineNode(n *Node) bool {
	if n == nil {
		return true
	}
	switch n.Type {
	case "plain", "quoteSingle", "quoteDouble":
	case "alias":
		return true
	default:
		return false
	}
	if p.o.ProseWrap == "preserve" {
		return n.Position.Start.Line == n.Position.End.Line
	}
	if reBackslashEOL.MatchString(p.text[n.Position.Start.Offset:n.Position.End.Offset]) {
		return false
	}
	switch p.o.ProseWrap {
	case "never":
		return !strings.Contains(n.Value, "\n")
	case "always":
		return !strings.ContainsAny(n.Value, "\n ")
	}
	return false
}

func isSingleLineNode(n *Node) bool {
	if n == nil {
		return true
	}
	switch n.Type {
	case "plain", "quoteDouble", "quoteSingle":
		return n.Position.Start.Line == n.Position.End.Line
	case "alias":
		return true
	}
	return false
}

func (p *printer) printMappingItem(f *path) doc.Doc {
	node := f.node
	parent := f.parent.node
	key, value := node.Children[0], node.Children[1]
	isEmptyKey := isEmptyNode(key)
	isEmptyValue := isEmptyNode(value)
	if isEmptyKey && isEmptyValue {
		return ": "
	}
	keyContent, valueContent := content(key), content(value)
	printedKey := p.print(f.child(key))
	var spaceBeforeColon doc.Doc = ""
	if keyContent != nil && keyContent.Type == "alias" {
		spaceBeforeColon = " "
	}
	if isEmptyValue {
		if node.Type == "flowMappingItem" && parent.Type == "flowMapping" {
			return printedKey
		}
		if node.Type == "mappingItem" && p.isAbsolutelyPrintedAsSingleLineNode(keyContent) && !hasTrailingComment(keyContent) &&
			(parent.Tag == nil || parent.Tag.Value != "tag:yaml.org,2002:set") {
			return []doc.Doc{printedKey, spaceBeforeColon, ":"}
		}
		return []doc.Doc{"? ", alignWithSpaces(2, printedKey)}
	}
	vf := f.child(value)
	printedValue := p.print(vf)
	if isEmptyKey {
		return []doc.Doc{": ", alignWithSpaces(2, printedValue)}
	}
	if hasLeadingComments(value) || !isInlineNode(keyContent) {
		parts := []doc.Doc{"? ", alignWithSpaces(2, printedKey), doc.Hardline}
		for i := range value.LeadingComments {
			parts = append(parts, []doc.Doc{p.print(vf.childAt(value.LeadingComments, i)), doc.Hardline})
		}
		return append(parts, ": ", alignWithSpaces(2, printedValue))
	}
	if isSingleLineNode(keyContent) && !hasLeadingComments(keyContent) && !hasMiddleComments(keyContent) &&
		!hasTrailingComment(keyContent) && !hasEndComments(key) && !hasLeadingComments(valueContent) &&
		!hasMiddleComments(valueContent) && !hasEndComments(value) &&
		p.isAbsolutelyPrintedAsSingleLineNode(valueContent) && p.isAbsolutelyPrintedAsSingleLineNode(keyContent) {
		return []doc.Doc{printedKey, spaceBeforeColon, ": ", printedValue}
	}
	groupID := doc.NewID("mappingKey")
	groupedKey := doc.GroupB([]doc.Doc{doc.IfBreakB("? ", ""), doc.GroupOpts(alignWithSpaces(2, printedKey), false, groupID)})
	explicitValue := []doc.Doc{doc.Hardline, ": ", alignWithSpaces(2, printedValue)}
	implicit := []doc.Doc{spaceBeforeColon, ":"}
	switch {
	case hasEndComments(value) && valueContent != nil && isNodeType(valueContent, "flowMapping", "flowSequence") && len(valueContent.Children) == 0:
		implicit = append(implicit, " ")
	case hasLeadingComments(valueContent) ||
		(hasEndComments(value) && valueContent != nil && !isNodeType(valueContent, "mapping", "sequence")) ||
		(parent.Type == "mapping" && hasTrailingComment(keyContent) && isInlineNode(valueContent)) ||
		(isNodeType(valueContent, "mapping", "sequence") && valueContent.Tag == nil && valueContent.Anchor == nil):
		implicit = append(implicit, doc.Hardline)
	case valueContent != nil:
		implicit = append(implicit, doc.LineD)
	case hasTrailingComment(value):
		implicit = append(implicit, " ")
	}
	implicit = append(implicit, printedValue)
	implicitValue := alignWithSpaces(p.o.TabWidth, implicit)
	if p.isAbsolutelyPrintedAsSingleLineNode(keyContent) && !hasLeadingComments(keyContent) && !hasMiddleComments(keyContent) &&
		!hasTrailingComment(keyContent) && !hasEndComments(key) {
		return doc.ConditionalGroup([]doc.Doc{[]doc.Doc{printedKey, implicitValue}}, false)
	}
	return doc.ConditionalGroup([]doc.Doc{[]doc.Doc{groupedKey, doc.IfBreakID(explicitValue, implicitValue, groupID)}}, false)
}

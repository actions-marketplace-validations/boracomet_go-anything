// This file ports postcss-selector-parser 2.2.3 dist/tokenize.js and dist/parser.js (lossless
// mode, as Prettier 3.10.1 runs it), with the selector node classes reduced to the fields
// Prettier reads.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// postcss-selector-parser is MIT licensed, Copyright (c) Ben Briggs (LICENSE-postcss-selector-parser).

package css

import (
	"regexp"
	"strings"
)

type stok struct {
	t, v string
	// [2], [3], [4], [5], [6] as numbers; -1 when absent
	f [5]int
}

type selectorError struct{ msg string }

func throwSel(msg string) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := &selectorError{msg}
	panic(err)
}

func selectorTokenize(css string) []*stok {
	var tokens []*stok
	length := len(css)
	offset := -1
	line := 1
	pos := 0
	at := func(i int) int {
		if i < 0 || i >= length {
			return -1
		}
		return int(css[i])
	}
	push5 := func(t, v string, a, b, c int) {
		tokens = append(tokens, &stok{t: t, v: v, f: [5]int{a, b, c, -1, -1}})
	}
	push7 := func(t, v string, a, b, c, d, e int) {
		tokens = append(tokens, &stok{t: t, v: v, f: [5]int{a, b, c, d, e}})
	}
	for pos < length {
		code := at(pos)
		if code == '\n' {
			offset = pos
			line++
		}
		switch code {
		case '\n', ' ', '\t', '\r', '\f':
			next := pos
			for {
				next++
				code = at(next)
				if code == '\n' {
					offset = next
					line++
				}
				if !(code == ' ' || code == '\n' || code == '\t' || code == '\r' || code == '\f') {
					break
				}
			}
			push5("space", css[pos:next], line, pos-offset, pos)
			pos = next - 1
		case '+', '>', '~', '|':
			next := pos
			for {
				next++
				code = at(next)
				if !(code == '+' || code == '>' || code == '~' || code == '|') {
					break
				}
			}
			push5("combinator", css[pos:next], line, pos-offset, pos)
			pos = next - 1
		case '*', '&', ',', '[', ']', ':', ';', '(', ')':
			ch := string(rune(code))
			push5(ch, ch, line, pos-offset, pos)
		case '\'', '"':
			quote := byte(code)
			next := pos
			for {
				escaped := false
				idx := strings.IndexByte(css[next+1:], quote)
				if idx == -1 {
					throwSel("Unclosed quote")
				}
				next = next + 1 + idx
				escapePos := next
				for at(escapePos-1) == '\\' {
					escapePos--
					escaped = !escaped
				}
				if !escaped {
					break
				}
			}
			push7("string", css[pos:next+1], line, pos-offset, line, next-offset, pos)
			pos = next
		case '@':
			next := length - 1
			for i := pos + 1; i < length; i++ {
				c := css[i]
				if c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '{' || c == '(' || c == ')' || c == '\'' || c == '"' || c == '\\' || c == ';' || c == '/' {
					next = i - 1
					break
				}
			}
			push7("at-word", css[pos:next+1], line, pos-offset, line, next-offset, pos)
			pos = next
		case '\\':
			next := pos
			escape := true
			for at(next+1) == '\\' {
				next++
				escape = !escape
			}
			c := at(next + 1)
			if escape && c != '/' && c != ' ' && c != '\n' && c != '\t' && c != '\r' && c != '\f' {
				next++
			}
			push7("word", css[pos:min(next+1, length)], line, pos-offset, line, next-offset, pos)
			pos = next
		default:
			if code == '/' && at(pos+1) == '*' {
				idx := -1
				if pos+2 <= length {
					idx = strings.Index(css[pos+2:], "*/")
				}
				if idx == -1 {
					throwSel("Unclosed comment")
				}
				next := pos + 2 + idx + 1
				content := css[pos : next+1]
				lines := strings.Split(content, "\n")
				last := len(lines) - 1
				var nextLine, nextOffset int
				if last > 0 {
					nextLine = line + last
					nextOffset = next - len(lines[last])
				} else {
					nextLine = line
					nextOffset = offset
				}
				push7("comment", content, line, pos-offset, nextLine, next-nextOffset, pos)
				offset = nextOffset
				line = nextLine
				pos = next
			} else {
				next := length - 1
				for i := pos + 1; i < length; i++ {
					c := css[i]
					if c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '(' || c == ')' || c == '*' || c == ':' || c == ';' || c == '@' || c == '!' || c == '&' || c == '\'' || c == '"' || c == '+' || c == '|' || c == '~' || c == '>' || c == ',' || c == '[' || c == ']' || c == '\\' || (c == '/' && i+1 < length && css[i+1] == '*') {
						next = i - 1
						break
					}
				}
				push7("word", css[pos:next+1], line, pos-offset, line, next-offset, pos)
				pos = next
			}
		}
		pos++
	}
	return tokens
}

type sParser struct {
	tokens   []*stok
	position int
	root     *node
	current  *node
	spaces   string
}

func newSelNode(typ string) *node {
	n := &node{typ: typ, srcStart: -1, srcEnd: -1}
	switch typ {
	case "root", "selector", "pseudo":
		n.hasNodes = true
		n.nodes = []*node{}
	}
	return n
}

func (p *sParser) tok(i int) *stok {
	if i < 0 || i >= len(p.tokens) {
		return nil
	}
	return p.tokens[i]
}
func (p *sParser) curr() *stok  { return p.tok(p.position) }
func (p *sParser) nextT() *stok { return p.tok(p.position + 1) }
func (p *sParser) prevT() *stok { return p.tok(p.position - 1) }

func must(t *stok) *stok {
	if t == nil {
		throwSel("TypeError: undefined token")
	}
	return t
}

func appendSel(parent, child *node) {
	child.parent = parent
	parent.nodes = append(parent.nodes, child)
}

// selectorParse runs `new Parser({css})`; it panics with *selectorError on failure.
func selectorParse(css string) *node {
	p := &sParser{tokens: selectorTokenize(css)}
	p.root = newSelNode("root")
	sel := newSelNode("selector")
	appendSel(p.root, sel)
	p.current = sel
	for p.position < len(p.tokens) {
		p.parse(true)
	}
	return p.root
}

func (p *sParser) newNode(n *node, namespace string, nsTrue bool) {
	if namespace != "" || nsTrue {
		n.hasNS = true
		n.namespace = namespace
		n.nsTrue = nsTrue
	}
	if p.spaces != "" {
		n.spacesBefore = p.spaces
		p.spaces = ""
	}
	appendSel(p.current, n)
}

func (p *sParser) parse(throwOnParen bool) {
	switch p.curr().t {
	case "space":
		p.space()
	case "comment":
		t := p.curr()
		n := newSelNode("comment")
		n.value = t.v
		n.sourceIndex, n.hasSourceIndex = t.f[4], true
		p.newNode(n, "", false)
		p.position++
	case "(":
		p.parentheses()
	case ")":
		if throwOnParen {
			throwSel("Expected opening parenthesis.")
		}
	case "[":
		p.attribute()
	case "]":
		throwSel("Expected opening square bracket.")
	case "at-word", "word":
		p.word("", false)
	case ":":
		p.pseudo()
	case ";":
		throwSel("Expected a backslash preceding the semicolon.")
	case ",":
		p.comma()
	case "*":
		p.universal("", false)
	case "&":
		t := p.curr()
		n := newSelNode("nesting")
		n.value = t.v
		p.newNode(n, "", false)
		p.position++
	case "combinator":
		p.combinator()
	case "string":
		t := p.curr()
		n := newSelNode("string")
		n.value = t.v
		p.newNode(n, "", false)
		p.position++
	}
}

var reAttrSplit = regexp.MustCompile(`((?:[*~^$|]?=))([\s\S]*)`)

func (p *sParser) attribute() {
	str := ""
	p.position++
	for p.position < len(p.tokens) && p.curr().t != "]" {
		str += p.tokens[p.position].v
		p.position++
	}
	if p.position == len(p.tokens) && !strings.Contains(str, "]") {
		throwSel("Expected a closing square bracket.")
	}
	// str.split(/((?:[*~^$|]?=))([^]*)/): parts[0], operator, value
	var part0, op, val string
	hasOp := false
	if m := reAttrSplit.FindStringSubmatchIndex(str); m != nil {
		part0 = str[:m[0]]
		op = str[m[2]:m[3]]
		val = str[m[4]:m[5]]
		hasOp = true
	} else {
		part0 = str
	}
	n := newSelNode("attribute")
	n.operator, n.hasOperator = op, hasOp
	if hasOp {
		n.value, n.hasValue = val, true
	}
	// namespace = parts[0].split(/(\|)/g)
	if i := strings.IndexByte(part0, '|'); i >= 0 {
		ns := strings.Split(part0, "|")
		// split with capture: [a, "|", b, "|", c...]; namespace[2] is the text after the first |
		n.attribute = ns[1]
		if ns[0] == "" {
			n.hasNS, n.nsTrue = true, true
		} else {
			n.hasNS, n.namespace = true, ns[0]
		}
	} else {
		n.attribute = part0
	}
	if hasOp && val != "" {
		// insensitive = parts[2].split(/(\s+i\s*?)$/)
		v0, ins := val, ""
		if m := reInsensitive.FindStringSubmatchIndex(val); m != nil {
			v0 = val[:m[0]]
			ins = val[m[2]:m[3]]
		}
		trimmed := jsTrim(v0)
		n.value = v0
		if ins != "" {
			n.insensitive = true
			n.raws.insensitive = ins
		}
		n.quoted = trimmed != "" && (trimmed[0] == '\'' || trimmed[0] == '"')
	}
	p.newNode(n, "", false)
	p.position++
}

var reInsensitive = regexp.MustCompile(`(\s+i\s*?)$`)

func (p *sParser) combinator() {
	if p.curr().v == "|" {
		p.namespace()
		return
	}
	n := newSelNode("combinator")
	n.value = ""
	for p.position < len(p.tokens) && p.curr() != nil && (p.curr().t == "space" || p.curr().t == "combinator") {
		nx := p.nextT()
		pv := p.prevT()
		if nx != nil && nx.t == "combinator" {
			n.spacesBefore = p.curr().v
		} else if pv != nil && pv.t == "combinator" {
			n.spacesAfter = p.curr().v
		} else if p.curr().t == "combinator" {
			n.value = p.curr().v
		} else if p.curr().t == "space" {
			n.value = p.curr().v
		}
		p.position++
	}
	p.newNode(n, "", false)
}

func (p *sParser) comma() {
	if p.position == len(p.tokens)-1 {
		p.root.trailingComma = true
		p.position++
		return
	}
	sel := newSelNode("selector")
	appendSel(p.current.parent, sel)
	p.current = sel
	p.position++
}

func (p *sParser) namespace() {
	before := ""
	if pv := p.prevT(); pv != nil {
		before = pv.v
	}
	nsTrue := before == ""
	nx := must(p.nextT())
	if nx.t == "word" {
		p.position++
		p.word(before, nsTrue)
	} else if nx.t == "*" {
		p.position++
		p.universal(before, nsTrue)
	}
}

func (p *sParser) parentheses() {
	last := p.current.last()
	if last != nil && last.typ == "pseudo" {
		sel := newSelNode("selector")
		cache := p.current
		appendSel(last, sel)
		p.current = sel
		balanced := 1
		p.position++
		for p.position < len(p.tokens) && balanced != 0 {
			if p.curr().t == "(" {
				balanced++
			}
			if p.curr().t == ")" {
				balanced--
			}
			if balanced != 0 {
				p.parse(false)
			} else {
				p.position++
			}
		}
		if balanced != 0 {
			throwSel("Expected closing parenthesis.")
		}
		p.current = cache
	} else {
		if last == nil {
			throwSel("TypeError: last is undefined")
		}
		balanced := 1
		p.position++
		last.value += "("
		for p.position < len(p.tokens) && balanced != 0 {
			if p.curr().t == "(" {
				balanced++
			}
			if p.curr().t == ")" {
				balanced--
			}
			last.value += p.curr().v
			p.position++
		}
		if balanced != 0 {
			throwSel("Expected closing parenthesis.")
		}
	}
}

func (p *sParser) pseudo() {
	pseudoStr := ""
	for p.curr() != nil && p.curr().t == ":" {
		pseudoStr += p.curr().v
		p.position++
	}
	if p.curr() == nil {
		throwSel("Expected pseudo-class or pseudo-element")
	}
	if p.curr().t == "word" {
		p.splitWord("", false, func(first string, length int) {
			pseudoStr += first
			n := newSelNode("pseudo")
			n.value = pseudoStr
			p.newNode(n, "", false)
			if length > 1 && p.nextT() != nil && p.nextT().t == "(" {
				throwSel("Misplaced parenthesis.")
			}
		})
	} else {
		throwSel("Unexpected \"" + p.curr().t + "\" found.")
	}
}

func (p *sParser) space() {
	t := p.curr()
	pv := p.prevT()
	nx := p.nextT()
	if p.position == 0 || pv.t == "," || pv.t == "(" {
		p.spaces = t.v
		p.position++
	} else if p.position == len(p.tokens)-1 || nx.t == "," || nx.t == ")" {
		last := p.current.last()
		if last == nil {
			throwSel("TypeError: last is undefined")
		}
		last.spacesAfter = t.v
		p.position++
	} else {
		p.combinator()
	}
}

func (p *sParser) universal(namespace string, nsTrue bool) {
	nx := p.nextT()
	if nx != nil && nx.v == "|" {
		p.position++
		p.namespace()
		return
	}
	n := newSelNode("universal")
	n.value = p.curr().v
	p.newNode(n, namespace, nsTrue)
	p.position++
}

func (p *sParser) splitWord(namespace string, nsTrue bool, firstCallback func(string, int)) {
	nextToken := p.nextT()
	word := p.curr().v
	for nextToken != nil && nextToken.t == "word" {
		p.position++
		current := p.curr().v
		word += current
		if strings.LastIndex(current, "\\") == len(current)-1 {
			nx := p.nextT()
			if nx != nil && nx.t == "space" {
				word += nx.v
				p.position++
			}
		}
		nextToken = p.nextT()
	}
	var hasClass, hasID []int
	for i := 0; i < len(word); i++ {
		if word[i] == '.' {
			hasClass = append(hasClass, i)
		}
		if word[i] == '#' && !(i+1 < len(word) && word[i+1] == '{') {
			hasID = append(hasID, i)
		}
	}
	set := map[int]bool{0: true}
	for _, i := range hasClass {
		set[i] = true
	}
	for _, i := range hasID {
		set[i] = true
	}
	indices := []int{0}
	for i := 1; i < len(word); i++ {
		if set[i] {
			indices = append(indices, i)
		}
	}
	isClass := map[int]bool{}
	for _, i := range hasClass {
		isClass[i] = true
	}
	isID := map[int]bool{}
	for _, i := range hasID {
		isID[i] = true
	}
	for i, ind := range indices {
		index := len(word)
		if i+1 < len(indices) && indices[i+1] != 0 {
			index = indices[i+1]
		}
		value := word[ind:index]
		if i == 0 && firstCallback != nil {
			firstCallback(value, len(indices))
			continue
		}
		var n *node
		if isClass[ind] {
			n = newSelNode("class")
			n.value = value[1:]
		} else if isID[ind] {
			n = newSelNode("id")
			n.value = value[1:]
		} else {
			n = newSelNode("tag")
			n.value = value
		}
		p.newNode(n, namespace, nsTrue)
	}
	p.position++
}

func (p *sParser) word(namespace string, nsTrue bool) {
	nx := p.nextT()
	if nx != nil && nx.v == "|" {
		p.position++
		p.namespace()
		return
	}
	p.splitWord(namespace, nsTrue, nil)
}

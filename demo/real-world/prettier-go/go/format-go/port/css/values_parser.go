// This file ports postcss-values-parser 2.0.1 lib/tokenize.js and lib/parser.js (with the
// node classes of lib/*.js reduced to the fields Prettier reads), as Prettier 3.10.1 bundles
// it (`node.constructor.name === 'Word'` replaced by `node.type === 'word'`), run with
// {loose: true}.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// postcss-values-parser is MIT licensed, Copyright (c) Andrew Powell (LICENSE-postcss-values-parser).

package css

import (
	"regexp"
	"strings"
)

// vtok is a values-parser token: [type, value, line, col, endLine, endCol, pos].
type vtok struct {
	t, v   string
	l1, c1 int
	l2, c2 int
	pos    int
	c2NaN  bool
}

type valueError struct{ msg string }

func throwValue(msg string) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := &valueError{msg}
	panic(err)
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isUnicodeRangeChar(b byte) bool {
	return (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') || (b >= '0' && b <= '9') || b == '?' || b == '-'
}

func valueWordEnd(css string, from int, num bool) int {
	for i := from; i < len(css); i++ {
		switch css[i] {
		case ' ', '\n', '\t', '\r', '(', ')', '{', '}', '*', ':', ';', '@', '!', '&', '\'', '"', '+', '|', '~', '>', ',', '[', ']', '\\':
			return i
		case '-':
			if num {
				return i
			}
		case '/':
			if num {
				return i
			}
			if i+1 < len(css) && css[i+1] == '*' {
				return i
			}
		}
	}
	return -1
}

func valuesTokenize(css string, loose bool) []*vtok {
	var tokens []*vtok
	length := len(css)
	offset := -1
	line := 1
	pos := 0
	parentCount := 0
	isURLArg := false
	next := 0
	nextUndefined := true
	at := func(i int) int {
		if i < 0 || i >= length {
			return -1
		}
		return int(css[i])
	}
	push := func(t, v string, l1, c1, l2, c2, p int) {
		tokens = append(tokens, &vtok{t: t, v: v, l1: l1, c1: c1, l2: l2, c2: c2, pos: p})
	}
	for pos < length {
		code := at(pos)
		if code == '\n' {
			offset = pos
			line++
		}
		switch code {
		case '\n', ' ', '\t', '\r', '\f':
			next = pos
			nextUndefined = false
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
			push("space", css[pos:next], line, pos-offset, line, next-offset, pos)
			pos = next - 1
		case ':':
			next = pos + 1
			nextUndefined = false
			push("colon", css[pos:next], line, pos-offset, line, next-offset, pos)
			pos = next - 1
		case ',':
			next = pos + 1
			nextUndefined = false
			push("comma", css[pos:next], line, pos-offset, line, next-offset, pos)
			pos = next - 1
		case '{', '}', '(', ')':
			if code == '(' {
				parentCount++
				isURLArg = !isURLArg && parentCount == 1 && len(tokens) > 0 &&
					tokens[len(tokens)-1].t == "word" && tokens[len(tokens)-1].v == "url"
			} else if code == ')' {
				parentCount--
				isURLArg = isURLArg && parentCount > 0
			}
			ch := string(rune(code))
			tokens = append(tokens, &vtok{t: ch, v: ch, l1: line, c1: pos - offset, l2: line, c2: next - offset, c2NaN: nextUndefined, pos: pos})
		case '\'', '"':
			quote := byte(code)
			next = pos
			nextUndefined = false
			for {
				escaped := false
				idx := strings.IndexByte(css[next+1:], quote)
				if idx == -1 {
					throwValue("Unclosed quote")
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
			push("string", css[pos:next+1], line, pos-offset, line, next-offset, pos)
			pos = next
		case '@':
			m := -1
			for i := pos + 1; i < length; i++ {
				switch css[i] {
				case ' ', '\n', '\t', '\r', '{', '(', ')', '\'', '"', '\\', ';', ',', '/':
					m = i
				}
				if m >= 0 {
					break
				}
			}
			if m == -1 {
				next = length - 1
			} else {
				next = m - 1
			}
			nextUndefined = false
			push("atword", css[pos:next+1], line, pos-offset, line, next-offset, pos)
			pos = next
		case '\\':
			next = pos
			nextUndefined = false
			push("word", css[pos:next+1], line, pos-offset, line, next-offset, pos)
			pos = next
		case '+', '-', '*':
			next = pos + 1
			nextUndefined = false
			if code == '-' && at(pos+1) == '-' {
				next++
				push("word", css[pos:next], line, pos-offset, line, next-offset, pos)
				pos = next - 1
				break
			}
			push("operator", css[pos:next], line, pos-offset, line, next-offset, pos)
			pos = next - 1
		default:
			if code == '/' && (at(pos+1) == '*' || (loose && !isURLArg && at(pos+1) == '/')) {
				isStandard := at(pos+1) == '*'
				if isStandard {
					idx := -1
					if pos+2 <= length {
						idx = strings.Index(css[pos+2:], "*/")
					}
					if idx == -1 {
						throwValue("Unclosed comment")
					}
					next = pos + 2 + idx + 1
				} else {
					nl := -1
					if pos+2 <= length {
						nl = strings.IndexByte(css[pos+2:], '\n')
					}
					if nl != -1 {
						next = pos + 2 + nl - 1
					} else {
						next = length
					}
				}
				nextUndefined = false
				end := min(next+1, length)
				content := css[pos:end]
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
				push("comment", content, line, pos-offset, nextLine, next-nextOffset, pos)
				offset = nextOffset
				line = nextLine
				pos = next
			} else if code == '#' && !(pos+1 < length && isAlphaNum(css[pos+1])) {
				next = pos + 1
				nextUndefined = false
				push("#", css[pos:next], line, pos-offset, line, next-offset, pos)
				pos = next - 1
			} else if (code == 'u' || code == 'U') && at(pos+1) == '+' {
				next = pos + 2
				for {
					next++
					if !(next < length && isUnicodeRangeChar(css[next])) {
						break
					}
				}
				nextUndefined = false
				push("unicoderange", css[pos:min(next, length)], line, pos-offset, line, next-offset, pos)
				pos = next - 1
			} else if code == '/' {
				next = pos + 1
				nextUndefined = false
				push("operator", css[pos:next], line, pos-offset, line, next-offset, pos)
				pos = next - 1
			} else {
				num := code >= '0' && code <= '9'
				m := valueWordEnd(css, pos+1, num)
				if m == -1 {
					next = length - 1
				} else {
					next = m - 1
				}
				if num || code == '.' {
					nc := at(next)
					nc1 := at(next + 1)
					nc2 := at(next + 2)
					if (nc == 'e' || nc == 'E') && (nc1 == '-' || nc1 == '+') && (nc2 >= '0' && nc2 <= '9') {
						m2 := valueWordEnd(css, next+2, true)
						if m2 == -1 {
							next = length - 1
						} else {
							next = m2 - 1
						}
					}
				}
				nextUndefined = false
				push("word", css[pos:next+1], line, pos-offset, line, next-offset, pos)
				pos = next
			}
		}
		pos++
	}
	return tokens
}

type vParser struct {
	tokens   []*vtok
	position int
	root     *node
	current  *node
	cache    []*node
	spaces   string
}

func newValueNode(typ string) *node {
	n := &node{typ: typ, hasRaws: true, srcStart: -1, srcEnd: -1}
	n.raws.hasBefore, n.raws.hasAfter = true, true
	switch typ {
	case "root", "value", "func", "atword":
		n.hasNodes = true
		n.nodes = []*node{}
	}
	if typ == "func" {
		n.unbalanced = -1
	}
	return n
}

func (p *vParser) tok(i int) *vtok {
	if i < 0 || i >= len(p.tokens) {
		return nil
	}
	return p.tokens[i]
}

func (p *vParser) curr() *vtok  { return p.tok(p.position) }
func (p *vParser) nextT() *vtok { return p.tok(p.position + 1) }

func mustTok(t *vtok) *vtok {
	if t == nil {
		throwValue("TypeError: undefined token")
	}
	return t
}

func setVSource(n *node, sl, sc, el, ec, idx int) {
	n.lcStart = &lineCol{sl, sc}
	n.lcEnd = &lineCol{el, ec}
	n.sourceIndex = idx
	n.hasSourceIndex = true
	n.hasSource = true
}

// valuesParse parses with loose: true and returns the Root, or a *valueError panic.
func valuesParse(input string) *node {
	p := &vParser{tokens: valuesTokenize(input, true)}
	p.root = newValueNode("root")
	v := newValueNode("value")
	v.parent = p.root
	p.root.nodes = append(p.root.nodes, v)
	p.current = v
	for p.position < len(p.tokens) {
		p.parseTokens()
	}
	last := p.current.last()
	if last == nil && p.spaces != "" {
		p.current.raws.before += p.spaces
	} else if p.spaces != "" {
		last.raws.after += p.spaces
	}
	p.spaces = ""
	return p.root
}

func (p *vParser) newNode(n *node) {
	if p.spaces != "" {
		n.raws.before += p.spaces
		p.spaces = ""
	}
	n.parent = p.current
	p.current.nodes = append(p.current.nodes, n)
}

func (p *vParser) parseTokens() {
	t := p.curr()
	switch t.t {
	case "space":
		p.space()
	case "colon", "comma":
		n := newValueNode(t.t)
		n.value, n.hasValue = t.v, true
		setVSource(n, t.l1, t.c1, t.l2, t.c2, t.pos)
		p.newNode(n)
		p.position++
	case "comment":
		p.comment()
	case "(":
		p.parenOpen()
	case ")":
		p.parenClose()
	case "operator":
		p.operator()
	case "string":
		p.string()
	case "unicoderange":
		n := newValueNode("unicode-range")
		n.value, n.hasValue = t.v, true
		setVSource(n, t.l1, t.c1, t.l2, t.c2, t.pos)
		p.newNode(n)
		p.position++
	default:
		p.splitWord()
	}
}

func (p *vParser) space() {
	t := p.curr()
	nx := p.nextT()
	if p.position == len(p.tokens)-1 || (nx != nil && (nx.t == "," || nx.t == ")")) {
		last := p.current.last()
		if last == nil {
			throwValue("TypeError: last is undefined")
		}
		last.raws.after += t.v
		p.position++
	} else {
		p.spaces = t.v
		p.position++
	}
}

func (p *vParser) comment() {
	t := p.curr()
	inline := false
	value := t.v
	value = strings.ReplaceAll(value, "/*", "\x00")
	value = strings.ReplaceAll(value, "*/", "\x00")
	value = strings.ReplaceAll(value, "\x00", "")
	if strings.HasPrefix(value, "//") {
		value = value[2:]
		inline = true
	}
	n := newValueNode("comment")
	n.value, n.hasValue = value, true
	n.inline = inline
	setVSource(n, t.l1, t.c1, t.l2, t.c2, t.pos)
	p.newNode(n)
	p.position++
}

func (p *vParser) operator() {
	t := p.curr()
	ch := t.v
	if ch == "+" || ch == "-" {
		cond := len(p.current.nodes) == 0
		if !cond {
			last := p.current.last()
			cond = last != nil && last.typ == "operator"
		}
		if cond && mustTok(p.nextT()).t == "word" {
			p.splitWord()
			return
		}
	}
	n := newValueNode("operator")
	n.value, n.hasValue = t.v, true
	// sourceIndex is token[4] (the line) in postcss-values-parser 2.0.1.
	setVSource(n, t.l1, t.c1, t.l1, t.c1, t.l2)
	p.position++
	p.newNode(n)
}

func (p *vParser) parenOpen() {
	unbalanced := 1
	pos := p.position + 1
	t := p.curr()
	for pos < len(p.tokens) && unbalanced != 0 {
		tk := p.tokens[pos]
		if tk.t == "(" {
			unbalanced++
		}
		if tk.t == ")" {
			unbalanced--
		}
		pos++
	}
	if unbalanced != 0 {
		throwValue("Expected closing parenthesis")
	}
	last := p.current.last()
	if last != nil && last.typ == "func" && last.unbalanced < 0 {
		last.unbalanced = 0
		p.current = last
	}
	p.current.unbalanced++
	n := newValueNode("paren")
	n.value, n.hasValue = t.v, true
	setVSource(n, t.l1, t.c1, t.l2, t.c2, t.pos)
	p.newNode(n)
	p.position++
}

func (p *vParser) parenClose() {
	t := p.curr()
	n := newValueNode("paren")
	n.value, n.hasValue = t.v, true
	setVSource(n, t.l1, t.c1, t.l2, t.c2, t.pos)
	p.newNode(n)
	p.position++
	if p.position >= len(p.tokens)-1 && p.current.unbalanced == 0 {
		return
	}
	p.current.unbalanced--
	if p.current.unbalanced < 0 {
		throwValue("Expected opening parenthesis")
	}
	if p.current.unbalanced == 0 && len(p.cache) > 0 {
		p.current = p.cache[len(p.cache)-1]
		p.cache = p.cache[:len(p.cache)-1]
	}
}

func (p *vParser) string() {
	t := p.curr()
	value := t.v
	quoted := value != "" && (value[0] == '"' || value[0] == '\'')
	quote := ""
	if quoted {
		quote = value[:1]
		value = value[1 : len(value)-1]
	}
	n := newValueNode("string")
	n.value, n.hasValue = value, true
	n.quoted = quoted
	n.raws.quote = quote
	setVSource(n, t.l1, t.c1, t.l2, t.c2, t.pos)
	p.newNode(n)
	p.position++
}

var (
	reVNumber   = regexp.MustCompile(`^[\+\-]?((\d+(\.\d*)?)|(\.\d+))([eE][\+\-]?\d+)?`)
	reVHex      = regexp.MustCompile(`^#(.+)`)
	reVColor    = regexp.MustCompile(`(?i)^#([0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	reVNoFollow = regexp.MustCompile(`(?i)^[\#\{\}]`)
	reVHashWord = regexp.MustCompile(`(?i)^\#([a-z0-9]+)`)
)

// rNoFollow is /^(?!\#([a-z0-9]+))[\#\{\}]/gi.test(word).
func vNoFollow(word string) bool {
	return reVNoFollow.MatchString(word) && !reVHashWord.MatchString(word)
}

func (p *vParser) splitWord() {
	nextToken := p.nextT()
	word := p.curr().v
	if !vNoFollow(word) {
		for nextToken != nil && nextToken.t == "word" {
			p.position++
			word += p.curr().v
			nextToken = p.nextT()
		}
	}
	var hasAt []int
	for i := 0; i < len(word); i++ {
		if word[i] == '@' {
			hasAt = append(hasAt, i)
		}
	}
	indices := []int{0}
	for _, a := range hasAt {
		if a != 0 {
			indices = append(indices, a)
		}
	}
	cur := p.curr()
	isAt := map[int]bool{}
	for _, a := range hasAt {
		isAt[a] = true
	}
	for i, ind := range indices {
		index := len(word)
		if i+1 < len(indices) && indices[i+1] != 0 {
			index = indices[i+1]
		}
		value := word[ind:index]
		var n *node
		if isAt[ind] {
			n = newValueNode("atword")
			n.value = value[1:]
		} else if reVNumber.MatchString(cur.v) {
			unit := reVNumber.ReplaceAllString(value, "")
			if !reVNumber.MatchString(value) {
				unit = value
			}
			n = newValueNode("number")
			n.value = strings.Replace(value, unit, "", 1)
			n.unit = unit
		} else {
			if nextToken != nil && nextToken.t == "(" {
				n = newValueNode("func")
				p.cache = append(p.cache, p.current)
			} else {
				n = newValueNode("word")
				n.isHex = reVHex.MatchString(value)
				n.isColor = reVColor.MatchString(value)
			}
			n.value = value
		}
		n.hasValue = true
		setVSource(n, cur.l1, cur.c1+ind, cur.l2, cur.c1+(index-1), cur.pos+ind)
		p.newNode(n)
	}
	p.position++
}

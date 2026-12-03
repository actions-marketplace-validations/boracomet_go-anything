// Port of yaml 2.9.1 dist/parse/lexer.js and the token types of dist/parse/cst.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// yaml is ISC licensed, Copyright Eemeli Aro (LICENSE-yaml).
//
// Offsets are byte offsets into the text (the original counts UTF-16 units); every test the
// lexer makes is on ASCII characters, so the token boundaries are the same.

package yaml

import "strings"

const (
	cstBOM      = "\uFEFF"
	cstDocument = "\x02"
	cstFlowEnd  = "\x18"
	cstScalar   = "\x1f"
)

func isEmptyCh(c int) bool {
	switch c {
	case -1, ' ', '\n', '\r', '\t':
		return true
	}
	return false
}

func isHexDigit(c int) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func isTagChar(c int) bool {
	if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
		return true
	}
	return c >= 0 && c < 128 && strings.IndexByte("-#;/?:@&=+$_.!~*'()", byte(c)) >= 0
}

func isFlowIndicator(c int) bool {
	switch c {
	case ',', '[', ']', '{', '}':
		return true
	}
	return false
}

func isNotAnchorChar(c int) bool {
	switch c {
	case -1, ' ', ',', '[', ']', '{', '}', '\n', '\r', '\t':
		return true
	}
	return false
}

// indexFrom is String.prototype.indexOf(sub, from).
func indexFrom(s string, sub byte, from int) int {
	if from < 0 {
		from = 0
	}
	if from >= len(s) {
		return -1
	}
	i := strings.IndexByte(s[from:], sub)
	if i < 0 {
		return -1
	}
	return i + from
}

func at(s string, i int) int {
	if i < 0 || i >= len(s) {
		return -1
	}
	return int(s[i])
}

type lexer struct {
	buf               string
	pos               int
	blockScalarIndent int
	blockScalarKeep   bool
	flowKey           bool
	flowLevel         int
	indentNext        int
	indentValue       int
	out               []string
}

// lex is Lexer.lex(source) on the whole input (incomplete = false).
func lex(src string) []string {
	l := &lexer{buf: src, blockScalarIndent: -1}
	next := "stream"
	for next != "" && l.pos+1 <= len(l.buf) {
		next = l.parseNext(next)
	}
	return l.out
}

func (l *lexer) emit(s string) { l.out = append(l.out, s) }

func (l *lexer) ch(i int) int { return at(l.buf, i) }

func (l *lexer) charAt(n int) int { return l.ch(l.pos + n) }

func (l *lexer) substr(from, n int) string {
	if from >= len(l.buf) || n <= 0 {
		return ""
	}
	end := from + n
	if end > len(l.buf) {
		end = len(l.buf)
	}
	return l.buf[from:end]
}

func (l *lexer) atLineEnd() bool {
	i := l.pos
	c := l.ch(i)
	for c == ' ' || c == '\t' {
		i++
		c = l.ch(i)
	}
	if c == -1 || c == '#' || c == '\n' {
		return true
	}
	if c == '\r' {
		return l.ch(i+1) == '\n'
	}
	return false
}

func (l *lexer) continueScalar(offset int) int {
	c := l.ch(offset)
	if l.indentNext > 0 {
		indent := 0
		for c == ' ' {
			indent++
			c = l.ch(indent + offset)
		}
		if c == '\r' {
			next := l.ch(indent + offset + 1)
			if next == '\n' {
				return offset + indent + 1
			}
		}
		if c == '\n' || indent >= l.indentNext {
			return offset + indent
		}
		return -1
	}
	if c == '-' || c == '.' {
		dt := l.substr(offset, 3)
		if (dt == "---" || dt == "...") && isEmptyCh(l.ch(offset+3)) {
			return -1
		}
	}
	return offset
}

func (l *lexer) getLine() string {
	end := indexFrom(l.buf, '\n', l.pos)
	if end == -1 {
		if l.pos >= len(l.buf) {
			return ""
		}
		return l.buf[l.pos:]
	}
	if l.ch(end-1) == '\r' {
		end--
	}
	// substring swaps its arguments when end < start
	a, b := l.pos, end
	if b < a {
		a, b = b, a
	}
	if a > len(l.buf) {
		return ""
	}
	return l.buf[a:b]
}

func (l *lexer) peek(n int) string { return l.substr(l.pos, n) }

func (l *lexer) parseNext(next string) string {
	switch next {
	case "stream":
		return l.parseStream()
	case "line-start":
		return l.parseLineStart()
	case "block-start":
		return l.parseBlockStart()
	case "doc":
		return l.parseDocument()
	case "flow":
		return l.parseFlowCollection()
	case "quoted-scalar":
		return l.parseQuotedScalar()
	case "block-scalar":
		return l.parseBlockScalar()
	case "plain-scalar":
		return l.parsePlainScalar()
	}
	return ""
}

func (l *lexer) parseStream() string {
	line := l.getLine()
	if strings.HasPrefix(line, cstBOM) {
		l.pushCount(len(cstBOM))
		line = line[len(cstBOM):]
	}
	if at(line, 0) == '%' {
		dirEnd := len(line)
		cs := strings.IndexByte(line, '#')
		for cs != -1 {
			c := at(line, cs-1)
			if c == ' ' || c == '\t' {
				dirEnd = cs - 1
				break
			}
			cs = indexFrom(line, '#', cs+1)
		}
		for {
			c := at(line, dirEnd-1)
			if c == ' ' || c == '\t' {
				dirEnd--
			} else {
				break
			}
		}
		n := l.pushCount(dirEnd) + l.pushSpaces(true)
		l.pushCount(len(line) - n) // possible comment
		// this.pushNewline() is called without yield* in the original: it does nothing
		return "stream"
	}
	if l.atLineEnd() {
		sp := l.pushSpaces(true)
		l.pushCount(len(line) - sp)
		l.pushNewline()
		return "stream"
	}
	l.emit(cstDocument)
	return l.parseLineStart()
}

func (l *lexer) parseLineStart() string {
	c := l.charAt(0)
	if c == '-' || c == '.' {
		s := l.peek(3)
		if (s == "---" || s == "...") && isEmptyCh(l.charAt(3)) {
			l.pushCount(3)
			l.indentValue = 0
			l.indentNext = 0
			if s == "---" {
				return "doc"
			}
			return "stream"
		}
	}
	l.indentValue = l.pushSpaces(false)
	if l.indentNext > l.indentValue && !isEmptyCh(l.charAt(1)) {
		l.indentNext = l.indentValue
	}
	return l.parseBlockStart()
}

func (l *lexer) parseBlockStart() string {
	ch0, ch1 := l.charAt(0), l.charAt(1)
	if (ch0 == '-' || ch0 == '?' || ch0 == ':') && isEmptyCh(ch1) {
		n := l.pushCount(1) + l.pushSpaces(true)
		l.indentNext = l.indentValue + 1
		l.indentValue += n
		return "block-start"
	}
	return "doc"
}

func (l *lexer) parseDocument() string {
	l.pushSpaces(true)
	line := l.getLine()
	n := l.pushIndicators()
	switch at(line, n) {
	case '#':
		l.pushCount(len(line) - n)
		l.pushNewline()
		return l.parseLineStart()
	case -1:
		l.pushNewline()
		return l.parseLineStart()
	case '{', '[':
		l.pushCount(1)
		l.flowKey = false
		l.flowLevel = 1
		return "flow"
	case '}', ']':
		l.pushCount(1)
		return "doc"
	case '*':
		l.pushUntil(isNotAnchorChar)
		return "doc"
	case '"', '\'':
		return l.parseQuotedScalar()
	case '|', '>':
		n += l.parseBlockScalarHeader()
		n += l.pushSpaces(true)
		l.pushCount(len(line) - n)
		l.pushNewline()
		return l.parseBlockScalar()
	}
	return l.parsePlainScalar()
}

func (l *lexer) parseFlowCollection() string {
	indent := -1
	for {
		nl := l.pushNewline()
		sp := 0
		if nl > 0 {
			sp = l.pushSpaces(false)
			l.indentValue = sp
			indent = sp
		}
		sp += l.pushSpaces(true)
		if nl+sp <= 0 {
			break
		}
	}
	line := l.getLine()
	if (indent != -1 && indent < l.indentNext && at(line, 0) != '#') ||
		(indent == 0 && (strings.HasPrefix(line, "---") || strings.HasPrefix(line, "...")) && isEmptyCh(at(line, 3))) {
		atFlowEndMarker := indent == l.indentNext-1 && l.flowLevel == 1 && (at(line, 0) == ']' || at(line, 0) == '}')
		if !atFlowEndMarker {
			l.flowLevel = 0
			l.emit(cstFlowEnd)
			return l.parseLineStart()
		}
	}
	n := 0
	for at(line, n) == ',' {
		n += l.pushCount(1)
		n += l.pushSpaces(true)
		l.flowKey = false
	}
	n += l.pushIndicators()
	switch at(line, n) {
	case -1:
		return "flow"
	case '#':
		l.pushCount(len(line) - n)
		return "flow"
	case '{', '[':
		l.pushCount(1)
		l.flowKey = false
		l.flowLevel++
		return "flow"
	case '}', ']':
		l.pushCount(1)
		l.flowKey = true
		l.flowLevel--
		if l.flowLevel != 0 {
			return "flow"
		}
		return "doc"
	case '*':
		l.pushUntil(isNotAnchorChar)
		return "flow"
	case '"', '\'':
		l.flowKey = true
		return l.parseQuotedScalar()
	case ':':
		next := l.charAt(1)
		if l.flowKey || isEmptyCh(next) || next == ',' {
			l.flowKey = false
			l.pushCount(1)
			l.pushSpaces(true)
			return "flow"
		}
	}
	l.flowKey = false
	return l.parsePlainScalar()
}

func (l *lexer) parseQuotedScalar() string {
	quote := byte(l.charAt(0))
	end := indexFrom(l.buf, quote, l.pos+1)
	if quote == '\'' {
		for end != -1 && l.ch(end+1) == '\'' {
			end = indexFrom(l.buf, '\'', end+2)
		}
	} else {
		for end != -1 {
			n := 0
			for l.ch(end-1-n) == '\\' {
				n++
			}
			if n%2 == 0 {
				break
			}
			end = indexFrom(l.buf, '"', end+1)
		}
	}
	qb := ""
	if end > 0 {
		qb = l.buf[:end]
	}
	nl := indexFrom(qb, '\n', l.pos)
	if nl != -1 {
		for nl != -1 {
			cs := l.continueScalar(nl + 1)
			if cs == -1 {
				break
			}
			nl = indexFrom(qb, '\n', cs)
		}
		if nl != -1 {
			if at(qb, nl-1) == '\r' {
				end = nl - 2
			} else {
				end = nl - 1
			}
		}
	}
	if end == -1 {
		end = len(l.buf)
	}
	l.pushToIndex(end+1, false)
	if l.flowLevel != 0 {
		return "flow"
	}
	return "doc"
}

func (l *lexer) parseBlockScalarHeader() int {
	l.blockScalarIndent = -1
	l.blockScalarKeep = false
	i := l.pos
	for {
		i++
		c := l.ch(i)
		if c == '+' {
			l.blockScalarKeep = true
		} else if c > '0' && c <= '9' {
			l.blockScalarIndent = c - '0' - 1
		} else if c != '-' {
			break
		}
	}
	return l.pushUntil(func(c int) bool { return isEmptyCh(c) || c == '#' })
}

func (l *lexer) parseBlockScalar() string {
	nl := l.pos - 1
	indent := 0
	c := -1
loop:
	for i := l.pos; ; i++ {
		c = l.ch(i)
		if c == -1 {
			break
		}
		switch c {
		case ' ':
			indent++
		case '\n':
			nl = i
			indent = 0
		case '\r':
			if l.ch(i+1) == '\n' {
				continue
			}
			break loop
		default:
			break loop
		}
	}
	if indent >= l.indentNext {
		if l.blockScalarIndent == -1 {
			l.indentNext = indent
		} else {
			base := l.indentNext
			if base == 0 {
				base = 1
			}
			l.indentNext = l.blockScalarIndent + base
		}
		for {
			cs := l.continueScalar(nl + 1)
			if cs == -1 {
				break
			}
			nl = indexFrom(l.buf, '\n', cs)
			if nl == -1 {
				break
			}
		}
		if nl == -1 {
			nl = len(l.buf)
		}
	}
	i := nl + 1
	c = l.ch(i)
	for c == ' ' {
		i++
		c = l.ch(i)
	}
	if c == '\t' {
		for c == '\t' || c == ' ' || c == '\r' || c == '\n' {
			i++
			c = l.ch(i)
		}
		nl = i - 1
	} else if !l.blockScalarKeep {
		for {
			i := nl - 1
			c := l.ch(i)
			if c == '\r' {
				i--
				c = l.ch(i)
			}
			lastChar := i
			for c == ' ' {
				i--
				c = l.ch(i)
			}
			if c == '\n' && i >= l.pos && i+1+indent > lastChar {
				nl = i
			} else {
				break
			}
		}
	}
	l.emit(cstScalar)
	l.pushToIndex(nl+1, true)
	return l.parseLineStart()
}

func (l *lexer) parsePlainScalar() string {
	inFlow := l.flowLevel > 0
	end := l.pos - 1
	i := l.pos - 1
	c := -1
	for {
		i++
		c = l.ch(i)
		if c == -1 {
			break
		}
		if c == ':' {
			next := l.ch(i + 1)
			if isEmptyCh(next) || (inFlow && isFlowIndicator(next)) {
				break
			}
			end = i
		} else if isEmptyCh(c) {
			next := l.ch(i + 1)
			if c == '\r' {
				if next == '\n' {
					i++
					c = '\n'
					next = l.ch(i + 1)
				} else {
					end = i
				}
			}
			if next == '#' || (inFlow && isFlowIndicator(next)) {
				break
			}
			if c == '\n' {
				cs := l.continueScalar(i + 1)
				if cs == -1 {
					break
				}
				if cs-2 > i {
					i = cs - 2
				}
			}
		} else {
			if inFlow && isFlowIndicator(c) {
				break
			}
			end = i
		}
	}
	l.emit(cstScalar)
	l.pushToIndex(end+1, true)
	if inFlow {
		return "flow"
	}
	return "doc"
}

func (l *lexer) pushCount(n int) int {
	if n > 0 {
		l.emit(l.substr(l.pos, n))
		l.pos += n
		return n
	}
	return 0
}

func (l *lexer) pushToIndex(i int, allowEmpty bool) int {
	if i > len(l.buf) {
		i = len(l.buf)
	}
	s := ""
	if i > l.pos {
		s = l.buf[l.pos:i]
	}
	if s != "" {
		l.emit(s)
		l.pos += len(s)
		return len(s)
	} else if allowEmpty {
		l.emit("")
	}
	return 0
}

func (l *lexer) pushIndicators() int {
	n := 0
	for {
		switch l.charAt(0) {
		case '!':
			n += l.pushTag()
			n += l.pushSpaces(true)
			continue
		case '&':
			n += l.pushUntil(isNotAnchorChar)
			n += l.pushSpaces(true)
			continue
		case '-', '?', ':':
			inFlow := l.flowLevel > 0
			ch1 := l.charAt(1)
			if isEmptyCh(ch1) || (inFlow && isFlowIndicator(ch1)) {
				if !inFlow {
					l.indentNext = l.indentValue + 1
				} else if l.flowKey {
					l.flowKey = false
				}
				n += l.pushCount(1)
				n += l.pushSpaces(true)
				continue
			}
		}
		break
	}
	return n
}

func (l *lexer) pushTag() int {
	if l.charAt(1) == '<' {
		i := l.pos + 2
		c := l.ch(i)
		for !isEmptyCh(c) && c != '>' {
			i++
			c = l.ch(i)
		}
		if c == '>' {
			return l.pushToIndex(i+1, false)
		}
		return l.pushToIndex(i, false)
	}
	i := l.pos + 1
	c := l.ch(i)
	for c != -1 {
		if isTagChar(c) {
			i++
			c = l.ch(i)
		} else if c == '%' && isHexDigit(l.ch(i+1)) && isHexDigit(l.ch(i+2)) {
			i += 3
			c = l.ch(i)
		} else {
			break
		}
	}
	return l.pushToIndex(i, false)
}

func (l *lexer) pushNewline() int {
	c := l.ch(l.pos)
	if c == '\n' {
		return l.pushCount(1)
	} else if c == '\r' && l.charAt(1) == '\n' {
		return l.pushCount(2)
	}
	return 0
}

func (l *lexer) pushSpaces(allowTabs bool) int {
	i := l.pos - 1
	var c int
	for {
		i++
		c = l.ch(i)
		if !(c == ' ' || (allowTabs && c == '\t')) {
			break
		}
	}
	n := i - l.pos
	if n > 0 {
		l.emit(l.buf[l.pos:i])
		l.pos = i
	}
	return n
}

func (l *lexer) pushUntil(test func(int) bool) int {
	i := l.pos
	c := l.ch(i)
	for !test(c) {
		i++
		c = l.ch(i)
	}
	return l.pushToIndex(i, false)
}

// tokenType is cst.tokenType.
func tokenType(source string) string {
	switch source {
	case cstBOM:
		return "byte-order-mark"
	case cstDocument:
		return "doc-mode"
	case cstFlowEnd:
		return "flow-error-end"
	case cstScalar:
		return "scalar"
	case "---":
		return "doc-start"
	case "...":
		return "doc-end"
	case "", "\n", "\r\n":
		return "newline"
	case "-":
		return "seq-item-ind"
	case "?":
		return "explicit-key-ind"
	case ":":
		return "map-value-ind"
	case "{":
		return "flow-map-start"
	case "}":
		return "flow-map-end"
	case "[":
		return "flow-seq-start"
	case "]":
		return "flow-seq-end"
	case ",":
		return "comma"
	}
	switch source[0] {
	case ' ', '\t':
		return "space"
	case '#':
		return "comment"
	case '%':
		return "directive-line"
	case '*':
		return "alias"
	case '&':
		return "anchor"
	case '!':
		return "tag"
	case '\'':
		return "single-quoted-scalar"
	case '"':
		return "double-quoted-scalar"
	case '|', '>':
		return "block-scalar-header"
	}
	return ""
}

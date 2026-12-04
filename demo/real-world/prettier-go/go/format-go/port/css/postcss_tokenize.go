// This file ports postcss 8.5.32 lib/tokenize.js and postcss-scss 4.0.9 lib/scss-tokenize.js
// (the SCSS patches are switched on by the scss flag).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// postcss is MIT licensed, Copyright 2013 Andrey Sitnik (LICENSE-postcss).
// postcss-scss is MIT licensed, Copyright 2013 Andrey Sitnik (LICENSE-postcss-scss).
//
// Offsets are byte offsets into the Go string; every special character is ASCII, so the token
// boundaries are the ones postcss finds on UTF-16 code units.

package css

import "strings"

// tok is a postcss token: [type, value, start, end, ...]. s and e are -1 when absent.
type tok struct {
	t, v   string
	s, e   int
	inline bool // token[4] === 'inline' (postcss-scss)
	// x4, x5 are token[4], token[5] of the tokens postcss-less builds (-1 when absent).
	x4, x5 int
}

func newTok(t, v string, s, e int) *tok { return &tok{t: t, v: v, s: s, e: e, x4: -1, x5: -1} }

// cssSyntaxError is what postcss throws (CssSyntaxError).
type cssSyntaxError struct{ msg string }

func (e *cssSyntaxError) Error() string { return "CssSyntaxError: " + e.msg }

func throwCSS(msg string) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := &cssSyntaxError{msg}
	panic(err)
}

type tokenizer struct {
	css      string
	scss     bool
	pos      int
	buffer   []*tok
	returned []*tok
	lastBad  int
}

func newTokenizer(css string, scss bool) *tokenizer {
	return &tokenizer{css: css, scss: scss, lastBad: -1}
}

func (t *tokenizer) position() int { return t.pos }

func (t *tokenizer) endOfFile() bool { return len(t.returned) == 0 && t.pos >= len(t.css) }

func (t *tokenizer) back(k *tok) { t.returned = append(t.returned, k) }

func (t *tokenizer) at(i int) int {
	if i < 0 || i >= len(t.css) {
		return -1
	}
	return int(t.css[i])
}

func isAtEnd(c byte) bool {
	switch c {
	case '\t', '\n', '\f', '\r', ' ', '"', '#', '\'', '(', ')', '/', ';', '[', '\\', ']', '{', '}':
		return true
	}
	return false
}

// wordEnd is RE_WORD_END searched from i: the index of the match, or -1.
func (t *tokenizer) wordEnd(i int) int {
	css := t.css
	for ; i < len(css); i++ {
		switch css[i] {
		case '\t', '\n', '\f', '\r', ' ', '!', '"', '#', '\'', '(', ')', ':', ';', '@', '[', '\\', ']', '{', '}':
			return i
		case ',':
			if t.scss {
				return i
			}
		case '/':
			if i+1 < len(css) && css[i+1] == '*' {
				return i
			}
		}
	}
	return -1
}

func isHexChar(c int) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isSpaceCode(c int) bool {
	return c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\f'
}

// badBracket is RE_BAD_BRACKET.test(content) (content starts with "(").
func badBracket(content string) bool {
	for i := 1; i < len(content); i++ {
		switch content[i] {
		case '\r', '\n', '"', '\'', '(', '/', '\\':
			return true
		}
	}
	return false
}

func (t *tokenizer) unclosed(what string) { throwCSS("Unclosed " + what) }

// interpolation is postcss-scss's interpolation(): it advances next.
func (t *tokenizer) interpolation(next int) int {
	css := t.css
	deep := 1
	stringQuote := -1
	stringEscaped := false
	for deep > 0 {
		next++
		if len(css) <= next {
			t.unclosed("interpolation")
		}
		code := t.at(next)
		n := t.at(next + 1)
		if stringQuote != -1 {
			if !stringEscaped && code == stringQuote {
				stringQuote = -1
				stringEscaped = false
			} else if code == '\\' {
				stringEscaped = !stringEscaped
			} else if stringEscaped {
				stringEscaped = false
			}
		} else if code == '\'' || code == '"' {
			stringQuote = code
		} else if code == '}' {
			deep--
		} else if code == '#' && n == '{' {
			deep++
		}
	}
	return next
}

func (t *tokenizer) nextToken(ignoreUnclosed bool) *tok {
	if len(t.returned) > 0 {
		k := t.returned[len(t.returned)-1]
		t.returned = t.returned[:len(t.returned)-1]
		return k
	}
	css := t.css
	length := len(css)
	if t.pos >= length {
		return nil
	}
	pos := t.pos
	code := t.at(pos)
	var cur *tok
	switch code {
	case '\n', ' ', '\t', '\r', '\f':
		next := pos
		for {
			next++
			c := t.at(next)
			if !isSpaceCode(c) {
				break
			}
		}
		cur = newTok("space", css[pos:next], -1, -1)
		pos = next - 1
	case '[', ']', '{', '}', ':', ';', ')':
		ch := string(rune(code))
		cur = newTok(ch, ch, pos, -1)
	case ',':
		if t.scss {
			cur = newTok("word", ",", pos, pos+1)
			break
		}
		cur = t.defaultToken(&pos, ignoreUnclosed)
	case '(':
		prev := ""
		if len(t.buffer) > 0 {
			prev = t.buffer[len(t.buffer)-1].v
			t.buffer = t.buffer[:len(t.buffer)-1]
		}
		n := t.at(pos + 1)
		if t.scss {
			if prev == "url" && n != '\'' && n != '"' {
				brackets := 1
				escaped := false
				next := pos + 1
				for next <= length-1 {
					n = t.at(next)
					if n == '\\' {
						escaped = !escaped
					} else if n == '(' {
						brackets++
					} else if n == ')' {
						brackets--
						if brackets == 0 {
							break
						}
					}
					next++
				}
				_ = escaped
				end := next + 1
				if end > length {
					end = length
				}
				cur = newTok("brackets", css[pos:end], pos, next)
				pos = next
			} else {
				next := strings.IndexByte(css[pos+1:], ')')
				if next >= 0 {
					next += pos + 1
				}
				var content string
				if next == -1 {
					content = css[pos:]
				} else {
					content = css[pos : next+1]
				}
				if next == -1 || badBracket(content) {
					cur = newTok("(", "(", pos, -1)
				} else {
					cur = newTok("brackets", content, pos, next)
					pos = next
				}
			}
			break
		}
		if prev == "url" && n != '\'' && n != '"' && n != ' ' && n != '\n' && n != '\t' && n != '\f' && n != '\r' {
			next := pos
			for {
				escaped := false
				idx := strings.IndexByte(css[next+1:], ')')
				if idx == -1 {
					if ignoreUnclosed {
						next = pos
						break
					}
					t.unclosed("bracket")
				}
				next = next + 1 + idx
				escapePos := next
				for t.at(escapePos-1) == '\\' {
					escapePos--
					escaped = !escaped
				}
				if !escaped {
					break
				}
			}
			cur = newTok("brackets", css[pos:next+1], pos, next)
			pos = next
		} else if pos <= t.lastBad {
			cur = newTok("(", "(", pos, -1)
		} else {
			next := strings.IndexByte(css[pos+1:], ')')
			if next >= 0 {
				next += pos + 1
			}
			var content string
			if next == -1 {
				content = css[pos:]
			} else {
				content = css[pos : next+1]
			}
			if next == -1 || badBracket(content) {
				if next == -1 {
					t.lastBad = length
				} else {
					t.lastBad = next
				}
				cur = newTok("(", "(", pos, -1)
			} else {
				cur = newTok("brackets", content, pos, next)
				pos = next
			}
		}
	case '\'', '"':
		if t.scss {
			quote := code
			next := pos
			escaped := false
			for next < length {
				next++
				if next == length {
					t.unclosed("string")
				}
				c := t.at(next)
				n := t.at(next + 1)
				if !escaped && c == quote {
					break
				} else if c == '\\' {
					escaped = !escaped
				} else if escaped {
					escaped = false
				} else if c == '#' && n == '{' {
					next = t.interpolation(next)
				}
			}
			cur = newTok("string", css[pos:next+1], pos, next)
			pos = next
			break
		}
		quote := byte(code)
		next := pos
		for {
			escaped := false
			idx := strings.IndexByte(css[next+1:], quote)
			if idx == -1 {
				if ignoreUnclosed {
					next = pos + 1
					break
				}
				t.unclosed("string")
			}
			next = next + 1 + idx
			escapePos := next
			for t.at(escapePos-1) == '\\' {
				escapePos--
				escaped = !escaped
			}
			if !escaped {
				break
			}
		}
		end := next + 1
		if end > length {
			end = length
		}
		cur = newTok("string", css[pos:end], pos, next)
		pos = next
	case '@':
		next := -1
		for i := pos + 1; i < length; i++ {
			if isAtEnd(css[i]) {
				next = i - 1
				break
			}
		}
		if next == -1 {
			next = length - 1
		}
		cur = newTok("at-word", css[pos:next+1], pos, next)
		pos = next
	case '\\':
		next := pos
		escape := true
		for t.at(next+1) == '\\' {
			next++
			escape = !escape
		}
		c := t.at(next + 1)
		if escape && c != '/' && c != ' ' && c != '\n' && c != '\t' && c != '\r' && c != '\f' {
			next++
			if isHexChar(t.at(next)) {
				for isHexChar(t.at(next + 1)) {
					next++
				}
				if t.at(next+1) == ' ' {
					next++
				}
			}
		}
		end := next + 1
		if end > length {
			end = length
		}
		cur = newTok("word", css[pos:end], pos, next)
		pos = next
	default:
		cur = t.defaultToken(&pos, ignoreUnclosed)
	}
	t.pos = pos + 1
	return cur
}

func (t *tokenizer) defaultToken(ppos *int, ignoreUnclosed bool) *tok {
	css := t.css
	pos := *ppos
	code := t.at(pos)
	n := t.at(pos + 1)
	var cur *tok
	if t.scss && code == '#' && n == '{' {
		next := t.interpolation(pos)
		cur = newTok("word", css[pos:next+1], pos, next)
		pos = next
	} else if code == '/' && n == '*' {
		idx := strings.Index(css[min(pos+2, len(css)):], "*/")
		next := 0
		if idx >= 0 {
			next = pos + 2 + idx + 1
		}
		if next == 0 {
			if !ignoreUnclosed {
				t.unclosed("comment")
			}
			next = len(css)
		}
		cur = newTok("comment", css[pos:min(next+1, len(css))], pos, next)
		pos = next
	} else if t.scss && code == '/' && n == '/' {
		next := -1
		for i := pos + 1; i < len(css); i++ {
			if css[i] == '\n' || css[i] == '\f' || css[i] == '\r' {
				next = i - 1
				break
			}
		}
		if next == -1 {
			next = len(css) - 1
		}
		cur = newTok("comment", css[pos:next+1], pos, next)
		cur.inline = true
		pos = next
	} else {
		m := t.wordEnd(pos + 1)
		next := len(css) - 1
		if m != -1 {
			next = m - 1
		}
		cur = newTok("word", css[pos:next+1], pos, next)
		t.buffer = append(t.buffer, cur)
		pos = next
	}
	*ppos = pos
	return cur
}

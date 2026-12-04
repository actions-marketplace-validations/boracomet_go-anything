// Port of graphql-js 17.1.0 src/language/lexer.ts, characterClasses.ts and blockString.ts
// (dedentBlockStringLines), as Prettier 3.10.1's parser-graphql uses them.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// graphql-js is MIT licensed, Copyright (c) GraphQL Contributors (LICENSE-graphql-js).
//
// Positions are byte offsets into the UTF-8 text (graphql-js counts UTF-16 code units); every
// decision the lexer and Prettier make on them looks at ASCII characters only, so the two
// agree. Doc rejects text that is not valid UTF-8 before lexing.
package graphql

import (
	"fmt"
	"strings"
	"unicode/utf16"
)

type tokenKind int

const (
	tokSOF tokenKind = iota
	tokEOF
	tokBang
	tokDollar
	tokAmp
	tokParenL
	tokParenR
	tokDot
	tokSpread
	tokColon
	tokEquals
	tokAt
	tokBracketL
	tokBracketR
	tokBraceL
	tokPipe
	tokBraceR
	tokName
	tokInt
	tokFloat
	tokString
	tokBlockString
	tokComment
)

var tokenKindNames = [...]string{
	tokSOF: "<SOF>", tokEOF: "<EOF>", tokBang: "!", tokDollar: "$", tokAmp: "&",
	tokParenL: "(", tokParenR: ")", tokDot: ".", tokSpread: "...", tokColon: ":",
	tokEquals: "=", tokAt: "@", tokBracketL: "[", tokBracketR: "]", tokBraceL: "{",
	tokPipe: "|", tokBraceR: "}", tokName: "Name", tokInt: "Int", tokFloat: "Float",
	tokString: "String", tokBlockString: "BlockString", tokComment: "Comment",
}

func (k tokenKind) String() string { return tokenKindNames[k] }

// token is graphql-js's Token (line and column left out: Prettier does not read them).
type token struct {
	kind       tokenKind
	start, end int
	value      string
	hasValue   bool
	next       *token
}

// syntaxError is a GraphQLError from the lexer or parser.
type syntaxError struct {
	pos int
	msg string
}

func (e *syntaxError) Error() string { return fmt.Sprintf("Syntax Error: %s (at %d)", e.msg, e.pos) }

type lexer struct {
	body      string
	lastToken *token
	token     *token
}

func newLexer(body string) *lexer {
	sof := &token{kind: tokSOF}
	return &lexer{body: body, lastToken: sof, token: sof}
}

func (l *lexer) advance() (*token, error) {
	l.lastToken = l.token
	t, err := l.lookahead()
	if err != nil {
		return nil, err
	}
	l.token = t
	return t, nil
}

func (l *lexer) lookahead() (*token, error) {
	t := l.token
	if t.kind != tokEOF {
		for {
			if t.next != nil {
				t = t.next
			} else {
				nt, err := l.readNextToken(t.end)
				if err != nil {
					return nil, err
				}
				t.next = nt
				t = nt
			}
			if t.kind != tokComment {
				break
			}
		}
	}
	return t, nil
}

// at is body.charCodeAt(i) for the byte at i, -1 (NaN) past either end.
func (l *lexer) at(i int) int {
	if i < 0 || i >= len(l.body) {
		return -1
	}
	return int(l.body[i])
}

func isDigit(c int) bool        { return c >= '0' && c <= '9' }
func isLetter(c int) bool       { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isNameStart(c int) bool    { return isLetter(c) || c == '_' }
func isNameContinue(c int) bool { return isLetter(c) || isDigit(c) || c == '_' }
func isWhiteSpace(c int) bool   { return c == '\t' || c == ' ' }

func isUnicodeScalarValue(c int) bool {
	return (c >= 0 && c <= 0xd7ff) || (c >= 0xe000 && c <= 0x10ffff)
}

func (l *lexer) errorf(pos int, format string, args ...any) error {
	return &syntaxError{pos: pos, msg: fmt.Sprintf(format, args...)}
}

func (l *lexer) tok(kind tokenKind, start, end int) *token {
	return &token{kind: kind, start: start, end: end}
}

func (l *lexer) tokV(kind tokenKind, start, end int, value string) *token {
	return &token{kind: kind, start: start, end: end, value: value, hasValue: true}
}

func (l *lexer) readNextToken(start int) (*token, error) {
	body := l.body
	n := len(body)
	pos := start
	for pos < n {
		c := int(body[pos])
		switch c {
		case '\t', ' ', ',':
			pos++
			continue
		case '\n':
			pos++
			continue
		case '\r':
			if l.at(pos+1) == '\n' {
				pos += 2
			} else {
				pos++
			}
			continue
		case 0xef: // U+FEFF (BOM) is ignored like white space.
			if strings.HasPrefix(body[pos:], "\uFEFF") {
				pos += 3
				continue
			}
		case '#':
			return l.readComment(pos), nil
		case '!':
			return l.tok(tokBang, pos, pos+1), nil
		case '$':
			return l.tok(tokDollar, pos, pos+1), nil
		case '&':
			return l.tok(tokAmp, pos, pos+1), nil
		case '(':
			return l.tok(tokParenL, pos, pos+1), nil
		case ')':
			return l.tok(tokParenR, pos, pos+1), nil
		case '.':
			next := l.at(pos + 1)
			if next == '.' && l.at(pos+2) == '.' {
				return l.tok(tokSpread, pos, pos+3), nil
			}
			if next == '.' {
				return nil, l.errorf(pos, `Unexpected "..", did you mean "..."?`)
			} else if isDigit(next) {
				return nil, l.errorf(pos, `Invalid number, expected digit before ".".`)
			}
		case ':':
			return l.tok(tokColon, pos, pos+1), nil
		case '=':
			return l.tok(tokEquals, pos, pos+1), nil
		case '@':
			return l.tok(tokAt, pos, pos+1), nil
		case '[':
			return l.tok(tokBracketL, pos, pos+1), nil
		case ']':
			return l.tok(tokBracketR, pos, pos+1), nil
		case '{':
			return l.tok(tokBraceL, pos, pos+1), nil
		case '|':
			return l.tok(tokPipe, pos, pos+1), nil
		case '}':
			return l.tok(tokBraceR, pos, pos+1), nil
		case '"':
			if l.at(pos+1) == '"' && l.at(pos+2) == '"' {
				return l.readBlockString(pos)
			}
			return l.readString(pos)
		}
		if isDigit(c) || c == '-' {
			return l.readNumber(pos, c)
		}
		if isNameStart(c) {
			return l.readName(pos), nil
		}
		return nil, l.errorf(pos, "Unexpected character.")
	}
	return l.tok(tokEOF, n, n), nil
}

func (l *lexer) readComment(start int) *token {
	body := l.body
	pos := start + 1
	for pos < len(body) {
		c := body[pos]
		if c == '\n' || c == '\r' {
			break
		}
		pos++
	}
	return l.tokV(tokComment, start, pos, body[start+1:pos])
}

func (l *lexer) readNumber(start, first int) (*token, error) {
	pos := start
	c := first
	isFloat := false
	if c == '-' {
		pos++
		c = l.at(pos)
	}
	if c == '0' {
		pos++
		c = l.at(pos)
		if isDigit(c) {
			return nil, l.errorf(pos, "Invalid number, unexpected digit after 0.")
		}
	} else {
		p, err := l.readDigits(pos, c)
		if err != nil {
			return nil, err
		}
		pos = p
		c = l.at(pos)
	}
	if c == '.' {
		isFloat = true
		pos++
		c = l.at(pos)
		p, err := l.readDigits(pos, c)
		if err != nil {
			return nil, err
		}
		pos = p
		c = l.at(pos)
	}
	if c == 'E' || c == 'e' {
		isFloat = true
		pos++
		c = l.at(pos)
		if c == '+' || c == '-' {
			pos++
			c = l.at(pos)
		}
		p, err := l.readDigits(pos, c)
		if err != nil {
			return nil, err
		}
		pos = p
		c = l.at(pos)
	}
	if c == '.' || isNameStart(c) {
		return nil, l.errorf(pos, "Invalid number, expected digit.")
	}
	kind := tokInt
	if isFloat {
		kind = tokFloat
	}
	return l.tokV(kind, start, pos, l.body[start:pos]), nil
}

func (l *lexer) readDigits(start, first int) (int, error) {
	if !isDigit(first) {
		return 0, l.errorf(start, "Invalid number, expected digit.")
	}
	pos := start + 1
	for isDigit(l.at(pos)) {
		pos++
	}
	return pos, nil
}

func (l *lexer) readString(start int) (*token, error) {
	body := l.body
	pos := start + 1
	chunkStart := pos
	var value strings.Builder
	for pos < len(body) {
		c := body[pos]
		if c == '"' {
			value.WriteString(body[chunkStart:pos])
			return l.tokV(tokString, start, pos+1, value.String()), nil
		}
		if c == '\\' {
			value.WriteString(body[chunkStart:pos])
			var r string
			var size int
			var err error
			if l.at(pos+1) == 'u' {
				if l.at(pos+2) == '{' {
					r, size, err = l.readEscapedUnicodeVariableWidth(pos)
				} else {
					r, size, err = l.readEscapedUnicodeFixedWidth(pos)
				}
			} else {
				r, size, err = l.readEscapedCharacter(pos)
			}
			if err != nil {
				return nil, err
			}
			value.WriteString(r)
			pos += size
			chunkStart = pos
			continue
		}
		if c == '\n' || c == '\r' {
			break
		}
		pos++
	}
	return nil, l.errorf(pos, "Unterminated string.")
}

func (l *lexer) readEscapedUnicodeVariableWidth(pos int) (string, int, error) {
	var point int32
	size := 3
	for size < 12 {
		c := l.at(pos + size)
		size++
		if c == '}' {
			if size < 5 || !isUnicodeScalarValue(int(point)) {
				break
			}
			return string(rune(point)), size, nil
		}
		point = point<<4 | int32(readHexDigit(c))
		if point < 0 {
			break
		}
	}
	return "", 0, l.errorf(pos, "Invalid Unicode escape sequence.")
}

func (l *lexer) readEscapedUnicodeFixedWidth(pos int) (string, int, error) {
	code := l.read16BitHexCode(pos + 2)
	if isUnicodeScalarValue(code) {
		return string(rune(code)), 6, nil
	}
	if code >= 0xd800 && code <= 0xdbff {
		if l.at(pos+6) == '\\' && l.at(pos+7) == 'u' {
			trailing := l.read16BitHexCode(pos + 8)
			if trailing >= 0xdc00 && trailing <= 0xdfff {
				return string(utf16.DecodeRune(rune(code), rune(trailing))), 12, nil
			}
		}
	}
	return "", 0, l.errorf(pos, "Invalid Unicode escape sequence.")
}

func (l *lexer) read16BitHexCode(pos int) int {
	return int(int32(readHexDigit(l.at(pos)))<<12 | int32(readHexDigit(l.at(pos+1)))<<8 |
		int32(readHexDigit(l.at(pos+2)))<<4 | int32(readHexDigit(l.at(pos+3))))
}

func readHexDigit(c int) int {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'A' && c <= 'F':
		return c - 0x37
	case c >= 'a' && c <= 'f':
		return c - 0x57
	}
	return -1
}

func (l *lexer) readEscapedCharacter(pos int) (string, int, error) {
	switch l.at(pos + 1) {
	case '"':
		return "\"", 2, nil
	case '\\':
		return "\\", 2, nil
	case '/':
		return "/", 2, nil
	case 'b':
		return "\b", 2, nil
	case 'f':
		return "\f", 2, nil
	case 'n':
		return "\n", 2, nil
	case 'r':
		return "\r", 2, nil
	case 't':
		return "\t", 2, nil
	}
	return "", 0, l.errorf(pos, "Invalid character escape sequence.")
}

func (l *lexer) readBlockString(start int) (*token, error) {
	body := l.body
	pos := start + 3
	chunkStart := pos
	var currentLine strings.Builder
	var blockLines []string
	for pos < len(body) {
		c := body[pos]
		if c == '"' && l.at(pos+1) == '"' && l.at(pos+2) == '"' {
			currentLine.WriteString(body[chunkStart:pos])
			blockLines = append(blockLines, currentLine.String())
			return l.tokV(tokBlockString, start, pos+3, strings.Join(dedentBlockStringLines(blockLines), "\n")), nil
		}
		if c == '\\' && l.at(pos+1) == '"' && l.at(pos+2) == '"' && l.at(pos+3) == '"' {
			currentLine.WriteString(body[chunkStart:pos])
			chunkStart = pos + 1
			pos += 4
			continue
		}
		if c == '\n' || c == '\r' {
			currentLine.WriteString(body[chunkStart:pos])
			blockLines = append(blockLines, currentLine.String())
			if c == '\r' && l.at(pos+1) == '\n' {
				pos += 2
			} else {
				pos++
			}
			currentLine.Reset()
			chunkStart = pos
			continue
		}
		pos++
	}
	return nil, l.errorf(pos, "Unterminated string.")
}

func (l *lexer) readName(start int) *token {
	pos := start + 1
	for pos < len(l.body) && isNameContinue(int(l.body[pos])) {
		pos++
	}
	return l.tokV(tokName, start, pos, l.body[start:pos])
}

// dedentBlockStringLines is graphql-js's dedentBlockStringLines.
func dedentBlockStringLines(lines []string) []string {
	commonIndent := int(^uint(0) >> 1)
	firstNonEmptyLine := -1
	lastNonEmptyLine := -1
	for i, line := range lines {
		indent := leadingWhitespace(line)
		if indent == len(line) {
			continue
		}
		if firstNonEmptyLine < 0 {
			firstNonEmptyLine = i
		}
		lastNonEmptyLine = i
		if i != 0 && indent < commonIndent {
			commonIndent = indent
		}
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		if i == 0 {
			out[i] = line
		} else if commonIndent < len(line) {
			out[i] = line[commonIndent:]
		} else {
			out[i] = ""
		}
	}
	if firstNonEmptyLine < 0 {
		firstNonEmptyLine = 0
	}
	if lastNonEmptyLine+1 <= firstNonEmptyLine {
		return nil
	}
	return out[firstNonEmptyLine : lastNonEmptyLine+1]
}

func leadingWhitespace(s string) int {
	i := 0
	for i < len(s) && isWhiteSpace(int(s[i])) {
		i++
	}
	return i
}

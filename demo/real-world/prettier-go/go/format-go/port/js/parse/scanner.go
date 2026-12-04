// Ports the scanner of TypeScript 6.0.3 (src/compiler/scanner.ts, as bundled in
// lib/typescript.js), the part typescript-estree 8.72.2 uses through ts.createSourceFile.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// TypeScript is Apache-2.0 licensed, Copyright (c) Microsoft Corporation (LICENSE-typescript).
// typescript-estree is MIT licensed, Copyright (c) 2019 typescript-eslint and other
// contributors (LICENSE-typescript-estree).

package parse

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tok int

const (
	tEOF tok = iota
	tIdent
	tPrivate
	tNum
	tBigInt
	tStr
	tNoSubTpl
	tTplHead
	tTplMiddle
	tTplTail
	tRegex
	tJsxText
	tJsxTextWS
	tLBrace
	tRBrace
	tLParen
	tRParen
	tLBracket
	tRBracket
	tDot
	tDotDotDot
	tSemi
	tComma
	tLt
	tLtSlash
	tGt
	tLtEq
	tGtEq
	tEqEq
	tNotEq
	tEqEqEq
	tNotEqEq
	tArrow
	tPlus
	tMinus
	tStar
	tStarStar
	tSlash
	tPercent
	tPlusPlus
	tMinusMinus
	tLtLt
	tGtGt
	tGtGtGt
	tAmp
	tBar
	tCaret
	tBang
	tTilde
	tAmpAmp
	tBarBar
	tQuestion
	tQQ
	tQDot
	tColon
	tAt
	tEq
	tPlusEq
	tMinusEq
	tStarEq
	tStarStarEq
	tSlashEq
	tPercentEq
	tLtLtEq
	tGtGtEq
	tGtGtGtEq
	tAmpEq
	tBarEq
	tCaretEq
	tAmpAmpEq
	tBarBarEq
	tQQEq
	tHash
	tBacktick
)

var tokText = map[tok]string{
	tLBrace: "{", tRBrace: "}", tLParen: "(", tRParen: ")", tLBracket: "[", tRBracket: "]",
	tDot: ".", tDotDotDot: "...", tSemi: ";", tComma: ",", tLt: "<", tLtSlash: "</", tGt: ">",
	tLtEq: "<=", tGtEq: ">=", tEqEq: "==", tNotEq: "!=", tEqEqEq: "===", tNotEqEq: "!==",
	tArrow: "=>", tPlus: "+", tMinus: "-", tStar: "*", tStarStar: "**", tSlash: "/",
	tPercent: "%", tPlusPlus: "++", tMinusMinus: "--", tLtLt: "<<", tGtGt: ">>", tGtGtGt: ">>>",
	tAmp: "&", tBar: "|", tCaret: "^", tBang: "!", tTilde: "~", tAmpAmp: "&&", tBarBar: "||",
	tQuestion: "?", tQQ: "??", tQDot: "?.", tColon: ":", tAt: "@", tEq: "=", tPlusEq: "+=",
	tMinusEq: "-=", tStarEq: "*=", tStarStarEq: "**=", tSlashEq: "/=", tPercentEq: "%=",
	tLtLtEq: "<<=", tGtGtEq: ">>=", tGtGtGtEq: ">>>=", tAmpEq: "&=", tBarEq: "|=", tCaretEq: "^=",
	tAmpAmpEq: "&&=", tBarBarEq: "||=", tQQEq: "??=", tHash: "#", tBacktick: "`",
}

// keywords is TypeScript's textToKeyword (every word token kind).
var keywords = map[string]bool{}

// reservedWords are the keywords that are never identifiers (FirstReservedWord..LastReservedWord).
var reservedWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("break case catch class const continue debugger default delete do else enum export extends false finally for function if import in instanceof new null return super switch this throw true try typeof var void while with") {
		reservedWords[w] = true
		keywords[w] = true
	}
	for _, w := range strings.Fields("abstract accessor any as asserts assert bigint boolean constructor declare defer from get implements infer interface intrinsic is keyof let module namespace never number object package private protected public override out readonly require global satisfies set static string symbol type undefined unique unknown using yield async await of") {
		keywords[w] = true
	}
}

type comment struct {
	block      bool
	start, end int
	value      string
}

// parseError aborts parsing (TypeScript would report a diagnostic; typescript-estree throws).
type parseError struct{ msg string }

// babelInvalid is Babel's tokenizer refusing the character at pos (getTokenFromCode's
// InvalidOrUnexpectedToken, "Unexpected character '…'."): a thrown error, which ends Babel's
// parse wherever it happens, speculation included.
type babelInvalid struct {
	pos int
	c   rune
}

// babelRefuses reports whether Babel's tokenizer throws InvalidOrUnexpectedToken for c at the
// start of a token: not Babel's whitespace or a line terminator, not a character any token
// starts with, and not an identifier start. Only characters Go's Unicode tables assign are
// claimed (an identifier start of a later Unicode version could be one in Babel's tables).
func babelRefuses(c rune) bool {
	if c < 0x80 {
		return c < 0x20 && c != '\t' && c != '\n' && c != '\v' && c != '\f' && c != '\r' || c == 0x7F
	}
	switch c {
	case 0xA0, 0x1680, 0x202F, 0x205F, 0x3000, 0xFEFF, 0x2028, 0x2029:
		return false
	}
	if c >= 0x2000 && c <= 0x200A {
		return false
	}
	if !unicode.In(c, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z, unicode.C) || unicode.Is(unicode.Co, c) || unicode.Is(unicode.Cs, c) {
		return false
	}
	return !isIDStart(c)
}

func fail(msg string) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := parseError{msg}
	panic(err)
}

type scanState struct {
	pos, start, fullStart int
	tok                   tok
	val                   string
	nl                    bool
	esc                   bool // identifier written with a unicode escape
	invalidEsc            bool // template with an invalid escape
	ncomments             int
}

type scanner struct {
	src string
	scanState
	comments []comment
	jsx      bool
	babel    bool
}

func isLineBreak(c rune) bool { return c == '\n' || c == '\r' || c == 0x2028 || c == 0x2029 }

func isWhiteSpaceSingleLine(c rune) bool {
	return c == ' ' || c == '\t' || c == 0x0B || c == 0x0C || c == 0xA0 || c == 0x85 || c == 0x1680 ||
		(c >= 0x2000 && c <= 0x200B) || c == 0x202F || c == 0x205F || c == 0x3000 || c == 0xFEFF
}

func isIDStart(c rune) bool {
	if c < 0x80 {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '$' || c == '_'
	}
	return unicode.IsLetter(c) || unicode.Is(unicode.Nl, c) || unicode.Is(unicode.Other_ID_Start, c)
}

func isIDPart(c rune) bool {
	if c < 0x80 {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '$' || c == '_' || c >= '0' && c <= '9'
	}
	return isIDStart(c) || unicode.In(c, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue) || c == 0x200C || c == 0x200D
}

func isDigit(c byte) bool    { return c >= '0' && c <= '9' }
func isHexDigit(c byte) bool { return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func (s *scanner) at(i int) byte {
	if i < len(s.src) {
		return s.src[i]
	}
	return 0
}

func (s *scanner) runeAt(i int) (rune, int) {
	if i >= len(s.src) {
		return -1, 0
	}
	c := s.src[i]
	if c < 0x80 {
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(s.src[i:])
}

func (s *scanner) save() scanState {
	st := s.scanState
	st.ncomments = len(s.comments)
	return st
}

func (s *scanner) restore(st scanState) {
	s.scanState = st
	s.comments = s.comments[:st.ncomments]
}

// dropCommentsFrom removes comments recorded at or after pos (the text is being rescanned).
func (s *scanner) dropCommentsFrom(pos int) {
	for len(s.comments) > 0 && s.comments[len(s.comments)-1].start >= pos {
		s.comments = s.comments[:len(s.comments)-1]
	}
}

// scan is scanner.scan(): skips trivia (recording comments) and scans one token.
func (s *scanner) scan() tok {
	s.fullStart = s.pos
	s.nl = false
	s.esc = false
	s.invalidEsc = false
	for {
		s.start = s.pos
		if s.pos >= len(s.src) {
			s.tok = tEOF
			return s.tok
		}
		c, size := s.runeAt(s.pos)
		switch {
		case c == '\n' || c == '\r':
			s.nl = true
			s.pos++
			continue
		case c == '\t' || c == ' ' || c == 0x0B || c == 0x0C:
			s.pos++
			continue
		case c == '/' && s.at(s.pos+1) == '/':
			st := s.pos
			s.pos += 2
			for s.pos < len(s.src) {
				r, n := s.runeAt(s.pos)
				if isLineBreak(r) {
					break
				}
				s.pos += n
			}
			s.comments = append(s.comments, comment{false, st, s.pos, s.src[st+2 : s.pos]})
			continue
		case c == '/' && s.at(s.pos+1) == '*':
			st := s.pos
			s.pos += 2
			closed := false
			for s.pos < len(s.src) {
				if s.src[s.pos] == '*' && s.at(s.pos+1) == '/' {
					s.pos += 2
					closed = true
					break
				}
				r, n := s.runeAt(s.pos)
				if isLineBreak(r) {
					s.nl = true
				}
				s.pos += n
			}
			if !closed {
				fail("'*/' expected.")
			}
			s.comments = append(s.comments, comment{true, st, s.pos, s.src[st+2 : s.pos-2]})
			continue
		case c >= 0x80 && isLineBreak(c):
			s.nl = true
			s.pos += size
			continue
		case c >= 0x80 && isWhiteSpaceSingleLine(c):
			if s.babel && babelRefuses(c) {
				// TypeScript's whitespace, not Babel's (U+0085, U+200B).
				panic(babelInvalid{s.pos, c})
			}
			s.pos += size
			continue
		}
		return s.scanToken(c, size)
	}
}

func (s *scanner) set(t tok, n int) tok {
	s.pos += n
	s.tok = t
	return t
}

func (s *scanner) scanToken(c rune, size int) tok {
	p := s.pos
	b1, b2, b3 := s.at(p+1), s.at(p+2), s.at(p+3)
	switch c {
	case '!':
		if b1 == '=' {
			if b2 == '=' {
				return s.set(tNotEqEq, 3)
			}
			return s.set(tNotEq, 2)
		}
		return s.set(tBang, 1)
	case '"', '\'':
		s.val = s.scanString(false)
		s.tok = tStr
		return tStr
	case '`':
		return s.scanTemplate(true)
	case '%':
		if b1 == '=' {
			return s.set(tPercentEq, 2)
		}
		return s.set(tPercent, 1)
	case '&':
		if b1 == '&' {
			if b2 == '=' {
				return s.set(tAmpAmpEq, 3)
			}
			return s.set(tAmpAmp, 2)
		}
		if b1 == '=' {
			return s.set(tAmpEq, 2)
		}
		return s.set(tAmp, 1)
	case '(':
		return s.set(tLParen, 1)
	case ')':
		return s.set(tRParen, 1)
	case '*':
		if b1 == '=' {
			return s.set(tStarEq, 2)
		}
		if b1 == '*' {
			if b2 == '=' {
				return s.set(tStarStarEq, 3)
			}
			return s.set(tStarStar, 2)
		}
		return s.set(tStar, 1)
	case '+':
		if b1 == '+' {
			return s.set(tPlusPlus, 2)
		}
		if b1 == '=' {
			return s.set(tPlusEq, 2)
		}
		return s.set(tPlus, 1)
	case ',':
		return s.set(tComma, 1)
	case '-':
		if b1 == '-' {
			return s.set(tMinusMinus, 2)
		}
		if b1 == '=' {
			return s.set(tMinusEq, 2)
		}
		return s.set(tMinus, 1)
	case '.':
		if isDigit(b1) {
			return s.scanNumber()
		}
		if b1 == '.' && b2 == '.' {
			return s.set(tDotDotDot, 3)
		}
		return s.set(tDot, 1)
	case '/':
		if b1 == '=' {
			return s.set(tSlashEq, 2)
		}
		return s.set(tSlash, 1)
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return s.scanNumber()
	case ':':
		return s.set(tColon, 1)
	case ';':
		return s.set(tSemi, 1)
	case '<':
		if b1 == '<' {
			if b2 == '=' {
				return s.set(tLtLtEq, 3)
			}
			if b2 == '<' && b3 == '<' {
				fail("Merge conflict marker encountered.")
			}
			return s.set(tLtLt, 2)
		}
		if b1 == '=' {
			return s.set(tLtEq, 2)
		}
		if s.jsx && b1 == '/' && b2 != '*' {
			return s.set(tLtSlash, 2)
		}
		return s.set(tLt, 1)
	case '=':
		if b1 == '=' {
			if b2 == '=' {
				return s.set(tEqEqEq, 3)
			}
			return s.set(tEqEq, 2)
		}
		if b1 == '>' {
			return s.set(tArrow, 2)
		}
		return s.set(tEq, 1)
	case '>':
		return s.set(tGt, 1)
	case '?':
		if b1 == '.' && !isDigit(b2) {
			return s.set(tQDot, 2)
		}
		if b1 == '?' {
			if b2 == '=' {
				return s.set(tQQEq, 3)
			}
			return s.set(tQQ, 2)
		}
		return s.set(tQuestion, 1)
	case '[':
		return s.set(tLBracket, 1)
	case ']':
		return s.set(tRBracket, 1)
	case '^':
		if b1 == '=' {
			return s.set(tCaretEq, 2)
		}
		return s.set(tCaret, 1)
	case '{':
		return s.set(tLBrace, 1)
	case '|':
		if b1 == '|' {
			if b2 == '=' {
				return s.set(tBarBarEq, 3)
			}
			return s.set(tBarBar, 2)
		}
		if b1 == '=' {
			return s.set(tBarEq, 2)
		}
		return s.set(tBar, 1)
	case '}':
		return s.set(tRBrace, 1)
	case '~':
		return s.set(tTilde, 1)
	case '@':
		return s.set(tAt, 1)
	case '#':
		if s.pos != 0 && b1 == '!' {
			fail("'#!' can only be used at the start of a file.")
		}
		s.pos++
		r, n := s.runeAt(s.pos)
		name := ""
		if r == '\\' {
			name = s.scanIdentRest("")
		} else if isIDStart(r) {
			s.pos += n
			name = s.scanIdentRest(string(r))
		}
		if name == "" {
			fail("Invalid character.")
		}
		s.val = "#" + name
		s.tok = tPrivate
		return tPrivate
	case '\\':
		name := s.scanIdentRest("")
		if name == "" {
			fail("Invalid character.")
		}
		s.val = name
		s.tok = tIdent
		return tIdent
	}
	if isIDStart(c) {
		s.pos += size
		s.val = s.scanIdentRest(string(c))
		s.tok = tIdent
		return tIdent
	}
	if s.babel && babelRefuses(c) {
		panic(babelInvalid{s.pos, c})
	}
	fail("Invalid character.")
	return tEOF
}

// scanIdentRest scans identifier parts (with \u escapes) after prefix.
func (s *scanner) scanIdentRest(prefix string) string {
	var sb strings.Builder
	sb.WriteString(prefix)
	for s.pos < len(s.src) {
		r, n := s.runeAt(s.pos)
		if r == '\\' {
			cp, l := s.peekUnicodeEscape(s.pos)
			if l == 0 || !(isIDPart(cp) || sb.Len() == 0 && isIDStart(cp)) {
				break
			}
			if sb.Len() == 0 && !isIDStart(cp) {
				break
			}
			s.esc = true
			sb.WriteRune(cp)
			s.pos += l
			continue
		}
		if !isIDPart(r) {
			break
		}
		sb.WriteString(s.src[s.pos : s.pos+n])
		s.pos += n
	}
	return sb.String()
}

// peekUnicodeEscape reads \uXXXX or \u{...} at i, returning the code point and length.
func (s *scanner) peekUnicodeEscape(i int) (rune, int) {
	if s.at(i) != '\\' || s.at(i+1) != 'u' {
		return 0, 0
	}
	if s.at(i+2) == '{' {
		j := i + 3
		for j < len(s.src) && isHexDigit(s.src[j]) {
			j++
		}
		if j == i+3 || s.at(j) != '}' {
			return 0, 0
		}
		v, err := strconv.ParseUint(s.src[i+3:j], 16, 32)
		if err != nil || v > 0x10FFFF {
			return 0, 0
		}
		return rune(v), j + 1 - i
	}
	for k := 2; k < 6; k++ {
		if !isHexDigit(s.at(i + k)) {
			return 0, 0
		}
	}
	v, _ := strconv.ParseUint(s.src[i+2:i+6], 16, 32)
	return rune(v), 6
}

func (s *scanner) scanDigitsSep(valid func(byte) bool) {
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if c == '_' {
			if s.pos+1 >= len(s.src) || !valid(s.src[s.pos+1]) || !valid(s.src[s.pos-1]) {
				fail("Numeric separators are not allowed here.")
			}
			s.pos++
			continue
		}
		if !valid(c) {
			break
		}
		s.pos++
	}
}

func (s *scanner) scanNumber() tok {
	st := s.pos
	c := s.src[s.pos]
	if c == '0' && s.pos+1 < len(s.src) {
		switch s.src[s.pos+1] | 0x20 {
		case 'x', 'b', 'o':
			s.pos += 2
			var valid func(byte) bool
			switch s.src[st+1] | 0x20 {
			case 'x':
				valid = isHexDigit
			case 'b':
				valid = func(c byte) bool { return c == '0' || c == '1' }
			default:
				valid = func(c byte) bool { return c >= '0' && c <= '7' }
			}
			ds := s.pos
			s.scanDigitsSep(valid)
			if s.pos == ds {
				fail("Digit expected.")
			}
			return s.numberEnd(st, true)
		}
		if isDigit(s.src[s.pos+1]) {
			// legacy octal or leading-zero decimal: TypeScript reports an error for both.
			fail("Octal literals are not allowed.")
		}
	}
	s.scanDigitsSep(isDigit)
	decimal := false
	if s.at(s.pos) == '.' {
		s.pos++
		decimal = true
		if isDigit(s.at(s.pos)) {
			s.scanDigitsSep(isDigit)
		}
	}
	if c := s.at(s.pos); c == 'e' || c == 'E' {
		decimal = true
		s.pos++
		if c := s.at(s.pos); c == '+' || c == '-' {
			s.pos++
		}
		if !isDigit(s.at(s.pos)) {
			fail("Digit expected.")
		}
		s.scanDigitsSep(isDigit)
	}
	if decimal {
		if s.at(s.pos) == 'n' {
			fail("A bigint literal must be an integer.")
		}
		return s.numberEnd(st, false)
	}
	return s.numberEnd(st, true)
}

func (s *scanner) numberEnd(st int, intOK bool) tok {
	s.tok = tNum
	if intOK && s.at(s.pos) == 'n' {
		s.pos++
		s.tok = tBigInt
	}
	r, _ := s.runeAt(s.pos)
	if r >= 0 && (isIDStart(r) || r == '\\') {
		fail("An identifier or keyword cannot immediately follow a numeric literal.")
	}
	s.val = s.src[st:s.pos]
	return s.tok
}

// scanString scans a quoted string at s.pos and returns its cooked value (WTF-8).
func (s *scanner) scanString(jsxAttr bool) string {
	quote := s.src[s.pos]
	s.pos++
	var sb strings.Builder
	st := s.pos
	for {
		if s.pos >= len(s.src) {
			fail("Unterminated string literal.")
		}
		c := s.src[s.pos]
		if c == quote {
			sb.WriteString(s.src[st:s.pos])
			s.pos++
			break
		}
		if c == '\\' && !jsxAttr {
			sb.WriteString(s.src[st:s.pos])
			s.escape(&sb, false, true)
			st = s.pos
			continue
		}
		if (c == '\n' || c == '\r') && !jsxAttr {
			fail("Unterminated string literal.")
		}
		s.pos++
	}
	return fixSurrogates(sb.String())
}

// escape scans one escape sequence at s.pos (a backslash) into sb. In a template
// (report=false) an invalid escape sets invalidEsc and writes the raw text.
func (s *scanner) escape(sb *strings.Builder, template, report bool) {
	st := s.pos
	s.pos++
	if s.pos >= len(s.src) {
		fail("Unexpected end of text.")
	}
	r, n := s.runeAt(s.pos)
	s.pos += n
	invalid := func() {
		if report {
			fail("Invalid escape sequence.")
		}
		s.invalidEsc = true
		sb.WriteString(s.src[st:s.pos])
	}
	switch r {
	case '0':
		if s.pos >= len(s.src) || !isDigit(s.src[s.pos]) {
			sb.WriteByte(0)
			return
		}
		fallthrough
	case '1', '2', '3', '4', '5', '6', '7':
		if s.pos < len(s.src) && s.src[s.pos] >= '0' && s.src[s.pos] <= '7' {
			s.pos++
			if r <= '3' && s.pos < len(s.src) && s.src[s.pos] >= '0' && s.src[s.pos] <= '7' {
				s.pos++
			}
		}
		invalid()
	case '8', '9':
		invalid()
	case 'b':
		sb.WriteByte('\b')
	case 't':
		sb.WriteByte('\t')
	case 'n':
		sb.WriteByte('\n')
	case 'v':
		sb.WriteByte('\v')
	case 'f':
		sb.WriteByte('\f')
	case 'r':
		sb.WriteByte('\r')
	case '\'', '"':
		sb.WriteRune(r)
	case 'u':
		if s.at(s.pos) == '{' {
			j := s.pos + 1
			for j < len(s.src) && isHexDigit(s.src[j]) {
				j++
			}
			if j == s.pos+1 || s.at(j) != '}' {
				s.pos = j
				invalid()
				return
			}
			v, err := strconv.ParseUint(s.src[s.pos+1:j], 16, 32)
			if err != nil || v > 0x10FFFF {
				s.pos = j
				invalid()
				return
			}
			s.pos = j + 1
			writeCodeUnit(sb, rune(v))
			return
		}
		for k := 0; k < 4; k++ {
			if !isHexDigit(s.at(s.pos)) {
				invalid()
				return
			}
			s.pos++
		}
		v, _ := strconv.ParseUint(s.src[s.pos-4:s.pos], 16, 32)
		writeCodeUnit(sb, rune(v))
	case 'x':
		for k := 0; k < 2; k++ {
			if !isHexDigit(s.at(s.pos)) {
				invalid()
				return
			}
			s.pos++
		}
		v, _ := strconv.ParseUint(s.src[s.pos-2:s.pos], 16, 32)
		sb.WriteRune(rune(v))
	case '\r':
		if s.at(s.pos) == '\n' {
			s.pos++
		}
	case '\n', 0x2028, 0x2029:
	default:
		sb.WriteString(s.src[s.pos-n : s.pos])
	}
}

// writeCodeUnit writes a code point; a surrogate is written as WTF-8 (fixSurrogates pairs them).
func writeCodeUnit(sb *strings.Builder, r rune) {
	if r >= 0xD800 && r <= 0xDFFF {
		sb.WriteByte(byte(0xE0 | r>>12))
		sb.WriteByte(byte(0x80 | (r>>6)&0x3F))
		sb.WriteByte(byte(0x80 | r&0x3F))
		return
	}
	sb.WriteRune(r)
}

// fixSurrogates joins WTF-8 encoded surrogate pairs into UTF-8.
func fixSurrogates(s string) string {
	if !strings.Contains(s, "\xED") {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0xED && i+5 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xAF && s[i+3] == 0xED && s[i+4] >= 0xB0 && s[i+4] <= 0xBF {
			hi := rune(0xD000) | rune(s[i+1]&0x3F)<<6 | rune(s[i+2]&0x3F)
			lo := rune(0xD000) | rune(s[i+4]&0x3F)<<6 | rune(s[i+5]&0x3F)
			sb.WriteRune(0x10000 + (hi-0xD800)<<10 + (lo - 0xDC00))
			i += 5
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

// scanTemplate scans a template token starting at ` (head) or } (middle/tail).
func (s *scanner) scanTemplate(backtick bool) tok {
	s.pos++
	var sb strings.Builder
	st := s.pos
	for {
		if s.pos >= len(s.src) {
			fail("Unterminated template literal.")
		}
		c := s.src[s.pos]
		if c == '`' {
			sb.WriteString(s.src[st:s.pos])
			s.pos++
			if backtick {
				s.tok = tNoSubTpl
			} else {
				s.tok = tTplTail
			}
			break
		}
		if c == '$' && s.at(s.pos+1) == '{' {
			sb.WriteString(s.src[st:s.pos])
			s.pos += 2
			if backtick {
				s.tok = tTplHead
			} else {
				s.tok = tTplMiddle
			}
			break
		}
		if c == '\\' {
			sb.WriteString(s.src[st:s.pos])
			s.escape(&sb, true, false)
			st = s.pos
			continue
		}
		if c == '\r' {
			sb.WriteString(s.src[st:s.pos])
			s.pos++
			if s.at(s.pos) == '\n' {
				s.pos++
			}
			sb.WriteByte('\n')
			st = s.pos
			continue
		}
		s.pos++
	}
	s.val = fixSurrogates(sb.String())
	return s.tok
}

// reScanTemplate rescans a `}` as a template middle/tail.
func (s *scanner) reScanTemplate() tok {
	s.pos = s.start
	s.invalidEsc = false
	return s.scanTemplate(false)
}

// reScanGreater is reScanGreaterToken.
func (s *scanner) reScanGreater() tok {
	if s.tok == tGt {
		p := s.pos
		if s.at(p) == '>' {
			if s.at(p+1) == '>' {
				if s.at(p+2) == '=' {
					return s.set(tGtGtGtEq, 3)
				}
				return s.set(tGtGtGt, 2)
			}
			if s.at(p+1) == '=' {
				return s.set(tGtGtEq, 2)
			}
			return s.set(tGtGt, 1)
		}
		if s.at(p) == '=' {
			return s.set(tGtEq, 1)
		}
	}
	return s.tok
}

// reScanLessThan is reScanLessThanToken.
func (s *scanner) reScanLessThan() tok {
	if s.tok == tLtLt {
		s.pos = s.start + 1
		s.tok = tLt
	}
	return s.tok
}

// reScanSlash is reScanSlashToken: scans a regular expression literal.
func (s *scanner) reScanSlash() tok {
	if s.tok != tSlash && s.tok != tSlashEq {
		return s.tok
	}
	p := s.start + 1
	inEscape, inClass := false, false
	for {
		if p >= len(s.src) {
			fail("Unterminated regular expression literal.")
		}
		r, n := s.runeAt(p)
		if isLineBreak(r) {
			fail("Unterminated regular expression literal.")
		}
		if inEscape {
			inEscape = false
		} else if r == '/' && !inClass {
			break
		} else if r == '[' {
			inClass = true
		} else if r == '\\' {
			inEscape = true
		} else if r == ']' {
			inClass = false
		}
		p += n
	}
	p++
	fs := p
	for p < len(s.src) {
		r, n := s.runeAt(p)
		if !isIDPart(r) {
			break
		}
		p += n
	}
	flags := s.src[fs:p]
	seen := map[rune]bool{}
	for _, f := range flags {
		if !strings.ContainsRune("dgimsuyv", f) {
			fail("Unknown regular expression flag.")
		}
		seen[f] = true
	}
	s.pos = p
	s.tok = tRegex
	s.val = s.src[s.start:p]
	return tRegex
}

// scanJsxToken is scanner.scanJsxToken (no trivia).
func (s *scanner) scanJsxToken() tok {
	s.fullStart = s.pos
	s.start = s.pos
	s.nl = false
	if s.pos >= len(s.src) {
		s.tok = tEOF
		return tEOF
	}
	c := s.src[s.pos]
	if c == '<' {
		if s.at(s.pos+1) == '/' {
			return s.set(tLtSlash, 2)
		}
		return s.set(tLt, 1)
	}
	if c == '{' {
		return s.set(tLBrace, 1)
	}
	firstNonWS := 0
	for s.pos < len(s.src) {
		r, n := s.runeAt(s.pos)
		if r == '{' || r == '<' {
			break
		}
		if r == '>' {
			fail("Unexpected token. Did you mean `{'>'}` or `&gt;`?")
		}
		if r == '}' {
			fail("Unexpected token. Did you mean `{'}'}` or `&rbrace;`?")
		}
		if isLineBreak(r) && firstNonWS == 0 {
			firstNonWS = -1
		} else if !(isLineBreak(r) || isWhiteSpaceSingleLine(r)) {
			firstNonWS = s.pos
		}
		s.pos += n
	}
	s.val = s.src[s.fullStart:s.pos]
	if firstNonWS == -1 {
		s.tok = tJsxTextWS
	} else {
		s.tok = tJsxText
	}
	return s.tok
}

// reScanJsx is reScanJsxToken.
func (s *scanner) reScanJsx() tok {
	s.pos = s.fullStart
	s.dropCommentsFrom(s.fullStart)
	return s.scanJsxToken()
}

// scanJsxIdentifier extends an identifier-or-keyword token with '-' parts.
func (s *scanner) scanJsxIdentifier() {
	if s.tok != tIdent {
		return
	}
	for s.pos < len(s.src) {
		if s.src[s.pos] == '-' {
			s.val += "-"
			s.pos++
			continue
		}
		old := s.pos
		s.val += s.scanIdentRest("")
		if s.pos == old {
			break
		}
	}
}

// scanJsxAttributeValue scans a quoted JSX attribute string or a normal token.
func (s *scanner) scanJsxAttributeValue() tok {
	s.fullStart = s.pos
	c := s.at(s.pos)
	if c == '"' || c == '\'' {
		// TypeScript does not skip trivia here: the value must follow '=' directly.
		s.start = s.pos
		s.nl = false
		s.val = s.scanString(true)
		s.tok = tStr
		return tStr
	}
	return s.scan()
}

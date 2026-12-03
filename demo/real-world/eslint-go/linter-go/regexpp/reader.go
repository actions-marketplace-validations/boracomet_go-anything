// Ports node_modules/@eslint-community/regexpp/index.js: Reader (legacyImpl, unicodeImpl),
// RegExpSyntaxError, newRegExpSyntaxError, and the character helpers.

package regexpp

import "errors"

// RegExpSyntaxError is regexpp's RegExpSyntaxError: Message is the whole message
// ("Invalid regular expression: /(/: Unterminated group"), Index a UTF-16 offset.
type RegExpSyntaxError struct {
	Message string
	Index   int
}

func (e *RegExpSyntaxError) Error() string { return e.Message }

// ErrUnknown is regexpp's `new Error("UnknownError")`, thrown when the parser's state does not
// match the validator's events (it should not happen).
var ErrUnknown = errors.New("UnknownError")

type srcKind uint8

const (
	srcLiteral srcKind = iota + 1
	srcFlags
	srcPattern
)

type srcCtx struct {
	source     []uint16
	start, end int
	kind       srcKind
}

// newRegExpSyntaxError ports newRegExpSyntaxError.
func newRegExpSyntaxError(ctx *srcCtx, unicode, unicodeSets bool, index int, message string) *RegExpSyntaxError {
	source := ""
	if ctx != nil {
		switch ctx.kind {
		case srcLiteral:
			literal := sliceUnits(ctx.source, ctx.start, ctx.end)
			if len(literal) > 0 {
				source = ": " + wtf8(literal)
			}
		case srcPattern:
			pattern := sliceUnits(ctx.source, ctx.start, ctx.end)
			flagsText := ""
			if unicode {
				flagsText += "u"
			}
			if unicodeSets {
				flagsText += "v"
			}
			source = ": /" + wtf8(pattern) + "/" + flagsText
		}
	}
	return &RegExpSyntaxError{Message: "Invalid regular expression" + source + ": " + message, Index: index}
}

// reader is regexpp's Reader over UTF-16 code units: at() reads a code unit (legacy) or a
// code point (unicode; a pair may straddle end, as String#codePointAt reads past it).
type reader struct {
	unicode bool
	s       []uint16
	i       int
	end     int
	cp1     int
	w1      int
	cp2     int
	w2      int
	cp3     int
	w3      int
	cp4     int
}

func (r *reader) at(i int) int {
	if i >= r.end || i >= len(r.s) || i < 0 {
		return -1
	}
	c := int(r.s[i])
	if r.unicode && c >= 0xd800 && c <= 0xdbff && i+1 < len(r.s) {
		d := int(r.s[i+1])
		if d >= 0xdc00 && d <= 0xdfff {
			return (c-0xd800)*0x400 + (d - 0xdc00) + 0x10000
		}
	}
	return c
}

func (r *reader) width(c int) int {
	if r.unicode && c > 0xffff {
		return 2
	}
	return 1
}

func (r *reader) reset(source []uint16, start, end int, uFlag bool) {
	r.unicode = uFlag
	r.s = source
	r.end = end
	r.rewind(start)
}

func (r *reader) rewind(index int) {
	r.i = index
	r.cp1 = r.at(index)
	r.w1 = r.width(r.cp1)
	r.cp2 = r.at(index + r.w1)
	r.w2 = r.width(r.cp2)
	r.cp3 = r.at(index + r.w1 + r.w2)
	r.w3 = r.width(r.cp3)
	r.cp4 = r.at(index + r.w1 + r.w2 + r.w3)
}

func (r *reader) advance() {
	if r.cp1 != -1 {
		r.i += r.w1
		r.cp1 = r.cp2
		r.w1 = r.w2
		r.cp2 = r.cp3
		r.w2 = r.width(r.cp2)
		r.cp3 = r.cp4
		r.w3 = r.width(r.cp3)
		r.cp4 = r.at(r.i + r.w1 + r.w2 + r.w3)
	}
}

func (r *reader) eat(cp int) bool {
	if r.cp1 == cp {
		r.advance()
		return true
	}
	return false
}

func (r *reader) eat2(cp1, cp2 int) bool {
	if r.cp1 == cp1 && r.cp2 == cp2 {
		r.advance()
		r.advance()
		return true
	}
	return false
}

func (r *reader) eat3(cp1, cp2, cp3 int) bool {
	if r.cp1 == cp1 && r.cp2 == cp2 && r.cp3 == cp3 {
		r.advance()
		r.advance()
		r.advance()
		return true
	}
	return false
}

// --- text helpers -------------------------------------------------------------------------

// sliceUnits is String#slice on code units (start and end clamped as slice clamps them).
func sliceUnits(s []uint16, start, end int) []uint16 {
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	if start >= end {
		return nil
	}
	return s[start:end]
}

// wtf8 returns the UTF-16 units as a Go string: pairs as one code point, lone surrogates in
// their three-byte (WTF-8) form.
func wtf8(units []uint16) string {
	b := make([]byte, 0, len(units))
	for i := 0; i < len(units); i++ {
		u := int(units[i])
		if u >= 0xd800 && u <= 0xdbff && i+1 < len(units) && units[i+1] >= 0xdc00 && units[i+1] <= 0xdfff {
			u = 0x10000 + (u-0xd800)<<10 + (int(units[i+1]) - 0xdc00)
			i++
		}
		b = appendCodePoint(b, u)
	}
	return string(b)
}

// fromCodePoint is String.fromCodePoint for one code point (a lone surrogate in WTF-8).
func fromCodePoint(cp int) string { return string(appendCodePoint(nil, cp)) }

func appendCodePoint(dst []byte, r int) []byte {
	switch {
	case r < 0x80:
		return append(dst, byte(r))
	case r < 0x800:
		return append(dst, 0xC0|byte(r>>6), 0x80|byte(r)&0x3F)
	case r < 0x10000:
		return append(dst, 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
	}
	return append(dst, 0xF0|byte(r>>18), 0x80|byte(r>>12)&0x3F, 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
}

// toUTF16 returns s (UTF-8 or WTF-8) as UTF-16 code units.
func toUTF16(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		var r rune
		var n int
		switch {
		case c < 0x80:
			r, n = rune(c), 1
		case c < 0xE0 && i+1 < len(s):
			r, n = rune(c&0x1F)<<6|rune(s[i+1]&0x3F), 2
		case c < 0xF0 && i+2 < len(s):
			r, n = rune(c&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F), 3
		case c >= 0xF0 && i+3 < len(s):
			r, n = rune(c&0x07)<<18|rune(s[i+1]&0x3F)<<12|rune(s[i+2]&0x3F)<<6|rune(s[i+3]&0x3F), 4
		default:
			r, n = 0xFFFD, 1
		}
		i += n
		if r >= 0x10000 {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			out = append(out, uint16(r))
		}
	}
	return out
}

// UTF16 returns s (UTF-8, or WTF-8 for lone surrogates) as the UTF-16 code units JavaScript
// holds; offsets in this package index this slice.
func UTF16(s string) []uint16 { return toUTF16(s) }

// WTF8 returns UTF-16 code units as a Go string (lone surrogates in WTF-8).
func WTF8(units []uint16) string { return wtf8(units) }

const (
	chBackspace          = 0x08
	chTab                = 0x09
	chLineFeed           = 0x0a
	chLineTab            = 0x0b
	chFormFeed           = 0x0c
	chCarriageReturn     = 0x0d
	chExclamation        = 0x21
	chNumberSign         = 0x23
	chDollar             = 0x24
	chPercent            = 0x25
	chAmpersand          = 0x26
	chLeftParen          = 0x28
	chRightParen         = 0x29
	chAsterisk           = 0x2a
	chPlus               = 0x2b
	chComma              = 0x2c
	chHyphen             = 0x2d
	chFullStop           = 0x2e
	chSolidus            = 0x2f
	chDigit0             = 0x30
	chDigit1             = 0x31
	chDigit7             = 0x37
	chDigit9             = 0x39
	chColon              = 0x3a
	chSemicolon          = 0x3b
	chLessThan           = 0x3c
	chEquals             = 0x3d
	chGreaterThan        = 0x3e
	chQuestion           = 0x3f
	chAt                 = 0x40
	chUpperA             = 0x41
	chUpperB             = 0x42
	chUpperD             = 0x44
	chUpperF             = 0x46
	chUpperP             = 0x50
	chUpperS             = 0x53
	chUpperW             = 0x57
	chUpperZ             = 0x5a
	chLowLine            = 0x5f
	chLowerA             = 0x61
	chLowerB             = 0x62
	chLowerC             = 0x63
	chLowerD             = 0x64
	chLowerF             = 0x66
	chLowerG             = 0x67
	chLowerI             = 0x69
	chLowerK             = 0x6b
	chLowerM             = 0x6d
	chLowerN             = 0x6e
	chLowerP             = 0x70
	chLowerQ             = 0x71
	chLowerR             = 0x72
	chLowerS             = 0x73
	chLowerT             = 0x74
	chLowerU             = 0x75
	chLowerV             = 0x76
	chLowerW             = 0x77
	chLowerX             = 0x78
	chLowerY             = 0x79
	chLowerZ             = 0x7a
	chLeftSquare         = 0x5b
	chBackslash          = 0x5c
	chRightSquare        = 0x5d
	chCircumflex         = 0x5e
	chGrave              = 0x60
	chLeftCurly          = 0x7b
	chVerticalLine       = 0x7c
	chRightCurly         = 0x7d
	chTilde              = 0x7e
	chZWNJ               = 0x200c
	chZWJ                = 0x200d
	chLineSeparator      = 0x2028
	chParagraphSeparator = 0x2029
	minCodePoint         = 0x00
	maxCodePoint         = 0x10ffff
)

func isLatinLetter(c int) bool {
	return (c >= chUpperA && c <= chUpperZ) || (c >= chLowerA && c <= chLowerZ)
}

func isDecimalDigit(c int) bool { return c >= chDigit0 && c <= chDigit9 }

func isOctalDigit(c int) bool { return c >= chDigit0 && c <= chDigit7 }

func isHexDigit(c int) bool {
	return (c >= chDigit0 && c <= chDigit9) || (c >= chUpperA && c <= chUpperF) || (c >= chLowerA && c <= chLowerF)
}

func isLineTerminator(c int) bool {
	return c == chLineFeed || c == chCarriageReturn || c == chLineSeparator || c == chParagraphSeparator
}

func isValidUnicode(c float64) bool { return c >= minCodePoint && c <= maxCodePoint }

func digitToInt(c int) int {
	if c >= chLowerA && c <= chLowerF {
		return c - chLowerA + 10
	}
	if c >= chUpperA && c <= chUpperF {
		return c - chUpperA + 10
	}
	return c - chDigit0
}

func isLeadSurrogate(c int) bool { return c >= 0xd800 && c <= 0xdbff }

func isTrailSurrogate(c int) bool { return c >= 0xdc00 && c <= 0xdfff }

func combineSurrogatePair(lead, trail int) int {
	return (lead-0xd800)*0x400 + (trail - 0xdc00) + 0x10000
}

func isSyntaxCharacter(cp int) bool {
	switch cp {
	case chCircumflex, chDollar, chBackslash, chFullStop, chAsterisk, chPlus, chQuestion,
		chLeftParen, chRightParen, chLeftSquare, chRightSquare, chLeftCurly, chRightCurly, chVerticalLine:
		return true
	}
	return false
}

func isClassSetReservedDoublePunctuatorCharacter(cp int) bool {
	switch cp {
	case chAmpersand, chExclamation, chNumberSign, chDollar, chPercent, chAsterisk, chPlus,
		chComma, chFullStop, chColon, chSemicolon, chLessThan, chEquals, chGreaterThan,
		chQuestion, chAt, chCircumflex, chGrave, chTilde:
		return true
	}
	return false
}

func isClassSetSyntaxCharacter(cp int) bool {
	switch cp {
	case chLeftParen, chRightParen, chLeftSquare, chRightSquare, chLeftCurly, chRightCurly,
		chSolidus, chHyphen, chBackslash, chVerticalLine:
		return true
	}
	return false
}

func isClassSetReservedPunctuator(cp int) bool {
	switch cp {
	case chAmpersand, chHyphen, chExclamation, chNumberSign, chPercent, chComma, chColon,
		chSemicolon, chLessThan, chEquals, chGreaterThan, chAt, chGrave, chTilde:
		return true
	}
	return false
}

func isIdentifierStartChar(cp int) bool {
	return isIDStart(cp) || cp == chDollar || cp == chLowLine
}

func isIdentifierPartChar(cp int) bool {
	return isIDContinue(cp) || cp == chDollar || cp == chZWNJ || cp == chZWJ
}

func isUnicodePropertyNameCharacter(cp int) bool { return isLatinLetter(cp) || cp == chLowLine }

func isUnicodePropertyValueCharacter(cp int) bool {
	return isUnicodePropertyNameCharacter(cp) || isDecimalDigit(cp)
}

func isRegularExpressionModifier(ch int) bool {
	return ch == chLowerI || ch == chLowerM || ch == chLowerS
}

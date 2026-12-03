// Port of micromark-util-character 2.1.1, micromark-util-classify-character 2.0.1,
// micromark-util-normalize-identifier 2.0.1,
// micromark-util-decode-numeric-character-reference 2.0.2, micromark-util-decode-string 2.0.1,
// micromark-util-html-tag-name 2.0.1, decode-named-character-reference 1.3.0 and
// micromark-factory-{space,whitespace,label,title,destination} 2.x.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark). decode-named-character-reference is MIT licensed, Copyright (c) Titus
// Wormer <tituswormer@gmail.com> (LICENSE-decode-named-character-reference).
package markdown

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

func asciiAlpha(c int) bool        { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') }
func asciiDigit(c int) bool        { return c >= '0' && c <= '9' }
func asciiAlphanumeric(c int) bool { return asciiAlpha(c) || asciiDigit(c) }
func asciiHexDigit(c int) bool {
	return asciiDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// /[#-'*+\--9=?A-Z^-~]/
func asciiAtext(c int) bool {
	return (c >= '#' && c <= '\'') || c == '*' || c == '+' || (c >= '-' && c <= '9') || c == '=' || c == '?' || (c >= 'A' && c <= 'Z') || (c >= '^' && c <= '~')
}

func asciiControl(c int) bool { return c != codeEOF && (c < ' ' || c == 0x7f) }

// /[!-/:-@[-`{-~]/
func asciiPunctuation(c int) bool {
	return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

func markdownLineEnding(c int) bool        { return c != codeEOF && c < codeHT }
func markdownLineEndingOrSpace(c int) bool { return c != codeEOF && (c < 0 || c == ' ') }
func markdownSpace(c int) bool             { return c == codeHT || c == codeVS || c == ' ' }

// isJSWhitespace is JS's /\s/ for one UTF-16 code unit.
func isJSWhitespace(r int) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func unicodeWhitespace(c int) bool { return c != codeEOF && c > -1 && c <= 0xFFFF && isJSWhitespace(c) }

func unicodePunctuation(c int) bool {
	return c != codeEOF && c > -1 && c <= 0xFFFF && inTable(punctPSTable, rune(c))
}

const (
	groupWhitespace  = 1
	groupPunctuation = 2
)

func classifyCharacter(c int) int {
	if c == codeEOF || markdownLineEndingOrSpace(c) || unicodeWhitespace(c) {
		return groupWhitespace
	}
	if unicodePunctuation(c) {
		return groupPunctuation
	}
	return 0
}

// normalizeIdentifier: collapse markdown whitespace, trim, lower then upper case.
func normalizeIdentifier(value string) string {
	var b strings.Builder
	inWS := false
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\t' || c == '\n' || c == '\r' || c == ' ' {
			if !inWS {
				b.WriteByte(' ')
			}
			inWS = true
			continue
		}
		inWS = false
		b.WriteByte(c)
	}
	s := b.String()
	s = strings.TrimPrefix(s, " ")
	s = strings.TrimSuffix(s, " ")
	return jsLowerUpperString(s)
}

// jsLowerUpper applies toLowerCase().toUpperCase() as JS does (full case mapping).
func jsLowerUpperString(s string) string {
	var b strings.Builder
	for _, r := range s {
		if m, ok := jsLowerUpper[r]; ok {
			b.WriteString(m)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func decodeNumericCharacterReference(value string, base int) string {
	n, err := strconv.ParseInt(value, base, 64)
	if err != nil {
		return "�"
	}
	code := n
	if code < '\t' || code == 0x0b || (code > '\r' && code < ' ') || (code > '~' && code < 160) ||
		(code > 55295 && code < 57344) || (code > 64975 && code < 65008) ||
		code&65535 == 65535 || code&65535 == 65534 || code > 1114111 {
		return "�"
	}
	return string(rune(code))
}

func decodeNamedCharacterReference(value string) (string, bool) {
	v, ok := characterEntities[value]
	return v, ok
}

// decodeString: /\\([!-/:-@[-`{-~])|&(#(?:\d{1,7}|x[\da-f]{1,6})|[\da-z]{1,31});/gi
func decodeString(value string) string {
	if !strings.ContainsAny(value, "\\&") {
		return value
	}
	var b strings.Builder
	i := 0
	for i < len(value) {
		c := value[i]
		if c == '\\' && i+1 < len(value) && asciiPunctuation(int(value[i+1])) {
			b.WriteByte(value[i+1])
			i += 2
			continue
		}
		if c == '&' {
			if s, n, ok := matchReference(value[i:]); ok {
				b.WriteString(s)
				i += n
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func matchReference(s string) (string, int, bool) {
	// s starts with '&'
	j := 1
	if j < len(s) && s[j] == '#' {
		j++
		if j < len(s) && (s[j] == 'x' || s[j] == 'X') {
			k := j + 1
			for k < len(s) && k-(j+1) < 6 && asciiHexDigit(int(s[k])) {
				k++
			}
			if k > j+1 && k < len(s) && s[k] == ';' {
				return decodeNumericCharacterReference(s[j+1:k], 16), k + 1, true
			}
			// fall through to decimal (x is not a digit): no match
			return "", 0, false
		}
		k := j
		for k < len(s) && k-j < 7 && asciiDigit(int(s[k])) {
			k++
		}
		if k > j && k < len(s) && s[k] == ';' {
			return decodeNumericCharacterReference(s[j:k], 10), k + 1, true
		}
		return "", 0, false
	}
	k := j
	for k < len(s) && k-j < 31 && asciiAlphanumeric(int(s[k])) {
		k++
	}
	if k > j && k < len(s) && s[k] == ';' {
		if v, ok := decodeNamedCharacterReference(s[j:k]); ok {
			return v, k + 1, true
		}
		return s[:k+1], k + 1, true
	}
	return "", 0, false
}

var htmlBlockNames = map[string]bool{}
var htmlRawNames = map[string]bool{"pre": true, "script": true, "style": true, "textarea": true}

func init() {
	for _, n := range []string{"address", "article", "aside", "base", "basefont", "blockquote", "body", "caption", "center", "col", "colgroup", "dd", "details", "dialog", "dir", "div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form", "frame", "frameset", "h1", "h2", "h3", "h4", "h5", "h6", "head", "header", "hr", "html", "iframe", "legend", "li", "link", "main", "menu", "menuitem", "nav", "noframes", "ol", "optgroup", "option", "p", "param", "search", "section", "summary", "table", "tbody", "td", "tfoot", "th", "thead", "title", "tr", "track", "ul"} {
		htmlBlockNames[n] = true
	}
}

func firstRune(s string) int {
	if s == "" {
		return codeEOF
	}
	r, _ := utf8.DecodeRuneInString(s)
	return int(r)
}

// ---- factories ----

func factorySpace(e *effects, ok state, typ string, max int) state {
	limit := 1 << 60
	if max > 0 {
		limit = max - 1
	}
	size := 0
	var prefix state
	prefix = func(code int) state {
		if markdownSpace(code) && size < limit {
			size++
			e.consume(code)
			return prefix
		}
		if markdownSpace(code) {
			size++
		}
		e.exit(typ)
		return ok(code)
	}
	return func(code int) state {
		if markdownSpace(code) {
			e.enter(typ)
			return prefix(code)
		}
		return ok(code)
	}
}

func factoryWhitespace(e *effects, ok state) state {
	seen := false
	var start state
	start = func(code int) state {
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			seen = true
			return start
		}
		if markdownSpace(code) {
			t := tLineSuffix
			if seen {
				t = tLinePrefix
			}
			return factorySpace(e, start, t, 0)(code)
		}
		return ok(code)
	}
	return start
}

func factoryLabel(c *tc, e *effects, ok, nok state, typ, markerType, stringType string) state {
	size := 0
	seen := false
	var atBreak, labelInside, labelEscape state
	atBreak = func(code int) state {
		if size > 999 || code == codeEOF || code == '[' || (code == ']' && !seen) {
			return nok(code)
		}
		if code == ']' {
			e.exit(stringType)
			e.enter(markerType)
			e.consume(code)
			e.exit(markerType)
			e.exit(typ)
			return ok
		}
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return atBreak
		}
		e.enter(tChunkString).contentType = "string"
		return labelInside(code)
	}
	labelInside = func(code int) state {
		if code == codeEOF || code == '[' || code == ']' || markdownLineEnding(code) || func() bool { s := size; size++; return s > 999 }() {
			e.exit(tChunkString)
			return atBreak(code)
		}
		e.consume(code)
		if !seen {
			seen = !markdownSpace(code)
		}
		if code == '\\' {
			return labelEscape
		}
		return labelInside
	}
	labelEscape = func(code int) state {
		if code == '[' || code == '\\' || code == ']' {
			e.consume(code)
			size++
			return labelInside
		}
		return labelInside(code)
	}
	return func(code int) state {
		e.enter(typ)
		e.enter(markerType)
		e.consume(code)
		e.exit(markerType)
		e.enter(stringType)
		return atBreak
	}
}

func factoryTitle(e *effects, ok, nok state, typ, markerType, stringType string) state {
	var marker int
	var begin, atBreak, inside, escape state
	begin = func(code int) state {
		if code == marker {
			e.enter(markerType)
			e.consume(code)
			e.exit(markerType)
			e.exit(typ)
			return ok
		}
		e.enter(stringType)
		return atBreak(code)
	}
	atBreak = func(code int) state {
		if code == marker {
			e.exit(stringType)
			return begin(marker)
		}
		if code == codeEOF {
			return nok(code)
		}
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return factorySpace(e, atBreak, tLinePrefix, 0)
		}
		e.enter(tChunkString).contentType = "string"
		return inside(code)
	}
	inside = func(code int) state {
		if code == marker || code == codeEOF || markdownLineEnding(code) {
			e.exit(tChunkString)
			return atBreak(code)
		}
		e.consume(code)
		if code == '\\' {
			return escape
		}
		return inside
	}
	escape = func(code int) state {
		if code == marker || code == '\\' {
			e.consume(code)
			return inside
		}
		return inside(code)
	}
	return func(code int) state {
		if code == '"' || code == '\'' || code == '(' {
			e.enter(typ)
			e.enter(markerType)
			e.consume(code)
			e.exit(markerType)
			if code == '(' {
				marker = ')'
			} else {
				marker = code
			}
			return begin
		}
		return nok(code)
	}
}

func factoryDestination(e *effects, ok, nok state, typ, literalType, literalMarkerType, rawType, stringType string, max int) state {
	limit := 1 << 60
	if max > 0 {
		limit = max
	}
	balance := 0
	var enclosedBefore, enclosed, enclosedEscape, raw, rawEscape state
	enclosedBefore = func(code int) state {
		if code == '>' {
			e.enter(literalMarkerType)
			e.consume(code)
			e.exit(literalMarkerType)
			e.exit(literalType)
			e.exit(typ)
			return ok
		}
		e.enter(stringType)
		e.enter(tChunkString).contentType = "string"
		return enclosed(code)
	}
	enclosed = func(code int) state {
		if code == '>' {
			e.exit(tChunkString)
			e.exit(stringType)
			return enclosedBefore(code)
		}
		if code == codeEOF || code == '<' || markdownLineEnding(code) {
			return nok(code)
		}
		e.consume(code)
		if code == '\\' {
			return enclosedEscape
		}
		return enclosed
	}
	enclosedEscape = func(code int) state {
		if code == '<' || code == '>' || code == '\\' {
			e.consume(code)
			return enclosed
		}
		return enclosed(code)
	}
	raw = func(code int) state {
		if balance == 0 && (code == codeEOF || code == ')' || markdownLineEndingOrSpace(code)) {
			e.exit(tChunkString)
			e.exit(stringType)
			e.exit(rawType)
			e.exit(typ)
			return ok(code)
		}
		if balance < limit && code == '(' {
			e.consume(code)
			balance++
			return raw
		}
		if code == ')' {
			e.consume(code)
			balance--
			return raw
		}
		if code == codeEOF || code == ' ' || code == '(' || asciiControl(code) {
			return nok(code)
		}
		e.consume(code)
		if code == '\\' {
			return rawEscape
		}
		return raw
	}
	rawEscape = func(code int) state {
		if code == '(' || code == ')' || code == '\\' {
			e.consume(code)
			return raw
		}
		return raw(code)
	}
	return func(code int) state {
		if code == '<' {
			e.enter(typ)
			e.enter(literalType)
			e.enter(literalMarkerType)
			e.consume(code)
			e.exit(literalMarkerType)
			return enclosedBefore
		}
		if code == codeEOF || code == ' ' || code == ')' || asciiControl(code) {
			return nok(code)
		}
		e.enter(typ)
		e.enter(rawType)
		e.enter(stringType)
		e.enter(tChunkString).contentType = "string"
		return raw(code)
	}
}

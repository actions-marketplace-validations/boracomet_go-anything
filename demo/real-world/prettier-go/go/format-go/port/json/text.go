// Ports Prettier 3.10.1's text utilities: src/utilities/skip.js, skip-newline.js,
// skip-inline-comment.js, skip-trailing-comment.js, has-newline.js, has-newline-in-range.js,
// is-next-line-empty.js, is-previous-line-empty.js, print-number.js, print-string.js,
// make-string.js and get-preferred-quote.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
//
// Positions are rune indexes into the text. Prettier counts UTF-16 code units; every test here
// compares characters with ASCII, U+2028/U+2029 or JavaScript whitespace (all in the BMP), so
// the answers are the same.
package json

import (
	"math"
	"strconv"
	"strings"

	"format_go/port/options"
)

// noIndex is `false` in the skip functions.
const noIndex = math.MinInt

// isJSSpace is JavaScript's /\s/ (WhiteSpace and LineTerminator).
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrimEnd(s string) string   { return strings.TrimRightFunc(s, isJSSpace) }
func jsTrimStart(s string) string { return strings.TrimLeftFunc(s, isJSSpace) }
func jsTrim(s string) string      { return strings.TrimFunc(s, isJSSpace) }

func charAt(text []rune, i int) rune {
	if i < 0 || i >= len(text) {
		return -1
	}
	return text[i]
}

func skip(pred func(rune) bool) func(text []rune, start int, backwards bool) int {
	return func(text []rune, start int, backwards bool) int {
		if start == noIndex {
			return noIndex
		}
		cursor := start
		for cursor >= 0 && cursor < len(text) {
			if !pred(text[cursor]) {
				return cursor
			}
			if backwards {
				cursor--
			} else {
				cursor++
			}
		}
		if cursor == -1 || cursor == len(text) {
			return cursor
		}
		return noIndex
	}
}

var (
	skipSpaces               = skip(func(r rune) bool { return r == ' ' || r == '\t' })
	skipToLineEnd            = skip(func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' })
	skipEverythingButNewLine = skip(func(r rune) bool { return r != '\n' && r != '\r' })
)

func isNewlineChar(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

func skipNewline(text []rune, start int, backwards bool) int {
	if start == noIndex {
		return noIndex
	}
	ch := charAt(text, start)
	if backwards {
		if charAt(text, start-1) == '\r' && ch == '\n' {
			return start - 2
		}
		if isNewlineChar(ch) {
			return start - 1
		}
	} else {
		if ch == '\r' && charAt(text, start+1) == '\n' {
			return start + 2
		}
		if isNewlineChar(ch) {
			return start + 1
		}
	}
	return start
}

func skipInlineComment(text []rune, start int) int {
	if start == noIndex {
		return noIndex
	}
	if charAt(text, start) == '/' && charAt(text, start+1) == '*' {
		for i := start + 2; i < len(text); i++ {
			if text[i] == '*' && charAt(text, i+1) == '/' {
				return i + 2
			}
		}
	}
	return start
}

func skipTrailingComment(text []rune, start int) int {
	if start == noIndex {
		return noIndex
	}
	if charAt(text, start) == '/' && charAt(text, start+1) == '/' {
		return skipEverythingButNewLine(text, start, false)
	}
	return start
}

func hasNewline(text []rune, start int, backwards bool) bool {
	i := start
	if backwards {
		i = start - 1
	}
	idx := skipSpaces(text, i, backwards)
	idx2 := skipNewline(text, idx, backwards)
	return idx != idx2
}

func hasNewlineInRange(text []rune, start, end int) bool {
	for i := start; i < end && i < len(text); i++ {
		if i >= 0 && text[i] == '\n' {
			return true
		}
	}
	return false
}

func isNextLineEmptyAfterIndex(text []rune, start int) bool {
	oldIdx := noIndex + 1
	idx := start
	for idx != oldIdx {
		oldIdx = idx
		idx = skipToLineEnd(text, idx, false)
		idx = skipInlineComment(text, idx)
		idx = skipSpaces(text, idx, false)
	}
	idx = skipTrailingComment(text, idx)
	idx = skipNewline(text, idx, false)
	return idx != noIndex && hasNewline(text, idx, false)
}

func isPreviousLineEmpty(text []rune, start int) bool {
	idx := start - 1
	idx = skipSpaces(text, idx, true)
	idx = skipNewline(text, idx, true)
	idx = skipSpaces(text, idx, true)
	idx2 := skipNewline(text, idx, true)
	return idx != idx2
}

// printNumber is src/utilities/print-number.js.
func printNumber(raw string) string {
	if len(raw) == 1 {
		return raw
	}
	s := strings.ToLower(raw)
	// Remove unnecessary plus and zeroes from scientific notation:
	// /^([+-]?[\d.]+e)(?:\+|(-))?0*(?=\d)/ -> "$1$2".
	{
		i := 0
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		j := i
		for j < len(s) && (isDigit(rune(s[j])) || s[j] == '.') {
			j++
		}
		if j > i && j < len(s) && s[j] == 'e' {
			head := s[:j+1]
			k := j + 1
			sign := ""
			if k < len(s) && (s[k] == '+' || s[k] == '-') {
				if s[k] == '-' {
					sign = "-"
				}
				k++
			}
			z := k
			for z < len(s) && s[z] == '0' {
				z++
			}
			// 0* backtracks so that a digit follows.
			for z > k && !(z < len(s) && isDigit(rune(s[z]))) {
				z--
			}
			if z < len(s) && isDigit(rune(s[z])) {
				s = head + sign + s[z:]
			}
		}
	}
	// Remove unnecessary scientific notation (1e0): /^([+-]?[\d.]+)e[+-]?0+$/ -> "$1".
	{
		i := 0
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		j := i
		for j < len(s) && (isDigit(rune(s[j])) || s[j] == '.') {
			j++
		}
		if j > i && j < len(s) && s[j] == 'e' {
			k := j + 1
			if k < len(s) && (s[k] == '+' || s[k] == '-') {
				k++
			}
			z := k
			for z < len(s) && s[z] == '0' {
				z++
			}
			if z > k && z == len(s) {
				s = s[:j]
			}
		}
	}
	// Make sure numbers always start with a digit: /^([+-])?\./ -> "$10.".
	if strings.HasPrefix(s, ".") {
		s = "0" + s
	} else if len(s) > 1 && (s[0] == '+' || s[0] == '-') && s[1] == '.' {
		s = s[:1] + "0" + s[1:]
	}
	// Remove extraneous trailing decimal zeroes: /(\.\d+?)0+(?=e|$)/ -> "$1".
	for d := 0; d < len(s); d++ {
		if s[d] != '.' {
			continue
		}
		e := d + 1
		for e < len(s) && isDigit(rune(s[e])) {
			e++
		}
		if !(e == len(s) || s[e] == 'e') {
			continue
		}
		keep := e
		for keep > d+1 && s[keep-1] == '0' {
			keep--
		}
		if keep == d+1 {
			keep = d + 2
		}
		if keep < e {
			s = s[:keep] + s[e:]
			break
		}
	}
	// Remove trailing dot: /\.(?=e|$)/ -> "".
	for d := 0; d < len(s); d++ {
		if s[d] == '.' && (d+1 == len(s) || s[d+1] == 'e') {
			s = s[:d] + s[d+1:]
			break
		}
	}
	return s
}

// isSimpleNumber is key.js's /^(?:\d+|\d+\.\d+)$/.
func isSimpleNumber(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, c := range p {
			if !isDigit(c) {
				return false
			}
		}
	}
	return true
}

// isDecimalRaw reports whether raw is a decimal number literal (no 0x/0o/0b prefix).
func isDecimalRaw(raw string) bool {
	return !(len(raw) > 1 && raw[0] == '0' && strings.ContainsRune("xXoObB", rune(raw[1])))
}

// jsNumberString is JavaScript's Number#toString() (radix 10).
func jsNumberString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	a := math.Abs(f)
	if a >= 1e-7 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64) // 1.5e-07
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[0]
	exp = strings.TrimLeft(exp[1:], "0")
	if exp == "" {
		exp = "0"
	}
	return mant + "e" + string(sign) + exp
}

// jsNumber is Number(raw) for a decimal literal; ok is false for other literals.
func jsNumber(raw string) (float64, bool) {
	if !isDecimalRaw(raw) {
		return 0, false
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f, true
		}
		return 0, false
	}
	return f, true
}

// getPreferredQuote is src/utilities/get-preferred-quote.js.
func getPreferredQuote(text string, preferSingle bool) byte {
	preferred, alternate := byte('"'), byte('\'')
	if preferSingle {
		preferred, alternate = alternate, preferred
	}
	pc, ac := 0, 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case preferred:
			pc++
		case alternate:
			ac++
		}
	}
	if pc > ac {
		return alternate
	}
	return preferred
}

// makeString is src/utilities/make-string.js.
func makeString(raw string, enclosing byte) string {
	other := byte('\'')
	if enclosing == '\'' {
		other = '"'
	}
	var b strings.Builder
	b.WriteByte(enclosing)
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\'' || raw[i+1] == '\\') {
			if raw[i+1] == other {
				b.WriteByte(other)
			} else {
				b.WriteByte('\\')
				b.WriteByte(raw[i+1])
			}
			i++
			continue
		}
		if c == enclosing {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	b.WriteByte(enclosing)
	return b.String()
}

// printString is src/utilities/print-string.js.
func printString(raw string, o *options.Options) string {
	content := raw[1 : len(raw)-1]
	var enclosing byte
	switch {
	case o.Parser == "json" || o.Parser == "jsonc" || o.Parser == "json-stringify" ||
		(o.Parser == "json5" && o.QuoteProps == "preserve" && !o.SingleQuote):
		enclosing = '"'
	default:
		enclosing = getPreferredQuote(content, o.SingleQuote)
	}
	if raw[0] == enclosing {
		return raw
	}
	return makeString(content, enclosing)
}

// jsonStringify is JSON.stringify for a string (well-formed: no lone surrogates here).
func jsonStringify(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte("0123456789abcdef"[r>>4])
				b.WriteByte("0123456789abcdef"[r&15])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// isEs5IdentifierName is is-es5-identifier-name (es5_identifier.go).
func isEs5IdentifierName(s string) bool { return es5IdentifierRe.MatchString(s) }

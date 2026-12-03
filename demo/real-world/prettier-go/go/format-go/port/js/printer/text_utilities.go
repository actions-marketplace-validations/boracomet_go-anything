// Port of Prettier 3.10.1 src/utilities: skip.js, skip-newline.js, has-newline.js,
// has-newline-in-range.js, is-next-line-empty.js, is-previous-line-empty.js,
// get-next-non-space-non-comment-character(-index).js, skip-inline-comment.js,
// skip-trailing-comment.js, print-string.js, make-string.js, get-preferred-quote.js,
// print-number.js, get-alignment-size.js, get-indent-size.js. Offsets are byte offsets.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"regexp"
	"strings"
)

// noIndex is Prettier's `false` index.
const noIndex = -1 << 40

func charAt(text string, i int) byte {
	if i < 0 || i >= len(text) {
		return 0
	}
	return text[i]
}

// isLS reports whether text has U+2028 or U+2029 starting at i.
func isLSAt(text string, i int) bool {
	return i >= 0 && i+2 < len(text) && text[i] == 0xE2 && text[i+1] == 0x80 && (text[i+2] == 0xA8 || text[i+2] == 0xA9)
}

// isLSEndingAt reports whether U+2028/9 ends at byte i (its last byte is i).
func isLSEndingAt(text string, i int) bool { return isLSAt(text, i-2) }

func skipChars(text string, start int, backwards bool, match func(c byte) bool) int {
	if start == noIndex {
		return noIndex
	}
	cursor := start
	for cursor >= 0 && cursor < len(text) {
		if !match(text[cursor]) {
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

func isJSSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

func skipWhitespace(text string, i int, backwards bool) int {
	// /\s/ also matches non-ASCII spaces; treat bytes >= 0x80 as non-space (conservative for
	// what callers use it for).
	return skipChars(text, i, backwards, isJSSpace)
}

func skipSpaces(text string, i int, backwards bool) int {
	return skipChars(text, i, backwards, func(c byte) bool { return c == ' ' || c == '\t' })
}

func skipToLineEnd(text string, i int, backwards bool) int {
	return skipChars(text, i, backwards, func(c byte) bool { return c == ',' || c == ';' || c == ' ' || c == '\t' })
}

func skipEverythingButNewLine(text string, i int, backwards bool) int {
	if i == noIndex {
		return noIndex
	}
	cursor := i
	for cursor >= 0 && cursor < len(text) {
		c := text[cursor]
		if c == '\n' || c == '\r' {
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

func skipNewline(text string, i int, backwards bool) int {
	if i == noIndex {
		return noIndex
	}
	c := charAt(text, i)
	if backwards {
		if charAt(text, i-1) == '\r' && c == '\n' {
			return i - 2
		}
		if c == '\n' || c == '\r' {
			return i - 1
		}
		if isLSEndingAt(text, i) {
			return i - 3
		}
	} else {
		if c == '\r' && charAt(text, i+1) == '\n' {
			return i + 2
		}
		if c == '\n' || c == '\r' {
			return i + 1
		}
		if isLSAt(text, i) {
			return i + 3
		}
	}
	return i
}

func hasNewline(text string, i int, backwards bool) bool {
	start := i
	if backwards {
		start = i - 1
	}
	idx := skipSpaces(text, start, backwards)
	idx2 := skipNewline(text, idx, backwards)
	return idx != idx2
}

func hasNewlineInRange(text string, start, end int) bool {
	for i := start; i < end && i < len(text); i++ {
		if i >= 0 && text[i] == '\n' {
			return true
		}
	}
	return false
}

func skipInlineComment(text string, i int) int {
	if i == noIndex {
		return noIndex
	}
	if charAt(text, i) == '/' && charAt(text, i+1) == '*' {
		for j := i + 2; j < len(text); j++ {
			if text[j] == '*' && charAt(text, j+1) == '/' {
				return j + 2
			}
		}
	}
	return i
}

func skipTrailingComment(text string, i int) int {
	if i == noIndex {
		return noIndex
	}
	if charAt(text, i) == '/' && charAt(text, i+1) == '/' {
		return skipEverythingButNewLine(text, i, false)
	}
	return i
}

func isNextLineEmptyAfterIndex(text string, i int) bool {
	old := noIndex - 1
	idx := i
	for idx != old {
		old = idx
		idx = skipToLineEnd(text, idx, false)
		idx = skipInlineComment(text, idx)
		idx = skipSpaces(text, idx, false)
	}
	idx = skipTrailingComment(text, idx)
	idx = skipNewline(text, idx, false)
	return idx != noIndex && hasNewline(text, idx, false)
}

func isPreviousLineEmptyBeforeIndex(text string, i int) bool {
	idx := i - 1
	idx = skipSpaces(text, idx, true)
	idx = skipNewline(text, idx, true)
	idx = skipSpaces(text, idx, true)
	idx2 := skipNewline(text, idx, true)
	return idx != idx2
}

func getNextNonSpaceNonCommentCharacterIndex(text string, i int) int {
	old := noIndex - 1
	next := i
	for next != old {
		old = next
		next = skipSpaces(text, next, false)
		next = skipInlineComment(text, next)
		next = skipTrailingComment(text, next)
		next = skipNewline(text, next, false)
	}
	return next
}

func getNextNonSpaceNonCommentCharacter(text string, i int) byte {
	idx := getNextNonSpaceNonCommentCharacterIndex(text, i)
	if idx == noIndex {
		return 0
	}
	return charAt(text, idx)
}

// getPreferredQuote is get-preferred-quote.js.
func getPreferredQuote(text string, preferSingle bool) byte {
	preferred, alternate := byte('"'), byte('\'')
	if preferSingle {
		preferred, alternate = '\'', '"'
	}
	pc, ac := 0, 0
	for i := 0; i < len(text); i++ {
		if text[i] == preferred {
			pc++
		} else if text[i] == alternate {
			ac++
		}
	}
	if pc > ac {
		return alternate
	}
	return preferred
}

// makeString is make-string.js.
func makeString(raw string, enclosing byte) string {
	other := byte('"')
	if enclosing == '"' {
		other = '\''
	}
	var b strings.Builder
	b.WriteByte(enclosing)
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\'' || raw[i+1] == '\\') {
			e := raw[i+1]
			if e == other {
				b.WriteByte(e)
			} else {
				b.WriteByte('\\')
				b.WriteByte(e)
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			if c == enclosing {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
			continue
		}
		b.WriteByte(c)
	}
	b.WriteByte(enclosing)
	return b.String()
}

// printString is print-string.js for the JS parsers.
func printString(raw string, singleQuote bool) string {
	content := raw[1 : len(raw)-1]
	enclosing := getPreferredQuote(content, singleQuote)
	if raw[0] == enclosing {
		return raw
	}
	return makeString(content, enclosing)
}

var (
	numRe1 = regexp.MustCompile(`^([+-]?[\d.]+e)(?:\+|(-))?0*(\d)`)
	numRe2 = regexp.MustCompile(`^([+-]?[\d.]+)e[+-]?0+$`)
	numRe3 = regexp.MustCompile(`^([+-])?\.`)
	numRe4 = regexp.MustCompile(`(\.\d+?)0+(e|$)`)
	numRe5 = regexp.MustCompile(`\.(e|$)`)
)

// printNumber is print-number.js.
func printNumber(raw string) string {
	if len(raw) == 1 {
		return raw
	}
	s := strings.ToLower(raw)
	s = replaceFirst(numRe1, s, "${1}${2}${3}")
	s = replaceFirst(numRe2, s, "${1}")
	s = replaceFirst(numRe3, s, "${1}0.")
	s = replaceFirst(numRe4, s, "${1}${2}")
	s = replaceFirst(numRe5, s, "${1}")
	return s
}

func replaceFirst(re *regexp.Regexp, s, repl string) string {
	loc := re.FindStringSubmatchIndex(s)
	if loc == nil {
		return s
	}
	var dst []byte
	dst = re.ExpandString(dst, repl, s, loc)
	return s[:loc[0]] + string(dst) + s[loc[1]:]
}

// getAlignmentSize is get-alignment-size.js.
func getAlignmentSize(text string, tabWidth int, start int) int {
	size := 0
	for i := start; i < len(text); i++ {
		if text[i] == '\t' {
			size = size + tabWidth - size%tabWidth
		} else {
			size++
		}
	}
	return size
}

// getIndentSize is get-indent-size.js.
func getIndentSize(value string, tabWidth int) int {
	i := strings.LastIndexByte(value, '\n')
	if i < 0 {
		return 0
	}
	rest := value[i+1:]
	j := 0
	for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
		j++
	}
	return getAlignmentSize(rest[:j], tabWidth, 0)
}

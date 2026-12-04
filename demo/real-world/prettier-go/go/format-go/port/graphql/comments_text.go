// GENERIC (not GraphQL-specific): port of Prettier 3.10.1 src/utilities/skip.js,
// skip-newline.js, skip-inline-comment.js, skip-trailing-comment.js, has-newline.js,
// is-next-line-empty.js and is-previous-line-empty.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
//
// Indexes are byte offsets into a UTF-8 string where Prettier uses UTF-16 indexes; every test
// here looks at ASCII characters or at the newlines U+2028 / U+2029, which are matched as
// whole UTF-8 sequences, so the results agree. noIndex is Prettier's `false`.
package graphql

import "strings"

const noIndex = -1 << 62

// skipChars is skip(characters)(text, startIndex, {backwards}).
func skipChars(text string, start int, backwards bool, match func(byte) bool) int {
	if start == noIndex {
		return noIndex
	}
	n := len(text)
	cursor := start
	for cursor >= 0 && cursor < n {
		if !match(text[cursor]) {
			return cursor
		}
		if backwards {
			cursor--
		} else {
			cursor++
		}
	}
	if cursor == -1 || cursor == n {
		return cursor
	}
	return noIndex
}

func skipSpaces(text string, start int, backwards bool) int {
	return skipChars(text, start, backwards, func(c byte) bool { return c == ' ' || c == '\t' })
}

func skipToLineEnd(text string, start int, backwards bool) int {
	return skipChars(text, start, backwards, func(c byte) bool { return c == ',' || c == ';' || c == ' ' || c == '\t' })
}

// skipEverythingButNewLine is skip(/[^\n\r]/). A UTF-8 byte of U+2028 is not \n or \r, as the
// UTF-16 unit is not.
func skipEverythingButNewLine(text string, start int, backwards bool) int {
	return skipChars(text, start, backwards, func(c byte) bool { return c != '\n' && c != '\r' })
}

// skipNewline is skipNewline(text, startIndex, {backwards}).
func skipNewline(text string, start int, backwards bool) int {
	if start == noIndex {
		return noIndex
	}
	if start < 0 || start >= len(text) {
		return start
	}
	c := text[start]
	if backwards {
		if c == '\n' && start >= 1 && text[start-1] == '\r' {
			return start - 2
		}
		if c == '\n' || c == '\r' {
			return start - 1
		}
		if start >= 2 && (text[start-2:start+1] == " " || text[start-2:start+1] == " ") {
			return start - 3
		}
	} else {
		if c == '\r' && start+1 < len(text) && text[start+1] == '\n' {
			return start + 2
		}
		if c == '\n' || c == '\r' {
			return start + 1
		}
		if strings.HasPrefix(text[start:], " ") || strings.HasPrefix(text[start:], " ") {
			return start + 3
		}
	}
	return start
}

func skipInlineComment(text string, start int) int {
	if start == noIndex {
		return noIndex
	}
	if strings.HasPrefix(text[min(max(start, 0), len(text)):], "/*") && start >= 0 {
		for i := start + 2; i < len(text); i++ {
			if text[i] == '*' && i+1 < len(text) && text[i+1] == '/' {
				return i + 2
			}
		}
	}
	return start
}

func skipTrailingComment(text string, start int) int {
	if start == noIndex {
		return noIndex
	}
	if start >= 0 && strings.HasPrefix(text[min(start, len(text)):], "//") {
		return skipEverythingButNewLine(text, start, false)
	}
	return start
}

// hasNewline is hasNewline(text, startIndex, {backwards}).
func hasNewline(text string, start int, backwards bool) bool {
	if backwards {
		start--
	}
	idx := skipSpaces(text, start, backwards)
	idx2 := skipNewline(text, idx, backwards)
	return idx != idx2
}

// isNextLineEmpty is isNextLineEmpty(text, startIndex).
func isNextLineEmpty(text string, start int) bool {
	oldIdx := noIndex - 1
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

// isPreviousLineEmpty is isPreviousLineEmpty(text, startIndex).
func isPreviousLineEmpty(text string, start int) bool {
	idx := start - 1
	idx = skipSpaces(text, idx, true)
	idx = skipNewline(text, idx, true)
	idx = skipSpaces(text, idx, true)
	idx2 := skipNewline(text, idx, true)
	return idx != idx2
}

// jsIsWhitespace is a character JavaScript's \s and String.prototype.trim treat as white space.
func jsIsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// jsTrim is String.prototype.trim.
func jsTrim(s string) string { return strings.TrimFunc(s, jsIsWhitespace) }

// jsTrimEnd is String.prototype.trimEnd.
func jsTrimEnd(s string) string { return strings.TrimRightFunc(s, jsIsWhitespace) }

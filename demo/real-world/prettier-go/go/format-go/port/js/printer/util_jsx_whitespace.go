// Port of Prettier 3.10.1 src/language-js/utilities/jsx-whitespace.js and the parts of
// src/utilities/whitespace-utilities.js it uses (split, trim, getTrailingWhitespace).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// isJsxWhitespaceChar: only U+0020 SPACE, U+000A LF, U+000D CR and U+0009 TAB are whitespace
// inside JSX.
func isJsxWhitespaceChar(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t'
}

// jsxWhitespaceTrailing is jsxWhitespace.getTrailingWhitespace(text).
func jsxWhitespaceTrailing(text string) string {
	i := len(text)
	for i > 0 && isJsxWhitespaceChar(text[i-1]) {
		i--
	}
	return text[i:]
}

// jsxWhitespaceTrim is jsxWhitespace.trim(text).
func jsxWhitespaceTrim(text string) string {
	s, e := 0, len(text)
	for s < e && isJsxWhitespaceChar(text[s]) {
		s++
	}
	for e > s && isJsxWhitespaceChar(text[e-1]) {
		e--
	}
	return text[s:e]
}

// jsxWhitespaceSplit is jsxWhitespace.split(text, captureWhitespace): String.prototype.split
// with /[ \n\r\t]+/ (captured when captureWhitespace).
func jsxWhitespaceSplit(text string, captureWhitespace bool) []string {
	var out []string
	start := 0
	for i := 0; i < len(text); {
		if !isJsxWhitespaceChar(text[i]) {
			i++
			continue
		}
		j := i
		for j < len(text) && isJsxWhitespaceChar(text[j]) {
			j++
		}
		out = append(out, text[start:i])
		if captureWhitespace {
			out = append(out, text[i:j])
		}
		start = j
		i = j
	}
	return append(out, text[start:])
}

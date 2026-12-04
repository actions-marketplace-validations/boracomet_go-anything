// Helpers for JavaScript string semantics the ports rely on (String.prototype.trim and
// friends, /\s/, UTF-16 slicing).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package yaml

import (
	"strings"
	"unicode/utf8"
)

// isJSSpace is /\s/ in JavaScript.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string      { return strings.TrimFunc(s, isJSSpace) }
func jsTrimStart(s string) string { return strings.TrimLeftFunc(s, isJSSpace) }
func jsTrimEnd(s string) string   { return strings.TrimRightFunc(s, isJSSpace) }

// jsSliceFrom is s.slice(n) with n counted in UTF-16 units.
func jsSliceFrom(s string, n int) string {
	if n <= 0 {
		return s
	}
	units := 0
	for i, r := range s {
		if units >= n {
			return s[i:]
		}
		if r >= 0x10000 && r != utf8.RuneError {
			units += 2
		} else {
			units++
		}
	}
	return ""
}

// startsWithJSSpace / endsWithJSSpace are /^\s/ and /\s$/.
func startsWithJSSpace(s string) bool {
	r, n := utf8.DecodeRuneInString(s)
	return n > 0 && isJSSpace(r)
}

func endsWithJSSpace(s string) bool {
	r, n := utf8.DecodeLastRuneInString(s)
	return n > 0 && isJSSpace(r)
}

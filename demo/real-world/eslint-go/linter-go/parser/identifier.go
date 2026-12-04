// Ports acorn 8.19.0 (acorn/dist/acorn.js): isInAstralSet, isIdentifierStart, isIdentifierChar,
// isNewLine, nextLineBreak, the whitespace tests, skipWhiteSpace, lineBreak, codePointToString.

package parser

func inRanges(c uint16, table [][2]uint16) bool {
	lo, hi := 0, len(table)
	for lo < hi {
		m := (lo + hi) / 2
		if c < table[m][0] {
			hi = m
		} else if c > table[m][1] {
			lo = m + 1
		} else {
			return true
		}
	}
	return false
}

func isInAstralSet(code int, set []int32) bool {
	pos := 0x10000
	for i := 0; i < len(set); i += 2 {
		pos += int(set[i])
		if pos > code {
			return false
		}
		pos += int(set[i+1])
		if pos >= code {
			return true
		}
	}
	return false
}

// isIdentifierStart tests whether a code point starts an identifier (astral: true unless
// ecmaVersion < 6).
func isIdentifierStart(code int, astral bool) bool {
	if code < 65 {
		return code == 36
	}
	if code < 91 {
		return true
	}
	if code < 97 {
		return code == 95
	}
	if code < 123 {
		return true
	}
	if code <= 0xffff {
		return code >= 0xaa && inRanges(uint16(code), nonASCIIidentifierStart)
	}
	if !astral {
		return false
	}
	return isInAstralSet(code, astralIdentifierStartCodes)
}

// isIdentifierChar tests whether a code point can be part of an identifier.
func isIdentifierChar(code int, astral bool) bool {
	if code < 48 {
		return code == 36
	}
	if code < 58 {
		return true
	}
	if code < 65 {
		return false
	}
	if code < 91 {
		return true
	}
	if code < 97 {
		return code == 95
	}
	if code < 123 {
		return true
	}
	if code <= 0xffff {
		return code >= 0xaa && inRanges(uint16(code), nonASCIIidentifier)
	}
	if !astral {
		return false
	}
	return isInAstralSet(code, astralIdentifierStartCodes) || isInAstralSet(code, astralIdentifierCodes)
}

func isNewLine(code int) bool {
	return code == 10 || code == 13 || code == 0x2028 || code == 0x2029
}

// nextLineBreak returns the offset after the next line break in code[from:end], or -1.
func nextLineBreak(code []uint16, from, end int) int {
	for i := from; i < end; i++ {
		next := int(code[i])
		if isNewLine(next) {
			if i < end-1 && next == 13 && code[i+1] == 10 {
				return i + 2
			}
			return i + 1
		}
	}
	return -1
}

// isNonASCIIWhitespace is acorn's nonASCIIwhitespace (U+1680, U+2000-U+200A, U+202F, U+205F, U+3000, U+FEFF).
func isNonASCIIWhitespace(c int) bool {
	return c == 0x1680 || (c >= 0x2000 && c <= 0x200a) || c == 0x202f || c == 0x205f || c == 0x3000 || c == 0xfeff
}

// isJSSpace is JavaScript's \s.
func isJSSpace(c int) bool {
	switch c {
	case 9, 10, 11, 12, 13, 32, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

// skipWhiteSpace runs acorn's skipWhiteSpace regexp, /(?:\s|\/\/.*|\/\*[^]*?\*\/)*/g, from pos and
// returns the offset where its match ends.
func skipWhiteSpace(in []uint16, pos int) int {
	n := len(in)
	for pos < n {
		c := int(in[pos])
		if isJSSpace(c) {
			pos++
			continue
		}
		if c == '/' && pos+1 < n {
			if in[pos+1] == '/' {
				pos += 2
				for pos < n && !isNewLine(int(in[pos])) {
					pos++
				}
				continue
			}
			if in[pos+1] == '*' {
				end := -1
				for i := pos + 2; i+1 < n; i++ {
					if in[i] == '*' && in[i+1] == '/' {
						end = i
						break
					}
				}
				if end < 0 {
					return pos
				}
				pos = end + 2
				continue
			}
		}
		break
	}
	return pos
}

// hasLineBreak is lineBreak.test(input.slice(start, end)).
func hasLineBreak(in []uint16, start, end int) bool {
	if start < 0 {
		start = 0
	}
	if end > len(in) {
		end = len(in)
	}
	for i := start; i < end; i++ {
		if isNewLine(int(in[i])) {
			return true
		}
	}
	return false
}

// appendCodePoint appends codePointToString(code) as UTF-16 units.
func appendCodePoint(dst []uint16, code int) []uint16 {
	if code <= 0xFFFF {
		return append(dst, uint16(code))
	}
	code -= 0x10000
	return append(dst, uint16((code>>10)+0xD800), uint16((code&1023)+0xDC00))
}

// Ports eslint/lib/rules/utils/char-source.js (ESLint 10.15.0): where in the source text each
// code unit of a string literal's or template token's value comes from. Offsets and lengths
// are UTF-16 code units, as in JavaScript.

package astutils

import (
	"eslintgo/ast"
	"eslintgo/rule"
)

// CodeUnit is CodeUnit: a code unit of the evaluated value, with the source text it comes
// from (Start is the offset of Source in the token's text).
type CodeUnit struct {
	Start  int
	Source string
	// SourceUnits is Source as UTF-16 code units.
	SourceUnits []uint16
}

// Length is the `length` getter: the source's length in UTF-16 code units.
func (c CodeUnit) Length() int { return len(c.SourceUnits) }

// End is the `end` getter: Start + Length.
func (c CodeUnit) End() int { return c.Start + c.Length() }

// textReader is TextReader.
type textReader struct {
	source []uint16
	pos    int
}

func (r *textReader) advance(length int) { r.pos += length }

// read is read(offset, length): source.slice(start, start + length) (clamped as slice is).
func (r *textReader) read(offset, length int) []uint16 {
	start := offset + r.pos
	end := start + length
	n := len(r.source)
	if start < 0 {
		start = max(n+start, 0)
	}
	start = min(start, n)
	end = max(min(end, n), start)
	return r.source[start:end]
}

// read1 is read(offset) as one code unit, -1 when out of range (the empty string).
func (r *textReader) read1(offset int) int {
	s := r.read(offset, 1)
	if len(s) == 0 {
		return -1
	}
	return int(s[0])
}

func isHexDigit(u uint16) bool {
	return (u >= '0' && u <= '9') || (u >= 'a' && u <= 'f') || (u >= 'A' && u <= 'F')
}

// readHexSequence returns the number of code units the sequence evaluates to (always 1).
func readHexSequence(reader *textReader, length int) int {
	reader.advance(length)
	return 1
}

// readUnicodeSequence: `{hex}` (one or two code units) or four hex digits (one).
func readUnicodeSequence(reader *textReader) int {
	// /\{(?<hexDigits>[\dA-F]+)\}/iuy at reader.pos
	s := reader.source
	p := reader.pos
	if p < len(s) && s[p] == '{' {
		j := p + 1
		for j < len(s) && isHexDigit(s[j]) {
			j++
		}
		if j > p+1 && j < len(s) && s[j] == '}' {
			codePoint := 0
			for _, u := range s[p+1 : j] {
				d := 0
				switch {
				case u >= '0' && u <= '9':
					d = int(u - '0')
				case u >= 'a' && u <= 'f':
					d = int(u-'a') + 10
				default:
					d = int(u-'A') + 10
				}
				codePoint = codePoint*16 + d
				if codePoint > 0x10FFFF {
					break
				}
			}
			if codePoint > 0x10FFFF {
				rule.Bail("char-source: String.fromCodePoint of an invalid code point")
			}
			reader.pos = j + 1
			if codePoint > 0xFFFF {
				return 2
			}
			return 1
		}
	}
	return readHexSequence(reader, 4)
}

// readOctalSequence: the reader is after the first octal digit.
func readOctalSequence(reader *textReader, maxLength int) int {
	s := reader.read(-1, maxLength)
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '7' {
		n++
	}
	if n == 0 {
		rule.Bail("char-source: octal sequence without digits")
	}
	reader.advance(n - 1)
	return 1
}

// readEscapeSequenceOrLineContinuation returns the number of code units (0, 1 or 2) the
// escape sequence or line continuation at the reader's backslash evaluates to.
func readEscapeSequenceOrLineContinuation(reader *textReader) int {
	char := reader.read1(1)
	reader.advance(2)
	switch char {
	case 'b', 'f', 'n', 'r', 't', 'v': // SIMPLE_ESCAPE_SEQUENCES
		return 1
	}
	switch char {
	case 'x':
		return readHexSequence(reader, 2)
	case 'u':
		return readUnicodeSequence(reader)
	case '\r':
		if reader.read1(0) == '\n' {
			reader.advance(1)
		}
		return 0
	case '\n', 0x2028, 0x2029:
		return 0
	case '0', '1', '2', '3':
		return readOctalSequence(reader, 3)
	case '4', '5', '6', '7':
		return readOctalSequence(reader, 2)
	case -1:
		return 0 // `char` is "" (the empty string evaluates to no code unit)
	}
	return 1
}

// mapEscapeSequenceOrLineContinuation: zero, one or two CodeUnits for the escape at the
// reader's backslash, each with the escape's whole source.
func mapEscapeSequenceOrLineContinuation(reader *textReader, out []CodeUnit) []CodeUnit {
	start := reader.pos
	n := readEscapeSequenceOrLineContinuation(reader)
	end := reader.pos
	src := reader.source[start:min(end, len(reader.source))]
	cu := CodeUnit{Start: start, Source: string(ast.WTF8(nil, src)), SourceUnits: src}
	switch n {
	case 0:
	case 1:
		out = append(out, cu)
	default:
		out = append(out, cu, cu)
	}
	return out
}

// ParseStringLiteral is parseStringLiteral: the code units of a string literal's value; the
// source includes the quotes.
func ParseStringLiteral(src string) []CodeUnit {
	reader := &textReader{source: ast.UTF16(src)}
	quote := reader.read1(0)
	reader.advance(1)
	codeUnits := []CodeUnit{}
	for {
		char := reader.read1(0)
		if char == quote {
			break
		}
		if char == -1 {
			rule.Bail("char-source: unterminated string literal")
		}
		if char == '\\' {
			codeUnits = mapEscapeSequenceOrLineContinuation(reader, codeUnits)
		} else {
			u := reader.source[reader.pos : reader.pos+1]
			codeUnits = append(codeUnits, CodeUnit{Start: reader.pos, Source: string(ast.WTF8(nil, u)), SourceUnits: u})
			reader.advance(1)
		}
	}
	return codeUnits
}

// ParseTemplateToken is parseTemplateToken: the code units of a template token's value; the
// source includes the delimiting `, ${ and }.
func ParseTemplateToken(src string) []CodeUnit {
	reader := &textReader{source: ast.UTF16(src)}
	reader.advance(1)
	codeUnits := []CodeUnit{}
	for {
		char := reader.read1(0)
		if char == '`' || (char == '$' && reader.read1(1) == '{') {
			break
		}
		if char == -1 {
			rule.Bail("char-source: unterminated template token")
		}
		if char == '\\' {
			codeUnits = mapEscapeSequenceOrLineContinuation(reader, codeUnits)
		} else {
			length := 1
			if char == '\r' && reader.read1(1) == '\n' {
				length = 2
			}
			u := reader.source[reader.pos : reader.pos+length]
			codeUnits = append(codeUnits, CodeUnit{Start: reader.pos, Source: string(ast.WTF8(nil, u)), SourceUnits: u})
			reader.advance(length)
		}
	}
	return codeUnits
}

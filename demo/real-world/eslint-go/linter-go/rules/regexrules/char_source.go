// Ports eslint/lib/rules/utils/char-source.js (ESLint 10.15.0). Strings are UTF-16 code
// units, offsets count them.

package regexrules

import (
	"eslintgo/rule"
)

// codeUnit is CodeUnit: where the source of one code unit of a string value starts, and the
// length of that source.
type codeUnit struct {
	start  int
	length int
}

func (c codeUnit) end() int { return c.start + c.length }

// textReader is TextReader.
type textReader struct {
	source []uint16
	pos    int
}

func (r *textReader) advance(length int) { r.pos += length }

// read is read(offset, length): source.slice(start, start + length).
func (r *textReader) read(offset, length int) []uint16 {
	start := offset + r.pos
	end := start + length
	if start < 0 {
		start = 0
	}
	if start > len(r.source) {
		start = len(r.source)
	}
	if end > len(r.source) {
		end = len(r.source)
	}
	if end < start {
		return nil
	}
	return r.source[start:end]
}

// readChar is read() / read(offset): one code unit, -1 for "".
func (r *textReader) readChar(offset int) int {
	s := r.read(offset, 1)
	if len(s) == 0 {
		return -1
	}
	return int(s[0])
}

func isHexDigit(c uint16) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c uint16) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}

// readHexSequence returns the length (in code units) of String.fromCharCode(...): always 1.
func readHexSequence(reader *textReader, length int) int {
	reader.advance(length)
	return 1
}

// readUnicodeSequence returns the length of the string the \u escape makes.
func readUnicodeSequence(reader *textReader) int {
	// /\{(?<hexDigits>[\dA-F]+)\}/iuy at reader.pos
	s := reader.source
	p := reader.pos
	if p < len(s) && s[p] == '{' {
		q := p + 1
		for q < len(s) && isHexDigit(s[q]) {
			q++
		}
		if q > p+1 && q < len(s) && s[q] == '}' {
			codePoint := 0
			for _, c := range s[p+1 : q] {
				codePoint = codePoint*16 + hexVal(c)
				if codePoint > 0x10FFFF {
					rule.Bail("char-source: \\u{...} out of range")
				}
			}
			reader.pos = q + 1
			if codePoint >= 0x10000 {
				return 2
			}
			return 1
		}
	}
	return readHexSequence(reader, 4)
}

// readOctalSequence returns the length of String.fromCharCode(octal): 1.
func readOctalSequence(reader *textReader, maxLength int) int {
	s := reader.read(-1, maxLength)
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '7' {
		n++
	}
	reader.advance(n - 1)
	return 1
}

// readEscapeSequenceOrLineContinuation returns the length of the string the escape makes.
func readEscapeSequenceOrLineContinuation(reader *textReader) int {
	char := reader.readChar(1)
	reader.advance(2)
	switch char {
	case 'b', 'f', 'n', 'r', 't', 'v':
		return 1
	case 'x':
		return readHexSequence(reader, 2)
	case 'u':
		return readUnicodeSequence(reader)
	case '\r':
		if reader.readChar(0) == '\n' {
			reader.advance(1)
		}
		return 0
	case '\n', 0x2028, 0x2029:
		return 0
	case '0', '1', '2', '3':
		return readOctalSequence(reader, 3)
	case '4', '5', '6', '7':
		return readOctalSequence(reader, 2)
	}
	if char < 0 {
		return 0
	}
	return 1
}

func mapEscapeSequenceOrLineContinuation(reader *textReader, out []codeUnit) []codeUnit {
	start := reader.pos
	n := readEscapeSequenceOrLineContinuation(reader)
	end := reader.pos
	cu := codeUnit{start: start, length: end - start}
	switch n {
	case 0:
	case 1:
		out = append(out, cu)
	default:
		out = append(out, cu, cu)
	}
	return out
}

// parseStringLiteral maps each code unit of a string literal's value to its source.
func parseStringLiteral(source []uint16) []codeUnit {
	reader := &textReader{source: source}
	quote := reader.readChar(0)
	reader.advance(1)
	var codeUnits []codeUnit
	for {
		char := reader.readChar(0)
		if char == quote {
			break
		}
		if char < 0 {
			rule.Bail("char-source: unterminated string literal")
		}
		if char == '\\' {
			codeUnits = mapEscapeSequenceOrLineContinuation(reader, codeUnits)
		} else {
			codeUnits = append(codeUnits, codeUnit{start: reader.pos, length: 1})
			reader.advance(1)
		}
	}
	return codeUnits
}

// parseTemplateToken maps each code unit of a template token's cooked value to its source.
func parseTemplateToken(source []uint16) []codeUnit {
	reader := &textReader{source: source}
	reader.advance(1)
	var codeUnits []codeUnit
	for {
		char := reader.readChar(0)
		if char == '`' || (char == '$' && reader.readChar(1) == '{') {
			break
		}
		if char < 0 {
			rule.Bail("char-source: unterminated template")
		}
		if char == '\\' {
			codeUnits = mapEscapeSequenceOrLineContinuation(reader, codeUnits)
		} else {
			unitLength := 1
			if char == '\r' && reader.readChar(1) == '\n' {
				unitLength = 2
			}
			codeUnits = append(codeUnits, codeUnit{start: reader.pos, length: unitLength})
			reader.advance(unitLength)
		}
	}
	return codeUnits
}

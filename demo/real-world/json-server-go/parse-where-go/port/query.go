package port

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// searchParams is `new URLSearchParams(query)` as Node parses a string: its own loop
// (`parseParams` in Node's internal/url.js), not the WHATWG decoder, so a name or value holding a
// valid `%XX` is decoded with `querystring.unescape`. Empty pairs are skipped and a pair without
// `=` has an empty value.
func searchParams(qs string) [][2]string {
	qs = strings.TrimPrefix(qs, "?")
	var out []string
	var buf strings.Builder
	seenSep, encoded := false, false
	check, pairStart, last := 0, 0, 0
	flush := func() {
		piece := buf.String()
		if encoded {
			piece = unescape(piece)
		}
		out = append(out, piece)
		buf.Reset()
		encoded, check = false, 0
	}
	for i := 0; i < len(qs); i++ {
		c := qs[i]
		switch {
		case c == '&':
			if pairStart == i {
				pairStart, last = i+1, i+1
				continue
			}
			buf.WriteString(qs[last:i])
			flush()
			if !seenSep {
				out = append(out, "")
			}
			seenSep = false
			pairStart, last = i+1, i+1
		case c == '=' && !seenSep:
			buf.WriteString(qs[last:i])
			flush()
			seenSep = true
			last = i + 1
		case c == '+':
			buf.WriteString(qs[last:i])
			buf.WriteByte(' ')
			last = i + 1
		case encoded:
		case c == '%':
			check = 1
		case check > 0 && isHex(c):
			if check++; check == 3 {
				encoded = true
			}
		default:
			check = 0
		}
	}
	if pairStart < len(qs) {
		buf.WriteString(qs[last:])
		flush()
		if !seenSep {
			out = append(out, "")
		}
	}
	pairs := make([][2]string, 0, len(out)/2)
	for i := 0; i+1 < len(out); i += 2 {
		pairs = append(pairs, [2]string{out[i], out[i+1]})
	}
	return pairs
}

func isHex(c byte) bool { return unhex(rune(c)) >= 0 }

func unhex(c rune) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// unescape is Node's `querystring.unescape`: `decodeURIComponent`, or, where that throws,
// `unescapeBuffer(s).toString()`.
func unescape(s string) string {
	if d, ok := decodeURIComponent(s); ok {
		return d
	}
	return unescapeBuffer(s)
}

// decodeURIComponent is JavaScript's; ok is false where it throws a URIError: a `%` without two
// hex digits, or escapes that are not one well-formed UTF-8 character.
func decodeURIComponent(s string) (string, bool) {
	byteAt := func(i int) (byte, bool) {
		if i+2 >= len(s) || s[i] != '%' {
			return 0, false
		}
		h, l := unhex(rune(s[i+1])), unhex(rune(s[i+2]))
		return byte(h*16 + l), h >= 0 && l >= 0
	}
	var out []byte
	for i := 0; i < len(s); {
		if s[i] != '%' {
			out = append(out, s[i])
			i++
			continue
		}
		first, ok := byteAt(i)
		if !ok {
			return "", false
		}
		n := 1
		switch {
		case first < 0x80:
		case first&0xE0 == 0xC0:
			n = 2
		case first&0xF0 == 0xE0:
			n = 3
		case first&0xF8 == 0xF0:
			n = 4
		default:
			return "", false
		}
		seq := []byte{first}
		for k := 1; k < n; k++ {
			b, ok := byteAt(i + 3*k)
			if !ok || b&0xC0 != 0x80 {
				return "", false
			}
			seq = append(seq, b)
		}
		if n > 1 && !utf8.Valid(seq) {
			return "", false
		}
		out = append(out, seq...)
		i += 3 * n
	}
	return string(out), true
}

// unescapeBuffer is Node's `querystring.unescapeBuffer(s).toString()`: every valid `%XX` becomes
// its byte, every other UTF-16 code unit keeps only its low byte, and the bytes are read as UTF-8
// with replacement characters.
func unescapeBuffer(s string) string {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(units))
	for i := 0; i < len(units); i++ {
		c := units[i]
		if c == '%' && i < len(units)-2 {
			hi := unhex(rune(units[i+1]))
			if hi < 0 {
				out = append(out, '%')
				continue
			}
			if lo := unhex(rune(units[i+2])); lo < 0 {
				out = append(out, '%')
				continue
			} else {
				c = uint16(hi*16 + lo)
				i += 2
			}
		}
		out = append(out, byte(c))
	}
	return decodeUTF8(out)
}

// decodeUTF8 reads bytes as UTF-8 the way Node's and the WHATWG decoder do: one U+FFFD for each
// maximal subpart of an ill-formed sequence (Go's own conversion gives one per byte).
func decodeUTF8(b []byte) string {
	var out strings.Builder
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || size > 1 {
			out.WriteRune(r)
			i += size
			continue
		}
		out.WriteRune(utf8.RuneError)
		i += prefixLen(b[i:])
	}
	return out.String()
}

// prefixLen is how many bytes of an ill-formed sequence form a valid prefix of a character
// (at least 1): the lead byte and the continuation bytes allowed after it.
func prefixLen(b []byte) int {
	var need int
	lo, hi := byte(0x80), byte(0xBF)
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c >= 0xE0 && c <= 0xEF:
		need = 2
		if c == 0xE0 {
			lo = 0xA0
		} else if c == 0xED {
			hi = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		need = 3
		if c == 0xF0 {
			lo = 0x90
		} else if c == 0xF4 {
			hi = 0x8F
		}
	default:
		return 1
	}
	n := 1
	for ; n <= need && n < len(b); n++ {
		if b[n] < lo || b[n] > hi {
			break
		}
		lo, hi = 0x80, 0xBF
	}
	return n
}

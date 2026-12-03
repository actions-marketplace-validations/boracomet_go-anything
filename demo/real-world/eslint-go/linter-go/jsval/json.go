package jsval

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Stringify is JSON.stringify(v) without indentation; ok is false when the result is
// undefined (v is undefined).
func Stringify(v any) (string, bool) {
	var b strings.Builder
	if !stringifyTo(&b, v, "", "") {
		return "", false
	}
	return b.String(), true
}

// MustStringify is Stringify for a value that is not undefined.
func MustStringify(v any) string {
	s, _ := Stringify(v)
	return s
}

// StringifyIndent is JSON.stringify(v, null, indent).
func StringifyIndent(v any, indent string) (string, bool) {
	var b strings.Builder
	if !stringifyTo(&b, v, indent, "") {
		return "", false
	}
	return b.String(), true
}

func stringifyTo(b *strings.Builder, v any, indent, cur string) bool {
	switch x := v.(type) {
	case undefinedType:
		return false
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		b.WriteString(QuoteJSON(x))
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return true
		}
		inner := cur + indent
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if indent != "" {
				b.WriteString("\n" + inner)
			}
			if !stringifyTo(b, e, indent, inner) {
				b.WriteString("null")
			}
		}
		if indent != "" {
			b.WriteString("\n" + cur)
		}
		b.WriteByte(']')
	case *Object:
		inner := cur + indent
		b.WriteByte('{')
		n := 0
		for _, k := range x.Keys() {
			val := x.vals[k]
			if IsUndefined(val) {
				continue
			}
			if n > 0 {
				b.WriteByte(',')
			}
			if indent != "" {
				b.WriteString("\n" + inner)
			}
			b.WriteString(QuoteJSON(k))
			b.WriteByte(':')
			if indent != "" {
				b.WriteByte(' ')
			}
			stringifyTo(b, val, indent, inner)
			n++
		}
		if n > 0 && indent != "" {
			b.WriteString("\n" + cur)
		}
		b.WriteByte('}')
	default:
		if f, ok := Num(v); ok {
			if math.IsNaN(f) || math.IsInf(f, 0) {
				b.WriteString("null")
			} else {
				b.WriteString(NumberToString(f))
			}
			return true
		}
		if m, ok := v.(Marshaler); ok {
			return stringifyTo(b, m.JSValue(), indent, cur)
		}
		b.WriteString("{}")
	}
	return true
}

// Marshaler is a Go value that stands for a JavaScript value when stringified.
type Marshaler interface {
	JSValue() any
}

const hexDigits = "0123456789abcdef"

// QuoteJSON is JSON.stringify of a string: `"` and `\` escaped, \b \f \n \r \t, other
// controls as \u00xx, lone surrogates (WTF-8) as \udxxx.
func QuoteJSON(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x80 {
			switch c {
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
				if c < 0x20 {
					b.WriteString(`\u00`)
					b.WriteByte(hexDigits[c>>4])
					b.WriteByte(hexDigits[c&0xF])
				} else {
					b.WriteByte(c)
				}
			}
			i++
			continue
		}
		// a lone surrogate in WTF-8: ED A0..BF xx
		if c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
			u := 0xD000 | rune(s[i+1]&0x3F)<<6 | rune(s[i+2]&0x3F)
			b.WriteString(`\u`)
			b.WriteString(strconv.FormatInt(int64(u), 16))
			i += 3
			continue
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		b.WriteString(s[i : i+n])
		i += n
	}
	b.WriteByte('"')
	return b.String()
}

// JSONError is a JSON.parse SyntaxError with V8's message.
type JSONError struct{ Message string }

func (e *JSONError) Error() string { return e.Message }

// ParseJSON is JSON.parse (V8's): objects keep JavaScript's property order, a repeated key
// keeps its first position and its last value. A syntax error is a *JSONError with V8's
// message.
func ParseJSON(text string) (v any, err error) {
	p := &jsonParser{src: utf16Units(text)}
	defer func() {
		if r := recover(); r != nil {
			if je, ok := r.(*JSONError); ok {
				v, err = nil, je
				return
			}
			panic(r)
		}
	}()
	p.ws()
	v = p.value()
	p.ws()
	if p.i != len(p.src) {
		p.report(p.i, "Unexpected non-whitespace character after JSON")
	}
	return v, nil
}

func utf16Units(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
			out = append(out, 0xD000|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r >= 0x10000 {
			a, b := utf16.EncodeRune(r)
			out = append(out, uint16(a), uint16(b))
		} else {
			out = append(out, uint16(r))
		}
		i += n
	}
	return out
}

type jsonParser struct {
	src []uint16
	i   int
}

const (
	v8MaxContextCharacters          = 10
	v8MinOriginalSourceLengthForCtx = v8MaxContextCharacters*2 + 1
)

func unitsString(u []uint16) string {
	var b []byte
	for i := 0; i < len(u); i++ {
		r := rune(u[i])
		if r >= 0xD800 && r <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			r = 0x10000 + (r-0xD800)<<10 + (rune(u[i+1]) - 0xDC00)
			i++
		}
		b = appendWTF8(b, r)
	}
	return string(b)
}

// location is V8's CalculateFileLocation: 1-based line and column of pos.
func (p *jsonParser) location(pos int) (int, int) {
	line, col := 1, 1
	for i := 0; i < pos && i < len(p.src); i++ {
		c := p.src[i]
		if c == '\r' && i+1 < pos && p.src[i+1] == '\n' {
			i++
		}
		if c == '\r' || c == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// report throws a SyntaxError with a message "<msg> in JSON at position % (line % column %)"
// (or the position-less form for "after JSON").
func (p *jsonParser) report(pos int, msg string) {
	line, col := p.location(pos)
	where := " at position " + strconv.Itoa(pos) + " (line " + strconv.Itoa(line) + " column " + strconv.Itoa(col) + ")"
	if strings.HasSuffix(msg, "after JSON") {
		panic(&JSONError{msg + where})
	}
	panic(&JSONError{msg + " in JSON" + where})
}

// unexpected is ReportUnexpectedToken without a message: by the token at pos.
func (p *jsonParser) unexpected(pos int) {
	if pos >= len(p.src) {
		panic(&JSONError{"Unexpected end of JSON input"})
	}
	c := p.src[pos]
	switch {
	case c == '"':
		p.report(pos, "Unexpected string")
	case c == '-' || (c >= '0' && c <= '9'):
		p.report(pos, "Unexpected number")
	}
	tok := unitsString([]uint16{c})
	length := len(p.src)
	if length <= v8MinOriginalSourceLengthForCtx {
		panic(&JSONError{"Unexpected token '" + tok + "', \"" + unitsString(p.src) + "\" is not valid JSON"})
	}
	switch {
	case pos < v8MaxContextCharacters:
		panic(&JSONError{"Unexpected token '" + tok + "', \"" + unitsString(p.src[:min(length, pos+v8MaxContextCharacters)]) + "\"... is not valid JSON"})
	case pos < length-v8MaxContextCharacters:
		panic(&JSONError{"Unexpected token '" + tok + "', ...\"" + unitsString(p.src[pos-v8MaxContextCharacters:pos+v8MaxContextCharacters]) + "\"... is not valid JSON"})
	}
	panic(&JSONError{"Unexpected token '" + tok + "', ...\"" + unitsString(p.src[pos-v8MaxContextCharacters:]) + "\" is not valid JSON"})
}

// expect is ReportUnexpectedToken with a message: at the end of input V8 still uses it.
func (p *jsonParser) expected(msg string) { p.report(p.i, msg) }

func (p *jsonParser) ws() {
	for p.i < len(p.src) {
		switch p.src[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *jsonParser) peekIs(c uint16) bool { return p.i < len(p.src) && p.src[p.i] == c }

func (p *jsonParser) value() any {
	if p.i >= len(p.src) {
		p.unexpected(p.i)
	}
	switch c := p.src[p.i]; {
	case c == '{':
		p.i++
		o := NewObject()
		p.ws()
		if p.peekIs('}') {
			p.i++
			return o
		}
		if !p.peekIs('"') {
			p.expected("Expected property name or '}'")
		}
		for {
			k := p.str()
			p.ws()
			if !p.peekIs(':') {
				p.expected("Expected ':' after property name")
			}
			p.i++
			p.ws()
			v := p.value()
			o.Set(k, v)
			p.ws()
			if p.peekIs(',') {
				p.i++
				p.ws()
				if !p.peekIs('"') {
					p.expected("Expected double-quoted property name")
				}
				continue
			}
			if p.peekIs('}') {
				p.i++
				return o
			}
			p.expected("Expected ',' or '}' after property value")
		}
	case c == '[':
		p.i++
		a := []any{}
		p.ws()
		if p.peekIs(']') {
			p.i++
			return a
		}
		for {
			p.ws()
			a = append(a, p.value())
			p.ws()
			if p.peekIs(',') {
				p.i++
				continue
			}
			if p.peekIs(']') {
				p.i++
				return a
			}
			p.expected("Expected ',' or ']' after array element")
		}
	case c == '"':
		return p.str()
	case c == 't':
		p.literal("true")
		return true
	case c == 'f':
		p.literal("false")
		return false
	case c == 'n':
		p.literal("null")
		return nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.num()
	}
	p.unexpected(p.i)
	return nil
}

// literal is ScanLiteral: the first character matched already.
func (p *jsonParser) literal(word string) {
	p.i++
	for k := 1; k < len(word); k++ {
		if p.i >= len(p.src) {
			p.unexpected(p.i)
		}
		if p.src[p.i] != uint16(word[k]) {
			p.unexpected(p.i)
		}
		p.i++
	}
}

func isDigitU(c uint16) bool { return c >= '0' && c <= '9' }

func (p *jsonParser) num() any {
	start := p.i
	if p.src[p.i] == '-' {
		p.i++
		if p.i >= len(p.src) || !isDigitU(p.src[p.i]) {
			p.report(p.i, "No number after minus sign")
		}
	}
	if p.src[p.i] == '0' {
		p.i++
		if p.i < len(p.src) && isDigitU(p.src[p.i]) {
			p.report(p.i, "Unexpected number")
		}
	} else {
		for p.i < len(p.src) && isDigitU(p.src[p.i]) {
			p.i++
		}
	}
	if p.peekIs('.') {
		p.i++
		if p.i >= len(p.src) || !isDigitU(p.src[p.i]) {
			p.report(p.i, "Unterminated fractional number")
		}
		for p.i < len(p.src) && isDigitU(p.src[p.i]) {
			p.i++
		}
	}
	if p.peekIs('e') || p.peekIs('E') {
		p.i++
		if p.peekIs('+') || p.peekIs('-') {
			p.i++
		}
		if p.i >= len(p.src) || !isDigitU(p.src[p.i]) {
			p.report(p.i, "Exponent part is missing a number")
		}
		for p.i < len(p.src) && isDigitU(p.src[p.i]) {
			p.i++
		}
	}
	f, _ := strconv.ParseFloat(unitsString(p.src[start:p.i]), 64)
	return f
}

func (p *jsonParser) str() string {
	p.i++ // opening quote
	var out []uint16
	for {
		if p.i >= len(p.src) {
			p.report(p.i, "Unterminated string")
		}
		c := p.src[p.i]
		switch {
		case c == '"':
			p.i++
			return unitsString(out)
		case c < 0x20:
			p.report(p.i, "Bad control character in string literal")
		case c == '\\':
			p.i++
			if p.i >= len(p.src) {
				p.report(p.i, "Unterminated string")
			}
			e := p.src[p.i]
			switch e {
			case '"', '\\', '/':
				out = append(out, e)
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'u':
				var v uint16
				for k := 1; k <= 4; k++ {
					if p.i+k >= len(p.src) {
						p.report(p.i+k, "Bad Unicode escape")
					}
					d := digitVal(rune(p.src[p.i+k]))
					if d < 0 || d > 15 {
						p.report(p.i+k, "Bad Unicode escape")
					}
					v = v*16 + uint16(d)
				}
				out = append(out, v)
				p.i += 4
			default:
				p.report(p.i, "Bad escaped character")
			}
			p.i++
		default:
			out = append(out, c)
			p.i++
		}
	}
}

// appendWTF8 appends a code point, lone surrogates in their three-byte form.
func appendWTF8(dst []byte, r rune) []byte {
	if r >= 0xD800 && r <= 0xDFFF {
		return append(dst, 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
	}
	return utf8.AppendRune(dst, r)
}

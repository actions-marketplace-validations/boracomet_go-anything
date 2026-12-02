// Package port is the Go port of `textkit.py` (Python).
//
// textkit's parameters carry no type annotations, so every argument arrives as a JSON value and
// the port answers the wrong types the way Python does: `title_case(5)` is an AttributeError
// naming `int`, `wrap("x", None)` is a TypeError from the comparison `width < 1`.
//
// Python semantics kept on purpose:
//   - whitespace is `str.isspace()`: Unicode spaces plus U+001C..U+001F, which Go's
//     unicode.IsSpace leaves out;
//   - `upper()` and `lower()` are the full case mappings (`ß` to `SS`, final sigma), which
//     strings.ToUpper and strings.ToLower are not;
//   - lengths and slices count code points, not bytes;
//   - an integer is unbounded and is told apart from a float by how it was written;
//   - a dict keeps the position of a key's first insertion.
package port

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"textkit_go/goany"
)

// pyKind is the Python type a JSON argument has once the caller's wrapper decoded it.
type pyKind uint8

const (
	pyNone pyKind = iota
	pyBool
	pyInt
	pyFloat
	pyStr
	pyList
	pyDict
)

// pyValue is an argument as Python sees it.
type pyValue struct {
	kind pyKind
	b    bool
	i    *big.Int
	f    float64
	s    string
}

// typeName is `type(x).__name__`.
func (v pyValue) typeName() string {
	switch v.kind {
	case pyNone:
		return "NoneType"
	case pyBool:
		return "bool"
	case pyInt:
		return "int"
	case pyFloat:
		return "float"
	case pyStr:
		return "str"
	case pyList:
		return "list"
	}
	return "dict"
}

// classify reads a JSON argument as the Python value it stands for. A number written without a
// fraction or an exponent is an int, as `json.loads` reads it.
func classify(v goany.Value) pyValue {
	switch v.Kind() {
	case goany.KindNull:
		return pyValue{kind: pyNone}
	case goany.KindBool:
		b, _ := v.AsBool()
		return pyValue{kind: pyBool, b: b}
	case goany.KindString:
		s, _ := v.AsString()
		return pyValue{kind: pyStr, s: s}
	case goany.KindArray:
		return pyValue{kind: pyList}
	case goany.KindNumber:
		lit := v.Literal()
		if !strings.ContainsAny(lit, ".eE") {
			if i, ok := new(big.Int).SetString(lit, 10); ok {
				return pyValue{kind: pyInt, i: i}
			}
		}
		f, err := strconv.ParseFloat(lit, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return pyValue{kind: pyFloat, f: math.NaN()}
		}
		return pyValue{kind: pyFloat, f: f}
	}
	// An object is a dict, unless it is one of the markers for a value JSON cannot express.
	if v.IsUndefined() {
		return pyValue{kind: pyNone}
	}
	if members := v.Members(); len(members) == 1 {
		switch members[0].Key {
		case "$num", "$float":
			if f, err := goany.Float64(v); err == nil {
				return pyValue{kind: pyFloat, f: f}
			}
		case "$int":
			if lit, ok := members[0].Value.AsString(); ok {
				if i, ok := new(big.Int).SetString(lit, 10); ok {
					return pyValue{kind: pyInt, i: i}
				}
			}
		case "$utf16":
			if s, err := goany.String(v); err == nil {
				return pyValue{kind: pyStr, s: s}
			}
		}
	}
	return pyValue{kind: pyDict}
}

// asInt is the value of an int or a bool as an integer (`True` is 1), the way Python compares
// and indexes with them.
func (v pyValue) asInt() *big.Int {
	if v.kind == pyBool {
		if v.b {
			return big.NewInt(1)
		}
		return new(big.Int)
	}
	return v.i
}

// strArg is the receiver of `text.<method>()`: a str, or the AttributeError Python raises.
func strArg(v goany.Value, method string) (string, error) {
	p := classify(v)
	if p.kind != pyStr {
		return "", fmt.Errorf("AttributeError: '%s' object has no attribute '%s'", p.typeName(), method)
	}
	return p.s, nil
}

// isSpace is `str.isspace()` for one character.
func isSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// split is `str.split()` with no argument: the runs of non-whitespace.
func split(s string) []string {
	return strings.FieldsFunc(s, isSpace)
}

// strip is `str.strip()` with no argument.
func strip(s string) string {
	return strings.TrimFunc(s, isSpace)
}

// splitLines is `str.splitlines()`: every line boundary Python knows, `\r\n` as one, and no
// empty last line after a trailing boundary.
func splitLines(s string) []string {
	var lines []string
	runes := []rune(s)
	start := 0
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			lines = append(lines, string(runes[start:i]))
			start = i + 1
		case '\r':
			lines = append(lines, string(runes[start:i]))
			if i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	if start < len(runes) {
		lines = append(lines, string(runes[start:]))
	}
	return lines
}

// upper and lower are `str.upper()` and `str.lower()`: the full Unicode case mappings.
func upper(s string) string { return cases.Upper(language.Und).String(s) }
func lower(s string) string { return cases.Lower(language.Und).String(s) }

var smallWords = map[string]bool{"a": true, "an": true, "and": true, "of": true, "the": true, "to": true, "in": true}

// TitleCase is the port of `title_case` (textkit.py:4).
func TitleCase(text goany.Value) (goany.Value, error) {
	s, err := strArg(text, "split")
	if err != nil {
		return goany.Null(), err
	}
	words := split(s)
	out := make([]string, len(words))
	for i, word := range words {
		low := lower(word)
		if i > 0 && i < len(words)-1 && smallWords[low] {
			out[i] = low
			continue
		}
		// word[:1].upper() + word[1:].lower(): each half is mapped on its own, so a sigma that
		// follows only the first letter is not a final sigma.
		runes := []rune(word)
		out[i] = upper(string(runes[:1])) + lower(string(runes[1:]))
	}
	return goany.Str(strings.Join(out, " ")), nil
}

// floatRepr is `repr(x)` of a float: the shortest digits that read back the same, in
// scientific notation from 1e16 up and below 1e-4.
func floatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	if _, expText, ok := strings.Cut(sci, "e"); ok {
		if exp, err := strconv.Atoi(expText); err == nil && (exp < -4 || exp >= 16) {
			return sci
		}
	}
	fixed := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(fixed, ".") {
		fixed += ".0"
	}
	return fixed
}

// group puts a comma between every three digits of the integer part of an unsigned number.
func group(digits string) string {
	whole, frac, hasFrac := strings.Cut(digits, ".")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if hasFrac {
		b.WriteByte('.')
		b.WriteString(frac)
	}
	return b.String()
}

// FormatNumber is the port of `format_number` (textkit.py:16).
//
// places defaults to 2 in the original; the caller's wrapper fills it in.
//
// sep defaults to "," in the original; the caller's wrapper fills it in.
func FormatNumber(value goany.Value, places goany.Value, sep goany.Value) (goany.Value, error) {
	num := classify(value)
	if num.kind != pyInt && num.kind != pyFloat {
		return goany.Null(), fmt.Errorf("TypeError: format_number: expected a number, got %s", num.typeName())
	}

	// not 0 <= places <= 20
	p := classify(places)
	var inRange bool
	var placesText string // str(places)
	switch p.kind {
	case pyBool, pyInt:
		n := p.asInt()
		inRange = n.Sign() >= 0 && n.Cmp(big.NewInt(20)) <= 0
		placesText = n.String()
	case pyFloat:
		inRange = p.f >= 0 && p.f <= 20
		placesText = floatRepr(p.f)
	default:
		return goany.Null(), fmt.Errorf("TypeError: '<=' not supported between instances of 'int' and '%s'", p.typeName())
	}
	if !inRange {
		return goany.Null(), fmt.Errorf("ValueError: format_number: places must be between 0 and 20, got %s", placesText)
	}

	// places == 0 holds for 0, False and 0.0 alike.
	placesIsZero := (p.kind == pyFloat && p.f == 0) || (p.kind != pyFloat && p.asInt().Sign() == 0)
	var digits string
	if num.kind == pyInt && placesIsZero {
		// f"{abs(value):,}"
		digits = group(new(big.Int).Abs(num.i).String())
	} else {
		// f"{abs(value):,.{places}f}": the precision is str(places), so only an int is one.
		switch {
		case p.kind == pyBool, strings.HasPrefix(placesText, "-"):
			return goany.Null(), errors.New("ValueError: Format specifier missing precision")
		case p.kind == pyFloat:
			return goany.Null(), fmt.Errorf("ValueError: Invalid format specifier ',.%sf' for object of type '%s'", placesText, num.typeName())
		}
		magnitude := math.Abs(num.f)
		if num.kind == pyInt {
			// An int is formatted as the float nearest to it.
			magnitude, _ = new(big.Float).SetInt(new(big.Int).Abs(num.i)).Float64()
			if math.IsInf(magnitude, 0) {
				return goany.Null(), errors.New("OverflowError: int too large to convert to float")
			}
		}
		switch {
		case math.IsNaN(magnitude):
			digits = "nan"
		case math.IsInf(magnitude, 0):
			digits = "inf"
		default:
			digits = group(strconv.FormatFloat(magnitude, 'f', int(p.i.Int64()), 64))
		}
	}

	if s := classify(sep); s.kind != pyStr {
		name := s.typeName()
		if s.kind == pyNone {
			name = "None"
		}
		return goany.Null(), fmt.Errorf("TypeError: replace() argument 2 must be str, not %s", name)
	} else if s.s != "," {
		digits = strings.ReplaceAll(digits, ",", s.s)
	}

	negative := (num.kind == pyInt && num.i.Sign() < 0) || (num.kind == pyFloat && num.f < 0)
	if negative {
		digits = "-" + digits
	}
	return goany.Str(digits), nil
}

// The characters Unicode leaves out of XID_Start and XID_Continue although they are ID_Start
// or ID_Continue: their NFKC forms are not identifiers (DerivedCoreProperties.txt).
var notXIDStart = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x037a, Hi: 0x037a, Stride: 1}, {Lo: 0x0e33, Hi: 0x0e33, Stride: 1}, {Lo: 0x0eb3, Hi: 0x0eb3, Stride: 1},
	{Lo: 0x309b, Hi: 0x309c, Stride: 1}, {Lo: 0xfc5e, Hi: 0xfc63, Stride: 1}, {Lo: 0xfdfa, Hi: 0xfdfb, Stride: 1},
	{Lo: 0xfe70, Hi: 0xfe7e, Stride: 2}, {Lo: 0xff9e, Hi: 0xff9f, Stride: 1},
}}

var notXIDContinue = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x037a, Hi: 0x037a, Stride: 1}, {Lo: 0x309b, Hi: 0x309c, Stride: 1}, {Lo: 0xfc5e, Hi: 0xfc63, Stride: 1},
	{Lo: 0xfdfa, Hi: 0xfdfb, Stride: 1}, {Lo: 0xfe70, Hi: 0xfe7e, Stride: 2},
}}

func idStart(r rune) bool {
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start) &&
		!unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}

func idContinue(r rune) bool {
	// Unicode 15.1 made the zero width joiner and non-joiner part of an identifier. Go's tables
	// are older than that in some toolchains, and Python 3.14 has it, so it is spelled out.
	if r == 0x200c || r == 0x200d {
		return true
	}
	return (idStart(r) || unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue)) &&
		!unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}

// isIdentifier is `str.isidentifier()`: XID_Start or `_`, then XID_Continue.
func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case i == 0 && (r == '_' || (idStart(r) && !unicode.Is(notXIDStart, r))):
		case i > 0 && idContinue(r) && !unicode.Is(notXIDContinue, r):
		default:
			return false
		}
	}
	return true
}

// repr is `repr(s)` of a str: single quotes unless the text holds one and no double quote, and
// everything that is not printable escaped.
func repr(s string) string {
	quote := '\''
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == quote || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteRune(quote)
	return b.String()
}

// ParseKv is the port of `parse_kv` (textkit.py:30).
func ParseKv(text goany.Value) (goany.Value, error) {
	s, err := strArg(text, "splitlines")
	if err != nil {
		return goany.Null(), err
	}
	result := goany.NewMap[string]()
	for i, raw := range splitLines(s) {
		lineno := i + 1
		line := strip(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			return goany.Null(), fmt.Errorf("ValueError: line %d: expected key=value", lineno)
		}
		key = strip(key)
		if !isIdentifier(key) {
			// The text after the class is the exception's argument: the caller's wrapper raises
			// KeyError(text), and Python shows that as the repr of the text.
			return goany.Null(), fmt.Errorf("KeyError: line %d: bad key %s", lineno, repr(key))
		}
		quoted := []rune(strip(value))
		if n := len(quoted); n >= 2 && quoted[0] == quoted[n-1] && (quoted[0] == '"' || quoted[0] == '\'') {
			quoted = quoted[1 : n-1]
		}
		result.Set(key, string(quoted))
	}
	return goany.EncMap(goany.EncString)(result), nil
}

// Wrap is the port of `wrap` (textkit.py:49).
func Wrap(text goany.Value, width goany.Value) (goany.Value, error) {
	w := classify(width)
	// more reports n > width and atMost reports n <= width, for an int, a bool or a float width.
	// Both are false against NaN, as in Python.
	var more, atMost func(n int) bool
	switch w.kind {
	case pyBool, pyInt:
		limit := w.asInt()
		more = func(n int) bool { return big.NewInt(int64(n)).Cmp(limit) > 0 }
		atMost = func(n int) bool { return big.NewInt(int64(n)).Cmp(limit) <= 0 }
	case pyFloat:
		more = func(n int) bool { return float64(n) > w.f }
		atMost = func(n int) bool { return float64(n) <= w.f }
	default:
		return goany.Null(), fmt.Errorf("TypeError: '<' not supported between instances of '%s' and 'int'", w.typeName())
	}
	// width < 1
	if more(1) {
		return goany.Null(), errors.New("ValueError: wrap: width must be at least 1")
	}
	s, err := strArg(text, "split")
	if err != nil {
		return goany.Null(), err
	}

	lines := []goany.Value{}
	var current []rune
	for _, field := range split(s) {
		word := []rune(field)
		for more(len(word)) {
			if len(current) > 0 {
				lines = append(lines, goany.Str(string(current)))
				current = nil
			}
			if w.kind == pyFloat {
				// word[:width] with a float width
				return goany.Null(), errors.New("TypeError: slice indices must be integers or None or have an __index__ method")
			}
			// more(len(word)) holds, so width is below the word's length and fits an int.
			cut := int(w.asInt().Int64())
			lines = append(lines, goany.Str(string(word[:cut])))
			word = word[cut:]
		}
		switch {
		case len(current) == 0:
			current = append([]rune(nil), word...)
		case atMost(len(current) + 1 + len(word)):
			current = append(append(current, ' '), word...)
		default:
			lines = append(lines, goany.Str(string(current)))
			current = append([]rune(nil), word...)
		}
	}
	if len(current) > 0 {
		lines = append(lines, goany.Str(string(current)))
	}
	return goany.Array(lines...), nil
}

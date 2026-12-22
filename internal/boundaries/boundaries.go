// Package boundaries finds the constants a function of the original compares its input with:
// `if (cents >= 7350)`, `switch (kind) { case "gift": }`, `len(title) > 80`. A port that writes
// `>` for `>=` differs from the original on exactly one such value, and a generated input almost
// never is that value, so `record`, `gate` and `fuzz` try each of them on purpose.
//
// It reads tree-sitter trees only: nothing is run, and no constant is guessed. One walk serves
// every language, because the grammars agree on the shape of a comparison (operand, operator,
// operand); what differs is the names of a few node kinds. The scan covers the function and the
// functions of the same file it calls, with the file's own constants resolved. rust-anything has
// no such scan (its `coverage` takes the intervals from the user, see internal/coverage).
package boundaries

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/syntax"
)

const (
	// Version changes when the scan finds more than it did, so a recording made before that is
	// not held to constants its `record` did not know.
	Version = 2
	// MaxPerFunction is how many constants of one function are kept.
	MaxPerFunction = 24
	// maxString is the longest compared string that is kept, in bytes.
	maxString = 200
	// maxLength is the longest string built to reach a compared length.
	maxLength = 4096
	// maxDepth is how many calls into helpers of the same file are followed.
	maxDepth = 4
)

// Constant is one value a function compares with.
type Constant struct {
	// Number is the value of a numeric constant, nil for a string.
	Number *big.Rat
	// Step is one unit of the constant's last digit: 1 for `7350`, 1/100 for `0.25`.
	Step *big.Rat
	// Text is the value of a string constant.
	Text string
	// Param is the parameter the constant is compared with as it came in, "" when the other side
	// is computed (`a * b >= 100`) or is not a parameter.
	Param string
	// Field is the field of Param that is compared: `total` of `order.total >= 100`.
	Field string
	// Length is true when the length of Param is compared: `title.length > 80`.
	Length bool
	// CodePoint is true when the code point of a character is compared: `ord(c) < 32`. The number
	// is that of a character, not of a text's length.
	CodePoint bool
	Line      int
}

// IsString reports a string constant.
func (c Constant) IsString() bool { return c.Number == nil }

// Value is the constant as a message shows it.
func (c Constant) Value() string {
	if c.IsString() {
		return strconv.Quote(c.Text)
	}
	return ratText(c.Number)
}

// Subject is what is compared: `cents`, `order.total`, `the length of title`.
func (c Constant) Subject() string {
	s := c.Param
	if c.Field != "" {
		s += "." + c.Field
	}
	switch {
	case c.Length:
		s = "the length of " + s
	case c.CodePoint && s == "":
		s = "a code point"
	case c.CodePoint:
		s = "the code point of " + s
	}
	return s
}

// Key identifies the constant within its function; it does not hold the line, so moving code
// does not change it.
func (c Constant) Key() string { return c.Subject() + " = " + c.Value() }

func ratText(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String()
	}
	f, _ := r.Float64()
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// HitBy reports that v, the argument given for Param, is the constant: the number, the string,
// a string of that length, or an object whose field is.
func (c Constant) HitBy(v jsonv.Value) bool {
	if c.Field != "" {
		f, ok := FieldOf(v, c.Field)
		if !ok {
			return false
		}
		v = f
	}
	switch {
	case c.Length:
		if v.Kind() != jsonv.String || !c.Number.IsInt() {
			return false
		}
		// Languages count bytes, UTF-16 units or characters.
		s, n := v.Str(), c.Number.Num().Int64()
		return int64(len(s)) == n || int64(utf8.RuneCountInString(s)) == n || int64(len(utf16.Encode([]rune(s)))) == n
	case c.CodePoint:
		r, ok := c.Rune()
		return ok && v.Kind() == jsonv.String && v.Str() == string(r)
	case c.IsString():
		return v.Kind() == jsonv.String && v.Str() == c.Text
	}
	text := ""
	if v.Kind() == jsonv.Number {
		text = v.Literal()
	} else if m := v.Members(); len(m) == 1 && (m[0].Key == "$int" || m[0].Key == "$float") {
		// The Python recorder's markers for an int outside 2^53 and a whole float.
		text = m[0].Value.Str()
	}
	r, ok := parseDecimal(text)
	if !ok {
		return false
	}
	if c.Number.IsInt() && r.IsInt() {
		return r.Cmp(c.Number) == 0
	}
	// A fraction reaches the original as the nearest binary64, as the constant does.
	a, _ := r.Float64()
	b, _ := c.Number.Float64()
	return a == b
}

// Rune is the character a code point is; false for a number no character has.
func (c Constant) Rune() (rune, bool) {
	if !c.CodePoint || !c.Number.IsInt() || !c.Number.Num().IsInt64() {
		return 0, false
	}
	n := c.Number.Num().Int64()
	if n < 0 || n > utf8.MaxRune || !utf8.ValidRune(rune(n)) {
		return 0, false
	}
	return rune(n), true
}

// FieldOf is a named field of an argument: a member of an object, or an attribute of a Python
// instance (`{"$object": name, "attrs": {..}}`).
func FieldOf(v jsonv.Value, name string) (jsonv.Value, bool) {
	if v.Kind() != jsonv.Object {
		return v, false
	}
	if attrs, ok := v.Get("attrs"); ok {
		if _, instance := v.Get("$object"); instance {
			v = attrs
		}
	}
	return v.Get(name)
}

// Function is what the scan found for one export.
type Function struct {
	Constants []Constant
	// Dropped counts the constants over MaxPerFunction, which were left out.
	Dropped int
}

// Scan finds the constants each of the exports compares with. All of them are in the file whose
// text is source. An export the scan cannot find in the file has no constants.
func Scan(lang core.Lang, g syntax.Grammar, source []byte, exports []core.Export) (map[string]Function, error) {
	tree, err := syntax.Parse(g, source)
	if err != nil {
		return nil, fmt.Errorf("boundaries: %w", err)
	}
	defer tree.Close()
	s := newScan(lang, source, tree.Root())
	out := map[string]Function{}
	for _, e := range exports {
		out[e.Name] = s.export(e)
	}
	return out, nil
}

// parseDecimal reads a decimal number; one with an exponent no float64 has is refused, since
// big.Rat would write all its digits.
func parseDecimal(s string) (*big.Rat, bool) {
	if s == "" || strings.ContainsAny(s, "/_xXpPbB") {
		return nil, false
	}
	if f, err := strconv.ParseFloat(s, 64); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		if n, err := strconv.Atoi(s[i+1:]); err != nil || n > 400 || n < -400 {
			return nil, false
		}
	}
	return new(big.Rat).SetString(s)
}

// parseNumber reads a number literal of any of the languages: digit separators, hexadecimal,
// octal and binary, and type suffixes (`10n`, `5L`, `0.5f`, `5i64`).
func parseNumber(lang core.Lang, text string) (value, step *big.Rat, ok bool) {
	t := strings.ToLower(strings.ReplaceAll(text, "_", ""))
	one := big.NewRat(1, 1)
	digits := func(t, allowed string) string {
		n := 0
		for n < len(t) && strings.IndexByte(allowed, t[n]) >= 0 {
			n++
		}
		if !numberSuffix(t[n:]) {
			return ""
		}
		return t[:n]
	}
	if len(t) > 2 && t[0] == '0' {
		base, allowed := 0, ""
		switch t[1] {
		case 'x':
			base, allowed = 16, "0123456789abcdef"
		case 'o':
			base, allowed = 8, "01234567"
		case 'b':
			base, allowed = 2, "01"
		}
		if base != 0 {
			n, ok := new(big.Int).SetString(digits(t[2:], allowed), base)
			if !ok {
				return nil, nil, false
			}
			return new(big.Rat).SetInt(n), one, true
		}
	}
	// A leading zero is octal in C and the languages that kept its rule.
	if len(t) > 1 && t[0] == '0' && t[1] >= '0' && t[1] <= '9' {
		switch lang {
		case core.LangC, core.LangJava, core.LangPHP, core.LangRuby, core.LangTS:
			n, ok := new(big.Int).SetString(digits(t, "01234567"), 8)
			if !ok {
				return nil, nil, false
			}
			return new(big.Rat).SetInt(n), one, true
		}
	}
	end, exponent := 0, false
	for end < len(t) {
		c := t[end]
		if c >= '0' && c <= '9' || c == '.' && !exponent {
			end++
			continue
		}
		if c == 'e' && !exponent && end+1 < len(t) {
			next := t[end+1]
			if (next == '+' || next == '-') && end+2 < len(t) {
				next = t[end+2]
			}
			if next >= '0' && next <= '9' {
				exponent = true
				end += 2
				continue
			}
		}
		break
	}
	if !numberSuffix(t[end:]) {
		return nil, nil, false
	}
	t = t[:end]
	value, ok = parseDecimal(t)
	if !ok {
		return nil, nil, false
	}
	mantissa, exp, _ := strings.Cut(t, "e")
	_, fraction, _ := strings.Cut(mantissa, ".")
	fraction = strings.TrimRight(fraction, "0")
	scale := len(fraction)
	if n, err := strconv.Atoi(exp); err == nil {
		scale -= n
	}
	if scale <= 0 || value.IsInt() {
		return value, one, true
	}
	return value, new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)), true
}

func numberSuffix(s string) bool {
	switch s {
	case "", "n", "l", "ll", "u", "ul", "ull", "lu", "llu", "f", "d", "m",
		"i8", "i16", "i32", "i64", "i128", "isize", "u8", "u16", "u32", "u64", "u128", "usize", "f32", "f64":
		return true
	}
	return false
}

// Package jsval holds the JavaScript value semantics the other packages need: the values a rule
// option, a message's data or a JSON document can hold, `Number#toString`, `String()`,
// `JSON.stringify` and `JSON.parse` (V8's, as ESLint runs on), and the property order of
// JavaScript objects.
//
// A JavaScript value is a Go `any` holding one of:
//
//	Undefined        undefined
//	nil              null
//	bool             a boolean
//	float64          a number (int values are accepted where a value is read, and read as numbers)
//	string           a string (WTF-8 when it holds a lone surrogate, as ast does)
//	[]any            an array
//	*Object          a plain object, with JavaScript's property order
package jsval

import (
	"math"
	"strconv"
	"strings"
)

// undefinedType is the type of Undefined.
type undefinedType struct{}

// Undefined is JavaScript's undefined.
var Undefined any = undefinedType{}

// IsUndefined says whether v is undefined.
func IsUndefined(v any) bool {
	_, ok := v.(undefinedType)
	return ok
}

// IsNullish is `v == null`.
func IsNullish(v any) bool { return v == nil || IsUndefined(v) }

// Object is a plain JavaScript object. Its keys come back in JavaScript's order: integer-like
// keys ascending, then the others in insertion order.
type Object struct {
	keys []string
	vals map[string]any
}

// NewObject returns an empty object.
func NewObject() *Object { return &Object{vals: map[string]any{}} }

// Obj builds an object from key, value pairs: Obj("a", 1.0, "b", "x").
func Obj(kv ...any) *Object {
	o := NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// Get returns the own property's value and whether it exists.
func (o *Object) Get(key string) (any, bool) {
	if o == nil {
		return Undefined, false
	}
	v, ok := o.vals[key]
	if !ok {
		return Undefined, false
	}
	return v, true
}

// Value returns the own property's value or undefined.
func (o *Object) Value(key string) any {
	v, _ := o.Get(key)
	return v
}

// Has is Object.hasOwn(o, key).
func (o *Object) Has(key string) bool {
	if o == nil {
		return false
	}
	_, ok := o.vals[key]
	return ok
}

// Set sets a property, keeping the position of an existing one.
func (o *Object) Set(key string, v any) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = v
}

// Delete removes a property.
func (o *Object) Delete(key string) {
	if _, ok := o.vals[key]; !ok {
		return
	}
	delete(o.vals, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

// Len is the number of own properties.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Keys is Object.keys(o): integer-like keys ascending, then the rest in insertion order.
func (o *Object) Keys() []string {
	if o == nil {
		return nil
	}
	var ints []string
	var rest []string
	for _, k := range o.keys {
		if _, ok := ArrayIndex(k); ok {
			ints = append(ints, k)
		} else {
			rest = append(rest, k)
		}
	}
	if len(ints) == 0 {
		return append([]string(nil), o.keys...)
	}
	// insertion sort by numeric value (few keys)
	for i := 1; i < len(ints); i++ {
		for j := i; j > 0; j-- {
			a, _ := ArrayIndex(ints[j-1])
			b, _ := ArrayIndex(ints[j])
			if a <= b {
				break
			}
			ints[j-1], ints[j] = ints[j], ints[j-1]
		}
	}
	return append(ints, rest...)
}

// Clone returns a shallow copy.
func (o *Object) Clone() *Object {
	c := NewObject()
	for _, k := range o.keys {
		c.Set(k, o.vals[k])
	}
	return c
}

// ArrayIndex says whether key is a canonical array index ("0", "12", not "01" or "-1") and
// returns it.
func ArrayIndex(key string) (uint32, bool) {
	if key == "" || len(key) > 10 || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(key, 10, 64)
	if err != nil || n >= 4294967295 {
		return 0, false
	}
	return uint32(n), true
}

// Num reads a number value (float64 or an int type).
func Num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

// TypeOf is JavaScript's typeof for the value kinds here.
func TypeOf(v any) string {
	switch v.(type) {
	case undefinedType:
		return "undefined"
	case nil:
		return "object"
	case bool:
		return "boolean"
	case float64, int, int64:
		return "number"
	case string:
		return "string"
	}
	return "object"
}

// Truthy is ToBoolean.
func Truthy(v any) bool {
	switch x := v.(type) {
	case undefinedType, nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	}
	if f, ok := Num(v); ok {
		return f != 0 && !math.IsNaN(f)
	}
	return true
}

// StrictEquals is `a === b` (objects and arrays by identity).
func StrictEquals(a, b any) bool {
	if fa, ok := Num(a); ok {
		fb, ok := Num(b)
		return ok && fa == fb
	}
	switch x := a.(type) {
	case undefinedType:
		return IsUndefined(b)
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case *Object:
		y, ok := b.(*Object)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		return ok && len(x) == len(y) && (len(x) == 0 && x == nil && y == nil || len(x) > 0 && &x[0] == &y[0])
	}
	return false
}

// ToString is String(v). Arrays join their elements' String with commas (null and undefined
// as empty), objects are "[object Object]".
func ToString(v any) string {
	switch x := v.(type) {
	case undefinedType:
		return "undefined"
	case nil:
		return "null"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return x
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if !IsNullish(e) {
				parts[i] = ToString(e)
			}
		}
		return strings.Join(parts, ",")
	case *Object:
		return "[object Object]"
	}
	if f, ok := Num(v); ok {
		return NumberToString(f)
	}
	return "[object Object]"
}

// ToNumber is Number(v) for the value kinds here (StringToNumber for strings).
func ToNumber(v any) float64 {
	switch x := v.(type) {
	case undefinedType:
		return math.NaN()
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		return StringToNumber(x)
	case []any:
		return StringToNumber(ToString(x))
	case *Object:
		return math.NaN()
	}
	f, _ := Num(v)
	return f
}

// isJSSpace is JavaScript's WhiteSpace and LineTerminator (String#trim, \s).
func IsJSSpace(r rune) bool {
	switch {
	case r >= 0x9 && r <= 0xD, r == ' ', r == 0xA0, r == 0x1680, r >= 0x2000 && r <= 0x200A,
		r == 0x2028, r == 0x2029, r == 0x202F, r == 0x205F, r == 0x3000, r == 0xFEFF:
		return true
	}
	return false
}

// Trim is String#trim.
func Trim(s string) string { return strings.TrimFunc(s, IsJSSpace) }

// TrimEnd is String#trimEnd.
func TrimEnd(s string) string { return strings.TrimRightFunc(s, IsJSSpace) }

// StringToNumber is JavaScript's StringToNumber (`+s`).
func StringToNumber(s string) float64 {
	t := Trim(s)
	if t == "" {
		return 0
	}
	if len(t) > 2 && t[0] == '0' {
		base := 0
		switch t[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			v := 0.0
			for _, c := range t[2:] {
				d := digitVal(c)
				if d < 0 || d >= base {
					return math.NaN()
				}
				v = v*float64(base) + float64(d)
			}
			return v
		}
	}
	switch t {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	// StrDecimalLiteral: digits, optional dot, optional exponent; no underscores, no hex here.
	i := 0
	if t[i] == '+' || t[i] == '-' {
		i++
	}
	digits := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
		digits++
	}
	if i < len(t) && t[i] == '.' {
		i++
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return math.NaN()
	}
	if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
		i++
		if i < len(t) && (t[i] == '+' || t[i] == '-') {
			i++
		}
		ed := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			ed++
		}
		if ed == 0 {
			return math.NaN()
		}
	}
	if i != len(t) {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		return math.NaN()
	}
	return f
}

func digitVal(c rune) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}

// NumberToString is Number#toString() (radix 10): the shortest digits that round-trip, in
// decimal notation for exponents from -7 to 20 and exponent notation ("1e+21", "1.5e-7")
// outside.
func NumberToString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	sign := ""
	if f < 0 {
		sign = "-"
		f = -f
	}
	// shortest digits and exponent
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddddde±XX
	mant, expStr, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, _ := strconv.Atoi(expStr)
	k := len(digits)
	n := exp + 1 // position of the decimal point
	var b strings.Builder
	b.WriteString(sign)
	switch {
	case k <= n && n <= 21:
		b.WriteString(digits)
		b.WriteString(strings.Repeat("0", n-k))
	case 0 < n && n <= 21:
		b.WriteString(digits[:n])
		b.WriteByte('.')
		b.WriteString(digits[n:])
	case -6 < n && n <= 0:
		b.WriteString("0.")
		b.WriteString(strings.Repeat("0", -n))
		b.WriteString(digits)
	default:
		b.WriteByte(digits[0])
		if k > 1 {
			b.WriteByte('.')
			b.WriteString(digits[1:])
		}
		b.WriteByte('e')
		if n-1 >= 0 {
			b.WriteByte('+')
		}
		b.WriteString(strconv.Itoa(n - 1))
	}
	return b.String()
}

// DeepCopy copies arrays and objects (structuredClone of JSON-like values).
func DeepCopy(v any) any {
	switch x := v.(type) {
	case []any:
		c := make([]any, len(x))
		for i, e := range x {
			c[i] = DeepCopy(e)
		}
		return c
	case *Object:
		c := NewObject()
		for _, k := range x.keys {
			c.Set(k, DeepCopy(x.vals[k]))
		}
		return c
	}
	return v
}

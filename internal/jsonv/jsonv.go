// Package jsonv is the JSON value every recording, manifest and wire message goes through.
//
// encoding/json loses two things a recording must keep: the order of an object's keys (the
// original's insertion order is behavior) and the exact text of a number (a recorded float must
// survive a round trip bit for bit, and 9223372036854775807 must not become 9.223372036854776e18).
// A Value keeps both: an object is a list of members in source order, duplicates included, and a
// number is its literal as written.
//
// It plays the part serde_json plays in rust-anything with `preserve_order`, `float_roundtrip`
// and `unbounded_depth`.
package jsonv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

// Kind is the JSON type of a Value.
type Kind uint8

const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

func (k Kind) String() string {
	switch k {
	case Null:
		return "null"
	case Bool:
		return "boolean"
	case Number:
		return "number"
	case String:
		return "string"
	case Array:
		return "array"
	case Object:
		return "object"
	}
	return "invalid"
}

// Member is one key of an object, in the position it was written.
type Member struct {
	Key   string
	Value Value
}

// Value is one JSON value. The zero Value is null.
type Value struct {
	kind Kind
	b    bool
	text string // the number's literal, or the string's contents
	arr  []Value
	obj  []Member
}

func NullValue() Value           { return Value{} }
func BoolValue(b bool) Value     { return Value{kind: Bool, b: b} }
func StringValue(s string) Value { return Value{kind: String, text: s} }
func ArrayValue(items ...Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{kind: Array, arr: items}
}
func ObjectValue(members ...Member) Value {
	if members == nil {
		members = []Member{}
	}
	return Value{kind: Object, obj: members}
}

// NumberLiteral makes a number from its JSON text. It fails on text that is not a JSON number,
// so NaN and Infinity cannot be smuggled in: those travel as markers (see the wire format).
func NumberLiteral(lit string) (Value, error) {
	if !validNumber(lit) {
		return Value{}, fmt.Errorf("jsonv: %q is not a JSON number", lit)
	}
	return Value{kind: Number, text: lit}, nil
}

// IntValue makes a number from an integer.
func IntValue(n int64) Value { return Value{kind: Number, text: strconv.FormatInt(n, 10)} }

// FloatValue makes a number from a finite float, written with the shortest text that parses back
// to the same bits. It fails on NaN and the infinities, which JSON cannot express.
func FloatValue(f float64) (Value, error) {
	if f != f || f > maxFloat || f < -maxFloat {
		return Value{}, fmt.Errorf("jsonv: %v is not a JSON number", f)
	}
	return Value{kind: Number, text: strconv.FormatFloat(f, 'g', -1, 64)}, nil
}

const maxFloat = 1.797693134862315708145274237317043567981e+308

func (v Value) Kind() Kind { return v.kind }

// Bool returns the value of a boolean, and false for any other kind.
func (v Value) Bool() bool { return v.kind == Bool && v.b }

// Str returns the contents of a string, and "" for any other kind.
func (v Value) Str() string {
	if v.kind == String {
		return v.text
	}
	return ""
}

// Literal returns a number exactly as it was written, and "" for any other kind.
func (v Value) Literal() string {
	if v.kind == Number {
		return v.text
	}
	return ""
}

// Float parses a number. ok is false for another kind or a literal out of float64's range.
func (v Value) Float() (f float64, ok bool) {
	if v.kind != Number {
		return 0, false
	}
	f, err := strconv.ParseFloat(v.text, 64)
	return f, err == nil
}

// Int parses a number written as an integer that fits int64.
func (v Value) Int() (n int64, ok bool) {
	if v.kind != Number {
		return 0, false
	}
	n, err := strconv.ParseInt(v.text, 10, 64)
	return n, err == nil
}

// Items returns an array's elements. The slice is the Value's own: do not change it.
func (v Value) Items() []Value { return v.arr }

// Members returns an object's members in source order. The slice is the Value's own.
func (v Value) Members() []Member { return v.obj }

// Get returns the last member named key, as JSON parsers that keep one value per key do.
func (v Value) Get(key string) (Value, bool) {
	for i := len(v.obj) - 1; i >= 0; i-- {
		if v.obj[i].Key == key {
			return v.obj[i].Value, true
		}
	}
	return Value{}, false
}

// Parse reads exactly one JSON value from data.
func Parse(data []byte) (Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decode(dec)
	if err != nil {
		return Value{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return Value{}, fmt.Errorf("jsonv: unexpected data after the value at offset %d", dec.InputOffset())
	}
	return v, nil
}

func decode(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Value{}, fmt.Errorf("jsonv: %w", err)
	}
	switch t := tok.(type) {
	case nil:
		return Value{}, nil
	case bool:
		return BoolValue(t), nil
	case json.Number:
		return Value{kind: Number, text: string(t)}, nil
	case string:
		return StringValue(t), nil
	case json.Delim:
		switch t {
		case '[':
			items := []Value{}
			for dec.More() {
				item, err := decode(dec)
				if err != nil {
					return Value{}, err
				}
				items = append(items, item)
			}
			if _, err := dec.Token(); err != nil {
				return Value{}, fmt.Errorf("jsonv: %w", err)
			}
			return Value{kind: Array, arr: items}, nil
		case '{':
			members := []Member{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return Value{}, fmt.Errorf("jsonv: %w", err)
				}
				key, ok := keyTok.(string)
				if !ok {
					return Value{}, fmt.Errorf("jsonv: object key is not a string at offset %d", dec.InputOffset())
				}
				val, err := decode(dec)
				if err != nil {
					return Value{}, err
				}
				members = append(members, Member{Key: key, Value: val})
			}
			if _, err := dec.Token(); err != nil {
				return Value{}, fmt.Errorf("jsonv: %w", err)
			}
			return Value{kind: Object, obj: members}, nil
		}
	}
	return Value{}, fmt.Errorf("jsonv: unexpected token %v at offset %d", tok, dec.InputOffset())
}

// Append writes v as compact JSON: no spaces, keys in their own order, numbers as written, and
// no HTML escaping, so "<" stays "<". Invalid UTF-8 in a string is written as U+FFFD.
func (v Value) Append(dst []byte) []byte {
	switch v.kind {
	case Null:
		return append(dst, "null"...)
	case Bool:
		return strconv.AppendBool(dst, v.b)
	case Number:
		return append(dst, v.text...)
	case String:
		return appendString(dst, v.text)
	case Array:
		dst = append(dst, '[')
		for i, item := range v.arr {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = item.Append(dst)
		}
		return append(dst, ']')
	case Object:
		dst = append(dst, '{')
		for i, m := range v.obj {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendString(dst, m.Key)
			dst = append(dst, ':')
			dst = m.Value.Append(dst)
		}
		return append(dst, '}')
	}
	return dst
}

// String is v as compact JSON.
func (v Value) String() string { return string(v.Append(nil)) }

// MarshalJSON and UnmarshalJSON let a Value sit inside a struct handled by encoding/json.
func (v Value) MarshalJSON() ([]byte, error) { return v.Append(nil), nil }

func (v *Value) UnmarshalJSON(data []byte) error {
	parsed, err := Parse(data)
	if err != nil {
		return err
	}
	*v = parsed
	return nil
}

func appendString(dst []byte, s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// A string always encodes; the error is for unsupported types.
	_ = enc.Encode(s)
	out := buf.Bytes()
	return append(dst, out[:len(out)-1]...) // Encode adds a newline
}

// Equal reports whether a and b are the same value: same kinds, same key order, and numbers
// equal as numbers (1.0 and 1 are equal, 0 and -0 are not, since the original told them apart).
// Looser comparisons (key order ignored, float tolerance) belong to the diff, not here.
func Equal(a, b Value) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case Null:
		return true
	case Bool:
		return a.b == b.b
	case String:
		return a.text == b.text
	case Number:
		return numbersEqual(a.text, b.text)
	case Array:
		if len(a.arr) != len(b.arr) {
			return false
		}
		for i := range a.arr {
			if !Equal(a.arr[i], b.arr[i]) {
				return false
			}
		}
		return true
	case Object:
		if len(a.obj) != len(b.obj) {
			return false
		}
		for i := range a.obj {
			if a.obj[i].Key != b.obj[i].Key || !Equal(a.obj[i].Value, b.obj[i].Value) {
				return false
			}
		}
		return true
	}
	return false
}

func numbersEqual(a, b string) bool {
	if a == b {
		return true
	}
	ai, aerr := strconv.ParseInt(a, 10, 64)
	bi, berr := strconv.ParseInt(b, 10, 64)
	if aerr == nil && berr == nil {
		// "-0" parses as the integer 0: keep its sign.
		return ai == bi && (ai != 0 || (a[0] == '-') == (b[0] == '-'))
	}
	af, aerr := strconv.ParseFloat(a, 64)
	bf, berr := strconv.ParseFloat(b, 64)
	if aerr != nil || berr != nil {
		return false
	}
	if af == 0 && bf == 0 {
		return (1/af > 0) == (1/bf > 0)
	}
	// Two integers too large for int64 can round to one float: compare those as text only.
	if isIntegerLiteral(a) && isIntegerLiteral(b) {
		return false
	}
	return af == bf
}

func isIntegerLiteral(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && !(i == 0 && c == '-') {
			return false
		}
	}
	return s != "" && s != "-"
}

func validNumber(s string) bool {
	dec := json.NewDecoder(bytes.NewReader([]byte(s)))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	n, ok := tok.(json.Number)
	if !ok || string(n) != s {
		return false
	}
	_, err = dec.Token()
	return err == io.EOF
}

// Package goany is the runtime of a go-anything port module: the JSON value the wire carries,
// an insertion-ordered map, and the decoders and encoders the generated bindings call. `bridge`
// copies this file into every port module (`goany/goany.go`), so a port module needs nothing
// outside the standard library. Do not edit the copy: `bridge --force` writes it again.
//
// The wire is described in go-anything's docs/wire.md. Values JSON cannot express travel as
// marker objects: {"$undefined": true}, {"$num": "NaN" | "Infinity" | "-Infinity" | "-0"},
// {"$int": "digits"}, {"$float": "1.0"}, {"$utf16": [units]}, {"$bytes": [..]}, {"$path": ".."}
// or {"$path": {"$bytes": [..]}}, {"$dict": [[key, value], ..]}.
package goany

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Kind is the JSON type of a Value.
type Kind uint8

const (
	KindNull Kind = iota
	KindBool
	KindNumber
	KindString
	KindArray
	KindObject
)

func (k Kind) String() string {
	switch k {
	case KindNull:
		return "null"
	case KindBool:
		return "boolean"
	case KindNumber:
		return "number"
	case KindString:
		return "string"
	case KindArray:
		return "array"
	case KindObject:
		return "object"
	}
	return "invalid"
}

// Member is one key of an object, in the position it was written.
type Member struct {
	Key   string
	Value Value
}

// Value is one JSON value, lossless: an object keeps its keys in order, a number keeps its
// literal. The zero Value is null. Values the source language has and JSON lacks are marker
// objects (see the package comment); Value keeps them as they are.
type Value struct {
	kind Kind
	b    bool
	text string
	arr  []Value
	obj  []Member
}

// Null is JSON null: Python's None.
func Null() Value { return Value{} }

// Undefined is JavaScript's undefined, as the marker {"$undefined": true}.
func Undefined() Value { return Object(Member{"$undefined", Bool(true)}) }

func Bool(b bool) Value  { return Value{kind: KindBool, b: b} }
func Str(s string) Value { return Value{kind: KindString, text: s} }
func Int(n int64) Value  { return Value{kind: KindNumber, text: strconv.FormatInt(n, 10)} }

// Uint is an unsigned 64-bit integer as a JSON number, its whole range kept.
func Uint(n uint64) Value { return Value{kind: KindNumber, text: strconv.FormatUint(n, 10)} }

// Float is a float as the wire writes it: always with a decimal point or an exponent, so a
// Python caller gets a float back and not an int; NaN, the infinities and -0 as {"$num": ..}.
func Float(f float64) Value {
	switch {
	case math.IsNaN(f):
		return numMarker("NaN")
	case math.IsInf(f, 1):
		return numMarker("Infinity")
	case math.IsInf(f, -1):
		return numMarker("-Infinity")
	case f == 0 && math.Signbit(f):
		return numMarker("-0")
	}
	text := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(text, ".e") {
		text += ".0"
	}
	return Value{kind: KindNumber, text: text}
}

func numMarker(s string) Value { return Object(Member{"$num", Str(s)}) }

// Number is a number from its JSON literal; it fails on text that is not one.
func Number(lit string) (Value, error) {
	v, err := Parse([]byte(lit))
	if err != nil || v.kind != KindNumber {
		return Value{}, fmt.Errorf("goany: %q is not a JSON number", lit)
	}
	return v, nil
}

func Array(items ...Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{kind: KindArray, arr: items}
}

func Object(members ...Member) Value {
	if members == nil {
		members = []Member{}
	}
	return Value{kind: KindObject, obj: members}
}

func (v Value) Kind() Kind { return v.kind }

// IsNull reports JSON null.
func (v Value) IsNull() bool { return v.kind == KindNull }

// IsUndefined reports the {"$undefined": true} marker.
func (v Value) IsUndefined() bool {
	inner, ok := v.marker("$undefined")
	return ok && inner.kind == KindBool && inner.b
}

// AsBool returns a boolean's value; ok is false for another kind.
func (v Value) AsBool() (b, ok bool) { return v.b, v.kind == KindBool }

// AsString returns a string's contents; ok is false for another kind.
func (v Value) AsString() (string, bool) { return v.text, v.kind == KindString }

// Literal returns a number as written, and "" for another kind.
func (v Value) Literal() string {
	if v.kind == KindNumber {
		return v.text
	}
	return ""
}

// AsFloat reads a number, or a {"$num"}, {"$float"} or {"$int"} marker.
func (v Value) AsFloat() (float64, bool) {
	f, err := Float64(v)
	return f, err == nil
}

// AsInt reads an integer, or an {"$int"} marker that fits int64.
func (v Value) AsInt() (int64, bool) {
	n, err := Int64(v)
	return n, err == nil
}

// Items returns an array's elements; the slice is the Value's own.
func (v Value) Items() []Value { return v.arr }

// Members returns an object's members in order; the slice is the Value's own.
func (v Value) Members() []Member { return v.obj }

// Len is the number of items or members.
func (v Value) Len() int { return len(v.arr) + len(v.obj) }

// Get returns the last member named key.
func (v Value) Get(key string) (Value, bool) {
	for i := len(v.obj) - 1; i >= 0; i-- {
		if v.obj[i].Key == key {
			return v.obj[i].Value, true
		}
	}
	return Value{}, false
}

// With returns a copy of the object with key set: replaced in place when present, else added
// at the end, as a JS object or a Python dict does.
func (v Value) With(key string, val Value) Value {
	members := make([]Member, 0, len(v.obj)+1)
	found := false
	for _, m := range v.obj {
		if m.Key == key && !found {
			m.Value, found = val, true
		}
		members = append(members, m)
	}
	if !found {
		members = append(members, Member{key, val})
	}
	return Object(members...)
}

// marker returns the inner value of a one-key object {"<key>": inner}.
func (v Value) marker(key string) (Value, bool) {
	if v.kind != KindObject || len(v.obj) != 1 || v.obj[0].Key != key {
		return Value{}, false
	}
	return v.obj[0].Value, true
}

// Equal reports whether two values are the same: same kinds, same key order, numbers equal as
// numbers.
func Equal(a, b Value) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case KindNull:
		return true
	case KindBool:
		return a.b == b.b
	case KindString:
		return a.text == b.text
	case KindNumber:
		if a.text == b.text {
			return true
		}
		x, errA := strconv.ParseFloat(a.text, 64)
		y, errB := strconv.ParseFloat(b.text, 64)
		return errA == nil && errB == nil && x == y && math.Signbit(x) == math.Signbit(y)
	case KindArray:
		if len(a.arr) != len(b.arr) {
			return false
		}
		for i := range a.arr {
			if !Equal(a.arr[i], b.arr[i]) {
				return false
			}
		}
		return true
	case KindObject:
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

// String is the value as compact JSON.
func (v Value) String() string { return string(v.Append(nil)) }

// Append writes v as compact JSON, keys in their order, no HTML escaping.
func (v Value) Append(dst []byte) []byte {
	switch v.kind {
	case KindNull:
		return append(dst, "null"...)
	case KindBool:
		return strconv.AppendBool(dst, v.b)
	case KindNumber:
		return append(dst, v.text...)
	case KindString:
		return appendString(dst, v.text)
	case KindArray:
		dst = append(dst, '[')
		for i, item := range v.arr {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = item.Append(dst)
		}
		return append(dst, ']')
	case KindObject:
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

func appendString(dst []byte, s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		// INFALLIBLE: encoding/json encodes every Go string.
		panic(err)
	}
	out := buf.Bytes()
	return append(dst, out[:len(out)-1]...)
}

// Parse reads exactly one JSON value.
func Parse(data []byte) (Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decode(dec)
	if err != nil {
		return Value{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return Value{}, errors.New("goany: unexpected data after the value")
	}
	return v, nil
}

func decode(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Value{}, fmt.Errorf("goany: %w", err)
	}
	switch t := tok.(type) {
	case nil:
		return Value{}, nil
	case bool:
		return Bool(t), nil
	case json.Number:
		return Value{kind: KindNumber, text: string(t)}, nil
	case string:
		return Str(t), nil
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
				return Value{}, fmt.Errorf("goany: %w", err)
			}
			return Array(items...), nil
		case '{':
			members := []Member{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return Value{}, fmt.Errorf("goany: %w", err)
				}
				key, _ := keyTok.(string)
				val, err := decode(dec)
				if err != nil {
					return Value{}, err
				}
				members = append(members, Member{key, val})
			}
			if _, err := dec.Token(); err != nil {
				return Value{}, fmt.Errorf("goany: %w", err)
			}
			return Object(members...), nil
		}
	}
	return Value{}, fmt.Errorf("goany: unexpected token %v", tok)
}

// MarshalJSON and UnmarshalJSON let a Value sit in a struct handled by encoding/json.
func (v Value) MarshalJSON() ([]byte, error) { return v.Append(nil), nil }

func (v *Value) UnmarshalJSON(data []byte) error {
	parsed, err := Parse(data)
	if err != nil {
		return err
	}
	*v = parsed
	return nil
}

// Map is a map that keeps the order keys were first set in, as a JS object, a JS Map and a
// Python dict do. Go's own map iterates in random order: never use it for a value the original
// returns in order. The zero Map is empty and ready to use.
type Map[V any] struct {
	keys  []string
	index map[string]int
	vals  []V
}

// NewMap returns an empty map.
func NewMap[V any]() *Map[V] { return &Map[V]{} }

// Len is the number of keys.
func (m *Map[V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// Get returns the value of key.
func (m *Map[V]) Get(key string) (V, bool) {
	var zero V
	if m == nil || m.index == nil {
		return zero, false
	}
	i, ok := m.index[key]
	if !ok {
		return zero, false
	}
	return m.vals[i], true
}

// Has reports whether key is set.
func (m *Map[V]) Has(key string) bool {
	_, ok := m.Get(key)
	return ok
}

// Set sets key: a new key goes last, an existing one keeps its place.
func (m *Map[V]) Set(key string, val V) {
	if m.index == nil {
		m.index = map[string]int{}
	}
	if i, ok := m.index[key]; ok {
		m.vals[i] = val
		return
	}
	m.index[key] = len(m.keys)
	m.keys = append(m.keys, key)
	m.vals = append(m.vals, val)
}

// Delete removes key, keeping the order of the others. It reports whether key was set.
func (m *Map[V]) Delete(key string) bool {
	if m == nil || m.index == nil {
		return false
	}
	i, ok := m.index[key]
	if !ok {
		return false
	}
	m.keys = append(m.keys[:i], m.keys[i+1:]...)
	m.vals = append(m.vals[:i], m.vals[i+1:]...)
	delete(m.index, key)
	for j := i; j < len(m.keys); j++ {
		m.index[m.keys[j]] = j
	}
	return true
}

// Keys returns the keys in order, as a new slice.
func (m *Map[V]) Keys() []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.keys...)
}

// All iterates the keys and values in order.
func (m *Map[V]) All() iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		if m == nil {
			return
		}
		for i, k := range m.keys {
			if !yield(k, m.vals[i]) {
				return
			}
		}
	}
}

// Decoder reads a wire value into a Go value. Its error says what was wrong, without the
// argument's name, which Arg adds.
type Decoder[T any] func(Value) (T, error)

// Encoder writes a Go value as a wire value.
type Encoder[T any] func(T) Value

func describe(v Value) string {
	if v.kind == KindObject && len(v.obj) == 1 && strings.HasPrefix(v.obj[0].Key, "$") {
		return v.obj[0].Key
	}
	return v.kind.String()
}

// String reads a string, or {"$utf16": units} when the units are well-formed UTF-16 (a string
// with a lone surrogate cannot be a Go string and is refused).
func String(v Value) (string, error) {
	if v.kind == KindString {
		return v.text, nil
	}
	if inner, ok := v.marker("$utf16"); ok && inner.kind == KindArray {
		units := make([]uint16, 0, len(inner.arr))
		for _, u := range inner.arr {
			n, err := strconv.ParseUint(u.text, 10, 16)
			if u.kind != KindNumber || err != nil {
				return "", errors.New("expected UTF-16 code units in $utf16")
			}
			units = append(units, uint16(n))
		}
		for i := 0; i < len(units); i++ {
			switch {
			case units[i] >= 0xD800 && units[i] < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000:
				i++
			case units[i] >= 0xD800 && units[i] < 0xE000:
				return "", errors.New("the string holds a lone surrogate, which a Go string cannot hold")
			}
		}
		return string(utf16.Decode(units)), nil
	}
	// {"$codepoints": [..]}: a Python string with a high surrogate followed by a low one, which
	// $utf16 would read back as one character. Without a surrogate it is an ordinary string.
	if inner, ok := v.marker("$codepoints"); ok && inner.kind == KindArray {
		runes := make([]rune, 0, len(inner.arr))
		for _, c := range inner.arr {
			n, err := strconv.ParseUint(c.text, 10, 32)
			if c.kind != KindNumber || err != nil || n > 0x10FFFF {
				return "", errors.New("expected code points in $codepoints")
			}
			if n >= 0xD800 && n < 0xE000 {
				return "", errors.New("the string holds a surrogate code point, which a Go string cannot hold")
			}
			runes = append(runes, rune(n))
		}
		return string(runes), nil
	}
	return "", fmt.Errorf("expected a string, got %s", describe(v))
}

// Float64 reads a number, {"$num": "NaN" | "Infinity" | "-Infinity" | "-0"}, {"$float": text}
// or {"$int": digits}.
func Float64(v Value) (float64, error) {
	if v.kind == KindNumber {
		f, err := strconv.ParseFloat(v.text, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return 0, fmt.Errorf("expected a number, got %s", v.text)
		}
		return f, nil
	}
	if inner, ok := v.marker("$num"); ok {
		switch inner.text {
		case "NaN":
			return math.NaN(), nil
		case "Infinity":
			return math.Inf(1), nil
		case "-Infinity":
			return math.Inf(-1), nil
		case "-0":
			return math.Copysign(0, -1), nil
		}
	}
	for _, key := range []string{"$float", "$int"} {
		if inner, ok := v.marker(key); ok && inner.kind == KindString {
			if f, err := strconv.ParseFloat(inner.text, 64); err == nil || errors.Is(err, strconv.ErrRange) {
				return f, nil
			}
		}
	}
	return 0, fmt.Errorf("expected a number, got %s", describe(v))
}

// Int64 reads an integer: a literal with no fraction, or {"$int": digits} that fits int64.
func Int64(v Value) (int64, error) {
	text := v.text
	if inner, ok := v.marker("$int"); ok && inner.kind == KindString {
		text = inner.text
	} else if v.kind != KindNumber {
		return 0, fmt.Errorf("expected an integer, got %s", describe(v))
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err == nil {
		return n, nil
	}
	if errors.Is(err, strconv.ErrRange) {
		return 0, fmt.Errorf("integer %s does not fit int64", text)
	}
	f, ferr := strconv.ParseFloat(text, 64)
	if ferr == nil && f == math.Trunc(f) && f >= -(1<<63) && f < 1<<63 {
		return int64(f), nil
	}
	return 0, fmt.Errorf("expected an integer, got %s", text)
}

// Uint64 reads an unsigned integer: a literal with no fraction, or {"$int": digits}, from 0 to
// 2^64-1 (a Rust u64 or usize, a Swift UInt64 or UInt).
func Uint64(v Value) (uint64, error) {
	text := v.text
	if inner, ok := v.marker("$int"); ok && inner.kind == KindString {
		text = inner.text
	} else if v.kind != KindNumber {
		return 0, fmt.Errorf("expected an integer, got %s", describe(v))
	}
	n, err := strconv.ParseUint(text, 10, 64)
	if err == nil {
		return n, nil
	}
	if errors.Is(err, strconv.ErrRange) {
		return 0, fmt.Errorf("integer %s does not fit uint64", text)
	}
	if _, ierr := strconv.ParseInt(text, 10, 64); ierr == nil || errors.Is(ierr, strconv.ErrRange) {
		return 0, fmt.Errorf("integer %s does not fit uint64", text)
	}
	f, ferr := strconv.ParseFloat(text, 64)
	if ferr == nil && f == math.Trunc(f) && f >= 0 && f < 1<<64 {
		return uint64(f), nil
	}
	if ferr == nil && f == math.Trunc(f) {
		return 0, fmt.Errorf("integer %s does not fit uint64", text)
	}
	return 0, fmt.Errorf("expected an integer, got %s", text)
}

// Boolean reads true or false.
func Boolean(v Value) (bool, error) {
	if v.kind == KindBool {
		return v.b, nil
	}
	return false, fmt.Errorf("expected a boolean, got %s", describe(v))
}

// Bytes reads {"$bytes": [..]} or {"$buffer": [..]}.
func Bytes(v Value) ([]byte, error) {
	inner, ok := v.marker("$bytes")
	if !ok {
		inner, ok = v.marker("$buffer")
	}
	if !ok || inner.kind != KindArray {
		return nil, fmt.Errorf("expected bytes, got %s", describe(v))
	}
	out := make([]byte, 0, len(inner.arr))
	for _, b := range inner.arr {
		n, err := strconv.ParseUint(b.text, 10, 8)
		if b.kind != KindNumber || err != nil {
			return nil, errors.New("expected byte values 0 to 255")
		}
		out = append(out, byte(n))
	}
	return out, nil
}

// Path reads {"$path": text} (a Python pathlib path), {"$path": {"$bytes": [..]}} (a path whose
// name is not UTF-8, by its bytes: a Go string holds them as they are) or a plain string.
func Path(v Value) (string, error) {
	if inner, ok := v.marker("$path"); ok {
		switch {
		case inner.kind == KindString:
			return inner.text, nil
		case inner.kind == KindObject:
			if _, ok := inner.marker("$bytes"); ok {
				b, err := Bytes(inner)
				if err != nil {
					return "", fmt.Errorf("a path by its bytes: %w", err)
				}
				return string(b), nil
			}
		}
	}
	if v.kind == KindString {
		return v.text, nil
	}
	return "", fmt.Errorf("expected a path, got %s", describe(v))
}

// JSON takes any value as it is.
func JSON(v Value) (Value, error) { return v, nil }

// Slice reads an array (or a Python tuple, {"$tuple": [..]}) of items.
func Slice[T any](item Decoder[T]) Decoder[[]T] {
	return func(v Value) ([]T, error) {
		items := v.arr
		if inner, ok := v.marker("$tuple"); ok && inner.kind == KindArray {
			items = inner.arr
		} else if v.kind != KindArray {
			return nil, fmt.Errorf("expected an array, got %s", describe(v))
		}
		out := make([]T, 0, len(items))
		for i, x := range items {
			got, err := item(x)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			out = append(out, got)
		}
		return out, nil
	}
}

// Ptr reads null or undefined as nil, and anything else as the inner type.
func Ptr[T any](inner Decoder[T]) Decoder[*T] {
	return func(v Value) (*T, error) {
		if v.IsNull() || v.IsUndefined() {
			return nil, nil
		}
		got, err := inner(v)
		if err != nil {
			return nil, err
		}
		return &got, nil
	}
}

// MapOf reads an object into an ordered map, or a Python dict that crossed as key-value pairs
// ({"$dict": [[key, value], ..]}, a dict with a key JSON cannot hold): each key is then read as
// a string, so a key with a lone surrogate is refused as a string parameter is.
func MapOf[T any](item Decoder[T]) Decoder[*Map[T]] {
	return func(v Value) (*Map[T], error) {
		if pairs, ok := v.marker("$dict"); ok && pairs.kind == KindArray {
			out := NewMap[T]()
			for i, pair := range pairs.arr {
				if pair.kind != KindArray || len(pair.arr) != 2 {
					return nil, fmt.Errorf("item %d of $dict: expected a key and a value", i)
				}
				key, err := String(pair.arr[0])
				if err != nil {
					return nil, fmt.Errorf("a key: %w", err)
				}
				got, err := item(pair.arr[1])
				if err != nil {
					return nil, fmt.Errorf("key %q: %w", key, err)
				}
				out.Set(key, got)
			}
			return out, nil
		}
		if v.kind != KindObject {
			return nil, fmt.Errorf("expected an object, got %s", describe(v))
		}
		out := NewMap[T]()
		for _, m := range v.obj {
			got, err := item(m.Value)
			if err != nil {
				return nil, fmt.Errorf("key %q: %w", m.Key, err)
			}
			out.Set(m.Key, got)
		}
		return out, nil
	}
}

// OptMap reads null or undefined as a nil map, and an object as MapOf does.
func OptMap[T any](item Decoder[T]) Decoder[*Map[T]] {
	return func(v Value) (*Map[T], error) {
		if v.IsNull() || v.IsUndefined() {
			return nil, nil
		}
		return MapOf(item)(v)
	}
}

// EncOptMap writes a nil map as none, and any other as EncMap does.
func EncOptMap[T any](item Encoder[T], none Value) Encoder[*Map[T]] {
	return func(m *Map[T]) Value {
		if m == nil {
			return none
		}
		return EncMap(item)(m)
	}
}

func EncString(s string) Value { return Str(s) }
func EncFloat(f float64) Value { return Float(f) }
func EncInt(n int64) Value     { return Int(n) }
func EncUint(n uint64) Value   { return Uint(n) }
func EncBool(b bool) Value     { return Bool(b) }
func EncJSON(v Value) Value    { return v }

// EncBytes writes {"$bytes": [..]}.
func EncBytes(b []byte) Value {
	items := make([]Value, len(b))
	for i, x := range b {
		items[i] = Int(int64(x))
	}
	return Object(Member{"$bytes", Array(items...)})
}

// EncPath writes {"$path": text}, or {"$path": {"$bytes": [..]}} for a name that is not UTF-8,
// which a JSON string cannot hold: the caller gets the same bytes back.
func EncPath(p string) Value {
	if !utf8.ValidString(p) {
		return Object(Member{"$path", EncBytes([]byte(p))})
	}
	return Object(Member{"$path", Str(p)})
}

// EncSlice writes an array; a nil slice is an empty array.
func EncSlice[T any](item Encoder[T]) Encoder[[]T] {
	return func(xs []T) Value {
		out := make([]Value, len(xs))
		for i, x := range xs {
			out[i] = item(x)
		}
		return Array(out...)
	}
}

// EncPtr writes nil as none (Null for Python, Undefined for JS) and anything else as the inner type.
func EncPtr[T any](inner Encoder[T], none Value) Encoder[*T] {
	return func(p *T) Value {
		if p == nil {
			return none
		}
		return inner(*p)
	}
}

// EncMap writes an ordered map as an object, in order; a nil map is an empty object.
func EncMap[T any](item Encoder[T]) Encoder[*Map[T]] {
	return func(m *Map[T]) Value {
		members := make([]Member, 0, m.Len())
		for k, x := range m.All() {
			members = append(members, Member{k, item(x)})
		}
		return Object(members...)
	}
}

// Args are the arguments of one call: by position, and by name (Python keyword arguments).
type Args struct {
	Positional []Value
	Keywords   []Member
}

// Arg decodes the argument at position i, or the keyword argument name when fewer were passed.
// A missing argument is undefined, which only an optional (pointer) parameter accepts.
func Arg[T any](a *Args, i int, name string, d Decoder[T]) (T, error) {
	v := Undefined()
	switch {
	case i < len(a.Positional):
		v = a.Positional[i]
	default:
		for _, m := range a.Keywords {
			if m.Key == name {
				v = m.Value
			}
		}
	}
	got, err := d(v)
	if err != nil {
		var zero T
		if v.IsUndefined() {
			return zero, fmt.Errorf("TypeError: missing argument '%s'", name)
		}
		return zero, fmt.Errorf("TypeError: argument '%s': %w", name, err)
	}
	return got, nil
}

// Answer is what one call gives back: a result or an error, plus the arguments it changed and
// what it printed.
type Answer struct {
	ok     Value
	err    error
	after  []Member
	stdout string
}

// Return is the answer of a call that returned ok, or failed with err.
func Return(ok Value, err error) Answer { return Answer{ok: ok, err: err} }

// Fail is the answer of a call whose arguments could not be decoded.
func Fail(err error) Answer { return Answer{err: err} }

// After records an argument's value after the call: the wrapper writes it back into the
// caller's own object.
func (a *Answer) After(name string, v Value) { a.after = append(a.after, Member{name, v}) }

// Print records what the call printed: the wrapper writes it to the caller's standard output.
func (a *Answer) Print(text string) { a.stdout = text }

// Func is one exported function as the dispatcher calls it.
type Func func(*Args) Answer

// Serve answers one request of the C ABI: {"fn", "args", "kwargs"} in, {"ok"} or {"error"} or
// {"panic"} out, with "args_after" and "stdout" when the call changed arguments or printed.
func Serve(request []byte, funcs map[string]Func) (answer []byte) {
	defer func() {
		if r := recover(); r != nil {
			answer = Object(Member{"panic", Str(fmt.Sprint(r))}).Append(nil)
		}
	}()
	req, err := Parse(request)
	if err != nil || req.kind != KindObject {
		return Object(Member{"panic", Str(fmt.Sprintf("go-anything: a request is a JSON object: %v", err))}).Append(nil)
	}
	nameV, _ := req.Get("fn")
	name, _ := nameV.AsString()
	fn, ok := funcs[name]
	if !ok {
		return Object(Member{"panic", Str(fmt.Sprintf("go-anything: no function %q in this port module", name))}).Append(nil)
	}
	args := &Args{}
	if v, ok := req.Get("args"); ok {
		args.Positional = v.Items()
	}
	if v, ok := req.Get("kwargs"); ok {
		args.Keywords = v.Members()
	}
	ans := fn(args)
	var members []Member
	if ans.err != nil {
		members = append(members, Member{"error", Str(ans.err.Error())})
	} else {
		members = append(members, Member{"ok", ans.ok})
	}
	if ans.after != nil {
		members = append(members, Member{"args_after", Object(ans.after...)})
	}
	if ans.stdout != "" {
		members = append(members, Member{"stdout", Str(ans.stdout)})
	}
	return Object(members...).Append(nil)
}

// ValidUTF8 reports whether every string in v is valid UTF-8.
func ValidUTF8(v Value) bool {
	switch v.kind {
	case KindString:
		return utf8.ValidString(v.text)
	case KindArray:
		for _, x := range v.arr {
			if !ValidUTF8(x) {
				return false
			}
		}
	case KindObject:
		for _, m := range v.obj {
			if !utf8.ValidString(m.Key) || !ValidUTF8(m.Value) {
				return false
			}
		}
	}
	return true
}

// JS string indexing. A JS string is indexed in UTF-16 code units, a Go string in UTF-8 bytes:
// a port of TS/JS code that returns or takes offsets uses these, or non-ASCII text gets wrong
// results silently (rust-anything's utf16.rs).

// Units are the UTF-16 code units of s, as JS sees the string.
func Units(s string) []uint16 { return utf16.Encode([]rune(s)) }

// SliceUnits is JS `slice` on code units, exactly: units[start:end], clamped to the string, a
// lone surrogate kept. Return it to JS with UTF16String.
func SliceUnits(units []uint16, start, end int) []uint16 {
	end = max(0, min(end, len(units)))
	start = max(0, min(start, end))
	return units[start:end]
}

// SliceText is the string units[start:end] decodes to. Unlike JS `slice`, a cut surrogate pair
// becomes U+FFFD: to hand a substring back to JS exactly, keep SliceUnits and return
// UTF16String of it (a Value), which carries a lone surrogate as JS has it.
func SliceText(units []uint16, start, end int) string {
	return string(utf16.Decode(SliceUnits(units, start, end)))
}

// IndexOf is JS `haystack.indexOf(needle, from)` in UTF-16 code units: -1 when it is not there.
func IndexOf(haystack, needle []uint16, from int) int {
	from = max(0, min(from, len(haystack)))
	if len(needle) == 0 {
		return from
	}
	for i := from; i+len(needle) <= len(haystack); i++ {
		if equalUnits(haystack[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

// LastIndexOf is JS `haystack.lastIndexOf(needle)` in UTF-16 code units: -1 when it is not there.
func LastIndexOf(haystack, needle []uint16) int {
	if len(needle) == 0 {
		return len(haystack)
	}
	for i := len(haystack) - len(needle); i >= 0; i-- {
		if equalUnits(haystack[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func equalUnits(a, b []uint16) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ByteOffset is the UTF-8 byte offset in s of a UTF-16 offset, for slicing a Go string.
func ByteOffset(s string, utf16Offset int) int {
	seen := 0
	for i, r := range s {
		if seen >= utf16Offset {
			return i
		}
		seen += utf16.RuneLen(r)
	}
	return len(s)
}

// UTF16Offset is the UTF-16 offset of a UTF-8 byte offset in s, for returning ranges to JS.
func UTF16Offset(s string, byteOffset int) int {
	n := 0
	for _, r := range s[:max(0, min(byteOffset, len(s)))] {
		n += utf16.RuneLen(r)
	}
	return n
}

// UTF16String is a JS string from UTF-16 code units: a plain string when they are well-formed,
// else {"$utf16": units}, which the JS wrapper turns into the exact string, lone surrogates
// included.
func UTF16String(units []uint16) Value {
	for i := 0; i < len(units); i++ {
		switch u := units[i]; {
		case u >= 0xD800 && u < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000:
			i++
		case u >= 0xD800 && u < 0xE000:
			items := make([]Value, len(units))
			for j, x := range units {
				items[j] = Int(int64(x))
			}
			return Object(Member{"$utf16", Array(items...)})
		}
	}
	return Str(string(utf16.Decode(units)))
}

// StringUnits are the UTF-16 code units of a string received from JS, plain or {"$utf16": ..}.
func StringUnits(v Value) ([]uint16, bool) {
	if v.kind == KindString {
		return Units(v.text), true
	}
	inner, ok := v.marker("$utf16")
	if !ok || inner.kind != KindArray {
		return nil, false
	}
	units := make([]uint16, 0, len(inner.arr))
	for _, u := range inner.arr {
		n, err := strconv.ParseUint(u.text, 10, 16)
		if u.kind != KindNumber || err != nil {
			return nil, false
		}
		units = append(units, uint16(n))
	}
	return units, true
}

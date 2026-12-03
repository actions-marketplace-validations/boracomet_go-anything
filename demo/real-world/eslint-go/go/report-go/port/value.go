package port

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"report_go/goany"
)

// kind is what `typeof` and Object.prototype.toString tell apart in a value that crossed the
// bridge.
type kind uint8

const (
	kUndefined kind = iota
	kNull
	kBool
	kNumber
	kString
	kArray
	kObject
	kBigint
	kSpecial // a Map, Set, Date, Uint8Array or Buffer: an object with no properties a doc reads
)

// member is one own property of an object, in insertion order.
type member struct {
	key string
	val *jv
}

// jv is a JavaScript value as the report functions see it; raw keeps the wire form, so the
// messages applyFixes hands back go out exactly as they came in.
type jv struct {
	kind kind
	b    bool
	num  float64
	str  []uint16
	arr  []*jv
	obj  []member
	tag  string // Object.prototype.toString of a kSpecial
	raw  goany.Value
	wire bool // read from the wire: raw is its form
}

var undefinedV = &jv{kind: kUndefined}

func newString(units []uint16) *jv { return &jv{kind: kString, str: units} }

func newObject(members ...member) *jv { return &jv{kind: kObject, obj: members} }

// decode reads a wire value.
func decode(v goany.Value) *jv {
	out := decodeValue(v)
	out.wire = true
	return out
}

func decodeValue(v goany.Value) *jv {
	switch v.Kind() {
	case goany.KindNull:
		return &jv{kind: kNull, raw: v}
	case goany.KindBool:
		b, _ := v.AsBool()
		return &jv{kind: kBool, b: b, raw: v}
	case goany.KindNumber:
		f, _ := goany.Float64(v) // INFALLIBLE: a number literal the wire already parsed
		return &jv{kind: kNumber, num: f, raw: v}
	case goany.KindString:
		s, _ := v.AsString()
		return &jv{kind: kString, str: utf16.Encode([]rune(s)), raw: v}
	case goany.KindArray:
		items := v.Items()
		out := &jv{kind: kArray, arr: make([]*jv, len(items)), raw: v}
		for i, item := range items {
			out.arr[i] = decode(item)
		}
		return out
	}
	m := v.Members()
	if len(m) == 1 && strings.HasPrefix(m[0].Key, "$") {
		inner := m[0].Value
		switch m[0].Key {
		case goany.Undefined().Members()[0].Key:
			return &jv{kind: kUndefined, raw: v}
		case "$num":
			f, _ := goany.Float64(v) // INFALLIBLE: the bridge writes $num only for NaN, the infinities and -0
			return &jv{kind: kNumber, num: f, raw: v}
		case "$bigint":
			return &jv{kind: kBigint, raw: v}
		case "$utf16":
			units := make([]uint16, 0, len(inner.Items()))
			for _, u := range inner.Items() {
				n, _ := u.AsInt()
				units = append(units, uint16(n))
			}
			return &jv{kind: kString, str: units, raw: v}
		case "$map":
			return &jv{kind: kSpecial, tag: "[object Map]", raw: v}
		case "$set":
			return &jv{kind: kSpecial, tag: "[object Set]", raw: v}
		case "$date":
			return &jv{kind: kSpecial, tag: "[object Date]", raw: v}
		case "$bytes":
			return &jv{kind: kSpecial, tag: "[object Uint8Array]", raw: v}
		case "$buffer":
			return &jv{kind: kSpecial, tag: "[object Uint8Array]", raw: v}
		}
	}
	out := &jv{kind: kObject, obj: make([]member, len(m)), raw: v}
	for i, mm := range m {
		out.obj[i] = member{mm.Key, decode(mm.Value)}
	}
	return out
}

// encode writes a value back in wire form: what did not change keeps its recorded form.
func (v *jv) encode() goany.Value {
	if v.wire {
		return v.raw
	}
	switch v.kind {
	case kArray:
		items := make([]goany.Value, len(v.arr))
		for i, item := range v.arr {
			items[i] = item.encode()
		}
		return goany.Array(items...)
	case kObject:
		members := make([]goany.Member, len(v.obj))
		for i, m := range v.obj {
			members[i] = goany.Member{Key: m.key, Value: m.val.encode()}
		}
		return goany.Object(members...)
	case kString:
		return stringValue(v.str)
	case kNumber:
		return goany.Float(v.num)
	case kBool:
		return goany.Bool(v.b)
	case kNull:
		return goany.Null()
	case kUndefined:
		return goany.Undefined()
	}
	return v.raw
}

// stringValue is a string on the wire: plain when it is well-formed UTF-16, else {"$utf16": units}.
func stringValue(units []uint16) goany.Value {
	runes := utf16.Decode(units)
	if !slices.Equal(utf16.Encode(runes), units) {
		// A lone surrogate: Decode made it U+FFFD.
		items := make([]goany.Value, len(units))
		for j, x := range units {
			items[j] = goany.Int(int64(x))
		}
		return goany.Object(goany.Member{Key: "$utf16", Value: goany.Array(items...)})
	}
	return goany.Str(string(runes))
}

// get is `v[key]` for own properties: a plain object's keys, an array's or a string's indexes
// and `length`; anything else is undefined (what the prototypes give is in proto.go).
func (v *jv) get(key string) *jv {
	switch v.kind {
	case kObject:
		for _, m := range v.obj {
			if m.key == key {
				return m.val
			}
		}
	case kArray:
		if key == "length" {
			return &jv{kind: kNumber, num: float64(len(v.arr))}
		}
		if i, ok := arrayIndex(key); ok && i < len(v.arr) {
			return v.arr[i]
		}
	case kString:
		if key == "length" {
			return &jv{kind: kNumber, num: float64(len(v.str))}
		}
		if i, ok := arrayIndex(key); ok && i < len(v.str) {
			return newString(v.str[i : i+1])
		}
	}
	return undefinedV
}

// arrayIndex reads a canonical array index: "0", "17", not "01" or "-1".
func arrayIndex(key string) (int, bool) {
	if key == "" || len(key) > 9 || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	n := 0
	for _, c := range key {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// truthy is ToBoolean.
func (v *jv) truthy() bool {
	switch v.kind {
	case kUndefined, kNull:
		return false
	case kBool:
		return v.b
	case kNumber:
		return v.num != 0 && !math.IsNaN(v.num)
	case kString:
		return len(v.str) > 0
	case kBigint:
		return v.raw.String() != `{"$bigint":"0"}`
	}
	return true
}

// typeOf is `typeof v`.
func (v *jv) typeOf() string {
	switch v.kind {
	case kUndefined:
		return "undefined" // recorded-literal: the name typeof gives undefined, built into JavaScript
	case kBool:
		return "boolean"
	case kNumber:
		return "number"
	case kString:
		return "string"
	case kBigint:
		return "bigint"
	}
	return "object"
}

// toJSString is `${v}`, for the values an error message or a property key can hold.
func (v *jv) toJSString() string {
	switch v.kind {
	case kUndefined:
		return v.typeOf()
	case kNull:
		return "null"
	case kBool:
		if v.b {
			return "true"
		}
		return "false"
	case kNumber:
		return numberToString(v.num)
	case kString:
		return string(utf16.Decode(v.str))
	case kBigint:
		inner, _ := v.raw.Get("$bigint")
		s, _ := inner.AsString()
		return s
	case kArray:
		parts := make([]string, len(v.arr))
		for i, item := range v.arr {
			if item.kind != kUndefined && item.kind != kNull {
				parts[i] = item.toJSString()
			}
		}
		return strings.Join(parts, ",")
	case kSpecial:
		return v.tag
	}
	return "[object Object]"
}

// toNumber is ToNumber for the values an option can hold.
func (v *jv) toNumber() float64 {
	switch v.kind {
	case kNull:
		return 0
	case kBool:
		if v.b {
			return 1
		}
		return 0
	case kNumber:
		return v.num
	case kString, kArray:
		return stringToNumber(v.toJSString())
	}
	return math.NaN()
}

// stringToNumber is Number(string) for decimal literals, Infinity and the empty string.
func stringToNumber(s string) float64 {
	s = strings.Trim(s, " \t\n\v\f\r\u00a0\ufeff\u2028\u2029")
	switch s {
	case "":
		return 0
	}
	if inf := numberToString(math.Inf(1)); s == inf || s == "+"+inf {
		return math.Inf(1)
	} else if s == "-"+inf {
		return math.Inf(-1)
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789+-.eE", c) {
			return math.NaN()
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// numberToString is Number.prototype.toString for the numbers a doc carries.
func numberToString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity" // recorded-literal: how Number#toString spells infinity, built into JavaScript
	case math.IsInf(f, -1):
		return "-" + numberToString(math.Inf(1))
	case f == 0:
		return "0"
	}
	abs := math.Abs(f)
	if abs >= 1e21 || abs < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		if exp[0] == '+' {
			return mant + "e+" + strings.TrimLeft(exp[1:], "0")
		}
		return mant + "e-" + strings.TrimLeft(exp[1:], "0")
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

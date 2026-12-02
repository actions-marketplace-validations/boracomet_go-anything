package port

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"matches_where_go/goany"
)

// jsv is a JavaScript value as matchesWhere sees one. Strings are UTF-16 code units, as JS
// compares and slices them. A function is one inherited from a prototype (`obj.toString`), kept
// as the source text `String()` gives it; proto is Object.prototype, read through `__proto__`.
type jsv struct {
	kind kind
	b    bool
	n    float64
	s    []uint16
	v    goany.Value
}

type kind uint8

const (
	undefKind kind = iota
	nullKind
	boolKind
	numberKind
	stringKind
	arrayKind
	objectKind
	opaqueKind // a JS object JSON cannot show (Map, Set, Date...): no entries, no fields
	protoKind  // Object.prototype
	funcKind
)

// fromValue reads a wire value: the markers for undefined, NaN and friends, and strings with
// lone surrogates become what they stand for.
func fromValue(v goany.Value) jsv {
	switch v.Kind() {
	case goany.KindNull:
		return jsv{kind: nullKind}
	case goany.KindBool:
		b, _ := v.AsBool()
		return jsv{kind: boolKind, b: b}
	case goany.KindNumber:
		n, _ := v.AsFloat()
		return jsv{kind: numberKind, n: n}
	case goany.KindString:
		s, _ := v.AsString()
		return str(s)
	case goany.KindArray:
		return jsv{kind: arrayKind, v: v}
	}
	if m := v.Members(); len(m) == 1 && strings.HasPrefix(m[0].Key, "$") {
		inner := m[0].Value
		switch m[0].Key {
		case "$undefined":
			return jsv{}
		case "$num":
			n, _ := v.AsFloat()
			return jsv{kind: numberKind, n: n}
		case "$utf16":
			units := make([]uint16, 0, inner.Len())
			for _, u := range inner.Items() {
				n, _ := u.AsInt()
				units = append(units, uint16(n))
			}
			return jsv{kind: stringKind, s: units}
		case "$object":
			return jsv{kind: objectKind, v: inner}
		}
		return jsv{kind: opaqueKind}
	}
	return jsv{kind: objectKind, v: v}
}

func str(s string) jsv { return jsv{kind: stringKind, s: utf16.Encode([]rune(s))} }

// isObject is `typeof v === 'object' && v !== null && !Array.isArray(v)`.
func (x jsv) isObject() bool {
	return x.kind == objectKind || x.kind == opaqueKind || x.kind == protoKind
}

// has is `name in x` for an object: own keys (Object.prototype has none of the operators).
func (x jsv) has(name string) bool {
	_, ok := x.v.Get(name)
	return x.kind == objectKind && ok
}

type entry struct {
	key   string
	value jsv
}

// entries is `Object.entries(x)`: array-index keys first in numeric order, then the others as
// inserted; a string's code units; nothing for other primitives; a TypeError for null and
// undefined.
func (x jsv) entries() ([]entry, error) {
	var out []entry
	switch x.kind {
	case undefKind, nullKind:
		return nil, errNullish
	case stringKind:
		for i, u := range x.s {
			out = append(out, entry{strconv.Itoa(i), jsv{kind: stringKind, s: []uint16{u}}})
		}
	case arrayKind:
		for i, item := range x.v.Items() {
			out = append(out, entry{strconv.Itoa(i), fromValue(item)})
		}
	case objectKind:
		for _, m := range x.v.Members() {
			out = append(out, entry{m.Key, fromValue(m.Value)})
		}
		sort.SliceStable(out, func(a, b int) bool {
			i, iok := arrayIndex(out[a].key)
			j, jok := arrayIndex(out[b].key)
			return iok && (!jok || i < j)
		})
	}
	return out, nil
}

// objectMethods are the functions every object inherits from Object.prototype.
var objectMethods = []string{"__defineGetter__", "__defineSetter__", "hasOwnProperty", "__lookupGetter__",
	"__lookupSetter__", "isPrototypeOf", "propertyIsEnumerable", "toString", "valueOf", "toLocaleString", "constructor"}

// get is `x[key]`: own properties, an array's or a string's indexes and `length`, and what
// Object.prototype gives every object. Other inherited methods (Array.prototype.map,
// String.prototype.trim...) read as undefined here.
func (x jsv) get(key string) (jsv, error) {
	switch x.kind {
	case undefKind, nullKind:
		return jsv{}, fmt.Errorf("TypeError: Cannot read properties of %s (reading '%s')", map[kind]string{undefKind: "undefined", nullKind: "null"}[x.kind], key)
	case objectKind:
		if v, ok := x.v.Get(key); ok {
			return fromValue(v), nil
		}
		if key == "__proto__" {
			return jsv{kind: protoKind}, nil
		}
	case protoKind:
		if key == "__proto__" {
			return jsv{kind: nullKind}, nil
		}
	case arrayKind, stringKind:
		n := len(x.s)
		if x.kind == arrayKind {
			n = len(x.v.Items())
		}
		if key == "length" {
			return jsv{kind: numberKind, n: float64(n)}, nil
		}
		if i, ok := arrayIndex(key); ok {
			switch {
			case i >= n:
				return jsv{}, nil
			case x.kind == arrayKind:
				return fromValue(x.v.Items()[i]), nil
			}
			return jsv{kind: stringKind, s: x.s[i : i+1]}, nil
		}
	case funcKind, opaqueKind:
		return jsv{}, nil
	}
	if slices.Contains(objectMethods, key) {
		name := key
		if key == "constructor" {
			name = map[kind]string{arrayKind: "Array", stringKind: "String", numberKind: "Number", boolKind: "Boolean"}[x.kind]
			if name == "" {
				name = "Object"
			}
		}
		return jsv{kind: funcKind, s: utf16.Encode([]rune("function " + name + "() { [native code] }"))}, nil
	}
	return jsv{}, nil
}

// arrayIndex reports a key JavaScript treats as an array index: canonical digits below 2^32-1.
func arrayIndex(key string) (int, bool) {
	if key == "" || (key[0] == '0' && key != "0") || len(key) > 10 {
		return 0, false
	}
	n, err := strconv.ParseUint(key, 10, 64)
	return int(n), err == nil && n < 1<<32-1
}

// toPrimitive is ToPrimitive for `<`: objects become strings (an array joins its items, a
// function gives its source); primitives stay.
func toPrimitive(x jsv) jsv {
	switch x.kind {
	case arrayKind, objectKind, opaqueKind, protoKind, funcKind:
		return jsv{kind: stringKind, s: x.toString()}
	}
	return x
}

// toString is `String(x)`.
func (x jsv) toString() []uint16 {
	text := ""
	switch x.kind {
	case undefKind:
		text = "undefined"
	case nullKind:
		text = "null"
	case boolKind:
		text = strconv.FormatBool(x.b)
	case numberKind:
		text = numberToString(x.n)
	case stringKind, funcKind:
		return x.s
	case arrayKind:
		var out []uint16
		for i, item := range x.v.Items() {
			if i > 0 {
				out = append(out, ',')
			}
			if v := fromValue(item); v.kind != undefKind && v.kind != nullKind {
				out = append(out, v.toString()...)
			}
		}
		return out
	default:
		text = "[object Object]"
	}
	return utf16.Encode([]rune(text))
}

// toNumber is ToNumber on a primitive.
func toNumber(x jsv) float64 {
	switch x.kind {
	case nullKind:
		return 0
	case boolKind:
		if x.b {
			return 1
		}
		return 0
	case numberKind:
		return x.n
	case stringKind:
		return stringToNumber(string(utf16.Decode(x.s)))
	}
	return math.NaN()
}

type ternary uint8

const (
	isUndefined ternary = iota // a comparison with NaN
	isTrue
	isFalse
)

// lessThan is the abstract relational comparison `a < b`. `a <= b` is `b < a` being false.
func lessThan(a, b jsv) ternary {
	pa, pb := toPrimitive(a), toPrimitive(b)
	if pa.kind == stringKind && pb.kind == stringKind {
		return of(slices.Compare(pa.s, pb.s) < 0)
	}
	x, y := toNumber(pa), toNumber(pb)
	if math.IsNaN(x) || math.IsNaN(y) {
		return isUndefined
	}
	return of(x < y)
}

func of(b bool) ternary {
	if b {
		return isTrue
	}
	return isFalse
}

// strictEqual is `===`. Two objects from different arguments are never the same object.
func strictEqual(a, b jsv) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case undefKind, nullKind:
		return true
	case boolKind:
		return a.b == b.b
	case numberKind:
		return a.n == b.n
	case stringKind:
		return slices.Equal(a.s, b.s)
	}
	return false
}

var lower = cases.Lower(language.Und)

// toLowerCase is `String.prototype.toLowerCase`: the full, locale-independent mappings (with
// final sigma) on each well-formed run; a lone surrogate stays as it is.
func toLowerCase(units []uint16) []uint16 {
	var out []uint16
	start := 0
	flush := func(end int) {
		if start < end {
			out = append(out, utf16.Encode([]rune(lower.String(string(utf16.Decode(units[start:end])))))...)
		}
	}
	for i := 0; i < len(units); i++ {
		u := units[i]
		if utf16.IsSurrogate(rune(u)) {
			if u < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
				i++
				continue
			}
			flush(i)
			out = append(out, u)
			start = i + 1
		}
	}
	flush(len(units))
	return out
}

// indexUnits is `text.includes(needle)` on code units: the first offset, or -1.
func indexUnits(text, needle []uint16) int {
	for i := 0; i+len(needle) <= len(text); i++ {
		if slices.Equal(text[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

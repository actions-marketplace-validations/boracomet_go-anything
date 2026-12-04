// Ports the JavaScript value semantics that @eslint-community/eslint-utils 4.10.1's
// getStaticValue (index.js, `operations`) relies on through the engine: property access on
// primitives, arrays, plain objects, regular expressions and builtins, ToPrimitive, ToString,
// ToNumber, ToNumeric, equality and typeof, as ECMA-262 and V8 (Node.js) define them.

package eslintutils

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
)

// The values getStaticValue produces are Go values:
//
//	jsval.Undefined  undefined
//	nil              null
//	bool, float64    booleans and numbers
//	string           strings (WTF-8 when they hold a lone surrogate, as ast does)
//	*BigInt          bigints
//	*Array           arrays (fresh objects: === compares identity)
//	*jsval.Object    plain objects (prototype Object.prototype)
//	*RegExp          regular expressions made from literals
//	*Builtin         a builtin function or object (Math, String.prototype.trim, ...)
type (
	// BigInt is a bigint value.
	BigInt struct{ V *big.Int }
	// Array is an array object; a hole is the Hole value.
	Array struct{ Elems []any }
	// RegExp is a RegExp object made from a literal (lastIndex 0).
	RegExp struct{ Source, Flags string }
)

type holeType struct{}

// Hole stands for a missing element of an Array.
var Hole any = holeType{}

// Unsupported is returned when the port cannot reproduce JavaScript's result exactly (for
// example a Date, a Map, a locale-dependent method, or a regular expression method): the
// caller must not guess, and should let the run go to ESLint.
type Unsupported struct{ Reason string }

func (u *Unsupported) Error() string { return "eslintutils: unsupported: " + u.Reason }

// throwSignal is a JavaScript exception thrown while evaluating (getStaticValue catches it
// and returns null).
type throwSignal struct{ kind string }

func decline(format string, args ...any) {
	panic(&Unsupported{Reason: fmt.Sprintf(format, args...)})
}

func throwJS(kind string) { panic(throwSignal{kind}) }

// ---------------------------------------------------------------------------
// Builtins.

type pkind uint8

const (
	pRef pkind = iota
	pUndef
	pNull
	pBool
	pNum
	pStr
	pGetter
	pNoGetter
	pOpaque
)

type bprop struct {
	key  string
	kind pkind
	val  string
}

type builtinObj struct {
	name    string
	isFunc  bool
	isArray bool
	tag     string // Object.prototype.toString.call(it)
	proto   string
	props   []bprop

	propMap  map[string]*bprop
	protoObj *builtinObj
}

// Builtin is a builtin function or object.
type Builtin = builtinObj

// Name is the builtin's canonical name ("Math", "String.prototype.trim", "proto(Int8Array)").
func (b *Builtin) Name() string { return b.name }

// IsFunction says whether typeof is "function".
func (b *Builtin) IsFunction() bool { return b.isFunc }

var builtins = map[string]*builtinObj{}

var (
	objectPrototype, functionPrototype, arrayPrototype, stringPrototype, numberPrototype,
	booleanPrototype, bigintPrototype, regexpPrototype *builtinObj
	callAllowed     = map[*builtinObj]bool{}
	callPassThrough = map[*builtinObj]bool{}
	builtinGlobals  = map[string]bool{}
)

func init() {
	for i := range builtinTable {
		b := &builtinTable[i]
		b.propMap = make(map[string]*bprop, len(b.props))
		for j := range b.props {
			b.propMap[b.props[j].key] = &b.props[j]
		}
		builtins[b.name] = b
	}
	for _, b := range builtins {
		if b.proto != "" {
			b.protoObj = mustBuiltin(b.proto)
		}
	}
	objectPrototype = mustBuiltin("Object.prototype")
	functionPrototype = mustBuiltin("Function.prototype")
	arrayPrototype = mustBuiltin("Array.prototype")
	stringPrototype = mustBuiltin("String.prototype")
	numberPrototype = mustBuiltin("Number.prototype")
	booleanPrototype = mustBuiltin("Boolean.prototype")
	bigintPrototype = mustBuiltin("BigInt.prototype")
	regexpPrototype = mustBuiltin("RegExp.prototype")
	for _, n := range callAllowedNames {
		callAllowed[mustBuiltin(n)] = true
	}
	for _, n := range callPassThroughNames {
		callPassThrough[mustBuiltin(n)] = true
	}
	for _, n := range builtinGlobalNames {
		builtinGlobals[n] = true
	}
}

func mustBuiltin(name string) *builtinObj {
	b := builtins[name]
	if b == nil {
		panic("eslintutils: no builtin " + name)
	}
	return b
}

// LookupBuiltin returns the builtin of a canonical name.
func LookupBuiltin(name string) (*Builtin, bool) {
	b, ok := builtins[name]
	return b, ok
}

// globalValue is globalThis[name] for one of builtinGlobalNames.
func globalValue(name string) any {
	switch name {
	case "undefined":
		return jsval.Undefined
	case "NaN":
		return math.NaN()
	case "Infinity":
		return math.Inf(1)
	}
	return mustBuiltin(name)
}

func (p *bprop) value() any {
	switch p.kind {
	case pRef:
		return mustBuiltin(p.val)
	case pUndef, pNoGetter:
		return jsval.Undefined
	case pNull:
		return nil
	case pBool:
		return p.val == "true"
	case pNum:
		if p.val == "-0" {
			return math.Copysign(0, -1)
		}
		return jsval.StringToNumber(p.val)
	case pStr:
		return p.val
	}
	decline("builtin property %s of kind %d", p.key, p.kind)
	return nil
}

// ---------------------------------------------------------------------------
// Kinds.

func isUndefined(v any) bool { return jsval.IsUndefined(v) }

func isNullish(v any) bool { return v == nil || jsval.IsUndefined(v) }

// isObjectLike says whether typeof v is "object" or "function" and v is not null.
func isObjectLike(v any) bool {
	switch v.(type) {
	case *Array, *jsval.Object, *RegExp, *builtinObj:
		return true
	}
	return false
}

// TypeOf is JavaScript's typeof.
func TypeOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "object"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case *BigInt:
		return "bigint"
	case *builtinObj:
		if x.isFunc {
			return "function"
		}
		return "object"
	case *Array, *jsval.Object, *RegExp:
		return "object"
	}
	if isUndefined(v) {
		return "undefined"
	}
	decline("typeof %T", v)
	return ""
}

// Truthy is ToBoolean.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	case *BigInt:
		return x.V.Sign() != 0
	}
	return !isUndefined(v)
}

// protoOf is the [[Prototype]] a value's property lookups continue on.
func protoOf(v any) *builtinObj {
	switch x := v.(type) {
	case string:
		return stringPrototype
	case float64:
		return numberPrototype
	case bool:
		return booleanPrototype
	case *BigInt:
		return bigintPrototype
	case *Array:
		return arrayPrototype
	case *jsval.Object:
		return objectPrototype
	case *RegExp:
		return regexpPrototype
	case *builtinObj:
		return x.protoObj
	}
	decline("prototype of %T", v)
	return nil
}

// ownProp returns a value's own property.
func ownProp(v any, key string) (val any, getter, found bool) {
	switch x := v.(type) {
	case string:
		if key == "length" {
			return float64(len(utf16(x))), false, true
		}
		if i, ok := jsval.ArrayIndex(key); ok {
			u := utf16(x)
			if int(i) < len(u) {
				return fromUTF16(u[i : i+1]), false, true
			}
		}
	case *Array:
		if key == "length" {
			return float64(len(x.Elems)), false, true
		}
		if i, ok := jsval.ArrayIndex(key); ok && int(i) < len(x.Elems) && x.Elems[i] != Hole {
			return x.Elems[i], false, true
		}
	case *jsval.Object:
		if val, ok := x.Get(key); ok {
			return val, false, true
		}
	case *RegExp:
		if key == "lastIndex" {
			return 0.0, false, true
		}
	case *builtinObj:
		if p, ok := x.propMap[key]; ok {
			if p.kind == pGetter {
				return nil, true, true
			}
			return p.value(), false, true
		}
	}
	return nil, false, false
}

// lookup is [[Get]] without running getters: the value, or getter true when the property
// found is an accessor with a getter.
func lookup(v any, key string) (val any, getter bool) {
	if val, g, ok := ownProp(v, key); ok {
		return val, g
	}
	for p := protoOf(v); p != nil; p = p.protoObj {
		if val, g, ok := ownProp(p, key); ok {
			return val, g
		}
	}
	return jsval.Undefined, false
}

// get is `v[key]` (v not null or undefined), running the getters this port knows.
func get(v any, key string) any {
	if isNullish(v) {
		throwJS("TypeError")
	}
	val, getter := lookup(v, key)
	if !getter {
		return val
	}
	if key == "__proto__" {
		if p := protoOf(v); p != nil {
			return p
		}
		return nil
	}
	if re, ok := v.(*RegExp); ok {
		if g, ok := re.getter(key); ok {
			return g
		}
	}
	decline("getter %s", key)
	return nil
}

// regExpFlagOrder is the order RegExp.prototype.flags lists the flags in.
const regExpFlagOrder = "dgimsuvy"

func (re *RegExp) getter(key string) (any, bool) {
	has := func(c byte) bool { return strings.IndexByte(re.Flags, c) >= 0 }
	switch key {
	case "source":
		if re.Source == "" {
			return "(?:)", true
		}
		return re.Source, true
	case "flags":
		var b strings.Builder
		for i := 0; i < len(regExpFlagOrder); i++ {
			if has(regExpFlagOrder[i]) {
				b.WriteByte(regExpFlagOrder[i])
			}
		}
		return b.String(), true
	case "hasIndices":
		return has('d'), true
	case "global":
		return has('g'), true
	case "ignoreCase":
		return has('i'), true
	case "multiline":
		return has('m'), true
	case "dotAll":
		return has('s'), true
	case "unicode":
		return has('u'), true
	case "unicodeSets":
		return has('v'), true
	case "sticky":
		return has('y'), true
	}
	return nil, false
}

// ---------------------------------------------------------------------------
// Strings.

func utf16(s string) []uint16 { return ast.UTF16(s) }

func fromUTF16(u []uint16) string { return string(ast.WTF8(nil, u)) }

// isASCII says whether s has only ASCII characters.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// concat is string concatenation: a lone high surrogate at the end of a and a lone low
// surrogate at the start of b make one code point.
func concat(a, b string) string {
	if len(a) >= 3 && len(b) >= 3 && a[len(a)-3] == 0xED && a[len(a)-2] >= 0xA0 && a[len(a)-2] <= 0xAF &&
		b[0] == 0xED && b[1] >= 0xB0 && b[1] <= 0xBF {
		return fromUTF16(append(utf16(a), utf16(b)...))
	}
	return a + b
}

// wellFormed says whether s (WTF-8) has no lone surrogate.
func wellFormed(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == 0xED && s[i+1] >= 0xA0 {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Conversions.

// toPrimitive is ToPrimitive(v, hint) for the values here.
func toPrimitive(v any, hint string) any {
	switch v.(type) {
	case *Array, *jsval.Object, *RegExp:
	case *builtinObj:
	case nil, bool, float64, string, *BigInt:
		return v
	default:
		if isUndefined(v) {
			return v
		}
		decline("ToPrimitive of %T", v)
	}
	methods := [2]string{"valueOf", "toString"}
	if hint == "string" {
		methods = [2]string{"toString", "valueOf"}
	}
	for _, m := range methods {
		fn, getter := lookup(v, m)
		if getter {
			decline("ToPrimitive through a getter")
		}
		b, ok := fn.(*builtinObj)
		if !ok {
			continue // not callable
		}
		if !b.isFunc {
			continue
		}
		r := callBuiltin(b, v, nil)
		if !isObjectLike(r) {
			return r
		}
	}
	throwJS("TypeError")
	return nil
}

// ToString is String(v) / ToString for the values here (it declines where JavaScript would
// call code this port does not have).
func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return jsval.NumberToString(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	case *BigInt:
		return x.V.String()
	}
	if isUndefined(v) {
		return "undefined"
	}
	return toString(toPrimitive(v, "string"))
}

// toNumber is ToNumber.
func toNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		return jsval.StringToNumber(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case nil:
		return 0
	case *BigInt:
		throwJS("TypeError")
	}
	if isUndefined(v) {
		return math.NaN()
	}
	return toNumber(toPrimitive(v, "number"))
}

// toNumeric is ToNumeric: a float64 or a *BigInt.
func toNumeric(v any) any {
	p := toPrimitive(v, "number")
	if b, ok := p.(*BigInt); ok {
		return b
	}
	return toNumber(p)
}

// toPropertyKey is ToPropertyKey for keys that are not symbols.
func toPropertyKey(v any) string {
	return toString(toPrimitive(v, "string"))
}

// toIntegerOrInfinity is ToIntegerOrInfinity.
func toIntegerOrInfinity(v any) float64 {
	n := toNumber(v)
	if math.IsNaN(n) || n == 0 {
		return 0
	}
	if math.IsInf(n, 0) {
		return n
	}
	return math.Trunc(n)
}

// toInt32 and toUint32 are ToInt32 and ToUint32.
func toUint32(n float64) uint32 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	n = math.Trunc(n)
	m := math.Mod(n, 4294967296)
	if m < 0 {
		m += 4294967296
	}
	return uint32(m)
}

func toInt32(n float64) int32 { return int32(toUint32(n)) }

// toLength is ToLength.
func toLength(v any) float64 {
	n := toIntegerOrInfinity(v)
	if n <= 0 {
		return 0
	}
	return math.Min(n, 9007199254740991)
}

// ---------------------------------------------------------------------------
// BigInts.

func newBig(x *big.Int) *BigInt { return &BigInt{V: x} }

// stringToBigInt is StringToBigInt: ok false when the text is not a StringIntegerLiteral.
func stringToBigInt(s string) (*big.Int, bool) {
	t := jsval.Trim(s)
	if t == "" {
		return new(big.Int), true
	}
	base := 10
	if len(t) > 2 && t[0] == '0' {
		switch t[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 10 {
			t = t[2:]
		}
	}
	neg := false
	if base == 10 && (t[0] == '+' || t[0] == '-') {
		neg = t[0] == '-'
		t = t[1:]
	}
	if t == "" {
		return nil, false
	}
	for i := 0; i < len(t); i++ {
		d := digitValue(t[i])
		if d < 0 || d >= base {
			return nil, false
		}
	}
	x, ok := new(big.Int).SetString(t, base)
	if !ok {
		return nil, false
	}
	if neg {
		x.Neg(x)
	}
	return x, true
}

func digitValue(c byte) int {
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

// bigToNumber is Number(bigint).
func bigToNumber(x *big.Int) float64 {
	f, _ := new(big.Float).SetInt(x).Float64()
	return f
}

// compareBigNumber compares a bigint with a number: -1, 0, 1, or 2 when the number is NaN.
func compareBigNumber(x *big.Int, n float64) int {
	if math.IsNaN(n) {
		return 2
	}
	if math.IsInf(n, 1) {
		return -1
	}
	if math.IsInf(n, -1) {
		return 1
	}
	return new(big.Float).SetInt(x).Cmp(big.NewFloat(n))
}

// ---------------------------------------------------------------------------
// Equality.

// strictEquals is IsStrictlyEqual.
func strictEquals(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case *BigInt:
		y, ok := b.(*BigInt)
		return ok && x.V.Cmp(y.V) == 0
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	case *Array:
		y, ok := b.(*Array)
		return ok && x == y
	case *jsval.Object:
		y, ok := b.(*jsval.Object)
		return ok && x == y
	case *RegExp:
		y, ok := b.(*RegExp)
		return ok && x == y
	case *builtinObj:
		y, ok := b.(*builtinObj)
		return ok && x == y
	}
	return isUndefined(a) && isUndefined(b)
}

// sameValueZero is SameValueZero; sameValue is SameValue.
func sameValueZero(a, b any) bool {
	x, ok1 := a.(float64)
	y, ok2 := b.(float64)
	if ok1 && ok2 && math.IsNaN(x) && math.IsNaN(y) {
		return true
	}
	return strictEquals(a, b)
}

func sameValue(a, b any) bool {
	x, ok1 := a.(float64)
	y, ok2 := b.(float64)
	if ok1 && ok2 {
		if math.IsNaN(x) && math.IsNaN(y) {
			return true
		}
		return x == y && math.Signbit(x) == math.Signbit(y)
	}
	return strictEquals(a, b)
}

// looseEquals is IsLooselyEqual.
func looseEquals(a, b any) bool {
	if sameType(a, b) {
		return strictEquals(a, b)
	}
	if isNullish(a) && isNullish(b) {
		return true
	}
	if isNullish(a) || isNullish(b) {
		return false
	}
	switch x := a.(type) {
	case float64:
		switch y := b.(type) {
		case string:
			return x == jsval.StringToNumber(y)
		case *BigInt:
			return compareBigNumber(y.V, x) == 0
		}
	case string:
		switch y := b.(type) {
		case float64:
			return jsval.StringToNumber(x) == y
		case *BigInt:
			n, ok := stringToBigInt(x)
			return ok && n.Cmp(y.V) == 0
		}
	case *BigInt:
		switch y := b.(type) {
		case string:
			n, ok := stringToBigInt(y)
			return ok && n.Cmp(x.V) == 0
		case float64:
			return compareBigNumber(x.V, y) == 0
		}
	}
	if x, ok := a.(bool); ok {
		return looseEquals(boolNum(x), b)
	}
	if y, ok := b.(bool); ok {
		return looseEquals(a, boolNum(y))
	}
	if isObjectLike(a) && !isObjectLike(b) {
		return looseEquals(toPrimitive(a, "default"), b)
	}
	if isObjectLike(b) && !isObjectLike(a) {
		return looseEquals(a, toPrimitive(b, "default"))
	}
	return false
}

func boolNum(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func sameType(a, b any) bool {
	if isObjectLike(a) && isObjectLike(b) {
		return true
	}
	switch a.(type) {
	case float64:
		_, ok := b.(float64)
		return ok
	case string:
		_, ok := b.(string)
		return ok
	case bool:
		_, ok := b.(bool)
		return ok
	case *BigInt:
		_, ok := b.(*BigInt)
		return ok
	case nil:
		return b == nil
	}
	return isUndefined(a) && isUndefined(b)
}

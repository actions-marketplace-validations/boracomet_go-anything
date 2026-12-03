// Ports the JavaScript builtins that @eslint-community/eslint-utils 4.10.1's getStaticValue
// calls (index.js: callAllowed, callPassThrough, getterAllowed), as ECMA-262 specifies them
// and V8 runs them. The functions of callAllowed that are not here (Date, Map, Set, RegExp,
// Symbol, the callback methods of Array.prototype, the iterator methods, the floating-point
// Math functions, decodeURI, escape, ...) make getStaticValue return *Unsupported.

package eslintutils

import (
	"math"
	"math/big"
	"math/bits"
	"strings"

	"eslintgo/jsval"
)

type implFn func(this any, args []any) any

var impls map[string]implFn

// callBuiltin calls a builtin function with a this value and arguments.
func callBuiltin(b *builtinObj, this any, args []any) any {
	fn, ok := impls[b.name]
	if !ok {
		decline("call of %s", b.name)
	}
	return fn(this, args)
}

// constructBuiltin is `new b(...args)` for a callAllowed builtin.
func constructBuiltin(b *builtinObj, args []any) any {
	switch b.name {
	case "Object":
		v := argAt(args, 0)
		if isNullish(v) {
			return jsval.NewObject()
		}
		if isObjectLike(v) {
			return v
		}
		decline("new Object of a primitive")
	case "Boolean", "Number", "String", "Date", "Map", "Set", "RegExp":
		decline("new %s", b.name)
	}
	// The other callAllowed functions are not constructors.
	throwJS("TypeError")
	return nil
}

func init() {
	impls = map[string]implFn{
		// Used by ToPrimitive.
		"Object.prototype.valueOf": func(this any, args []any) any {
			if isObjectLike(this) {
				return this
			}
			decline("Object.prototype.valueOf of a primitive")
			return nil
		},
		"Object.prototype.toString": func(this any, args []any) any {
			switch this.(type) {
			case *Array:
				return "[object Array]"
			case *jsval.Object:
				return "[object Object]"
			case *RegExp:
				return "[object RegExp]"
			case nil:
				return "[object Null]"
			case string:
				return "[object String]"
			case float64:
				return "[object Number]"
			case bool:
				return "[object Boolean]"
			case *BigInt:
				return "[object BigInt]"
			case *builtinObj:
				return this.(*builtinObj).tag
			}
			if isUndefined(this) {
				return "[object Undefined]"
			}
			decline("Object.prototype.toString of %T", this)
			return nil
		},
		"Function.prototype.toString": func(this any, args []any) any {
			b, ok := this.(*builtinObj)
			if !ok || !b.isFunc {
				decline("Function.prototype.toString of %T", this)
			}
			name, ok := b.propMap["name"]
			if !ok || name.kind != pStr {
				decline("Function.prototype.toString of %s", b.name)
			}
			return "function " + name.val + "() { [native code] }"
		},
		"RegExp.prototype.toString": func(this any, args []any) any {
			re, ok := this.(*RegExp)
			if !ok {
				decline("RegExp.prototype.toString of %T", this)
			}
			src, _ := re.getter("source")
			flags, _ := re.getter("flags")
			return "/" + src.(string) + "/" + flags.(string)
		},

		// Array.
		"Array.isArray": func(this any, args []any) any {
			switch x := argAt(args, 0).(type) {
			case *Array:
				return true
			case *builtinObj:
				return x.isArray
			}
			return false
		},
		"Array.of": func(this any, args []any) any {
			if b, ok := this.(*builtinObj); ok && b.isFunc && b.name != "Array" {
				decline("Array.of with a constructor this")
			}
			return &Array{Elems: append([]any(nil), args...)}
		},
		"Array.prototype.at": func(this any, args []any) any {
			a := thisArray(this)
			n := float64(len(a.Elems))
			rel := toIntegerOrInfinity(argAt(args, 0))
			k := rel
			if rel < 0 {
				k = n + rel
			}
			if k < 0 || k >= n {
				return jsval.Undefined
			}
			return a.elem(int(k))
		},
		"Array.prototype.concat": func(this any, args []any) any {
			a := thisArray(this)
			var out []any
			for _, e := range append([]any{a}, args...) {
				switch x := e.(type) {
				case *Array:
					out = append(out, x.Elems...)
				case *builtinObj:
					if x.isArray {
						decline("concat of a builtin array")
					}
					out = append(out, e)
				default:
					out = append(out, e)
				}
			}
			if out == nil {
				out = []any{}
			}
			return &Array{Elems: out}
		},
		"Array.prototype.flat": func(this any, args []any) any {
			a := thisArray(this)
			depth := 1.0
			if d := argAt(args, 0); !isUndefined(d) {
				depth = toIntegerOrInfinity(d)
				if depth < 0 {
					depth = 0
				}
			}
			out := []any{}
			var flatten func(src *Array, depth float64)
			flatten = func(src *Array, depth float64) {
				for _, el := range src.Elems {
					if el == Hole {
						continue
					}
					if depth > 0 {
						if inner, ok := el.(*Array); ok {
							flatten(inner, depth-1)
							continue
						}
						if b, ok := el.(*builtinObj); ok && b.isArray {
							decline("flat of a builtin array")
						}
					}
					out = append(out, el)
				}
			}
			flatten(a, depth)
			return &Array{Elems: out}
		},
		"Array.prototype.includes": func(this any, args []any) any {
			a := thisArray(this)
			n := float64(len(a.Elems))
			if n == 0 {
				return false
			}
			k := toIntegerOrInfinity(argAt(args, 1))
			if math.IsInf(k, 1) {
				return false
			}
			if k < 0 {
				k = math.Max(n+k, 0)
			}
			for i := int(k); i < len(a.Elems); i++ {
				if sameValueZero(a.elem(i), argAt(args, 0)) {
					return true
				}
			}
			return false
		},
		"Array.prototype.indexOf": func(this any, args []any) any {
			a := thisArray(this)
			n := float64(len(a.Elems))
			if n == 0 {
				return -1.0
			}
			k := toIntegerOrInfinity(argAt(args, 1))
			if math.IsInf(k, 1) {
				return -1.0
			}
			if k < 0 {
				k = math.Max(n+k, 0)
			}
			for i := int(k); i < len(a.Elems); i++ {
				if a.Elems[i] != Hole && strictEquals(a.Elems[i], argAt(args, 0)) {
					return float64(i)
				}
			}
			return -1.0
		},
		"Array.prototype.lastIndexOf": func(this any, args []any) any {
			a := thisArray(this)
			n := float64(len(a.Elems))
			if n == 0 {
				return -1.0
			}
			k := n - 1
			if len(args) > 1 {
				k = toIntegerOrInfinity(args[1])
			}
			if math.IsInf(k, -1) {
				return -1.0
			}
			if k >= 0 {
				k = math.Min(k, n-1)
			} else {
				k = n + k
			}
			for i := int(k); i >= 0; i-- {
				if a.Elems[i] != Hole && strictEquals(a.Elems[i], argAt(args, 0)) {
					return float64(i)
				}
			}
			return -1.0
		},
		"Array.prototype.join": func(this any, args []any) any {
			return thisArray(this).join(argAt(args, 0))
		},
		"Array.prototype.toString": func(this any, args []any) any {
			return thisArray(this).join(jsval.Undefined)
		},
		"Array.prototype.slice": func(this any, args []any) any {
			a := thisArray(this)
			n := float64(len(a.Elems))
			from := relIndex(toIntegerOrInfinity(argAt(args, 0)), n)
			to := n
			if e := argAt(args, 1); !isUndefined(e) {
				to = relIndex(toIntegerOrInfinity(e), n)
			}
			out := []any{}
			for i := int(from); i < int(to); i++ {
				out = append(out, a.Elems[i])
			}
			return &Array{Elems: out}
		},

		// Conversions and globals.
		"BigInt": func(this any, args []any) any {
			prim := toPrimitive(argAt(args, 0), "number")
			switch x := prim.(type) {
			case float64:
				if math.IsNaN(x) || math.IsInf(x, 0) || x != math.Trunc(x) {
					throwJS("RangeError")
				}
				n, _ := new(big.Float).SetFloat64(x).Int(nil)
				return newBig(n)
			case string:
				n, ok := stringToBigInt(x)
				if !ok {
					throwJS("SyntaxError")
				}
				return newBig(n)
			case bool:
				return newBig(big.NewInt(int64(boolNum(x))))
			case *BigInt:
				return x
			}
			throwJS("TypeError")
			return nil
		},
		"Boolean": func(this any, args []any) any { return Truthy(argAt(args, 0)) },
		"Number": func(this any, args []any) any {
			if len(args) == 0 {
				return 0.0
			}
			n := toNumeric(args[0])
			if b, ok := n.(*BigInt); ok {
				return bigToNumber(b.V)
			}
			return n
		},
		"String": func(this any, args []any) any {
			if len(args) == 0 {
				return ""
			}
			return toString(args[0])
		},
		"Object": func(this any, args []any) any {
			v := argAt(args, 0)
			if isNullish(v) {
				return jsval.NewObject()
			}
			if isObjectLike(v) {
				return v
			}
			decline("Object() of a primitive")
			return nil
		},
		"isFinite": func(this any, args []any) any {
			n := toNumber(argAt(args, 0))
			return !math.IsNaN(n) && !math.IsInf(n, 0)
		},
		"isNaN":      func(this any, args []any) any { return math.IsNaN(toNumber(argAt(args, 0))) },
		"parseFloat": func(this any, args []any) any { return parseFloat(argAt(args, 0)) },
		"parseInt": func(this any, args []any) any {
			return parseInt(argAt(args, 0), argAt(args, 1))
		},
		"encodeURI":          func(this any, args []any) any { return encodeURI(toString(argAt(args, 0)), ";/?:@&=+$,#") },
		"encodeURIComponent": func(this any, args []any) any { return encodeURI(toString(argAt(args, 0)), "") },

		// Number.
		"Number.isFinite": func(this any, args []any) any {
			n, ok := argAt(args, 0).(float64)
			return ok && !math.IsNaN(n) && !math.IsInf(n, 0)
		},
		"Number.isNaN": func(this any, args []any) any {
			n, ok := argAt(args, 0).(float64)
			return ok && math.IsNaN(n)
		},
		"Number.prototype.toExponential": func(this any, args []any) any {
			return toExponential(thisNumberValue(this), argAt(args, 0))
		},
		"Number.prototype.toFixed": func(this any, args []any) any {
			return toFixed(thisNumberValue(this), argAt(args, 0))
		},
		"Number.prototype.toPrecision": func(this any, args []any) any {
			return toPrecision(thisNumberValue(this), argAt(args, 0))
		},
		"Number.prototype.toString": func(this any, args []any) any {
			return numberToStringRadix(thisNumberValue(this), argAt(args, 0))
		},

		// Object.
		"Object.keys": func(this any, args []any) any {
			keys := ownEnumerableKeys(argAt(args, 0))
			out := make([]any, len(keys))
			for i, k := range keys {
				out[i] = k
			}
			return &Array{Elems: out}
		},
		"Object.values": func(this any, args []any) any {
			o := argAt(args, 0)
			keys := ownEnumerableKeys(o)
			out := make([]any, len(keys))
			for i, k := range keys {
				out[i] = get(o, k)
			}
			return &Array{Elems: out}
		},
		"Object.entries": func(this any, args []any) any {
			o := argAt(args, 0)
			keys := ownEnumerableKeys(o)
			out := make([]any, len(keys))
			for i, k := range keys {
				out[i] = &Array{Elems: []any{k, get(o, k)}}
			}
			return &Array{Elems: out}
		},
		"Object.is": func(this any, args []any) any { return sameValue(argAt(args, 0), argAt(args, 1)) },
		"Object.isExtensible": func(this any, args []any) any {
			return objectState(argAt(args, 0), false)
		},
		"Object.isFrozen": func(this any, args []any) any {
			return objectState(argAt(args, 0), true)
		},
		"Object.isSealed": func(this any, args []any) any {
			return objectState(argAt(args, 0), true)
		},

		// String.
		"String.fromCharCode": func(this any, args []any) any {
			u := make([]uint16, len(args))
			for i, a := range args {
				u[i] = uint16(toUint32(toNumber(a)))
			}
			return fromUTF16(u)
		},
		"String.fromCodePoint": func(this any, args []any) any {
			var u []uint16
			for _, a := range args {
				n := toNumber(a)
				if n != math.Trunc(n) || n < 0 || n > 0x10FFFF || math.IsNaN(n) {
					throwJS("RangeError")
				}
				c := int(n)
				if c >= 0x10000 {
					c -= 0x10000
					u = append(u, uint16(0xD800+(c>>10)), uint16(0xDC00+(c&0x3FF)))
				} else {
					u = append(u, uint16(c))
				}
			}
			return fromUTF16(u)
		},
		"String.raw": func(this any, args []any) any {
			var subs []any
			if len(args) > 1 {
				subs = args[1:]
			}
			cooked := argAt(args, 0)
			if isNullish(cooked) {
				throwJS("TypeError")
			}
			return stringRaw(get(cooked, "raw"), subs)
		},
		"String.prototype.at": func(this any, args []any) any {
			u := utf16(thisString(this))
			n := float64(len(u))
			rel := toIntegerOrInfinity(argAt(args, 0))
			k := rel
			if rel < 0 {
				k = n + rel
			}
			if k < 0 || k >= n {
				return jsval.Undefined
			}
			return fromUTF16(u[int(k) : int(k)+1])
		},
		"String.prototype.charAt": func(this any, args []any) any {
			u := utf16(thisString(this))
			k := toIntegerOrInfinity(argAt(args, 0))
			if k < 0 || k >= float64(len(u)) {
				return ""
			}
			return fromUTF16(u[int(k) : int(k)+1])
		},
		"String.prototype.charCodeAt": func(this any, args []any) any {
			u := utf16(thisString(this))
			k := toIntegerOrInfinity(argAt(args, 0))
			if k < 0 || k >= float64(len(u)) {
				return math.NaN()
			}
			return float64(u[int(k)])
		},
		"String.prototype.codePointAt": func(this any, args []any) any {
			u := utf16(thisString(this))
			k := toIntegerOrInfinity(argAt(args, 0))
			if k < 0 || k >= float64(len(u)) {
				return jsval.Undefined
			}
			i := int(k)
			c := u[i]
			if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
				return float64(0x10000 + (int(c)-0xD800)<<10 + int(u[i+1]) - 0xDC00)
			}
			return float64(c)
		},
		"String.prototype.concat": func(this any, args []any) any {
			r := thisString(this)
			for _, a := range args {
				r = concat(r, toString(a))
			}
			return r
		},
		"String.prototype.endsWith": func(this any, args []any) any {
			s := utf16(thisString(this))
			search := utf16(searchString(argAt(args, 0)))
			end := float64(len(s))
			if e := argAt(args, 1); !isUndefined(e) {
				end = clamp(toIntegerOrInfinity(e), 0, float64(len(s)))
			}
			start := int(end) - len(search)
			if start < 0 {
				return false
			}
			return equalUnits(s[start:int(end)], search)
		},
		"String.prototype.startsWith": func(this any, args []any) any {
			s := utf16(thisString(this))
			search := utf16(searchString(argAt(args, 0)))
			start := int(clamp(toIntegerOrInfinity(argAt(args, 1)), 0, float64(len(s))))
			if start+len(search) > len(s) {
				return false
			}
			return equalUnits(s[start:start+len(search)], search)
		},
		"String.prototype.includes": func(this any, args []any) any {
			s := utf16(thisString(this))
			search := utf16(searchString(argAt(args, 0)))
			start := int(clamp(toIntegerOrInfinity(argAt(args, 1)), 0, float64(len(s))))
			return indexOfUnits(s, search, start) >= 0
		},
		"String.prototype.indexOf": func(this any, args []any) any {
			s := utf16(thisString(this))
			search := utf16(toString(argAt(args, 0)))
			start := int(clamp(toIntegerOrInfinity(argAt(args, 1)), 0, float64(len(s))))
			return float64(indexOfUnits(s, search, start))
		},
		"String.prototype.lastIndexOf": func(this any, args []any) any {
			s := utf16(thisString(this))
			search := utf16(toString(argAt(args, 0)))
			numPos := toNumber(argAt(args, 1))
			pos := math.Inf(1)
			if !math.IsNaN(numPos) {
				pos = toIntegerOrInfinity(numPos)
			}
			start := int(clamp(pos, 0, float64(len(s))))
			if len(search) > len(s) {
				return -1.0
			}
			if start > len(s)-len(search) {
				start = len(s) - len(search)
			}
			for i := start; i >= 0; i-- {
				if equalUnits(s[i:i+len(search)], search) {
					return float64(i)
				}
			}
			return -1.0
		},
		"String.prototype.normalize": func(this any, args []any) any {
			s := thisString(this)
			f := "NFC"
			if a := argAt(args, 0); !isUndefined(a) {
				f = toString(a)
			}
			switch f {
			case "NFC", "NFD", "NFKC", "NFKD":
			default:
				throwJS("RangeError")
			}
			if !isASCII(s) {
				decline("normalize of a non-ASCII string")
			}
			return s
		},
		"String.prototype.padEnd": func(this any, args []any) any {
			return pad(thisString(this), argAt(args, 0), argAt(args, 1), false)
		},
		"String.prototype.padStart": func(this any, args []any) any {
			return pad(thisString(this), argAt(args, 0), argAt(args, 1), true)
		},
		"String.prototype.slice": func(this any, args []any) any {
			u := utf16(thisString(this))
			n := float64(len(u))
			from := relIndex(toIntegerOrInfinity(argAt(args, 0)), n)
			to := n
			if e := argAt(args, 1); !isUndefined(e) {
				to = relIndex(toIntegerOrInfinity(e), n)
			}
			if from >= to {
				return ""
			}
			return fromUTF16(u[int(from):int(to)])
		},
		"String.prototype.substr": func(this any, args []any) any {
			u := utf16(thisString(this))
			size := float64(len(u))
			start := toIntegerOrInfinity(argAt(args, 0))
			switch {
			case math.IsInf(start, -1):
				start = 0
			case start < 0:
				start = math.Max(size+start, 0)
			default:
				start = math.Min(start, size)
			}
			length := size
			if l := argAt(args, 1); !isUndefined(l) {
				length = toIntegerOrInfinity(l)
			}
			length = clamp(length, 0, size)
			end := math.Min(start+length, size)
			if start >= end {
				return ""
			}
			return fromUTF16(u[int(start):int(end)])
		},
		"String.prototype.substring": func(this any, args []any) any {
			u := utf16(thisString(this))
			n := float64(len(u))
			start := clamp(toIntegerOrInfinity(argAt(args, 0)), 0, n)
			end := n
			if e := argAt(args, 1); !isUndefined(e) {
				end = clamp(toIntegerOrInfinity(e), 0, n)
			}
			from, to := math.Min(start, end), math.Max(start, end)
			return fromUTF16(u[int(from):int(to)])
		},
		"String.prototype.toLowerCase": func(this any, args []any) any {
			s := thisString(this)
			if !isASCII(s) {
				decline("toLowerCase of a non-ASCII string")
			}
			return strings.ToLower(s)
		},
		"String.prototype.toUpperCase": func(this any, args []any) any {
			s := thisString(this)
			if !isASCII(s) {
				decline("toUpperCase of a non-ASCII string")
			}
			return strings.ToUpper(s)
		},
		"String.prototype.toString": func(this any, args []any) any {
			switch x := this.(type) {
			case string:
				return x
			case *builtinObj:
				if x == stringPrototype {
					return ""
				}
			}
			throwJS("TypeError")
			return nil
		},
		"String.prototype.trim":      func(this any, args []any) any { return jsval.Trim(thisString(this)) },
		"String.prototype.trimStart": func(this any, args []any) any { return trimStartJS(thisString(this)) },
		"String.prototype.trimEnd":   func(this any, args []any) any { return jsval.TrimEnd(thisString(this)) },

		// Math.
		"Math.abs":   math1(math.Abs),
		"Math.ceil":  math1(math.Ceil),
		"Math.floor": math1(math.Floor),
		"Math.trunc": math1(math.Trunc),
		"Math.sqrt":  math1(math.Sqrt),
		"Math.round": math1(jsRound),
		"Math.fround": math1(func(x float64) float64 {
			return float64(float32(x))
		}),
		"Math.sign": math1(func(x float64) float64 {
			if math.IsNaN(x) || x == 0 {
				return x
			}
			if x < 0 {
				return -1
			}
			return 1
		}),
		"Math.clz32": func(this any, args []any) any {
			return float64(bits.LeadingZeros32(toUint32(toNumber(argAt(args, 0)))))
		},
		"Math.imul": func(this any, args []any) any {
			a := toUint32(toNumber(argAt(args, 0)))
			b := toUint32(toNumber(argAt(args, 1)))
			return float64(int32(a * b))
		},
		"Math.max": func(this any, args []any) any { return mathMaxMin(args, true) },
		"Math.min": func(this any, args []any) any { return mathMaxMin(args, false) },
		"Math.pow": func(this any, args []any) any {
			return jsPow(toNumber(argAt(args, 0)), toNumber(argAt(args, 1)))
		},
	}
}

func math1(f func(float64) float64) implFn {
	return func(this any, args []any) any { return f(toNumber(argAt(args, 0))) }
}

// jsRound is Math.round.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x == math.Trunc(x) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	if r == 0 && x < 0 {
		return math.Copysign(0, -1)
	}
	return r
}

func mathMaxMin(args []any, isMax bool) any {
	nums := make([]float64, len(args))
	for i, a := range args {
		nums[i] = toNumber(a)
	}
	r := math.Inf(-1)
	if !isMax {
		r = math.Inf(1)
	}
	for _, n := range nums {
		switch {
		case math.IsNaN(n):
			return math.NaN()
		case isMax && (n > r || (n == 0 && r == 0 && !math.Signbit(n))):
			r = n
		case !isMax && (n < r || (n == 0 && r == 0 && math.Signbit(n))):
			r = n
		}
	}
	return r
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(x, hi)) }

// relIndex resolves a relative index (negative from the end) into [0, n].
func relIndex(rel, n float64) float64 {
	if rel < 0 {
		return math.Max(n+rel, 0)
	}
	return math.Min(rel, n)
}

func thisArray(this any) *Array {
	a, ok := this.(*Array)
	if !ok {
		if isNullish(this) {
			throwJS("TypeError")
		}
		decline("Array.prototype method on %T", this)
	}
	return a
}

func (a *Array) elem(i int) any {
	if a.Elems[i] == Hole {
		return jsval.Undefined
	}
	return a.Elems[i]
}

// join is Array.prototype.join.
func (a *Array) join(separator any) string {
	sep := ","
	if !isUndefined(separator) {
		sep = toString(separator)
	}
	var b strings.Builder
	parts := make([]string, len(a.Elems))
	for i, el := range a.Elems {
		if el != Hole && !isNullish(el) {
			parts[i] = toString(el)
		}
	}
	for i, p := range parts {
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(p)
	}
	s := b.String()
	if !wellFormed(s) {
		// Pieces may join into surrogate pairs.
		var u []uint16
		for i, p := range parts {
			if i > 0 {
				u = append(u, utf16(sep)...)
			}
			u = append(u, utf16(p)...)
		}
		return fromUTF16(u)
	}
	return s
}

// thisString is ToString(RequireObjectCoercible(this)).
func thisString(this any) string {
	if isNullish(this) {
		throwJS("TypeError")
	}
	if _, ok := this.(*builtinObj); ok {
		decline("String.prototype method on a builtin")
	}
	return toString(this)
}

// searchString is the search argument of includes, startsWith and endsWith.
func searchString(v any) string {
	if _, ok := v.(*RegExp); ok {
		throwJS("TypeError")
	}
	return toString(v)
}

func equalUnits(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func indexOfUnits(s, search []uint16, from int) int {
	for i := from; i+len(search) <= len(s); i++ {
		if equalUnits(s[i:i+len(search)], search) {
			return i
		}
	}
	return -1
}

// pad is StringPaddingBuiltinsImpl.
func pad(s string, maxLength, fillString any, start bool) string {
	intMaxLength := toLength(maxLength)
	u := utf16(s)
	if intMaxLength <= float64(len(u)) {
		return s
	}
	fill := " "
	if !isUndefined(fillString) {
		fill = toString(fillString)
	}
	if fill == "" {
		return s
	}
	if intMaxLength > 1<<20 {
		decline("padding to %v", intMaxLength)
	}
	fu := utf16(fill)
	n := int(intMaxLength) - len(u)
	filler := make([]uint16, 0, n)
	for len(filler) < n {
		filler = append(filler, fu...)
	}
	filler = filler[:n]
	if start {
		return fromUTF16(append(filler, u...))
	}
	return fromUTF16(append(u, filler...))
}

// stringRaw is String.raw with the template's raw strings object.
func stringRaw(raw any, subs []any) string {
	if isNullish(raw) {
		throwJS("TypeError")
	}
	literalCount := int(toLength(get(raw, "length")))
	if literalCount > 1<<20 {
		decline("String.raw of %d literals", literalCount)
	}
	var u []uint16
	for i := 0; i < literalCount; i++ {
		u = append(u, utf16(toString(get(raw, jsval.NumberToString(float64(i)))))...)
		if i+1 == literalCount {
			break
		}
		if i < len(subs) {
			u = append(u, utf16(toString(subs[i]))...)
		}
	}
	return fromUTF16(u)
}

// ownEnumerableKeys is EnumerableOwnProperties(ToObject(o), key).
func ownEnumerableKeys(o any) []string {
	switch x := o.(type) {
	case nil:
		throwJS("TypeError")
	case string:
		n := len(utf16(x))
		keys := make([]string, n)
		for i := range keys {
			keys[i] = jsval.NumberToString(float64(i))
		}
		return keys
	case *Array:
		var keys []string
		for i, el := range x.Elems {
			if el != Hole {
				keys = append(keys, jsval.NumberToString(float64(i)))
			}
		}
		return keys
	case *jsval.Object:
		return x.Keys()
	case *RegExp, float64, bool, *BigInt:
		return nil
	case *builtinObj:
		decline("own keys of a builtin")
	}
	if isUndefined(o) {
		throwJS("TypeError")
	}
	decline("own keys of %T", o)
	return nil
}

// objectState is Object.isExtensible (frozenOrSealed false) or Object.isFrozen/isSealed.
func objectState(o any, frozenOrSealed bool) bool {
	switch o.(type) {
	case *Array, *jsval.Object, *RegExp:
		return !frozenOrSealed
	case *builtinObj:
		decline("integrity of a builtin")
	}
	return frozenOrSealed
}

// encodeURI is the Encode operation of encodeURI and encodeURIComponent.
func encodeURI(s string, extraUnescaped string) string {
	const hex = "0123456789ABCDEF"
	u := utf16(s)
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.IndexByte("-_.!~*'()", byte(c)) >= 0 || strings.IndexByte(extraUnescaped, byte(c)) >= 0) {
			b.WriteByte(byte(c))
			continue
		}
		var r rune
		switch {
		case c >= 0xDC00 && c <= 0xDFFF:
			throwJS("URIError")
		case c >= 0xD800 && c <= 0xDBFF:
			if i+1 >= len(u) || u[i+1] < 0xDC00 || u[i+1] > 0xDFFF {
				throwJS("URIError")
			}
			r = 0x10000 + (rune(c)-0xD800)<<10 + rune(u[i+1]) - 0xDC00
			i++
		default:
			r = rune(c)
		}
		var buf [4]byte
		n := encodeRune(buf[:], r)
		for _, x := range buf[:n] {
			b.WriteByte('%')
			b.WriteByte(hex[x>>4])
			b.WriteByte(hex[x&15])
		}
	}
	return b.String()
}

func encodeRune(p []byte, r rune) int {
	switch {
	case r < 0x80:
		p[0] = byte(r)
		return 1
	case r < 0x800:
		p[0], p[1] = 0xC0|byte(r>>6), 0x80|byte(r)&0x3F
		return 2
	case r < 0x10000:
		p[0], p[1], p[2] = 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F
		return 3
	}
	p[0], p[1], p[2], p[3] = 0xF0|byte(r>>18), 0x80|byte(r>>12)&0x3F, 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F
	return 4
}

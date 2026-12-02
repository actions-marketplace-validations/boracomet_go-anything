package codegen

import (
	"fmt"
	"strings"
)

// The TS/JS side of the binary wire (rust-anything's `codegen_tswire.rs`): per wired function, an
// encoder that writes the arguments into a buffer handed to the library with every call and
// returns false when one does not have the declared shape (the call then goes through the JSON
// wire, so behavior on unexpected inputs stays exactly as before), and a decoder of the result.

type jsLines struct {
	b     strings.Builder
	fresh int
}

func (l *jsLines) line(depth int, format string, a ...any) {
	l.b.WriteString(strings.Repeat("  ", depth))
	fmt.Fprintf(&l.b, format, a...)
	l.b.WriteByte('\n')
}

func (l *jsLines) name(prefix string) string {
	l.fresh++
	return fmt.Sprintf("%s%d", prefix, l.fresh)
}

// enc writes statements writing x, of type t, into the wire buffer; `return false` when x does
// not have the shape.
func (l *jsLines) enc(depth int, x string, t Type) {
	switch t.Kind {
	case Str, Path:
		l.line(depth, "if (typeof %s !== 'string' || !%s.isWellFormed()) return false", x, x)
		l.line(depth, "wStr(%s)", x)
	case Float:
		l.line(depth, "if (typeof %s !== 'number') return false", x)
		l.line(depth, "wF64(%s)", x)
	case Int:
		l.line(depth, "if (!Number.isSafeInteger(%s)) return false", x)
		l.line(depth, "wF64(%s)", x)
	case Bool:
		l.line(depth, "if (typeof %s !== 'boolean') return false", x)
		l.line(depth, "wU8(%s ? 1 : 0)", x)
	case Slice:
		i, v := l.name("i"), l.name("v")
		l.line(depth, "if (!Array.isArray(%s)) return false", x)
		l.line(depth, "wU32(%s.length)", x)
		l.line(depth, "for (let %s = 0; %s < %s.length; %s++) {", i, i, x, i)
		l.line(depth+1, "const %s = %s[%s]", v, x, i)
		l.enc(depth+1, v, *t.Elem)
		l.line(depth, "}")
	case Opt:
		if t.Elem.Kind == JSON {
			l.line(depth, "if (!wDyn(%s, 0)) return false", x)
			return
		}
		l.line(depth, "if (%s === undefined || %s === null) wU8(0)", x, x)
		l.line(depth, "else {")
		l.line(depth+1, "wU8(1)")
		l.enc(depth+1, x, *t.Elem)
		l.line(depth, "}")
	default:
		l.line(depth, "if (!wDyn(%s, 0)) return false", x)
	}
}

// dec writes statements reading a value of t from the result buffer into v; an object that may
// be a marker sets `seen`, and the result then goes through dec, as the JSON wire's always does.
func (l *jsLines) dec(depth int, v string, t Type) {
	switch t.Kind {
	case Str, Path:
		l.line(depth, "%s = rStr()", v)
	case Float, Int:
		l.line(depth, "%s = rF64()", v)
	case Bool:
		l.line(depth, "%s = rU8() !== 0", v)
	case Slice:
		n, i, x := l.name("n"), l.name("i"), l.name("v")
		l.line(depth, "{")
		l.line(depth+1, "const %s = rU32()", n)
		l.line(depth+1, "%s = new Array(%s)", v, n)
		l.line(depth+1, "for (let %s = 0; %s < %s; %s++) {", i, i, n, i)
		l.line(depth+2, "let %s", x)
		l.dec(depth+2, x, *t.Elem)
		l.line(depth+2, "%s[%s] = %s", v, i, x)
		l.line(depth+1, "}")
		l.line(depth, "}")
	case Opt:
		if t.Elem.Kind == JSON {
			l.line(depth, "%s = rDyn()", v)
			return
		}
		none := "undefined"
		if t.Null {
			none = "null"
		}
		l.line(depth, "if (rU8() === 0) %s = %s", v, none)
		l.line(depth, "else {")
		l.dec(depth+1, v, *t.Elem)
		l.line(depth, "}")
	case Map:
		n, i, k, x := l.name("n"), l.name("i"), l.name("k"), l.name("v")
		l.line(depth, "{")
		l.line(depth+1, "const %s = rU32()", n)
		l.line(depth+1, "%s = {}", v)
		l.line(depth+1, "for (let %s = 0; %s < %s; %s++) {", i, i, n, i)
		l.line(depth+2, "const %s = rStr()", k)
		l.line(depth+2, "let %s", x)
		l.dec(depth+2, x, *t.Elem)
		l.line(depth+2, "put(%s, %s, %s)", v, k, x)
		l.line(depth+1, "}")
		l.line(depth+1, "if (%s === 1) noteMarker(%s)", n, v)
		l.line(depth, "}")
	default:
		l.line(depth, "%s = rDyn()", v)
	}
}

// jsWired writes the encoder and decoder of a wired function and returns the head of its
// wrapper's body, which falls through to the JSON wire.
func jsWired(b *strings.Builder, f Func, index int, pass []string) string {
	var l jsLines
	var params []string
	for i := range f.Params {
		params = append(params, fmt.Sprintf("a%d", i))
	}
	l.line(0, "")
	l.line(0, "const enc_%s = (%s) => {", f.GoName, strings.Join(params, ", "))
	for i, p := range f.Params {
		l.enc(1, params[i], p.Type)
	}
	l.line(1, "return true")
	l.line(0, "}")
	hasResult := f.Ret.Kind != Unit && GoType(f.Ret) != ""
	if hasResult {
		l.line(0, "const dec_%s = () => {", f.GoName)
		l.line(1, "seen = false")
		l.line(1, "let t")
		l.dec(1, "t", f.Ret)
		l.line(1, "return seen ? dec(t) : t")
		l.line(0, "}")
	}
	b.WriteString(l.b.String())
	decode := "undefined"
	if hasResult {
		decode = "dec_" + f.GoName
	}
	// The body assigns no global and declares one local whose name no parameter is likely to
	// have, so a parameter named `at` or `busy` cannot change what the call sends.
	return fmt.Sprintf("  const goAnythingAnswer = viaWire(%d, enc_%s, %s, %s)\n  if (goAnythingAnswer !== NO_WIRE) return goAnythingAnswer\n",
		index, f.GoName, decode, "["+strings.Join(pass, ", ")+"]")
}

// jsBatches writes the batch classes of index.cjs.
func jsBatches(b *strings.Builder, plans []BatchPlan) {
	for i, p := range plans {
		var l jsLines
		fixed := p.Fixed()
		var params, names []string
		for j, q := range fixed {
			params = append(params, fmt.Sprintf("a%d", j))
			names = append(names, q.Name)
		}
		l.line(0, "")
		l.line(0, "const encb_%s = (%s) => {", p.Class, strings.Join(params, ", "))
		for j, q := range fixed {
			l.enc(1, params[j], q.Type)
		}
		l.line(1, "return true")
		l.line(0, "}")
		b.WriteString(l.b.String())
		item := map[Kind]string{Str: "Str", Float: "Float", Int: "Int", Bool: "Bool"}[p.ItemType().Kind]
		ret := map[Kind]string{Str: "Str", Float: "Float", Int: "Float", Bool: "Bool"}[p.Func.Ret.Kind]
		least := "min"
		for _, n := range names {
			if n == least {
				least = "min_"
			}
		}
		fmt.Fprintf(b, "// `%s` over many `%s` values kept in Go: `run` maps them all in one call, on all cores", p.Func.Export.Name, p.Batch.Param)
		if p.Ranks() {
			fmt.Fprintf(b, ";\n// `rank` returns the indexes of the results at least `min`, best first")
		}
		fmt.Fprintf(b, ".\nclass %s {\n  #handle\n  constructor (items) {\n    this.#handle = batchNew(%d, () => items%s(items, %s, %s))\n    batches?.register(this, this.#handle)\n  }\n",
			p.Class, i, item, jsStr(p.Class), jsStr(p.Batch.Param))
		fmt.Fprintf(b, "\n  // The result of `%s` for every item, in order.\n  run (%s) {\n    return batchCall(this.#handle, -4, () => encb_%s(%s), [%s], false, undefined, results%s)\n  }\n",
			p.Func.Export.Name, strings.Join(names, ", "), p.Class, strings.Join(names, ", "), strings.Join(names, ", "), ret)
		if p.Ranks() {
			fmt.Fprintf(b, "\n  // The indexes of the items whose result is at least `%s`, highest result first.\n  rank (%s) {\n    return batchCall(this.#handle, -5, () => encb_%s(%s), [%s], true, %s, resultsRank)\n  }\n",
				least, strings.Join(append(append([]string{}, names...), least), ", "), p.Class, strings.Join(names, ", "), strings.Join(names, ", "), least)
		}
		fmt.Fprintf(b, "}\nexports.%s = %s\n", p.Class, p.Class)
	}
}

// jsWireRuntime is what every index.cjs carries for the binary wire and the batches.
func jsWireRuntime(table string) string {
	return `
// ---- the binary wire (go-anything's docs/wire.md) -------------------------------------------
// Arguments are written into wIn, results read from wOut; both are handed to the library with
// every call. A call whose arguments do not have the declared shape goes through the JSON wire.
// What the library answers when it was built from the same signatures as this wrapper:
const WIRE_TABLE = ` + jsStr(table) + `
let wIn = new Uint8Array(1 << 16), wOut = new Uint8Array(1 << 16)
let iv = new DataView(wIn.buffer), ov = new DataView(wOut.buffer), at = 0, p = 0
let busy = false, seen = false, wireFn
const enc8 = new TextEncoder()
// ignoreBOM: a leading U+FEFF is part of the string, not a byte-order mark.
const dec8 = new TextDecoder('utf-8', { ignoreBOM: true })
const wireReady = () => {
  if (wireFn === undefined) {
    wireFn = null
    const lib = library()
    let fn
    try {
      fn = lib.lib.func('int64_t GoAnythingWire(int64_t op, int64_t handle, const uint8_t *in, size_t len, uint8_t *out, size_t cap)')
    } catch {}
    if (fn) {
      const n = Number(fn(-2, 0, null, 0, wOut, wOut.length))
      if (n > 0 && wOut[0] === 0 && dec8.decode(wOut.subarray(1, n)) === WIRE_TABLE) wireFn = fn
    }
  }
  return wireFn !== null
}
// Runs the call written into wIn: true with the result at p, false to use the JSON wire.
const wire = (op, handle) => {
  let n = Number(wireFn(op, handle, wIn, at, wOut, wOut.length))
  if (n < 0) {
    const token = wOut.slice(0, 8)
    wOut = new Uint8Array(Math.max(wOut.length * 2, -n))
    ov = new DataView(wOut.buffer)
    n = Number(wireFn(-1, 0, token, 8, wOut, wOut.length))
  }
  p = 1
  const status = wOut[0]
  if (status === 0) return true
  if (status === 3) return false
  const text = dec8.decode(wOut.subarray(1, n))
  if (status === 1) throw rebuild(text)
  const e = new Error(text)
  e.name = 'GoPanic'
  e.code = 'GO_PANIC'
  throw e
}
// A wired call: its answer, or NO_WIRE when the call goes through the JSON wire instead (the
// arguments do not fit, the library has no binary wire for this wrapper, or a call is encoding).
const NO_WIRE = Symbol('go-anything: use the JSON wire')
const viaWire = (index, encode, decode, args) => {
  if (busy || !wireReady()) return NO_WIRE
  busy = true
  try {
    at = 0
    if (encode(...args) && wire(index, 0)) return decode === undefined ? undefined : decode()
  } finally {
    busy = false
  }
  return NO_WIRE
}
const need = n => {
  if (at + n <= wIn.length) return
  const grown = new Uint8Array(Math.max(wIn.length * 2, at + n))
  grown.set(wIn)
  wIn = grown
  iv = new DataView(wIn.buffer)
}
const wU8 = v => { need(1); wIn[at++] = v }
const wU32 = v => { need(4); iv.setUint32(at, v, true); at += 4 }
const wF64 = v => { need(8); iv.setFloat64(at, v, true); at += 8 }
// A string as its UTF-8 length and bytes (a well-formed one: the encoders check).
const wStr = s => {
  const n = s.length
  need(4 + 3 * n)
  let q = at + 4
  let i = 0
  for (; i < n; i++) {
    const c = s.charCodeAt(i)
    if (c >= 0x80) break
    wIn[q++] = c
  }
  if (i < n) q += enc8.encodeInto(i === 0 ? s : s.slice(i), wIn.subarray(q)).written
  iv.setUint32(at, q - at - 4, true)
  at = q
}
const wNumber = v => {
  if (Number.isInteger(v) && v >= -2147483648 && v <= 2147483647 && !Object.is(v, -0)) {
    need(9)
    wIn[at++] = 4
    iv.setInt32(at, v, true)
    iv.setInt32(at + 4, v < 0 ? -1 : 0, true)
    at += 8
  } else if (Number.isFinite(v) && !Object.is(v, -0)) {
    wU8(5)
    wStr(String(v))
  } else {
    // NaN, the infinities and -0 cross as the JSON wire's {"$num": ..} marker.
    wU8(8); wU32(1); wStr('$num'); wU8(6)
    wStr(Number.isNaN(v) ? 'NaN' : Object.is(v, -0) ? '-0' : v > 0 ? 'Infinity' : '-Infinity')
  }
}
// Any value as the JSON wire would send it; false for what it sends otherwise (a class instance,
// a Map, a BigInt, a string with a lone surrogate ...), which then goes through the JSON wire.
const wDyn = (v, depth) => {
  if (depth > 500) return false
  switch (typeof v) {
    case 'undefined': wU8(0); return true
    case 'boolean': wU8(v ? 3 : 2); return true
    case 'number': wNumber(v); return true
    case 'string':
      if (!v.isWellFormed()) return false
      wU8(6); wStr(v); return true
    case 'object': {
      if (v === null) { wU8(1); return true }
      if (Array.isArray(v)) {
        wU8(7); wU32(v.length)
        for (let i = 0; i < v.length; i++) {
          const x = v[i]
          // A hole is null, as JSON.stringify writes it.
          if (x === undefined && !(i in v)) wU8(1)
          else if (!wDyn(x, depth + 1)) return false
        }
        return true
      }
      const proto = Object.getPrototypeOf(v)
      if (proto !== Object.prototype && proto !== null) return false
      const keys = Object.keys(v)
      if (keys.length === 1 && MARKERS.includes(keys[0])) return false
      wU8(8); wU32(keys.length)
      for (const k of keys) {
        if (!k.isWellFormed()) return false
        wStr(k)
        if (!wDyn(v[k], depth + 1)) return false
      }
      return true
    }
  }
  return false
}
const rU8 = () => wOut[p++]
const rU32 = () => { const v = ov.getUint32(p, true); p += 4; return v }
const rF64 = () => { const v = ov.getFloat64(p, true); p += 8; return v }
const rStr = () => {
  const n = rU32()
  let s = ''
  let i = 0
  if (n <= 32) {
    for (; i < n; i++) {
      const c = wOut[p + i]
      if (c >= 0x80) break
      s += String.fromCharCode(c)
    }
  }
  if (i < n) s = dec8.decode(wOut.subarray(p, p + n))
  p += n
  return s
}
const put = (o, k, v) => {
  if (k === '__proto__') Object.defineProperty(o, k, { value: v, writable: true, enumerable: true, configurable: true })
  else o[k] = v
}
const noteMarker = o => { if (MARKERS.includes(Object.keys(o)[0])) seen = true }
const rDyn = () => {
  switch (rU8()) {
    case 0: seen = true; return { $undefined: true }
    case 1: return null
    case 2: return false
    case 3: return true
    case 4: { const lo = ov.getUint32(p, true), hi = ov.getInt32(p + 4, true); p += 8; return hi * 4294967296 + lo }
    case 5: return Number(rStr())
    case 6: return rStr()
    case 7: { const n = rU32(); const a = new Array(n); for (let i = 0; i < n; i++) a[i] = rDyn(); return a }
    case 8: {
      const n = rU32()
      const o = {}
      for (let i = 0; i < n; i++) { const k = rStr(); put(o, k, rDyn()) }
      if (n === 1) noteMarker(o)
      return o
    }
  }
  throw new Error('go-anything: unknown value tag on the binary wire')
}

// Batches: the items cross once, into Go; run and rank cross only their other arguments.
const batchWire = (op, handle) => {
  if (!wireReady()) throw new Error('go-anything: the Go library has no binary wire for these batches: run ` + "`go-anything build`" + ` again')
  if (!wire(op, handle)) throw new Error('go-anything: a batch call did not decode')
}
const batchNew = (index, writeItems) => {
  if (busy) throw new Error('go-anything: a batch was made while the wire was busy')
  busy = true
  try {
    at = 0
    wU32(index)
    writeItems()
    batchWire(-3, 0)
    const lo = ov.getUint32(p, true), hi = ov.getInt32(p + 4, true)
    return hi * 4294967296 + lo
  } finally {
    busy = false
  }
}
const batches = typeof FinalizationRegistry === 'function' ? new FinalizationRegistry(handle => {
  if (busy || !wireFn) return
  busy = true
  try { at = 0; wire(-6, handle) } catch {} finally { busy = false }
}) : undefined
Object.defineProperty(exports, '__goAnythingBatches', {
  enumerable: false,
  value: () => {
    busy = true
    try { at = 0; batchWire(-7, 0); return ov.getUint32(p, true) + ov.getInt32(p + 4, true) * 4294967296 } finally { busy = false }
  },
})
// A run (-4) or rank (-5): the arguments over the binary wire, or as JSON when they do not have
// the declared types, so a wrong one is refused with the JSON wire's message.
const batchCall = (handle, op, encode, args, rank, least, decode) => {
  if (busy) throw new Error('go-anything: a batch was called while the wire was busy')
  busy = true
  try {
    at = 0
    wU8(0)
    let ok = encode()
    if (ok && rank) {
      if (typeof least === 'number') wF64(least)
      else ok = false
    }
    if (!ok || !(wireReady() && wire(op, handle))) {
      at = 0
      wU8(1)
      const text = JSON.stringify((rank ? [...args, least] : args).map(a => enc(a)))
      need(3 * text.length)
      at += enc8.encodeInto(text, wIn.subarray(at)).written
      batchWire(op, handle)
    }
    return decode()
  } finally {
    busy = false
  }
}
const itemsOf = (items, name, what) => {
  if (!Array.isArray(items)) throw new TypeError(name + ': items must be an array of ' + what)
  return items
}
const itemsStr = (items, name, param) => {
  itemsOf(items, name, 'strings')
  wU32(items.length)
  let end = 0
  for (const s of items) {
    if (typeof s !== 'string') throw new TypeError(name + ': items must be an array of strings')
    if (!s.isWellFormed()) throw new TypeError("argument '" + param + "': the string holds a lone surrogate, which a Go string cannot hold")
    end += s.length
    wU32(end)
  }
  wStr(items.join(''))
}
const itemsFloat = (items, name) => {
  itemsOf(items, name, 'numbers')
  wU32(items.length)
  for (const x of items) {
    if (typeof x !== 'number') throw new TypeError(name + ': items must be an array of numbers')
    wF64(x)
  }
}
const itemsInt = (items, name) => {
  itemsOf(items, name, 'integers')
  wU32(items.length)
  for (const x of items) {
    if (!Number.isSafeInteger(x)) throw new TypeError(name + ': items must be an array of integers')
    wF64(x)
  }
}
const itemsBool = (items, name) => {
  itemsOf(items, name, 'booleans')
  wU32(items.length)
  for (const x of items) {
    if (typeof x !== 'boolean') throw new TypeError(name + ': items must be an array of booleans')
    wU8(x ? 1 : 0)
  }
}
// A call through the JSON wire, as every function makes it when its arguments do not fit the
// binary one: for comparing the two.
Object.defineProperty(exports, '__goAnythingJSON', { enumerable: false, value: (name, args) => call(name, args, []) })
const resultsFloat = () => { const n = rU32(); return new Float64Array(wOut.buffer.slice(p, p + 8 * n)) }
const resultsBool = () => { const n = rU32(); return new Uint8Array(wOut.buffer.slice(p, p + n)) }
const resultsRank = () => { const n = rU32(); return new Uint32Array(wOut.buffer.slice(p, p + 4 * n)) }
const resultsStr = () => {
  const n = rU32()
  const ends = new Uint32Array(wOut.buffer.slice(p, p + 4 * n))
  p += 4 * n
  const text = rStr()
  const out = new Array(n)
  for (let i = 0, from = 0; i < n; from = ends[i++]) out[i] = text.slice(from, ends[i])
  return out
}
`
}

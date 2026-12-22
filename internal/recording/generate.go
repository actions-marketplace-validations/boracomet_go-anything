// Package recording makes and keeps what `record` saves: the generated inputs (edge cases per
// type and the semantic traps), the `--inputs` lines, `recorded-from.json` (what the recording
// was made from) and `known-diffs.jsonl` (differences a person accepted). It is rust-anything's
// `recording.rs` with the input generators of its `harness.rs`.
//
// The generators are ported value for value, seed for seed: the same function gets the same
// generated inputs from either tool.
package recording

import (
	"math"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Strings that break naive ports: empty, case, whitespace, non-ASCII, astral, combining.
var Strings = []string{
	"", "a", "ab", "abc", "hello", "hello world", "Hello World", "HELLO", "  padded  ", "a.b.c",
	"ns:key.path", "a:b:c", ":", ".leading", "trailing.", "a..b", "src/a/b.ts", "./x/**/*.json",
	"key_name-1", "{name} has {count} items", "line1\nline2", "tab\tseparated", "ünïcödé",
	"straße", "İstanbul", "ΣΊΣΥΦΟΣ", "日本語のテキスト", "emoji 👍🏽 mix", "😀", "a😀b😀c",
	"é", "\uFEFFbom",
}

// StringTraps are the strings every string parameter gets (rust-anything's `STRING_TRAPS`).
var StringTraps = []string{
	"héllo wörld", "👍🏽 thumbs", "日本語", "", "é", "İstanbul", "straße", "ılık ırmak",
	"👨‍👩‍👧 family", "a b",
}

// RegexTraps are the extra strings a string parameter gets when its file uses regular
// expressions: case folding, Unicode digits and spaces, joiners, line separators.
var RegexTraps = []string{
	"Iı İi", "K K k", "ſ s S", "x‍y 👨‍👩‍👧", "a b c　d", "١٢٣ ٤٥",
	"𝟘𝟙 ²³", "snake_case foo-bar o'neil", "ǅungla Ǆ", "one\r\ntwo three\u0085four",
	"café café", "ΣΑΣ σας ς",
}

// jsonTraps are the JSON values every `any` parameter gets: key order (integer-like keys
// first in JS), big integers, float printing.
var jsonTraps = []string{
	`{"zebra":1,"apple":2,"10":3,"2":4,"é":5,"Apple":6}`,
	`{"n":9007199254740993,"f":1e21,"t":0.1,"neg":-7}`,
}

const jsonValues = `[null, true, 0, "x", [], {}, {"a": "b"}, {"a": {"b": "c"}}, ["a", 1]]`

// paths for a pathlib parameter; none of them has to exist.
var paths = []string{"", ".", "notes.txt", "src/main.py", "/tmp/report.tar.gz", ".hidden", "dir/",
	"a/../b/./c.txt", "my docs/ünïcödé 文件.md", "/"}

// keys for generated objects: plain, nested-looking, integer-like, non-ASCII.
var keys = []string{"a", "b", "nav", "home", "title", "2", "10", "ünï", "😀", "a.b"}

// Rng is xorshift64*: deterministic, so a recording is reproducible.
type Rng struct{ s uint64 }

// NewRng seeds a generator.
func NewRng(seed uint64) *Rng { return &Rng{seed | 1} }

// Below is a number in [0, n).
func (r *Rng) Below(n int) int {
	if n <= 0 {
		return 0
	}
	r.s ^= r.s >> 12
	r.s ^= r.s << 25
	r.s ^= r.s >> 27
	x := r.s * 0x2545F4914F6CDD1D
	return int((x >> 33) % uint64(n))
}

func seed(name string, start uint64) uint64 {
	h := start
	for i := 0; i < len(name); i++ {
		h = (h ^ uint64(name[i])) * 0x100000001B3
	}
	return h
}

// rtype is the type the generators reason with: rust-anything's RType, where a Record is a
// JSON value like any other structured type.
func rtype(t codegen.Type) codegen.Type {
	switch t.Kind {
	case codegen.Map:
		return codegen.Type{Kind: codegen.JSON}
	case codegen.Slice, codegen.Opt:
		e := rtype(*t.Elem)
		return codegen.Type{Kind: t.Kind, Elem: &e}
	}
	return t
}

// paramType is a parameter's type for the generators (rust-anything's `param_type`).
func paramType(p core.Param) codegen.Type {
	base := rtype(codegen.ParseType(p.TSType))
	if p.Rest && base.Kind != codegen.Slice {
		// A copy: &base itself would make the slice its own element, a type without end.
		elem := base
		base = codegen.Type{Kind: codegen.Slice, Elem: &elem}
	}
	if p.Optional && base.Kind != codegen.Opt {
		return codegen.Type{Kind: codegen.Opt, Elem: &base}
	}
	return base
}

// FloatLiteral writes a float as serde_json (ryu) does, which is what rust-anything's recordings
// hold: integral floats keep `.0` (so Python reads a float), 1e21 and 1e-7 in exponent form.
func FloatLiteral(f float64) string {
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	neg := strings.HasPrefix(sci, "-")
	sci = strings.TrimPrefix(sci, "-")
	mant, expText, _ := strings.Cut(sci, "e")
	exp, _ := strconv.Atoi(expText)
	digits := strings.Replace(mant, ".", "", 1)
	n := len(digits)
	kk := exp + 1 // position of the decimal point after the first digit
	var out string
	switch {
	case 0 <= kk-n && kk <= 16:
		out = digits + strings.Repeat("0", kk-n) + ".0"
	case 0 < kk && kk <= 16:
		out = digits[:kk] + "." + digits[kk:]
	case -5 < kk && kk <= 0:
		out = "0." + strings.Repeat("0", -kk) + digits
	case n == 1:
		out = digits + "e" + strconv.Itoa(kk-1)
	default:
		out = digits[:1] + "." + digits[1:] + "e" + strconv.Itoa(kk-1)
	}
	if neg {
		out = "-" + out
	}
	return out
}

func num(f float64) jsonv.Value {
	v, err := jsonv.NumberLiteral(FloatLiteral(f))
	if err != nil {
		// INFALLIBLE: FloatLiteral writes JSON numbers for every finite float.
		panic(err)
	}
	return v
}

func marker(key string, v jsonv.Value) jsonv.Value {
	return jsonv.ObjectValue(jsonv.Member{Key: key, Value: v})
}

func numMarker(s string) jsonv.Value    { return marker("$num", jsonv.StringValue(s)) }
func undefinedValue() jsonv.Value       { return marker("$undefined", jsonv.BoolValue(true)) }
func isUndefined(v jsonv.Value) bool    { _, ok := v.Get("$undefined"); return ok }
func mustParse(text string) jsonv.Value { v, _ := jsonv.Parse([]byte(text)); return v }

var intValues = []int64{0, 1, -1, 2, 7, 42, 100, -100, 255, math.MaxInt32, math.MinInt32, math.MaxInt64}

// uintValues are the unsigned integers (a Rust u64 or usize, a Swift UInt64): up to 2^64-1,
// which no int64 holds.
var uintValues = []uint64{0, 1, 2, 7, 42, 100, 255, math.MaxInt32, math.MaxUint32, math.MaxInt64, 1 << 63, math.MaxUint64}

// uintValue is n as a JSON number.
func uintValue(n uint64) jsonv.Value {
	v, err := jsonv.NumberLiteral(strconv.FormatUint(n, 10))
	if err != nil {
		// INFALLIBLE: the digits of a uint64 are a JSON number.
		panic(err)
	}
	return v
}

var floatValues = []float64{0, 1, -1, 2, 3, 10, 0.5, -2.5, 42, 100, 1000, 1e6, 2147483648, 9007199254740992}

// value is a random value of type t (rust-anything's `value`).
func value(t codegen.Type, rng *Rng) jsonv.Value {
	switch t.Kind {
	case codegen.Str:
		a := Strings[rng.Below(len(Strings))]
		if rng.Below(5) == 0 {
			return jsonv.StringValue(a + Strings[rng.Below(len(Strings))])
		}
		return jsonv.StringValue(a)
	case codegen.Int:
		return jsonv.IntValue(intValues[rng.Below(len(intValues))])
	case codegen.Uint:
		return uintValue(uintValues[rng.Below(len(uintValues))])
	case codegen.Big:
		if i := rng.Below(len(intValues) + len(wideInts)); i >= len(intValues) {
			return wideIntValues()[i-len(intValues)]
		} else {
			return jsonv.IntValue(intValues[i])
		}
	case codegen.Float:
		i := rng.Below(len(floatValues) + 4)
		switch {
		case i < len(floatValues):
			return num(floatValues[i])
		case i == len(floatValues):
			return numMarker("-0")
		case i == len(floatValues)+1:
			return numMarker("NaN")
		case i == len(floatValues)+2:
			return numMarker("Infinity")
		}
		return numMarker("-Infinity")
	case codegen.Bool:
		return jsonv.BoolValue(rng.Below(2) == 0)
	case codegen.Bytes:
		n := rng.Below(6)
		items := make([]jsonv.Value, n)
		for i := range items {
			items[i] = jsonv.IntValue(int64(rng.Below(256)))
		}
		return marker("$bytes", jsonv.ArrayValue(items...))
	case codegen.Path:
		return marker("$path", jsonv.StringValue(paths[rng.Below(len(paths))]))
	case codegen.Unit:
		return undefinedValue()
	case codegen.Slice:
		n := rng.Below(4)
		items := make([]jsonv.Value, 0, n)
		for i := 0; i < n; i++ {
			items = append(items, value(*t.Elem, rng))
		}
		return jsonv.ArrayValue(items...)
	case codegen.Opt:
		if rng.Below(4) == 0 {
			return undefinedValue()
		}
		return value(*t.Elem, rng)
	}
	values := mustParse(jsonValues).Items()
	return values[rng.Below(len(values))]
}

var bigintValues = []string{
	"0", "1", "-1", "2", "42", "-100",
	"9007199254740993", "-9007199254740993",
	"18446744073709551616", "-18446744073709551616",
}

var dateValues = []string{
	"1970-01-01T00:00:00.000Z",
	"1969-07-20T20:17:40.000Z",
	"2024-02-29T12:00:00.000Z",
	"2024-06-15T08:30:45.123Z",
	"Invalid",
}

// isHostBuiltInShape reports whether s is a Date, Set, Map, Uint8Array, or bigint shape (or a
// union of them with null/undefined), which should not receive random JSON values.
func isHostBuiltInShape(s Shape, types []LocalType) bool {
	switch s.Kind {
	case ShDate, ShSet, ShMap, ShUint8Array, ShBigInt, ShLitBigInt:
		return true
	case ShRef:
		return isHostBuiltInShape(resolveShape(s.Str, s.Items, types), types)
	case ShUnion:
		has := false
		for _, item := range s.Items {
			if item.Kind == ShNull || item.Kind == ShUndefined {
				continue
			}
			if !isHostBuiltInShape(item, types) {
				return false
			}
			has = true
		}
		return has
	}
	return false
}

func isStringLiteralUnion(s Shape) bool {
	if s.Kind != ShUnion || len(s.Items) == 0 {
		return false
	}
	for _, it := range s.Items {
		if it.Kind != ShLitStr && it.Kind != ShNull && it.Kind != ShUndefined {
			return false
		}
	}
	return true
}

// shaped is a value that fits a TS shape (rust-anything's `shaped`); recursion stops at a depth.
func shaped(s Shape, types []LocalType, rng *Rng, depth int) jsonv.Value {
	switch s.Kind {
	case ShStr:
		return value(codegen.Type{Kind: codegen.Str}, rng)
	case ShNum:
		return value(codegen.Type{Kind: codegen.Float}, rng)
	case ShInt:
		return value(codegen.Type{Kind: codegen.Int}, rng)
	case ShBigInt:
		return marker("$bigint", jsonv.StringValue(bigintValues[rng.Below(len(bigintValues))]))
	case ShLitBigInt:
		return marker("$bigint", jsonv.StringValue(s.Str))
	case ShBool:
		return value(codegen.Type{Kind: codegen.Bool}, rng)
	case ShBytes:
		return value(codegen.Type{Kind: codegen.Bytes}, rng)
	case ShPath:
		return value(codegen.Type{Kind: codegen.Path}, rng)
	case ShDate:
		return marker("$date", jsonv.StringValue(dateValues[rng.Below(len(dateValues))]))
	case ShUint8Array:
		n := rng.Below(6)
		items := make([]jsonv.Value, n)
		for i := range items {
			items[i] = jsonv.IntValue(int64(rng.Below(256)))
		}
		return marker("$typed", jsonv.ObjectValue(
			jsonv.Member{Key: "kind", Value: jsonv.StringValue("Uint8Array")},
			jsonv.Member{Key: "values", Value: jsonv.ArrayValue(items...)},
		))
	case ShSet:
		if depth < 6 && s.Elem != nil {
			n := rng.Below(4)
			seen := map[string]bool{}
			items := make([]jsonv.Value, 0, n)
			for i := 0; i < n; i++ {
				v := shaped(*s.Elem, types, rng, depth+1)
				k := v.String()
				if !seen[k] {
					seen[k] = true
					items = append(items, v)
				}
			}
			return marker("$set", jsonv.ArrayValue(items...))
		}
		return marker("$set", jsonv.ArrayValue())
	case ShMap:
		if depth < 6 && len(s.Items) == 2 {
			n := rng.Below(4)
			seen := map[string]bool{}
			pairs := make([]jsonv.Value, 0, n)
			for i := 0; i < n; i++ {
				kv := shaped(s.Items[0], types, rng, depth+1)
				k := kv.String()
				if !seen[k] {
					seen[k] = true
					vv := shaped(s.Items[1], types, rng, depth+1)
					pairs = append(pairs, jsonv.ArrayValue(kv, vv))
				}
			}
			return marker("$map", jsonv.ArrayValue(pairs...))
		}
		return marker("$map", jsonv.ArrayValue())
	case ShNull:
		return jsonv.NullValue()
	case ShUndefined:
		return undefinedValue()
	case ShLitStr:
		return jsonv.StringValue(s.Str)
	case ShLitNum:
		return num(s.Num)
	case ShLitBool:
		return jsonv.BoolValue(s.Bool)
	case ShUnion:
		if len(s.Items) > 0 {
			return shaped(s.Items[rng.Below(len(s.Items))], types, rng, depth)
		}
	case ShArray:
		if depth < 6 {
			n := rng.Below(4)
			items := make([]jsonv.Value, 0, n)
			for i := 0; i < n; i++ {
				items = append(items, shaped(*s.Elem, types, rng, depth+1))
			}
			return jsonv.ArrayValue(items...)
		}
	case ShTuple:
		items := make([]jsonv.Value, 0, len(s.Items))
		for _, item := range s.Items {
			items = append(items, shaped(item, types, rng, depth+1))
		}
		return jsonv.ArrayValue(items...)
	case ShObject:
		if depth < 6 {
			var members []jsonv.Member
			insert := func(k string, v jsonv.Value) {
				for i := range members {
					if members[i].Key == k {
						members[i].Value = v
						return
					}
				}
				members = append(members, jsonv.Member{Key: k, Value: v})
			}
			for _, p := range s.Props {
				if p.Optional && rng.Below(4) == 0 {
					continue
				}
				insert(p.Name, shaped(p.Shape, types, rng, depth+1))
			}
			if s.Index != nil {
				n := rng.Below(4)
				for i := 0; i < n; i++ {
					k := keys[rng.Below(len(keys))]
					insert(k, shaped(*s.Index, types, rng, depth+1))
				}
			}
			return jsonv.ObjectValue(members...)
		}
	case ShRef:
		if depth < 6 {
			return shaped(resolveShape(s.Str, s.Items, types), types, rng, depth+1)
		}
	case ShAny:
		return value(codegen.Type{Kind: codegen.JSON}, rng)
	}
	return jsonv.NullValue()
}

// argsFor is one argument list: values that fit, edge cases, and sometimes omitted optionals.
func argsFor(params []core.Param, types []LocalType, rng *Rng) []jsonv.Value {
	var args []jsonv.Value
	required := 0
	for _, p := range params {
		t := paramType(p)
		sh := ParseShape(p.TSType)
		structured := func() jsonv.Value {
			if !isHostBuiltInShape(sh, types) && rng.Below(100) < 15 {
				return value(codegen.Type{Kind: codegen.JSON}, rng)
			}
			return shaped(sh, types, rng, 0)
		}
		switch {
		case p.Rest:
			inner := t
			if t.Kind == codegen.Slice {
				inner = *t.Elem
			}
			n := rng.Below(3)
			for i := 0; i < n; i++ {
				args = append(args, value(inner, rng))
			}
		case t.ContainsJSON():
			v := structured()
			if p.Optional && rng.Below(5) == 0 {
				v = undefinedValue()
			}
			args = append(args, v)
		case (t.Kind == codegen.Str || (t.Kind == codegen.Opt && t.Elem != nil && t.Elem.Kind == codegen.Str)) && isStringLiteralUnion(sh):
			if rng.Below(100) < 85 {
				args = append(args, shaped(sh, types, rng, 0))
			} else {
				args = append(args, value(t, rng))
			}
		default:
			args = append(args, value(t, rng))
		}
		if !p.Optional && !p.Rest {
			required = len(args)
		}
	}
	// Search-like functions rarely hit on random text: often derive one string from another.
	var stringsAt []int
	for i, a := range args {
		if a.Kind() == jsonv.String {
			stringsAt = append(stringsAt, i)
		}
	}
	if len(stringsAt) >= 2 && rng.Below(10) < 5 {
		from := stringsAt[rng.Below(len(stringsAt))]
		to := stringsAt[rng.Below(len(stringsAt))]
		if from != to {
			source := []rune(args[from].Str())
			if len(source) > 0 {
				start := rng.Below(len(source))
				end := start + 1 + rng.Below(len(source)-start)
				piece := string(source[start:end])
				if rng.Below(4) == 0 {
					piece = upper(piece)
				}
				args[to] = jsonv.StringValue(piece)
			}
		}
	}
	// Trailing optional arguments: sometimes omit them, the way JS callers do.
	for len(args) > required && isUndefined(args[len(args)-1]) && rng.Below(2) == 0 {
		args = args[:len(args)-1]
	}
	return args
}

// upper is Rust's `str::to_uppercase`: full case mapping, so `ß` becomes `SS`.
func upper(s string) string {
	var b strings.Builder
	for _, r := range s {
		if full, ok := fullUpper[r]; ok {
			b.WriteString(full)
			continue
		}
		b.WriteString(strings.ToUpper(string(r)))
	}
	return b.String()
}

// fullUpper is the unconditional SpecialCasing upper-case mappings the generated strings reach.
var fullUpper = map[rune]string{'ß': "SS", 'ŉ': "ʼN", 'ǰ': "J̌", 'ΐ': "Ϊ́", 'ΰ': "Ϋ́", 'և': "ԵՒ", 'ﬀ': "FF", 'ﬁ': "FI", 'ﬂ': "FL", 'ﬃ': "FFI", 'ﬄ': "FFL", 'ﬅ': "ST", 'ﬆ': "ST"}

// Generate is `count` argument lists for one function, all different (rust-anything's
// `generate_salted`; salt 0 gives the recorded inputs, any other value fresh ones).
func Generate(params []core.Param, name string, count int, salt uint64) [][]jsonv.Value {
	return GenerateTyped(params, name, count, salt, nil)
}

// GenerateTyped is Generate with the types the function's file can name (LocalType): a
// parameter typed as one of them gets values of its shape, a Python `@dataclass` an instance.
func GenerateTyped(params []core.Param, name string, count int, salt uint64, types []LocalType) [][]jsonv.Value {
	rng := NewRng(seed(name, 0x9E3779B97F4A7C15) ^ salt)
	seen := map[string]bool{}
	var out [][]jsonv.Value
	for attempts := 0; len(out) < count && attempts < count*20; attempts++ {
		args := argsFor(params, types, rng)
		key := jsonv.ArrayValue(args...).String()
		if !seen[key] {
			seen[key] = true
			out = append(out, args)
		}
	}
	return out
}

// Scenarios are `count` class scenarios: construct with arguments that fit the constructor,
// then call 1 to 12 methods picked at random (rust-anything's `scenarios_salted`). Stateful
// classes need calls that meet again (`set(k)` then `get(k)`), so a string argument often
// reuses a string seen earlier in the scenario.
func Scenarios(c core.Class, count int, salt uint64) []Input {
	rng := NewRng(seed(c.Name, 0x2545F4914F6CDD1D) ^ salt)
	out := make([]Input, 0, count)
	for range count {
		ctor := argsFor(c.Constructor, nil, rng)
		if ctor == nil {
			ctor = []jsonv.Value{}
		}
		steps := 0
		if len(c.Methods) > 0 {
			steps = 1 + rng.Below(12)
		}
		var seen []jsonv.Value
		for _, v := range ctor {
			if v.Kind() == jsonv.String {
				seen = append(seen, v)
			}
		}
		calls := make([]jsonv.Value, 0, steps)
		for range steps {
			m := c.Methods[rng.Below(len(c.Methods))]
			args := argsFor(m.Params, nil, rng)
			for i, a := range args {
				if a.Kind() != jsonv.String {
					continue
				}
				if len(seen) > 0 && rng.Below(2) == 0 {
					args[i] = seen[rng.Below(len(seen))]
				} else {
					seen = append(seen, a)
				}
			}
			calls = append(calls, callValue(m.Name, args))
		}
		out = append(out, Input{Class: c.Name, Ctor: ctor, Calls: calls})
	}
	return out
}

// TrapValues are the semantic traps for a value of type t: what most often behaves differently
// once ported (string length and case, signed division and overflow, float printing, key order).
func TrapValues(t codegen.Type) []jsonv.Value {
	var out []jsonv.Value
	switch t.Kind {
	case codegen.Str:
		for _, s := range append(append([]string{}, StringTraps...), "ΣΊΣΥΦΟΣ", "a😀b", "\uFEFFbom", "a²b x½ y①", "aⅠb Ⅻ", "a𐐀b 𝐀bc", "कि ٣٤") {
			out = append(out, jsonv.StringValue(s))
		}
	case codegen.Int:
		for _, n := range []int64{-7, -1, 0, 2147483648, -2147483649, 9007199254740993, math.MaxInt64, math.MinInt64} {
			out = append(out, jsonv.IntValue(n))
		}
	case codegen.Big:
		out = append(TrapValues(codegen.Type{Kind: codegen.Int}), wideIntValues()...)
	case codegen.Uint:
		for _, n := range []uint64{0, 1, 4294967296, 9007199254740993, math.MaxInt64, 1 << 63, math.MaxUint64} {
			out = append(out, uintValue(n))
		}
	case codegen.Float:
		for _, f := range []float64{-7.5, 0.1, 0.30000000000000004, 1e21, 1e-7, 5e-324, math.MaxFloat64, 9007199254740992} {
			out = append(out, num(f))
		}
		out = append(out, numMarker("-0"))
	case codegen.Slice:
		switch t.Elem.Kind {
		case codegen.Str:
			out = append(out, mustParse(`[]`), mustParse(`["b","a","B","é","10","9","a"]`))
		case codegen.Int:
			out = append(out, mustParse(`[]`), mustParse(`[-7,3,0,9223372036854775807,-1]`))
		case codegen.Uint:
			out = append(out, mustParse(`[]`), mustParse(`[7,3,0,18446744073709551615,9223372036854775808]`))
		case codegen.Big:
			out = append(out, mustParse(`[]`), jsonv.ArrayValue(append(mustParse(`[-7,3,0]`).Items(), wideIntValues()...)...))
		case codegen.Float:
			out = append(out, mustParse(`[]`), mustParse(`[0.1,0.2,-0.5,1e21]`))
		default:
			out = append(out, mustParse(`[]`))
		}
	case codegen.Opt:
		out = append(out, undefinedValue())
		out = append(out, TrapValues(*t.Elem)...)
	case codegen.JSON:
		for _, text := range jsonTraps {
			out = append(out, mustParse(text))
		}
		out = append(out, mustParse(`[3,1,2]`), mustParse(`{}`))
	case codegen.Bytes:
		for _, text := range []string{`[]`, `[0]`, `[0,1,255]`, `[104,101,108,108,111]`} {
			out = append(out, marker("$bytes", mustParse(text)))
		}
	case codegen.Path:
		for _, p := range paths {
			out = append(out, marker("$path", jsonv.StringValue(p)))
		}
	}
	return out
}

// TrapArgs puts every trap value in every parameter, one at a time, the other arguments as in
// base. Structured parameters (objects with a known shape) are left as generated.
func TrapArgs(params []core.Param, base []jsonv.Value, regex bool) [][]jsonv.Value {
	var out [][]jsonv.Value
	needed := 0
	for _, p := range params {
		if !p.Rest {
			needed++
		}
	}
	if len(base) < needed {
		return nil
	}
	for i, p := range params {
		if p.Rest || i >= len(base) {
			continue
		}
		t := paramType(p)
		structured := t.ContainsJSON() && t.Kind != codegen.JSON
		switch strings.TrimSpace(p.TSType) {
		case "any", "unknown", "object", "Object":
			if structured {
				continue
			}
		default:
			if structured || t.Kind == codegen.JSON {
				continue
			}
		}
		values := TrapValues(t)
		if regex && t.Kind == codegen.Str {
			for _, s := range RegexTraps {
				values = append(values, jsonv.StringValue(s))
			}
		}
		for _, v := range values {
			if jsonv.Equal(base[i], v) && base[i].String() == v.String() {
				continue
			}
			args := append([]jsonv.Value(nil), base...)
			args[i] = v
			out = append(out, args)
		}
	}
	return out
}

// Intify passes integral `number` arguments as ints: Python callers pass ints where floats
// are expected, and int-ness can leak into results.
func Intify(params []core.Param, args []jsonv.Value) {
	for i := 0; i < len(params) && i < len(args); i++ {
		if params[i].TSType != "number" {
			continue
		}
		f, ok := args[i].Float()
		if !ok || f != math.Trunc(f) || math.Abs(f) >= 1e15 || (f == 0 && math.Signbit(f)) {
			continue
		}
		args[i] = jsonv.IntValue(int64(f))
	}
}

// UsesRegex reports source text that uses regular expressions, so its string inputs get the
// regex traps (rust-anything's `risks::uses_regex`): the language's Source.UsesRegex, false for
// a language without one.
func UsesRegex(lang core.Lang, source string) bool {
	src, ok := Sources.Lookup(lang)
	return ok && src.UsesRegex(source)
}

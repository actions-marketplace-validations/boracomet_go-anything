package gate

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang/c"
	"github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/recording"
)

// HeldOutCases is how many fresh inputs per function (and as many perturbed recorded ones) the
// held-out check tries when nothing says otherwise.
const HeldOutCases = 50

// kind is the type of a parameter as far as the held-out generator can model it. The language
// plugins write types in a TS-like dialect: `string`, `number`, `int`, `boolean`, `T[]`,
// `T | undefined`. Anything else (an object literal, `Record<string, T>`, a union of literals)
// is left as recorded, since changing it would be a different call.
type kind int

const (
	kindOther kind = iota
	kindString
	kindNumber
	kindInt
	kindBool
	kindArray
	kindUint // an unsigned 64-bit integer (`uint`): never negative
)

type paramType struct {
	kind kind
	elem *paramType
}

func parseType(s string) paramType {
	s = strings.TrimSpace(s)
	// `T | undefined`, `T | null`: the value is a T when present.
	if strings.Contains(s, "|") {
		var rest []string
		for _, part := range strings.Split(s, "|") {
			part = strings.TrimSpace(part)
			if part != "undefined" && part != "null" && part != "None" {
				rest = append(rest, part)
			}
		}
		if len(rest) != 1 {
			return paramType{}
		}
		s = rest[0]
	}
	s = strings.TrimPrefix(s, "readonly ")
	switch {
	case s == "string":
		return paramType{kind: kindString}
	case s == "number":
		return paramType{kind: kindNumber}
	case s == "int":
		return paramType{kind: kindInt}
	case s == "uint":
		return paramType{kind: kindUint}
	case s == "boolean":
		return paramType{kind: kindBool}
	case strings.HasSuffix(s, "[]"):
		e := parseType(strings.TrimSuffix(s, "[]"))
		if e.kind == kindOther {
			return paramType{}
		}
		return paramType{kind: kindArray, elem: &e}
	case strings.HasPrefix(s, "Array<") && strings.HasSuffix(s, ">"):
		e := parseType(s[len("Array<") : len(s)-1])
		if e.kind == kindOther {
			return paramType{}
		}
		return paramType{kind: kindArray, elem: &e}
	}
	return paramType{}
}

// gen draws values from a seeded generator.
type gen struct{ r *rand.Rand }

var stringPool = []string{"", "a", "hello world", "  padded  ", "UPPER lower", "ünïcödé ✓", "tab\there", "12345", "x-y_z", "line\nbreak", "a,b;c", "The quick brown fox"}

func (g *gen) value(t paramType) jsonv.Value {
	switch t.kind {
	case kindString:
		if g.r.IntN(3) == 0 {
			return jsonv.StringValue(stringPool[g.r.IntN(len(stringPool))])
		}
		n := g.r.IntN(48)
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(' ' + g.r.IntN(95))
		}
		return jsonv.StringValue(string(b))
	case kindInt:
		return jsonv.IntValue([]int64{0, 1, -1, 100, 90, 60, 7, 1000}[g.r.IntN(8)] + int64(g.r.IntN(41)-20))
	case kindUint:
		return jsonv.IntValue([]int64{0, 1, 100, 90, 60, 7, 1000}[g.r.IntN(7)] + int64(g.r.IntN(21)))
	case kindNumber:
		if g.r.IntN(2) == 0 {
			return jsonv.IntValue(int64(g.r.IntN(2001) - 1000))
		}
		v, err := jsonv.FloatValue(float64(g.r.IntN(200001)-100000) / 8)
		if err != nil {
			return jsonv.IntValue(0)
		}
		return v
	case kindBool:
		return jsonv.BoolValue(g.r.IntN(2) == 0)
	case kindArray:
		n := g.r.IntN(5)
		items := make([]jsonv.Value, n)
		for i := range items {
			items[i] = g.value(*t.elem)
		}
		return jsonv.ArrayValue(items...)
	}
	return jsonv.NullValue()
}

// below is a choice in [0, n), and 0 when n is 0 (rust-anything's `Pick::below`).
func (g *gen) below(n int) int { return g.r.IntN(max(n, 1)) }

// changeChar is the string with one character replaced by another, or "a" for an empty one
// (rust-anything's `change_char`): the length stays, and a character is never replaced by itself.
func (g *gen) changeChar(s string) string {
	rs := []rune(s)
	if len(rs) == 0 {
		return "a"
	}
	at := g.below(len(rs))
	old := rs[at]
	toggled := old
	if old >= 'a' && old <= 'z' {
		toggled = old - 'a' + 'A'
	} else if old >= 'A' && old <= 'Z' {
		toggled = old - 'A' + 'a'
	}
	var options []rune
	for _, c := range []rune{toggled, 'a', 'Z', '0', ' ', '-', '/', 'é'} {
		if c != old {
			options = append(options, c)
		}
	}
	rs[at] = options[g.below(len(options))]
	return string(rs)
}

// floatLiteral writes f so it reads back as a float (`-7.0`, not `-7`), as rust-anything writes
// an f64: a Python caller of a `float` parameter still gets a float.
func floatLiteral(f float64) (jsonv.Value, bool) {
	v, err := jsonv.FloatValue(f)
	if err != nil {
		return v, false
	}
	if lit := v.Literal(); !strings.ContainsAny(lit, ".eE") {
		v, err = jsonv.NumberLiteral(lit + ".0")
	}
	return v, err == nil
}

// perturb changes one thing in a recorded value (rust-anything's `perturb_value`): one character
// of a string, the sign of a number (zero becomes 1), a boolean, or one change to a list. ok is
// false for a value it cannot change without leaving the type (a structured value, a missing
// optional, an encoded NaN or undefined, a string for a number, an empty list).
func (g *gen) perturb(t paramType, v jsonv.Value) (jsonv.Value, bool) {
	switch t.kind {
	case kindString:
		if v.Kind() != jsonv.String {
			return v, false
		}
		return jsonv.StringValue(g.changeChar(v.Str())), true
	case kindInt:
		n, ok := v.Int()
		if !ok || n == math.MinInt64 {
			return v, false
		}
		if n == 0 {
			return jsonv.IntValue(1), true
		}
		return jsonv.IntValue(-n), true
	case kindNumber:
		f, ok := v.Float()
		if !ok {
			return v, false
		}
		if f == 0 {
			return floatLiteral(1)
		}
		return floatLiteral(-f)
	case kindUint:
		// One more: a sign change would leave the type.
		if n, ok := v.Int(); ok && v.Kind() == jsonv.Number && n >= 0 && n < math.MaxInt64 {
			return jsonv.IntValue(n + 1), true
		}
		return v, false
	case kindBool:
		if v.Kind() != jsonv.Bool {
			return v, false
		}
		return jsonv.BoolValue(!v.Bool()), true
	case kindArray:
		if v.Kind() != jsonv.Array {
			return v, false
		}
		return g.changeList(v.Items(), *t.elem)
	}
	return v, false
}

// changeList is one change to a list (rust-anything's `change_list`): two different items
// swapped, one removed, one added (a copy of another, so it has the list's type), or one
// perturbed. An empty list has nothing to swap, remove or copy.
func (g *gen) changeList(items []jsonv.Value, inner paramType) (jsonv.Value, bool) {
	for range 8 {
		out := append([]jsonv.Value{}, items...)
		changed := false
		switch g.below(4) {
		case 0:
			if len(items) >= 2 {
				i, j := g.below(len(items)), g.below(len(items))
				changed = i != j && normKey(items[i]) != normKey(items[j])
				if changed {
					out[i], out[j] = out[j], out[i]
				}
			}
		case 1:
			if len(items) > 0 {
				i := g.below(len(items))
				out = append(out[:i], out[i+1:]...)
				changed = true
			}
		case 2:
			if len(items) > 0 {
				c := items[g.below(len(items))]
				at := g.below(len(items) + 1)
				out = append(out[:at], append([]jsonv.Value{c}, out[at:]...)...)
				changed = true
			}
		case 3:
			if len(items) > 0 {
				i := g.below(len(items))
				if v, ok := g.perturb(inner, items[i]); ok {
					out[i] = v
					changed = true
				}
			}
		}
		if changed {
			return jsonv.ArrayValue(out...), true
		}
	}
	return jsonv.NullValue(), false
}

// perturbArgs is args with one argument changed, trying each from a random one on
// (rust-anything's `perturb_args`). A rest parameter, and a type with a string literal in it
// (`'fast' | 'safe'`, a template literal), which is a smaller set than `string`, are left alone.
func (g *gen) perturbArgs(args []jsonv.Value, params []core.Param) ([]jsonv.Value, bool) {
	start := g.below(len(args))
	for k := range args {
		i := (start + k) % len(args)
		if i >= len(params) || params[i].Rest || strings.ContainsAny(params[i].TSType, "'\"`") {
			continue
		}
		changed, ok := g.perturb(parseType(params[i].TSType), args[i])
		if !ok {
			continue
		}
		out := append([]jsonv.Value{}, args...)
		out[i] = changed
		return out, true
	}
	return nil, false
}

// normKey writes a value with numbers compared by value and object keys sorted, so the same
// value from two runtimes (`1` and `1.0`, keys in another order) is one key (rust-anything's
// `norm`).
func normKey(v jsonv.Value) string {
	var b strings.Builder
	writeNorm(&b, v)
	return b.String()
}

func writeNorm(b *strings.Builder, v jsonv.Value) {
	switch v.Kind() {
	case jsonv.Number:
		if f, ok := v.Float(); ok {
			b.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
			return
		}
		b.WriteString(v.Literal())
	case jsonv.Array:
		b.WriteByte('[')
		for i, item := range v.Items() {
			if i > 0 {
				b.WriteByte(',')
			}
			writeNorm(b, item)
		}
		b.WriteByte(']')
	case jsonv.Object:
		ms := append([]jsonv.Member{}, v.Members()...)
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].Key < ms[j].Key })
		b.WriteByte('{')
		for i, m := range ms {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonv.StringValue(m.Key).String())
			b.WriteByte(':')
			writeNorm(b, m.Value)
		}
		b.WriteByte('}')
	default:
		b.WriteString(v.String())
	}
}

// nonEmptyKwargs are a call's keyword arguments when it has some: `{}` is no keyword arguments.
func nonEmptyKwargs(c core.Case) *jsonv.Value {
	if c.Kwargs != nil && c.Kwargs.Kind() == jsonv.Object && len(c.Kwargs.Members()) > 0 {
		return c.Kwargs
	}
	return nil
}

// callKeyOf identifies a call by its function, its arguments and its non-empty keyword
// arguments, normalized (rust-anything's `case_id`), to leave out inputs the recording or an
// earlier draw already holds.
func callKeyOf(c core.Case) string {
	key := c.Fn + "|" + normKey(jsonv.ArrayValue(c.Args...))
	if kw := nonEmptyKwargs(c); kw != nil {
		key += "|" + normKey(*kw)
	}
	return key
}

// signatures are the declared parameters of each export with the types of its file in scope,
// to tell a call the signature allows from one it does not (rust-anything's `Signatures`).
type signatures map[string]signature

type signature struct {
	params []core.Param
	types  []recording.LocalType
	// ranges are, for a C function, the integers each parameter's C type holds (nil where the
	// type is not a narrow integer): a value outside it is not a value of that type.
	ranges []*intRange
}

// intRange is the values a C integer type holds.
type intRange struct{ min, max int64 }

// cRanges are the integer ranges of the parameters of each function of a C unit, in the
// manifest's order (a length that goes with a buffer is not a parameter there): `char` holds
// -128..127. The C driver casts an argument to its parameter's type, so a held-out value outside
// it would reach the original as another value (2147483648 as a `char` is 0) and the call would
// not be one the signature allows.
func cRanges(root, unit string) map[string][]*intRange {
	protos, _, err := c.UnitPrototypes(root, unit)
	if err != nil {
		return nil
	}
	out := map[string][]*intRange{}
	for _, p := range protos {
		var ranges []*intRange
		for _, q := range p.Params {
			if q.Kind == c.Len {
				continue
			}
			var r *intRange
			if s, ok := c.ScalarOf(q.Scalar); ok && (q.Kind == c.Scalar || q.Kind == c.Out) && s.Bits > 0 && s.Bits < 64 {
				if s.Signed {
					r = &intRange{-(int64(1) << (s.Bits - 1)), int64(1)<<(s.Bits-1) - 1}
				} else {
					r = &intRange{0, int64(1)<<s.Bits - 1}
				}
			}
			ranges = append(ranges, r)
		}
		out[p.Name] = ranges
	}
	return out
}

// fitsRanges: every argument with a C integer range is an integer inside it.
func fitsRanges(ranges []*intRange, args []jsonv.Value) bool {
	for i, r := range ranges {
		if r == nil || i >= len(args) {
			continue
		}
		n, ok := args[i].Int()
		if !ok || n < r.min || n > r.max {
			return false
		}
	}
	return true
}

// signaturesOf reads the types each export's file can name from `root`, the original's
// repository; with root "" no file is read, and a type the unit declares accepts anything.
func signaturesOf(m *core.Manifest, root string) signatures {
	byFile := map[string][]recording.LocalType{}
	out := signatures{}
	var ranges map[string][]*intRange
	if m.Language == core.LangC && root != "" {
		ranges = cRanges(root, m.Unit)
	}
	for _, e := range m.Exports {
		types, ok := byFile[e.File]
		if !ok && root != "" && m.Language == core.LangTS {
			if text, err := os.ReadFile(filepath.Join(root, e.File)); err == nil {
				for _, t := range ts.TypesInScope(root, e.File, string(text)) {
					types = append(types, recording.LocalType{Name: t.Name, Text: t.Text, Alias: t.Alias})
				}
			}
			byFile[e.File] = types
		}
		out[e.Name] = signature{e.Params, types, ranges[e.Name]}
	}
	return out
}

// allows: a call to `name` with `args` is within its signature; a function this does not know is
// not judged.
func (s signatures) allows(name string, args []jsonv.Value) bool {
	sig, ok := s[name]
	return !ok || fitsSignature(sig.params, args, sig.types) && fitsRanges(sig.ranges, args)
}

// allowsKwargs: each keyword argument of a call to `name` is within the parameter of the same
// name; a function or a name this does not know is not judged.
func (s signatures) allowsKwargs(name string, kwargs *jsonv.Value) bool {
	sig, ok := s[name]
	if !ok || kwargs == nil {
		return true
	}
	for _, m := range kwargs.Members() {
		for _, p := range sig.params {
			if p.Name == m.Key {
				if !fitsSignature([]core.Param{p}, []jsonv.Value{m.Value}, sig.types) {
					return false
				}
				break
			}
		}
	}
	return true
}

// heldOutInputs is heldOutInputsIn without the original's files: a parameter typed as a type the
// unit declares accepts anything.
func heldOutInputs(m *core.Manifest, cases []core.Case, n int, seed uint64) (inputs []core.Case, fresh, illTyped int) {
	return heldOutInputsIn(m, "", cases, n, seed)
}

// heldOutInputsIn makes the inputs the recording does not hold: per function, `n` fresh ones
// drawn from the parameter types, then up to `n` made by changing one thing in a recorded call.
// It returns them with the fresh ones first, and how many are fresh. A call outside the declared
// types (with the types the unit declares, read from `root`, the original's repository) is not
// an input the port owes an answer to: a fresh one is counted in illTyped and left out, and a
// recorded one is not perturbed.
func heldOutInputsIn(m *core.Manifest, root string, cases []core.Case, n int, seed uint64) (inputs []core.Case, fresh, illTyped int) {
	sigs := signaturesOf(m, root)
	have := map[string]bool{}
	for _, c := range cases {
		have[callKeyOf(c)] = true
	}
	for _, e := range m.Exports {
		if len(e.Params) == 0 {
			continue
		}
		// Fresh: the generator `record` uses (the traps, the extreme ints and floats, the strings
		// that behave differently once ported), drawn with a salt taken from the seed so no draw is
		// the recorded one.
		for i, args := range recording.Generate(e.Params, e.Name, n, splitmix(seed)|0x100) {
			recording.ShapeArgs(m.Language, i, e.Params, args)
			// A call outside the signature (a string for a literal union, a non-array for an
			// array) is not an input the port owes an answer to.
			if !sigs.allows(e.Name, args) {
				illTyped++
				continue
			}
			c := core.Case{Fn: e.Name, Args: []jsonv.Value{}}
			var kw []jsonv.Member
			for i, p := range e.Params {
				if i >= len(args) {
					break
				}
				if p.KeywordOnly {
					kw = append(kw, jsonv.Member{Key: p.Name, Value: args[i]})
				} else {
					c.Args = append(c.Args, args[i])
				}
			}
			if kw != nil {
				v := jsonv.ObjectValue(kw...)
				c.Kwargs = &v
			}
			if have[callKeyOf(c)] {
				continue
			}
			have[callKeyOf(c)] = true
			inputs = append(inputs, c)
			fresh++
		}
	}
	return append(inputs, perturbedInputs(m, sigs, cases, n, seed, have)...), fresh, illTyped
}

// perturbedInputs are up to `n` new calls of each function, each a recorded call with one
// positional argument changed, or a keyword argument when no positional one can change; the
// other bindings are kept as recorded (rust-anything's `perturbed_cases`). A recorded call with
// no argument, or outside its signature, is not changed. Calls in `have` are left out, and the
// ones made are added to it.
func perturbedInputs(m *core.Manifest, sigs signatures, cases []core.Case, n int, seed uint64, have map[string]bool) []core.Case {
	g := &gen{r: rand.New(rand.NewPCG(splitmix(seed^0x005EED0FC0DE), 1))}
	var out []core.Case
	for _, e := range m.Exports {
		var calls []core.Case
		for _, c := range cases {
			kw := nonEmptyKwargs(c)
			if c.Fn == e.Name && (len(c.Args) > 0 || kw != nil) && sigs.allows(e.Name, c.Args) && sigs.allowsKwargs(e.Name, kw) {
				calls = append(calls, c)
			}
		}
		if len(calls) == 0 {
			continue
		}
		made := 0
		for range n * 8 {
			if made == n {
				break
			}
			base := calls[g.below(len(calls))]
			args := append([]jsonv.Value{}, base.Args...)
			var kwargs []jsonv.Member
			if kw := nonEmptyKwargs(base); kw != nil {
				kwargs = append(kwargs, kw.Members()...)
			}
			if changed, ok := g.perturbArgs(args, e.Params); ok {
				args = changed
			} else {
				// No positional argument can change: change one named binding, keep the others.
				var params []core.Param
				var at []int
				var values []jsonv.Value
				for _, p := range e.Params {
					for i := len(kwargs) - 1; i >= 0; i-- {
						if kwargs[i].Key == p.Name {
							params = append(params, p)
							at = append(at, i)
							values = append(values, kwargs[i].Value)
							break
						}
					}
				}
				changed, ok := g.perturbArgs(values, params)
				if !ok {
					continue
				}
				for k, i := range at {
					kwargs[i].Value = changed[k]
				}
			}
			// A perturbation keeps the dialect type, but a C integer can leave its C type
			// (-128 for a `char` becomes 128): that is not a call the signature allows.
			if !fitsRanges(sigs[e.Name].ranges, args) {
				continue
			}
			c := core.Case{Fn: e.Name, Args: args}
			if kwargs != nil {
				v := jsonv.ObjectValue(kwargs...)
				c.Kwargs = &v
			}
			if key := callKeyOf(c); !have[key] {
				have[key] = true
				out = append(out, c)
				made++
			}
		}
	}
	return out
}

// fitsSignature: every argument is a value of its parameter's declared type, with the types the
// unit declares in scope (rust-anything's `call_conforms`). A rest parameter and arguments beyond
// the declared ones are not judged; an optional parameter also takes null and undefined.
func fitsSignature(params []core.Param, args []jsonv.Value, types []recording.LocalType) bool {
	for i, a := range args {
		if i >= len(params) || params[i].Rest {
			continue
		}
		if params[i].Optional && (a.Kind() == jsonv.Null || isMarker(a, "$undefined")) {
			continue
		}
		if !fitsShape(recording.ParseShape(params[i].TSType), a, types, 0) {
			return false
		}
	}
	return true
}

func isMarker(v jsonv.Value, key string) bool {
	if v.Kind() != jsonv.Object {
		return false
	}
	m := v.Members()
	return len(m) == 1 && m[0].Key == key
}

// isAnyMarker: v is one of the record codec's markers (`{"$undefined": true}`, `{"$num": "NaN"}`,
// `{"$utf16": [..]}`), an object of one key that starts with `$`.
func isAnyMarker(v jsonv.Value) bool {
	m := v.Members()
	return v.Kind() == jsonv.Object && len(m) == 1 && strings.HasPrefix(m[0].Key, "$")
}

// fitsShape: v is a value of the type `s`, as far as the type says (rust-anything's `conforms`).
// A type this does not model (`unknown`, a library type, a name not in scope) accepts anything;
// deeper than a few levels nothing is judged.
func fitsShape(s recording.Shape, v jsonv.Value, types []recording.LocalType, depth int) bool {
	if depth > 8 {
		return true
	}
	next := depth + 1
	undefined := isMarker(v, "$undefined")
	switch s.Kind {
	case recording.ShAny, recording.ShBytes, recording.ShPath:
		return true
	case recording.ShUnion:
		if len(s.Items) == 0 {
			return true
		}
		for _, item := range s.Items {
			if fitsShape(item, v, types, next) {
				return true
			}
		}
		return false
	case recording.ShRef:
		r := recording.ResolveShapeIn(s.Str, s.Items, types)
		return r.Kind == recording.ShAny || fitsShape(r, v, types, next)
	case recording.ShUndefined:
		return undefined
	case recording.ShNull:
		return v.Kind() == jsonv.Null
	}
	if undefined {
		return false
	}
	switch s.Kind {
	case recording.ShStr:
		return v.Kind() == jsonv.String || isMarker(v, "$utf16")
	case recording.ShNum:
		return v.Kind() == jsonv.Number || isMarker(v, "$num") || isMarker(v, "$float")
	case recording.ShInt:
		return v.Kind() == jsonv.Number || isMarker(v, "$int") || isMarker(v, "$num")
	case recording.ShBool:
		return v.Kind() == jsonv.Bool
	case recording.ShLitStr:
		return v.Kind() == jsonv.String && v.Str() == s.Str
	case recording.ShLitBool:
		return v.Kind() == jsonv.Bool && v.Bool() == s.Bool
	case recording.ShLitNum:
		f, ok := v.Float()
		return ok && f == s.Num
	case recording.ShArray:
		if v.Kind() != jsonv.Array {
			return false
		}
		for _, item := range v.Items() {
			if !fitsShape(*s.Elem, item, types, next) {
				return false
			}
		}
		return true
	case recording.ShTuple:
		if v.Kind() != jsonv.Array {
			return false
		}
		for i, item := range v.Items() {
			if i < len(s.Items) && !fitsShape(s.Items[i], item, types, next) {
				return false
			}
		}
		return true
	case recording.ShObject:
		if v.Kind() != jsonv.Object || isAnyMarker(v) {
			return false
		}
		absent := jsonv.ObjectValue(jsonv.Member{Key: "$undefined", Value: jsonv.BoolValue(true)})
		for _, p := range s.Props {
			if x, ok := v.Get(p.Name); ok {
				if !fitsShape(p.Shape, x, types, next) {
					return false
				}
			} else if !p.Optional && !fitsShape(p.Shape, absent, types, next) {
				return false
			}
		}
		if s.Index != nil {
			for _, m := range v.Members() {
				named := false
				for _, p := range s.Props {
					named = named || p.Name == m.Key
				}
				if !named && !fitsShape(*s.Index, m.Value, types, next) {
					return false
				}
			}
		}
		return true
	}
	return true
}

// splitmix is SplitMix64, to turn a seed into a salt.
func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func showCall(c core.Case) string {
	if c.IsScenario() {
		return fmt.Sprintf("%s%s", c.Class, jsonv.ArrayValue(jsonv.ArrayValue(c.Ctor...), jsonv.ArrayValue(c.Calls...)))
	}
	parts := make([]string, len(c.Args))
	for i, a := range c.Args {
		parts[i] = a.String()
	}
	return fmt.Sprintf("%s(%s)", c.Fn, strings.Join(parts, ", "))
}

// heldOutCheck: inputs the recording does not hold, run through the original and the port with
// a seed taken from the clock (printed, not saved). `diff` replays recorded cases, which a port
// can match by memorising them; this is what it cannot. The known-diffs.jsonl entries that
// explained one of the inputs are returned, so `known diffs` does not call them stale.
func heldOutCheck(ctx context.Context, h core.Harness, harnessErr error, moduleDir string, m *core.Manifest, cases []core.Case, opts Options, notes *[]string) (Check, []string) {
	const name = "held-out"
	if opts.HeldOutCases == 0 {
		*notes = append(*notes, "held-out check off with --held-out-cases 0: only the recorded cases were checked")
		return pass(name, "off (--held-out-cases 0): only the recorded cases were checked, and a port that matches them but not other inputs passes"), nil
	}
	seed := uint64(time.Now().UnixNano())
	if opts.HeldOutSeed != nil {
		seed = *opts.HeldOutSeed
	}
	if harnessErr != nil {
		return Check{Name: name, Status: Fail, Detail: harnessMissing("no input outside the recording was tried", harnessErr), Fix: harnessFix}, nil
	}
	root, _ := m.OriginalRoot(moduleDir)
	inputs, fresh, illTyped := heldOutInputsIn(m, root, cases, opts.HeldOutCases, seed)
	started := time.Now()
	// Each TS/JS and Python class explored again with values drawn from the seed, the runs the
	// recording does not hold put after the fresh inputs (rust-anything's `add_explored`).
	explored := 0
	if x, ok := h.(explorer); ok && harnessErr == nil {
		more, err := x.ExploredInputs(ctx, moduleDir, splitmix(seed)|0x100, explore.DefaultBounds(), opts.NodeArgs)
		if err != nil {
			return Check{Name: name, Status: Fail, Detail: fmt.Sprintf("exploring the classes' states again with values from the seed failed (seed %d): %s", seed, lastLines(err.Error(), 15))}, nil
		}
		held := map[string]bool{}
		for _, c := range cases {
			if c.IsScenario() {
				held[explore.ScenarioKey(c)] = true
			}
		}
		var add []core.Case
		for _, c := range more {
			if k := explore.ScenarioKey(c); !held[k] {
				held[k] = true
				add = append(add, c)
			}
		}
		explored = len(add)
		inputs = append(append(append([]core.Case{}, inputs[:fresh]...), add...), inputs[fresh:]...)
	}
	secs := func() float64 { return time.Since(started).Seconds() }
	if len(inputs) == 0 {
		return pass(name, fmt.Sprintf("nothing new to try (%.1fs): every input it generated is already in the recording, so only the recorded cases were checked", secs())), nil
	}
	// The run on these inputs is stopped after twelve case timeouts' worth of time, so a port that
	// loops on an input fails the check instead of hanging gate.
	limit := heldOutLimit()
	rctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	rep, err := h.Replay(rctx, moduleDir, inputs, core.DiffOptions{KnownDiffs: true, NodeArgs: opts.NodeArgs})
	if err != nil && ctx.Err() == nil && rctx.Err() != nil {
		return Check{Name: name, Status: Fail,
			Detail: fmt.Sprintf("the run on %s the recording does not hold was stopped after %s (twelve case timeouts): a port or an original that loops on an input fails the check instead of hanging gate (seed %d)", count(len(inputs), "input"), limit.Round(time.Millisecond), seed),
			Fix:    fmt.Sprintf("find the input that never returns, with `%s gate %s --held-out-seed %d --held-out-cases %d`; %s (seconds) sets the time one case may take", core.Name, moduleDir, seed, opts.HeldOutCases, "GO_ANYTHING_CASE_TIMEOUT")}, nil
	}
	if err != nil {
		if errors.Is(err, core.ErrNotImplemented) {
			return Check{Name: name, Status: Fail, Detail: harnessMissing("no input outside the recording was tried", err), Fix: harnessFix}, nil
		}
		return Check{Name: name, Status: Fail, Detail: fmt.Sprintf("%s (%.1fs)", lastLines(err.Error(), 15), secs())}, nil
	}
	// Inputs the original could not answer (a timeout, an exit, a missing function) are left out
	// of the comparison by the harness: say how many, and never pass on none.
	leftOut := ""
	if illTyped > 0 {
		leftOut = fmt.Sprintf("; %s outside the declared parameter types left out", count(illTyped, "generated input"))
	}
	if left := len(inputs) - rep.Total; left > 0 && rep.Total > 0 {
		leftOut += fmt.Sprintf("; %s of the original's answers could not be recorded (timed out, ended the process or lacks the function) and %s left out", count(left, "input"), plural(left, "was", "were"))
	}
	if rep.Total == 0 {
		return Check{Name: name, Status: Fail,
			Detail: fmt.Sprintf("%s generated, and none could be recorded (the original timed out, ended the run or lacks the function on each): nothing was compared, so this is not a pass (seed %d, %.1fs)",
				count(len(inputs), "input"), seed, secs()),
			Fix: fmt.Sprintf("raise %s (seconds), or check that the original runs; replay this draw with `%s gate %s --held-out-seed %d --held-out-cases %d`", "GO_ANYTHING_CASE_TIMEOUT", core.Name, moduleDir, seed, opts.HeldOutCases)}, nil
	}
	used := usedKnown(moduleDir, rep.StaleKnown)
	perturbed := len(inputs) - fresh - explored
	freshFailed, exploredFailed, perturbedFailed := 0, 0, 0
	for _, mm := range rep.Mismatches {
		switch {
		case mm.Index < fresh:
			freshFailed++
		case mm.Index < fresh+explored:
			exploredFailed++
		default:
			perturbedFailed++
		}
	}
	kinds := fmt.Sprintf("%d fresh and %d perturbed", fresh, perturbed)
	failedKinds := fmt.Sprintf("%d of %d fresh and %d of %d perturbed", freshFailed, fresh, perturbedFailed, perturbed)
	if explored > 0 {
		kinds = fmt.Sprintf("%d fresh, %d explored and %d perturbed", fresh, explored, perturbed)
		failedKinds = fmt.Sprintf("%d of %d fresh, %d of %d explored and %d of %d perturbed", freshFailed, fresh, exploredFailed, explored, perturbedFailed, perturbed)
	}
	explained := ""
	if rep.Known > 0 {
		explained = fmt.Sprintf(", %d accepted as known differences in %s", rep.Known, core.KnownDiffsFile)
	}
	if len(rep.Mismatches) == 0 && rep.Matched+rep.Known == rep.Total {
		if rep.Known == 0 {
			return pass(name, fmt.Sprintf("%s inputs match the original (seed %d, %.1fs)%s", kinds, seed, secs(), leftOut)), used
		}
		return pass(name, fmt.Sprintf("%s inputs, %d match the original%s (seed %d, %.1fs)%s", kinds, rep.Matched, explained, seed, secs(), leftOut)), used
	}
	// The failing input with the shortest arguments first.
	ms := append([]core.Mismatch(nil), rep.Mismatches...)
	sort.SliceStable(ms, func(i, j int) bool {
		return len(showCall(inputs[min(ms[i].Index, len(inputs)-1)])) < len(showCall(inputs[min(ms[j].Index, len(inputs)-1)]))
	})
	failed := len(ms)
	first := ""
	if len(ms) > 0 {
		first = showCall(inputs[min(ms[0].Index, len(inputs)-1)]) + ": " + ms[0].Detail
	}
	detail := fmt.Sprintf("%d of %d inputs the recording does not hold differ from the original; shortest: %s\n%s inputs differ%s (seed %d, %.1fs)%s",
		failed, rep.Total, first, failedKinds, explained, seed, secs(), leftOut)
	for _, mm := range ms[min(1, len(ms)):min(5, len(ms))] {
		detail += "\nalso: " + showCall(inputs[min(mm.Index, len(inputs)-1)]) + ": " + mm.Detail
	}
	node := ""
	for _, a := range opts.NodeArgs {
		node += " --node-arg=" + shellQuote(a)
	}
	return Check{Name: name, Status: Fail, Detail: detail,
		Fix: fmt.Sprintf("make the port compute what the original computes: it matches the recorded cases and not these inputs, which are drawn again on every gate. Replay this draw with `%s gate %s --held-out-seed %d --held-out-cases %d%s`; `%s fuzz %s --cases %d --keep%s` adds fresh failures to the recording",
			core.Name, moduleDir, seed, opts.HeldOutCases, node, core.Name, moduleDir, opts.HeldOutCases, node)}, used
}

// explorer is a harness that explores each class again with values drawn from a seed
// (internal/harness's ExploredInputs): the held-out check adds those runs when it has one.
type explorer interface {
	ExploredInputs(ctx context.Context, moduleDir string, seed uint64, b explore.Bounds, nodeArgs []string) ([]core.Case, error)
}

// heldOutLimit is how long the replay of the held-out inputs may take: twelve case timeouts, which
// are 10 seconds each unless GO_ANYTHING_CASE_TIMEOUT says another number of seconds.
func heldOutLimit() time.Duration {
	per := 10 * time.Second
	if s, err := strconv.ParseFloat(os.Getenv("GO_ANYTHING_CASE_TIMEOUT"), 64); err == nil && s > 0 {
		per = time.Duration(s * float64(time.Second))
	}
	return 12 * per
}

// usedKnown are the labels of the known-diffs.jsonl entries that explained a held-out input: the
// entries Replay did not report as stale.
func usedKnown(moduleDir string, stale []string) []string {
	entries, err := knownDiffs(moduleDir)
	if err != nil {
		return nil
	}
	isStale := map[string]bool{}
	for _, l := range stale {
		isStale[l] = true
	}
	var used []string
	for _, e := range entries {
		if l := recording.EntryLabel(e); !isStale[l] {
			used = append(used, l)
		}
	}
	return used
}

func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./=:@,+") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

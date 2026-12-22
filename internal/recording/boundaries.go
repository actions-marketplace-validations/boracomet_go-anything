package recording

import (
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/boundaries"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang/c"
)

// The inputs at the edges of what the original compares with (internal/boundaries): the constant
// and its two neighbours for a number, the compared string for a string. They come after every
// input the generators make, so the ported generators keep their values.

const (
	// maxBoundaryInputs is how many inputs one function gets from its boundaries.
	maxBoundaryInputs = 200
	// boundaryBases is how many argument lists each value is put into when a function has more
	// than one parameter: another argument can hide the comparison.
	boundaryBases = 3
)

// IntRange is the values a C integer type holds.
type IntRange struct{ Min, Max int64 }

// CRanges are the integer ranges of the parameters of each function of a C unit, in the
// manifest's order (a length that goes with a buffer is not a parameter there): `char` holds
// -128..127, nil is a type that is not a narrow integer. The C driver casts an argument to its
// parameter's type, so a value outside it would reach the original as another value (2147483648
// as a `char` is 0).
func CRanges(root, unit string) map[string][]*IntRange {
	protos, _, err := c.UnitPrototypes(root, unit)
	if err != nil {
		return nil
	}
	out := map[string][]*IntRange{}
	for _, p := range protos {
		var ranges []*IntRange
		for _, q := range p.Params {
			if q.Kind == c.Len {
				continue
			}
			var r *IntRange
			if s, ok := c.ScalarOf(q.Scalar); ok && (q.Kind == c.Scalar || q.Kind == c.Out) && s.Bits > 0 && s.Bits < 64 {
				if s.Signed {
					r = &IntRange{-(int64(1) << (s.Bits - 1)), int64(1)<<(s.Bits-1) - 1}
				} else {
					r = &IntRange{0, int64(1)<<s.Bits - 1}
				}
			}
			ranges = append(ranges, r)
		}
		out[p.Name] = ranges
	}
	return out
}

// Boundaries are the constants each export of a unit compares with.
type Boundaries struct {
	Functions map[string]boundaries.Function
	ranges    map[string][]*IntRange
	lang      core.Lang
}

// FindBoundaries scans the files of the unit's exports. A file that cannot be read or parsed has
// none.
func FindBoundaries(m *core.Manifest, root string) *Boundaries {
	b := &Boundaries{Functions: map[string]boundaries.Function{}, lang: m.Language}
	byFile := map[string][]core.Export{}
	for _, e := range m.Exports {
		byFile[e.File] = append(byFile[e.File], e)
	}
	for file, exports := range byFile {
		path := filepath.Join(root, filepath.FromSlash(file))
		g, ok := Grammar(path)
		if !ok {
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		found, err := boundaries.Scan(m.Language, g, text, exports)
		if err != nil {
			continue
		}
		for name, f := range found {
			b.Functions[name] = f
		}
	}
	if m.Language == core.LangC {
		b.ranges = CRanges(root, m.Unit)
	}
	return b
}

// boundaryValues are the values a parameter of type t takes around c: the constant first (when
// the type holds it), then the neighbours. direct is false for a constant whose other side is not
// the parameter itself, which an untyped parameter then does not get.
func boundaryValues(t codegen.Type, p core.Param, c boundaries.Constant, r *IntRange, direct bool) (exact *jsonv.Value, near []jsonv.Value) {
	if t.Kind == codegen.Opt {
		return boundaryValues(*t.Elem, p, c, r, direct)
	}
	untyped := false
	switch strings.TrimSpace(p.TSType) {
	case "any", "unknown":
		untyped = direct
	}
	if c.IsString() {
		if t.Kind != codegen.Str && !untyped {
			return nil, nil
		}
		v := jsonv.StringValue(c.Text)
		return &v, nil
	}
	if c.CodePoint {
		n, ok := c.Rune()
		if t.Kind != codegen.Str && !untyped || !ok {
			return nil, nil
		}
		for _, r := range []rune{n - 1, n + 1} {
			if r >= 0 && utf8.ValidRune(r) {
				near = append(near, jsonv.StringValue(string(r)))
			}
		}
		v := jsonv.StringValue(string(n))
		return &v, near
	}
	if c.Length {
		if t.Kind != codegen.Str {
			return nil, nil
		}
		n := int(c.Number.Num().Int64())
		text := func(n int) jsonv.Value { return jsonv.StringValue(strings.Repeat("a", n)) }
		v := text(n)
		if n > 0 {
			near = append(near, text(n-1))
		}
		return &v, append(near, text(n+1))
	}
	whole := t.Kind == codegen.Int || t.Kind == codegen.Uint || t.Kind == codegen.Big
	if !whole && t.Kind != codegen.Float && !untyped {
		return nil, nil
	}
	make := func(x *big.Rat) *jsonv.Value {
		if !whole && !(untyped && x.IsInt()) {
			f, _ := x.Float64()
			if math.IsInf(f, 0) {
				return nil
			}
			v := num(f)
			return &v
		}
		if t.Kind == codegen.Big && x.IsInt() && !x.Num().IsInt64() {
			v := marker("$int", jsonv.StringValue(x.Num().String()))
			return &v
		}
		if !x.IsInt() || t.Kind == codegen.Uint && (x.Sign() < 0 || !x.Num().IsUint64()) || t.Kind != codegen.Uint && !x.Num().IsInt64() {
			return nil
		}
		if r != nil && (x.Num().Int64() < r.Min || x.Num().Int64() > r.Max) {
			return nil
		}
		v, err := jsonv.NumberLiteral(x.Num().String())
		if err != nil {
			return nil
		}
		return &v
	}
	low, high := new(big.Rat).Sub(c.Number, c.Step), new(big.Rat).Add(c.Number, c.Step)
	if whole && !c.Number.IsInt() {
		// The integers on both sides of 2.5.
		floor := new(big.Int).Div(c.Number.Num(), c.Number.Denom())
		low = new(big.Rat).SetInt(floor)
		high = new(big.Rat).SetInt(floor.Add(floor, big.NewInt(1)))
	}
	if whole && t.Kind == codegen.Int {
		// A neighbour across the end of int32 does not fit the int of Java, C# and the like.
		switch {
		case low.IsInt() && c.Number.Cmp(big.NewRat(math.MinInt32, 1)) == 0:
			low = c.Number
		case high.IsInt() && c.Number.Cmp(big.NewRat(math.MaxInt32, 1)) == 0:
			high = c.Number
		}
	}
	exact = make(c.Number)
	for _, x := range []*big.Rat{low, high} {
		if v := make(x); v != nil && x.Cmp(c.Number) != 0 {
			near = append(near, *v)
		}
	}
	return exact, near
}

// fieldValues are boundaryValues for a field of an object argument, by the kind of value the
// field holds in base: the declared shape of the object is not known here.
func fieldValues(now jsonv.Value, c boundaries.Constant) (*jsonv.Value, []jsonv.Value) {
	var t codegen.Type
	switch {
	case now.Kind() == jsonv.String && (c.IsString() || c.Length || c.CodePoint):
		t.Kind = codegen.Str
	case now.Kind() == jsonv.Number && !c.IsString() && !c.Length && !c.CodePoint:
		t.Kind = codegen.Float
		if !strings.ContainsAny(now.Literal(), ".eE") {
			t.Kind = codegen.Int
		}
	default:
		return nil, nil
	}
	return boundaryValues(t, core.Param{}, c, nil, true)
}

// setField is the object v with a field it has changed.
func setField(v jsonv.Value, name string, to jsonv.Value) jsonv.Value {
	members := append([]jsonv.Member{}, v.Members()...)
	if _, instance := v.Get("$object"); instance {
		if attrs, ok := v.Get("attrs"); ok {
			name, to = "attrs", setField(attrs, name, to)
		}
	}
	for i := range members {
		if members[i].Key == name {
			members[i].Value = to
		}
	}
	return jsonv.ObjectValue(members...)
}

func (b *Boundaries) rangeOf(fn string, i int) *IntRange {
	if r := b.ranges[fn]; i < len(r) {
		return r[i]
	}
	return nil
}

// Args are up to limit argument lists for f at its boundaries, made from bases (argument lists
// that fit f): every constant itself first, then its neighbours. A constant compared with a
// parameter goes into that parameter, any other one into each parameter of its type.
func (b *Boundaries) Args(f core.Export, bases [][]jsonv.Value, limit int) [][]jsonv.Value {
	found := b.Functions[f.Name].Constants
	if len(found) == 0 || len(bases) == 0 {
		return nil
	}
	var exact, near [][]jsonv.Value
	put := func(into *[][]jsonv.Value, base []jsonv.Value, i int, v jsonv.Value) {
		args := append([]jsonv.Value(nil), base...)
		for len(args) <= i { // optional arguments this call leaves out
			args = append(args, undefinedValue())
		}
		args[i] = v
		*into = append(*into, args)
	}
	most := boundaryBases
	if len(f.Params) == 1 {
		most = 1
	}
	for _, c := range found {
		for i, p := range f.Params {
			if p.Rest || c.Param != "" && c.Param != p.Name {
				continue
			}
			t := paramType(p)
			used := 0
			for _, base := range bases {
				if used == most {
					break
				}
				var v *jsonv.Value
				var around []jsonv.Value
				wrap := func(v jsonv.Value) jsonv.Value { return v }
				if c.Field != "" {
					if i >= len(base) {
						continue
					}
					now, ok := boundaries.FieldOf(base[i], c.Field)
					if !ok {
						continue
					}
					v, around = fieldValues(now, c)
					wrap = func(v jsonv.Value) jsonv.Value { return setField(base[i], c.Field, v) }
				} else {
					v, around = boundaryValues(t, p, c, b.rangeOf(f.Name, i), c.Param != "")
				}
				if v == nil && len(around) == 0 {
					continue
				}
				used++
				if v != nil {
					put(&exact, base, i, wrap(*v))
				}
				for _, x := range around {
					put(&near, base, i, wrap(x))
				}
			}
		}
	}
	// One constant's neighbour can be another constant: the first place keeps it.
	var out [][]jsonv.Value
	seen := map[string]bool{}
	for _, args := range append(exact, near...) {
		if key := jsonv.ArrayValue(args...).String(); !seen[key] && len(out) < limit {
			seen[key] = true
			out = append(out, args)
		}
	}
	return out
}

// Fresh are up to limit inputs of f at its boundaries for `fuzz` and gate's held-out check, made
// from recorded calls that returned a value and from fresh argument lists.
func (b *Boundaries) Fresh(f core.Export, recorded []core.Case, fresh [][]jsonv.Value, limit int) [][]jsonv.Value {
	var bases [][]jsonv.Value
	for _, c := range recorded {
		if c.Fn != f.Name || c.OK == nil {
			continue
		}
		if args, ok := joined(b.lang, f.Params, c.Args, c.Kwargs); ok && len(args) > 0 {
			if bases = append(bases, args); len(bases) == boundaryBases-1 {
				break
			}
		}
	}
	return b.Args(f, append(bases, fresh...), limit)
}

// Untested is a constant compared with a parameter that no recorded case hits exactly.
type Untested struct {
	Fn      string `json:"function"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Param   string `json:"parameter"`
	Subject string `json:"subject"`
	Value   string `json:"value"`
	// Key names the constant in recorded-from.json: function, subject and value.
	Key string `json:"-"`
	// Direct is true when the parameter itself is compared, which any recording can hit; false
	// for a field of it.
	Direct bool `json:"-"`
}

// String is `deliveryFee: cents = 7350 (fees.ts:3)`.
func (u Untested) String() string { return u.Key + " (" + u.File + ":" + strconv.Itoa(u.Line) + ")" }

// Untested are the constants no case hits, in the order of the exports, and how many constants
// there are to hit. A constant the parameter's type cannot hold is not one of them.
func (b *Boundaries) Untested(m *core.Manifest, cases []core.Case) (missed []Untested, total int) {
	byFn := map[string][]core.Case{}
	for _, c := range cases {
		byFn[c.Fn] = append(byFn[c.Fn], c)
	}
	for _, f := range m.Exports {
		for _, c := range b.Functions[f.Name].Constants {
			at := -1
			for i, p := range f.Params {
				if c.Param != "" && p.Name == c.Param && !p.Rest {
					at = i
				}
			}
			if at < 0 {
				continue
			}
			if c.Field == "" {
				if v, _ := boundaryValues(paramType(f.Params[at]), f.Params[at], c, b.rangeOf(f.Name, at), true); v == nil {
					continue
				}
			}
			total++
			hit := false
			for _, k := range byFn[f.Name] {
				if at < len(k.Args) && !f.Params[at].KeywordOnly && c.HitBy(k.Args[at]) {
					hit = true
					break
				}
				if k.Kwargs != nil {
					if v, ok := k.Kwargs.Get(c.Param); ok && c.HitBy(v) {
						hit = true
						break
					}
				}
			}
			if !hit {
				missed = append(missed, Untested{Fn: f.Name, File: f.File, Line: c.Line, Param: c.Param, Subject: c.Subject(), Value: c.Value(),
					Key: f.Name + ": " + c.Key(), Direct: c.Field == ""})
			}
		}
	}
	return missed, total
}

// Dropped counts the constants left out because their function compares with too many.
func (b *Boundaries) Dropped() int {
	n := 0
	for _, f := range b.Functions {
		n += f.Dropped
	}
	return n
}

// BoundaryNote is recorded-from.json's "boundaries": that `record` tried the constants the
// original compares with, absent in a recording made before it did.
type BoundaryNote struct {
	// Scan is boundaries.Version when it recorded.
	Scan   int `json:"scan"`
	Inputs int `json:"inputs"`
	// LeftOut are the constants no recorded case hits although record generated inputs: the
	// original could not be recorded there, or no argument of that shape was generated.
	LeftOut []string `json:"left_out,omitempty"`
}

package shrink

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

const (
	// maxCandidates and maxBytes bound what one input proposes at once.
	maxCandidates = 2048
	maxBytes      = 32 << 20
	// maxOffsets is how many places of one size are tried in a long text or list.
	maxOffsets = 64
	// steps are the cuts tried between nothing and the whole value.
	steps = 16
)

// candidates are smaller inputs, the smallest first.
type candidates struct {
	cases []jsonv.Value
	// truncated: there were more smaller inputs than are proposed at once.
	truncated bool
}

// step is a key or an index on the way to a value inside an input.
type step struct {
	key   string
	index int // when key is ""
}

func key(k string) step { return step{key: k} }
func at(i int) step     { return step{index: i} }

// lookup is the value at path inside v.
func lookup(v jsonv.Value, path []step) (jsonv.Value, bool) {
	for _, s := range path {
		if s.key != "" {
			inner, ok := v.Get(s.key)
			if !ok {
				return jsonv.Value{}, false
			}
			v = inner
			continue
		}
		if s.index >= len(v.Items()) {
			return jsonv.Value{}, false
		}
		v = v.Items()[s.index]
	}
	return v, true
}

// replaced is v with the value at path changed; everything else is shared with v.
func replaced(v jsonv.Value, path []step, to jsonv.Value) jsonv.Value {
	if len(path) == 0 {
		return to
	}
	s := path[0]
	if s.key != "" {
		members := slices.Clone(v.Members())
		for i := range members {
			if members[i].Key == s.key {
				members[i].Value = replaced(members[i].Value, path[1:], to)
			}
		}
		return jsonv.ObjectValue(members...)
	}
	got := slices.Clone(v.Items())
	if s.index < len(got) {
		got[s.index] = replaced(got[s.index], path[1:], to)
	}
	return jsonv.ArrayValue(got...)
}

func extend(path []step, more ...step) []step {
	return append(slices.Clone(path), more...)
}

func undefined() jsonv.Value {
	return jsonv.ObjectValue(jsonv.Member{Key: "$undefined", Value: jsonv.BoolValue(true)})
}

// slot is an argument of an input, with the parameter it is for.
type slot struct {
	at    []step
	param core.Param
	types []recording.LocalType
	// listed are the only values the argument takes, when its type lists them (`1 | 2 | 5`).
	listed []jsonv.Value
}

// takes: value is one the slot's parameter allows.
func (s *slot) takes(value jsonv.Value) bool {
	one := s.param
	one.Rest = false
	if s.param.Rest && recording.ParseShape(one.TSType).Kind == recording.ShArray {
		value = jsonv.ArrayValue(value)
	}
	return recording.Fits([]core.Param{one}, []jsonv.Value{value}, s.types)
}

// listedValues are the values of a type that is a union of numbers. A smaller number would leave
// the type, and the numbers in it are not near each other.
func listedValues(p core.Param) []jsonv.Value {
	shape := recording.ParseShape(p.TSType)
	if shape.Kind != recording.ShUnion {
		return nil
	}
	var out []jsonv.Value
	for _, s := range shape.Items {
		if s.Kind != recording.ShLitNum {
			return nil
		}
		v, err := jsonv.FloatValue(s.Num)
		if err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// candidates are the smaller inputs one change away from input, each within its signature. The
// error says why there can be none.
func (s *Signatures) candidates(input jsonv.Value) (candidates, error) {
	if s.m.Language != core.LangTS && s.m.Language != core.LangPython {
		return candidates{}, fmt.Errorf("inputs are not made smaller for %s", s.m.Language.DisplayName())
	}
	p := newProposals(input)
	var slots []slot
	if name, ok := input.Get("class"); ok {
		i := slices.IndexFunc(s.m.Classes, func(c core.Class) bool { return c.Name == name.Str() })
		if i < 0 {
			return candidates{}, fmt.Errorf("`%s` is not a class of this unit", name.Str())
		}
		class := s.m.Classes[i]
		calls, _ := input.Get("calls")
		p.withoutItems(input, []step{key("calls")}, calls.Items())
		slots = s.arguments(input, []step{key("ctor")}, class.Constructor, class.File, p, slots)
		for n, call := range calls.Items() {
			method, _ := call.Get("method")
			i := slices.IndexFunc(class.Methods, func(e core.Export) bool { return e.Name == method.Str() })
			if i >= 0 {
				slots = s.arguments(input, []step{key("calls"), at(n), key("args")}, class.Methods[i].Params, class.File, p, slots)
			}
		}
	} else {
		name, _ := input.Get("fn")
		i := slices.IndexFunc(s.m.Exports, func(e core.Export) bool { return e.Name == name.Str() })
		if i < 0 {
			return candidates{}, fmt.Errorf("`%s` is not a function of this unit", name.Str())
		}
		f := s.m.Exports[i]
		slots = s.arguments(input, []step{key("args")}, f.Params, f.File, p, slots)
		kwargs, _ := input.Get("kwargs")
		for _, m := range kwargs.Members() {
			i := slices.IndexFunc(f.Params, func(q core.Param) bool { return q.Name == m.Key })
			if i < 0 {
				continue
			}
			if f.Params[i].Optional {
				fewer := slices.DeleteFunc(slices.Clone(kwargs.Members()), func(q jsonv.Member) bool { return q.Key == m.Key })
				p.push(replaced(input, []step{key("kwargs")}, jsonv.ObjectValue(fewer...)))
			}
			slots = append(slots, slot{at: []step{key("kwargs"), key(m.Key)}, param: f.Params[i], types: s.types[f.File], listed: listedValues(f.Params[i])})
		}
	}
	p.values(input, slots)
	return p.finish(), nil
}

// requiredArgs is how many positional arguments a call gives at least.
func requiredArgs(params []core.Param) int {
	for i := len(params) - 1; i >= 0; i-- {
		if !params[i].Optional && !params[i].Rest {
			return i + 1
		}
	}
	return 0
}

// arguments proposes calls that leave arguments out of the list at path, and returns slots with
// one for each argument in it.
func (s *Signatures) arguments(input jsonv.Value, path []step, params []core.Param, file string, p *proposals, slots []slot) []slot {
	list, ok := lookup(input, path)
	if !ok || list.Kind() != jsonv.Array {
		return slots
	}
	args := list.Items()
	var positional []core.Param
	for _, q := range params[:min(len(params), len(args))] {
		if !q.KeywordOnly {
			positional = append(positional, q)
		}
	}
	for n := requiredArgs(positional); n < len(args); n++ {
		p.push(replaced(input, path, jsonv.ArrayValue(args[:n:n]...)))
	}
	rest := slices.IndexFunc(params, func(q core.Param) bool { return q.Rest })
	if rest >= 0 && rest < len(args) {
		cuts, more := chunks(len(args) - rest)
		p.truncated = p.truncated || more
		for _, c := range cuts {
			p.push(replaced(input, path, jsonv.ArrayValue(without(args, span{rest + c.from, rest + c.to})...)))
		}
	}
	for i, arg := range args {
		n := i
		if n >= len(params) {
			n = rest
		}
		if n < 0 {
			continue
		}
		here := extend(path, at(i))
		if _, gone := arg.Get("$undefined"); params[n].Optional && s.m.Language == core.LangTS && !gone {
			p.push(replaced(input, here, undefined()))
		}
		slots = append(slots, slot{at: here, param: params[n], types: s.types[file], listed: listedValues(params[n])})
	}
	return slots
}

// proposals collects the smaller inputs of one input.
type proposals struct {
	size      size
	found     []proposal
	seen      map[string]bool
	most      int
	truncated bool
}

type proposal struct {
	size  size
	input jsonv.Value
}

func newProposals(input jsonv.Value) *proposals {
	return &proposals{
		size: sizeOf(input),
		seen: map[string]bool{},
		most: min(max(maxBytes/max(len(input.String()), 1), 8), maxCandidates),
	}
}

func (p *proposals) full() bool { return len(p.found) >= p.most }

func (p *proposals) push(input jsonv.Value) {
	if p.full() {
		p.truncated = true
		return
	}
	size := sizeOf(input)
	if !size.less(p.size) {
		return
	}
	if text := input.String(); !p.seen[text] {
		p.seen[text] = true
		p.found = append(p.found, proposal{size, input})
	}
}

func (p *proposals) withoutItems(input jsonv.Value, path []step, items []jsonv.Value) {
	cuts, more := chunks(len(items))
	p.truncated = p.truncated || more
	for _, c := range cuts {
		p.push(replaced(input, path, jsonv.ArrayValue(without(items, c)...)))
	}
}

// values proposes changes inside the arguments, the outermost values first.
func (p *proposals) values(input jsonv.Value, slots []slot) {
	type place struct {
		slot *slot
		path []step
	}
	var queue []place
	for i := range slots {
		queue = append(queue, place{slot: &slots[i]})
	}
	tries := 0
	for ; len(queue) > 0; queue = queue[1:] {
		s, path := queue[0].slot, queue[0].path
		arg, ok := lookup(input, s.at)
		if !ok {
			continue
		}
		if s.listed != nil {
			for _, v := range s.listed {
				p.push(replaced(input, s.at, v))
			}
			continue
		}
		value, ok := lookup(arg, path)
		if !ok {
			continue
		}
		edits, more := smaller(value)
		p.truncated = p.truncated || more
		now := sizeOfValue(value)
		for _, edit := range edits {
			if !sizeOfValue(edit).less(now) {
				continue
			}
			tries++
			if p.full() || tries > 2*p.most {
				p.truncated = true
				return
			}
			if changed := replaced(arg, path, edit); s.takes(changed) {
				p.push(replaced(input, s.at, changed))
			}
		}
		for _, inner := range inside(value) {
			queue = append(queue, place{s, extend(path, inner...)})
		}
	}
}

func (p *proposals) finish() candidates {
	slices.SortStableFunc(p.found, func(a, b proposal) int {
		switch {
		case a.size.less(b.size):
			return -1
		case b.size.less(a.size):
			return 1
		}
		return 0
	})
	out := candidates{truncated: p.truncated}
	for _, f := range p.found {
		out.cases = append(out.cases, f.input)
	}
	return out
}

// opaque is the form of an object with more keys beside a `$` one: a descriptor, left alone.
const opaque = "opaque"

// form is the codec marker a value is, with what it holds (`{"$num": "NaN"}`), "" for a plain
// value.
func form(v jsonv.Value) (name string, inner jsonv.Value) {
	for _, m := range v.Members() {
		if strings.HasPrefix(m.Key, "$") {
			if len(v.Members()) == 1 {
				return m.Key, m.Value
			}
			return opaque, jsonv.Value{}
		}
	}
	return "", jsonv.Value{}
}

func wrap(name string, inner jsonv.Value) jsonv.Value {
	return jsonv.ObjectValue(jsonv.Member{Key: name, Value: inner})
}

// inside are the paths of the values inside v that can be made smaller by themselves.
func inside(v jsonv.Value) [][]step {
	var out [][]step
	name, inner := form(v)
	switch name {
	case "":
		for i := range v.Items() {
			out = append(out, []step{at(i)})
		}
		for _, m := range v.Members() {
			if m.Key != "" {
				out = append(out, []step{key(m.Key)})
			}
		}
	case "$tuple", "$bytes", "$buffer":
		for i := range inner.Items() {
			out = append(out, []step{key(name), at(i)})
		}
	case "$map", "$dict":
		for i := range inner.Items() {
			out = append(out, []step{key(name), at(i), at(1)})
		}
	case "$path":
		out = append(out, []step{key(name)})
	}
	return out
}

// smaller are smaller values of the same kind as v, and whether some were left out.
func smaller(v jsonv.Value) ([]jsonv.Value, bool) {
	name, inner := form(v)
	switch name {
	case "":
	case "$num":
		return []jsonv.Value{float(0)}, false
	case "$int", "$bigint":
		if inner.Kind() != jsonv.String {
			return nil, false
		}
		var out []jsonv.Value
		for _, d := range smallerDigits(inner.Str()) {
			out = append(out, wrap(name, jsonv.StringValue(d)))
		}
		return out, false
	case "$bytes", "$buffer", "$set", "$map", "$dict", "$utf16", "$codepoints":
		if inner.Kind() != jsonv.Array {
			return nil, false
		}
		cuts, more := chunks(len(inner.Items()))
		var out []jsonv.Value
		for _, c := range cuts {
			fewer := without(inner.Items(), c)
			if text, ok := wellFormed(name, fewer); ok {
				out = append(out, jsonv.StringValue(text))
				continue
			}
			out = append(out, wrap(name, jsonv.ArrayValue(fewer...)))
		}
		return out, more
	default:
		return nil, false
	}
	switch v.Kind() {
	case jsonv.Bool:
		if v.Bool() {
			return []jsonv.Value{jsonv.BoolValue(false)}, false
		}
	case jsonv.Number:
		return smallerNumber(v), false
	case jsonv.String:
		return smallerText(v.Str())
	case jsonv.Array:
		cuts, more := chunks(len(v.Items()))
		var out []jsonv.Value
		for _, c := range cuts {
			out = append(out, jsonv.ArrayValue(without(v.Items(), c)...))
		}
		return out, more
	case jsonv.Object:
		var out []jsonv.Value
		for i := range v.Members()[:min(len(v.Members()), maxOffsets)] {
			out = append(out, jsonv.ObjectValue(without(v.Members(), span{i, i + 1})...))
		}
		return out, len(v.Members()) > maxOffsets
	}
	return nil, false
}

// wellFormed is the text of a `$utf16` or `$codepoints` list that has no lone surrogate left: it
// is then a plain string.
func wellFormed(name string, list []jsonv.Value) (string, bool) {
	limit := int64(math.MaxUint16)
	switch name {
	case "$utf16":
	case "$codepoints":
		limit = utf8.MaxRune
	default:
		return "", false
	}
	units := make([]rune, len(list))
	for i, v := range list {
		n, ok := v.Int()
		if !ok || n < 0 || n > limit {
			return "", false
		}
		units[i] = rune(n)
	}
	var out []rune
	for i := 0; i < len(units); i++ {
		r := units[i]
		if utf16.IsSurrogate(r) {
			if name == "$codepoints" || i+1 == len(units) {
				return "", false
			}
			if r = utf16.DecodeRune(r, units[i+1]); r == utf8.RuneError {
				return "", false
			}
			i++
		}
		out = append(out, r)
	}
	return string(out), true
}

// span is the items from up to to, to excluded.
type span struct{ from, to int }

func without[T any](list []T, s span) []T {
	out := make([]T, 0, len(list)-(s.to-s.from))
	return append(append(out, list[:s.from]...), list[s.to:]...)
}

// chunks are the items of n to take out: all, halves, quarters, down to single ones, and cuts of a
// sixteenth at either end. Of a size with too many places, only the two ends, and more is true.
func chunks(n int) (out []span, more bool) {
	for size := n; size > 0; size /= 2 {
		if (n+size-1)/size > maxOffsets {
			more = true
			out = append(out, span{0, size}, span{n - size, n})
			continue
		}
		for i := 0; i < n; i += size {
			out = append(out, span{i, min(i+size, n)})
		}
	}
	for i := 1; i < steps; i++ {
		if cut := n * i / steps; cut > 0 {
			out = append(out, span{0, cut}, span{cut, n})
		}
	}
	return out, more
}

func smallerText(s string) ([]jsonv.Value, bool) {
	runes := []rune(s)
	cuts, more := chunks(len(runes))
	var out []jsonv.Value
	for _, c := range cuts {
		out = append(out, jsonv.StringValue(string(without(runes, c))))
	}
	var odd []int
	for i, r := range runes {
		if r != 'a' {
			odd = append(odd, i)
		}
	}
	if len(odd) > 1 {
		out = append(out, jsonv.StringValue(strings.Repeat("a", len(runes))))
	}
	for _, i := range odd[:min(len(odd), maxOffsets)] {
		plain := slices.Clone(runes)
		plain[i] = 'a'
		out = append(out, jsonv.StringValue(string(plain)))
	}
	return out, more || len(odd) > maxOffsets
}

// towardZero are integers between zero and n, closer together near both ends, and -n for a
// negative one.
func towardZero(n *big.Int) []*big.Int {
	sign := big.NewInt(int64(n.Sign()))
	size := new(big.Int).Abs(n)
	signed := func(x *big.Int) *big.Int { return new(big.Int).Mul(sign, x) }
	var out []*big.Int
	part := new(big.Int).Div(size, big.NewInt(steps))
	for i := range int64(steps) {
		out = append(out, signed(new(big.Int).Mul(part, big.NewInt(i))))
	}
	power := big.NewInt(1)
	for step := new(big.Int).Rsh(size, 1); step.Sign() > 0; step = new(big.Int).Rsh(step, 1) {
		out = append(out, signed(new(big.Int).Sub(size, step)), signed(power))
		power = new(big.Int).Lsh(power, 1)
	}
	if size.Sign() > 0 {
		out = append(out, signed(new(big.Int).Sub(size, big.NewInt(1))))
	}
	if n.Sign() < 0 {
		out = append(out, size)
	}
	return out
}

// smallerDigits are the integers towardZero gives, written out; of a text too long for that, zero
// and its first half.
func smallerDigits(text string) []string {
	var out []string
	if n, ok := integer(text); ok {
		for _, x := range towardZero(n) {
			out = append(out, x.String())
		}
		return out
	}
	out = append(out, "0")
	if _, ok := new(big.Int).SetString(text, 10); ok {
		if half, ok := new(big.Int).SetString(text[:len(text)/2], 10); ok {
			out = append(out, half.String())
		}
	}
	return out
}

// float is x written so that it reads back as a float: `7.0`, not `7`.
func float(x float64) jsonv.Value {
	v, _ := jsonv.NumberLiteral(recording.FloatLiteral(x))
	return v
}

func smallerNumber(v jsonv.Value) []jsonv.Value {
	var out []jsonv.Value
	if !strings.ContainsAny(v.Literal(), ".eE") {
		fits := func(n *big.Int) bool { return n.IsInt64() || n.IsUint64() }
		now, ok := new(big.Int).SetString(v.Literal(), 10)
		small := ok && fits(now)
		for _, d := range smallerDigits(v.Literal()) {
			if n, ok := new(big.Int).SetString(d, 10); ok && (!small || fits(n)) {
				if lit, err := jsonv.NumberLiteral(d); err == nil {
					out = append(out, lit)
				}
			}
		}
		return out
	}
	x, ok := v.Float()
	if !ok {
		return nil
	}
	size := math.Abs(x)
	whole := math.Trunc(size)
	sizes := []float64{0, whole}
	for i := 1; i < steps; i++ {
		sizes = append(sizes, math.Trunc(whole*float64(i)/steps))
	}
	power := 1.0
	for step := math.Trunc(whole / 2); step >= 1 && len(sizes) < 2*maxOffsets; step = math.Trunc(step / 2) {
		sizes = append(sizes, whole-step, power)
		power *= 2
	}
	sizes = append(sizes, whole-1)
	if part := size - whole; part > 0 {
		short := math.Round(part*10) / 10
		for _, w := range slices.Clone(sizes) {
			sizes = append(sizes, w+short)
		}
		for _, k := range []float64{10, 100, 1000} {
			sizes = append(sizes, math.Round(size*k)/k)
		}
		sizes = append(sizes, 0.5)
	}
	for _, s := range sizes {
		if s < 0 || math.IsInf(s, 0) || math.IsNaN(s) {
			continue
		}
		if x < 0 && s > 0 {
			s = -s
		}
		out = append(out, float(s))
	}
	if x < 0 {
		out = append(out, float(size))
	}
	return out
}

package gate

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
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

// perturb changes one thing in a recorded value: one character of a string, the sign of a
// number, a boolean, two list items swapped, or one list element added or removed. ok is false
// for a value it cannot change.
func (g *gen) perturb(t paramType, v jsonv.Value) (jsonv.Value, bool) {
	switch t.kind {
	case kindString:
		if v.Kind() != jsonv.String {
			return v, false
		}
		rs := []rune(v.Str())
		switch {
		case len(rs) == 0:
			return jsonv.StringValue("x"), true
		case g.r.IntN(3) == 0:
			i := g.r.IntN(len(rs))
			return jsonv.StringValue(string(append(append([]rune{}, rs[:i]...), rs[i+1:]...))), true
		case g.r.IntN(2) == 0:
			i := g.r.IntN(len(rs) + 1)
			ins := rune('a' + g.r.IntN(26))
			return jsonv.StringValue(string(rs[:i]) + string(ins) + string(rs[i:])), true
		default:
			i := g.r.IntN(len(rs))
			out := append([]rune{}, rs...)
			out[i] = rune('!' + g.r.IntN(90))
			return jsonv.StringValue(string(out)), true
		}
	case kindInt, kindNumber:
		if v.Kind() != jsonv.Number {
			return v, false
		}
		if n, ok := v.Int(); ok {
			if n == 0 {
				return jsonv.IntValue(1), true
			}
			return jsonv.IntValue(-n), true
		}
		f, ok := v.Float()
		if !ok || f == 0 {
			return v, false
		}
		out, err := jsonv.FloatValue(-f)
		return out, err == nil
	case kindBool:
		if v.Kind() != jsonv.Bool {
			return v, false
		}
		return jsonv.BoolValue(!v.Bool()), true
	case kindArray:
		if v.Kind() != jsonv.Array {
			return v, false
		}
		items := append([]jsonv.Value{}, v.Items()...)
		switch {
		case len(items) >= 2 && g.r.IntN(3) == 0:
			i, j := g.r.IntN(len(items)), g.r.IntN(len(items))
			if i == j {
				j = (i + 1) % len(items)
			}
			items[i], items[j] = items[j], items[i]
		case len(items) > 0 && g.r.IntN(2) == 0:
			i := g.r.IntN(len(items))
			items = append(items[:i], items[i+1:]...)
		default:
			items = append(items, g.value(*t.elem))
		}
		return jsonv.ArrayValue(items...), true
	}
	return v, false
}

// callKeyOf identifies a call by its function and arguments, to leave out inputs the recording
// already holds.
func callKeyOf(c core.Case) string {
	args := jsonv.ArrayValue(c.Args...)
	key := c.Fn + "|" + args.String()
	if c.Kwargs != nil {
		key += "|" + c.Kwargs.String()
	}
	return key
}

// heldOutInputs makes the inputs the recording does not hold: per function, `n` fresh ones drawn
// from the parameter types, and up to `n` made by changing one thing in a recorded call. It
// returns them with the fresh ones first, and how many are fresh. Parameters of a type the
// generator cannot model are left as recorded, and a function with such a parameter gets no fresh
// inputs, only perturbed ones.
func heldOutInputs(m *core.Manifest, cases []core.Case, n int, seed uint64) (inputs []core.Case, fresh int) {
	g := &gen{r: rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))}
	have := map[string]bool{}
	for _, c := range cases {
		have[callKeyOf(c)] = true
	}
	var perturbed []core.Case
	for _, e := range m.Exports {
		types := make([]paramType, len(e.Params))
		allModelled := true
		for i, p := range e.Params {
			types[i] = parseType(p.TSType)
			if types[i].kind == kindOther {
				allModelled = false
			}
		}
		build := func(values []jsonv.Value) core.Case {
			c := core.Case{Fn: e.Name, Args: []jsonv.Value{}}
			var kw []jsonv.Member
			for i, p := range e.Params {
				if i >= len(values) {
					break
				}
				if p.KeywordOnly {
					kw = append(kw, jsonv.Member{Key: p.Name, Value: values[i]})
				} else {
					c.Args = append(c.Args, values[i])
				}
			}
			if kw != nil {
				v := jsonv.ObjectValue(kw...)
				c.Kwargs = &v
			}
			return c
		}
		if allModelled && len(e.Params) > 0 {
			made := 0
			for try := 0; made < n && try < n*4; try++ {
				values := make([]jsonv.Value, len(e.Params))
				for i, t := range types {
					values[i] = g.value(t)
				}
				c := build(values)
				if have[callKeyOf(c)] {
					continue
				}
				have[callKeyOf(c)] = true
				inputs = append(inputs, c)
				made++
			}
			fresh += made
		}
		// Perturbed: recorded calls of this function with one argument changed.
		made := 0
		for _, rc := range cases {
			if rc.Fn != e.Name || made >= n {
				continue
			}
			values := make([]jsonv.Value, len(e.Params))
			pos := 0
			for i, p := range e.Params {
				switch {
				case p.KeywordOnly && rc.Kwargs != nil:
					if v, ok := rc.Kwargs.Get(p.Name); ok {
						values[i] = v
					}
				case !p.KeywordOnly && pos < len(rc.Args):
					values[i] = rc.Args[pos]
					pos++
				}
			}
			// Only arguments of a modelled type are changed; pick one that can be.
			start := g.r.IntN(max(len(types), 1))
			for k := 0; k < len(types); k++ {
				i := (start + k) % len(types)
				if types[i].kind == kindOther {
					continue
				}
				changed, ok := g.perturb(types[i], values[i])
				if !ok {
					continue
				}
				next := append([]jsonv.Value{}, values...)
				next[i] = changed
				c := build(next)
				if have[callKeyOf(c)] {
					continue
				}
				have[callKeyOf(c)] = true
				perturbed = append(perturbed, c)
				made++
				break
			}
		}
	}
	return append(inputs, perturbed...), fresh
}

func showCall(c core.Case) string {
	parts := make([]string, len(c.Args))
	for i, a := range c.Args {
		parts[i] = a.String()
	}
	return fmt.Sprintf("%s(%s)", c.Fn, strings.Join(parts, ", "))
}

// heldOutCheck: inputs the recording does not hold, run through the original and the port with
// a seed taken from the clock (printed, not saved). `diff` replays recorded cases, which a port
// can match by memorising them; this is what it cannot.
func heldOutCheck(ctx context.Context, h core.Harness, harnessErr error, moduleDir string, m *core.Manifest, cases []core.Case, opts Options, notes *[]string) Check {
	const name = "held-out"
	if opts.HeldOutCases == 0 {
		*notes = append(*notes, "held-out check off with --held-out-cases 0: only the recorded cases were checked")
		return pass(name, "off (--held-out-cases 0): only the recorded cases were checked, and a port that matches them but not other inputs passes")
	}
	seed := uint64(time.Now().UnixNano())
	if opts.HeldOutSeed != nil {
		seed = *opts.HeldOutSeed
	}
	if harnessErr != nil {
		return Check{Name: name, Status: Fail, Detail: harnessMissing("no input outside the recording was tried", harnessErr), Fix: harnessFix}
	}
	inputs, fresh := heldOutInputs(m, cases, opts.HeldOutCases, seed)
	if len(inputs) == 0 {
		return pass(name, fmt.Sprintf("nothing new to try: every input it could generate is already in the recording, so only the recorded cases were checked (seed %d)", seed))
	}
	started := time.Now()
	rep, err := h.Replay(ctx, moduleDir, inputs, core.DiffOptions{})
	secs := time.Since(started).Seconds()
	if err != nil {
		if errors.Is(err, core.ErrNotImplemented) {
			return Check{Name: name, Status: Fail, Detail: harnessMissing("no input outside the recording was tried", err), Fix: harnessFix}
		}
		return Check{Name: name, Status: Fail, Detail: fmt.Sprintf("%s (%.1fs)", lastLines(err.Error(), 15), secs)}
	}
	perturbed := len(inputs) - fresh
	freshFailed, perturbedFailed := 0, 0
	for _, mm := range rep.Mismatches {
		if mm.Index < fresh {
			freshFailed++
		} else {
			perturbedFailed++
		}
	}
	explained := ""
	if rep.Known > 0 {
		explained = fmt.Sprintf(", %d accepted as known differences in %s", rep.Known, core.KnownDiffsFile)
	}
	if len(rep.Mismatches) == 0 && rep.Matched+rep.Known == rep.Total {
		return pass(name, fmt.Sprintf("%d fresh and %d perturbed inputs match the original%s (seed %d, %.1fs)", fresh, perturbed, explained, seed, secs))
	}
	failed := len(rep.Mismatches)
	first := ""
	if len(rep.Mismatches) > 0 {
		mm := rep.Mismatches[0]
		first = showCall(inputs[min(mm.Index, len(inputs)-1)]) + ": " + mm.Detail
	}
	detail := fmt.Sprintf("%d of %d inputs the recording does not hold differ from the original; shortest: %s\n%d of %d fresh and %d of %d perturbed inputs differ%s (seed %d, %.1fs)",
		failed, rep.Total, first, freshFailed, fresh, perturbedFailed, perturbed, explained, seed, secs)
	for _, mm := range rep.Mismatches[min(1, len(rep.Mismatches)):min(5, len(rep.Mismatches))] {
		detail += "\nalso: " + showCall(inputs[min(mm.Index, len(inputs)-1)]) + ": " + mm.Detail
	}
	return Check{Name: name, Status: Fail, Detail: detail,
		Fix: fmt.Sprintf("make the port compute what the original computes: it matches the recorded cases and not these inputs, which are drawn again on every gate. Replay this draw with `%s gate %s --held-out-seed %d --held-out-cases %d`",
			core.Name, moduleDir, seed, opts.HeldOutCases)}
}

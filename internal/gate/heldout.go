package gate

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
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
func heldOutInputs(m *core.Manifest, cases []core.Case, n int, seed uint64) (inputs []core.Case, fresh, illTyped int) {
	g := &gen{r: rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))}
	have := map[string]bool{}
	for _, c := range cases {
		have[callKeyOf(c)] = true
	}
	var perturbed []core.Case
	for _, e := range m.Exports {
		types := make([]paramType, len(e.Params))
		for i, p := range e.Params {
			types[i] = parseType(p.TSType)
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
		// Fresh: the generator `record` uses (the traps, the extreme ints and floats, the strings
		// that behave differently once ported), drawn with a salt taken from the seed so no draw is
		// the recorded one.
		if len(e.Params) > 0 {
			made := 0
			for i, args := range recording.Generate(e.Params, e.Name, n, splitmix(seed)|0x100) {
				if m.Language == core.LangPython && i%4 == 3 {
					recording.Intify(e.Params, args)
				}
				// A call outside the signature (a string for a literal union, a non-array for an
				// array) is not an input the port owes an answer to.
				if !fitsSignature(e.Params, args) {
					illTyped++
					continue
				}
				c := build(args)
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
	return append(inputs, perturbed...), fresh, illTyped
}

// fitsSignature: every argument is a value of its parameter's declared type. A type the check
// cannot model accepts anything.
func fitsSignature(params []core.Param, args []jsonv.Value) bool {
	for i, a := range args {
		if i >= len(params) || params[i].Rest {
			continue
		}
		if !fitsShape(recording.ParseShape(params[i].TSType), a) {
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

func fitsShape(s recording.Shape, v jsonv.Value) bool {
	switch s.Kind {
	case recording.ShStr:
		return v.Kind() == jsonv.String || isMarker(v, "$utf16")
	case recording.ShNum:
		return v.Kind() == jsonv.Number || isMarker(v, "$num") || isMarker(v, "$float")
	case recording.ShInt:
		return v.Kind() == jsonv.Number || isMarker(v, "$int") || isMarker(v, "$num")
	case recording.ShBool:
		return v.Kind() == jsonv.Bool
	case recording.ShNull:
		return v.Kind() == jsonv.Null
	case recording.ShUndefined:
		return isMarker(v, "$undefined")
	case recording.ShLitStr:
		return v.Kind() == jsonv.String && v.Str() == s.Str
	case recording.ShLitBool:
		return v.Kind() == jsonv.Bool && v.Bool() == s.Bool
	case recording.ShLitNum:
		f, ok := v.Float()
		return v.Kind() == jsonv.Number && ok && f == s.Num
	case recording.ShUnion:
		for _, item := range s.Items {
			if fitsShape(item, v) {
				return true
			}
		}
		return false
	case recording.ShArray:
		if v.Kind() != jsonv.Array {
			return false
		}
		for _, item := range v.Items() {
			if !fitsShape(*s.Elem, item) {
				return false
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
	inputs, fresh, illTyped := heldOutInputs(m, cases, opts.HeldOutCases, seed)
	started := time.Now()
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
		if rep.Known == 0 {
			return pass(name, fmt.Sprintf("%d fresh and %d perturbed inputs match the original (seed %d, %.1fs)%s", fresh, perturbed, seed, secs(), leftOut)), used
		}
		return pass(name, fmt.Sprintf("%d fresh and %d perturbed inputs, %d match the original%s (seed %d, %.1fs)%s", fresh, perturbed, rep.Matched, explained, seed, secs(), leftOut)), used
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
	detail := fmt.Sprintf("%d of %d inputs the recording does not hold differ from the original; shortest: %s\n%d of %d fresh and %d of %d perturbed inputs differ%s (seed %d, %.1fs)%s",
		failed, rep.Total, first, freshFailed, fresh, perturbedFailed, perturbed, explained, seed, secs(), leftOut)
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

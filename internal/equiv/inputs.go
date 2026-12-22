package equiv

import (
	"errors"
	"math/big"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/boundaries"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

const (
	// maxAround is how many inputs one function gets around the constants of one port.
	maxAround = 200
	// maxCtors is how many ways of constructing a class its methods' constants are tried on.
	maxCtors = 2
	// maxBases is how many recorded calls the constants are put into.
	maxBases = 4
)

// salt turns a seed into a salt the recorded inputs were not drawn with.
func salt(seed uint64) uint64 { return seed*0x9E3779B97F4A7C15 | 0x100 }

// NewInputs are the inputs two ports are compared on besides the recorded ones: count fresh ones
// per function and class drawn from the seed, those around the constants the original compares
// with, and those around the constants of each port (the folders in ports). A call outside a
// function's signature, and one the recording holds, is left out.
func NewInputs(m *core.Manifest, root string, ports []string, count int, seed uint64, recorded []core.Case) ([]recording.Input, error) {
	if count < 1 {
		return nil, errors.New("the number of new inputs must be at least 1")
	}
	draw := salt(seed)
	out := recording.Fresh(m, count, draw)
	out = append(out, recording.FreshBoundaries(m, recording.FindBoundaries(m, root), recorded, maxAround, draw)...)
	for _, c := range m.Classes {
		out = append(out, recording.Scenarios(c, count, draw)...)
	}
	fresh := slices.Clone(out)
	code := make([]*portCode, len(ports))
	texts := true
	for i, dir := range ports {
		code[i] = readPort(dir)
		texts = texts && !code[i].outside
	}
	types := map[string][]recording.LocalType{}
	typesOf := func(file string) []recording.LocalType {
		t, ok := types[file]
		if !ok {
			t = recording.TypesOf(m, root, file)
			types[file] = t
		}
		return t
	}
	for _, p := range code {
		for _, e := range m.Exports {
			bases := basesOf(e.Name, recorded, fresh)
			for _, args := range around(e, p.constants(codegen.ExportGoName(m, e.Name)), bases, texts) {
				out = append(out, recording.SplitNamed(m.Language, e, args))
			}
		}
	}
	classes, err := codegen.PlanClasses(m)
	if err != nil {
		return nil, err
	}
	for _, c := range classes {
		ctors, calls := scenarioBases(c.Class, recorded, fresh)
		var tried []recording.Input
		for _, p := range code {
			for _, args := range around(core.Export{Name: c.Class.Name, Params: c.Class.Constructor}, p.constants(c.NewName), ctors, texts) {
				tried = append(tried, recording.Input{Class: c.Class.Name, Ctor: args, Calls: firstCalls(recorded, fresh, c.Class.Name)})
			}
			for _, f := range c.Methods {
				for _, args := range around(f.Export, p.constants(f.GoName), calls[f.Export.Name], texts) {
					call := jsonv.ObjectValue(
						jsonv.Member{Key: "args", Value: jsonv.ArrayValue(args...)},
						jsonv.Member{Key: "method", Value: jsonv.StringValue(f.Export.Name)},
					)
					for _, ctor := range ctors[:min(len(ctors), maxCtors)] {
						tried = append(tried, recording.Input{Class: c.Class.Name, Ctor: ctor, Calls: []jsonv.Value{call}})
					}
				}
			}
		}
		out = append(out, tried...)
	}

	have := map[string]bool{}
	for _, c := range recorded {
		have[fuzz.CaseID(c)] = true
	}
	return slices.DeleteFunc(out, func(in recording.Input) bool {
		if !within(m, in, typesOf) {
			return true
		}
		id := fuzz.CaseID(core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs, Class: in.Class, Ctor: in.Ctor, Calls: in.Calls})
		if have[id] {
			return true
		}
		have[id] = true
		return false
	}), nil
}

// within: the input is within the signature of what it calls.
func within(m *core.Manifest, in recording.Input, typesOf func(string) []recording.LocalType) bool {
	if in.Class != "" {
		i := slices.IndexFunc(m.Classes, func(c core.Class) bool { return c.Name == in.Class })
		if i < 0 || !recording.Fits(m.Classes[i].Constructor, in.Ctor, typesOf(m.Classes[i].File)) {
			return false
		}
		c := m.Classes[i]
		for _, call := range in.Calls {
			name, _ := call.Get("method")
			args, _ := call.Get("args")
			k := slices.IndexFunc(c.Methods, func(e core.Export) bool { return e.Name == name.Str() })
			if k < 0 || !recording.Fits(c.Methods[k].Params, args.Items(), typesOf(c.File)) {
				return false
			}
		}
		return true
	}
	i := slices.IndexFunc(m.Exports, func(e core.Export) bool { return e.Name == in.Fn })
	return i >= 0 && recording.Fits(m.Exports[i].Params, in.Args, typesOf(m.Exports[i].File))
}

// basesOf are the argument lists the constants are put into: recorded calls of the function that
// returned a value first, since a person or a test chose those, then fresh ones.
func basesOf(fn string, recorded []core.Case, fresh []recording.Input) [][]jsonv.Value {
	var out [][]jsonv.Value
	for _, c := range recorded {
		if c.Fn == fn && c.OK != nil && len(c.Args) > 0 && (c.Kwargs == nil || len(c.Kwargs.Members()) == 0) && len(out) < maxBases {
			out = append(out, c.Args)
		}
	}
	for _, in := range fresh {
		if in.Fn == fn && (in.Kwargs == nil || len(in.Kwargs.Members()) == 0) && len(out) < 2*maxBases {
			out = append(out, in.Args)
		}
	}
	return out
}

// scenarioBases are the ways the scenarios construct a class, and the argument lists they call
// each method with.
func scenarioBases(c core.Class, recorded []core.Case, fresh []recording.Input) (ctors [][]jsonv.Value, calls map[string][][]jsonv.Value) {
	calls = map[string][][]jsonv.Value{}
	seen := map[string]bool{}
	add := func(ctor, steps []jsonv.Value) {
		if key := jsonv.ArrayValue(ctor...).String(); !seen[key] && len(ctors) < 2*maxBases {
			seen[key] = true
			ctors = append(ctors, ctor)
		}
		for _, s := range steps {
			name, _ := s.Get("method")
			args, _ := s.Get("args")
			if len(calls[name.Str()]) < maxBases {
				calls[name.Str()] = append(calls[name.Str()], args.Items())
			}
		}
	}
	for _, r := range recorded {
		// A constructor that threw ends its scenario: nothing can be called on it.
		if r.Class == c.Name && len(r.Results) > 1 {
			add(r.Ctor, r.Calls)
		}
	}
	for _, in := range fresh {
		if in.Class == c.Name {
			add(in.Ctor, in.Calls)
		}
	}
	return ctors, calls
}

// firstCalls are the calls of one scenario of the class, to see what a constructor argument does.
func firstCalls(recorded []core.Case, fresh []recording.Input, class string) []jsonv.Value {
	for _, r := range recorded {
		if r.Class == class && len(r.Calls) > 0 && len(r.Results) > 1 {
			return r.Calls
		}
	}
	for _, in := range fresh {
		if in.Class == class && len(in.Calls) > 0 {
			return in.Calls
		}
	}
	return []jsonv.Value{}
}

// around are argument lists of e with a constant, or a value next to it, in place of one argument
// or of one value inside an argument. Text constants are used only when texts is true.
func around(e core.Export, constants []boundaries.Constant, bases [][]jsonv.Value, texts bool) [][]jsonv.Value {
	if !texts {
		constants = slices.DeleteFunc(slices.Clone(constants), boundaries.Constant.IsString)
	}
	if len(constants) == 0 || len(bases) == 0 {
		return nil
	}
	found := &recording.Boundaries{Functions: map[string]boundaries.Function{e.Name: {Constants: constants}}}
	out := found.Args(e, bases, maxAround)
	for _, base := range bases[:min(len(bases), maxBases)] {
		for i, arg := range base {
			changed := insideOf(arg, constants, 0)
			if arg.Kind() == jsonv.String || i < len(e.Params) && untyped(e.Params[i]) {
				// A text around a constant (`a=1` and a comma), and, when no type says what the
				// argument is, values like the one the call gives it.
				changed = append(changed, leafValues(arg, constants)...)
			}
			for _, v := range changed {
				if len(out) >= 2*maxAround {
					return out
				}
				args := slices.Clone(base)
				args[i] = v
				out = append(out, args)
			}
		}
	}
	return out
}

func untyped(p core.Param) bool {
	t := strings.TrimSpace(p.TSType)
	return t == "any" || t == "unknown"
}

// insideOf are copies of v with one value inside it changed to a constant or a neighbour of one,
// and copies of a list with a compared length. Codec markers are left as they are.
func insideOf(v jsonv.Value, constants []boundaries.Constant, depth int) []jsonv.Value {
	if depth > 3 {
		return nil
	}
	var out []jsonv.Value
	leaf := func(x jsonv.Value) []jsonv.Value {
		if x.Kind() == jsonv.Array || x.Kind() == jsonv.Object {
			return insideOf(x, constants, depth+1)
		}
		return leafValues(x, constants)
	}
	switch v.Kind() {
	case jsonv.Array:
		items := v.Items()
		for i := range items[:min(len(items), 2)] {
			for _, x := range leaf(items[i]) {
				changed := slices.Clone(items)
				changed[i] = x
				out = append(out, jsonv.ArrayValue(changed...))
			}
		}
		if len(items) == 0 {
			return out
		}
		for _, c := range constants {
			if !c.Length {
				continue
			}
			n := int(c.Number.Num().Int64())
			for _, n := range []int{n, n - 1, n + 1} {
				if n < 0 || n == len(items) {
					continue
				}
				changed := make([]jsonv.Value, n)
				for i := range changed {
					changed[i] = items[i%len(items)]
				}
				out = append(out, jsonv.ArrayValue(changed...))
			}
		}
	case jsonv.Object:
		members := v.Members()
		for _, m := range members {
			if strings.HasPrefix(m.Key, "$") {
				return nil
			}
		}
		for i := range members {
			for _, x := range leaf(members[i].Value) {
				changed := slices.Clone(members)
				changed[i].Value = x
				out = append(out, jsonv.ObjectValue(changed...))
			}
		}
	}
	return out
}

// leafValues are the values around the constants that are of the kind now is.
func leafValues(now jsonv.Value, constants []boundaries.Constant) []jsonv.Value {
	var out []jsonv.Value
	for _, c := range constants {
		switch {
		case now.Kind() == jsonv.String && c.IsString():
			out = append(out, jsonv.StringValue(c.Text), jsonv.StringValue(now.Str()+c.Text), jsonv.StringValue(c.Text+now.Str()))
		case now.Kind() == jsonv.String && c.Length:
			n := int(c.Number.Num().Int64())
			for _, n := range []int{n, n - 1, n + 1} {
				if n >= 0 {
					out = append(out, jsonv.StringValue(strings.Repeat("a", n)))
				}
			}
		case now.Kind() == jsonv.Number && !c.IsString() && !c.Length:
			whole := !strings.ContainsAny(now.Literal(), ".eE")
			for _, x := range []*big.Rat{c.Number, new(big.Rat).Sub(c.Number, c.Step), new(big.Rat).Add(c.Number, c.Step)} {
				if whole {
					if x.IsInt() && x.Num().IsInt64() {
						out = append(out, jsonv.IntValue(x.Num().Int64()))
					}
					continue
				}
				f, _ := x.Float64()
				if v, err := jsonv.NumberLiteral(recording.FloatLiteral(f)); err == nil {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// recordedInputs are the inputs of a module's recording, none when nothing was recorded.
func recordedInputs(cases []core.Case) []recording.Input {
	out := make([]recording.Input, len(cases))
	for i, c := range cases {
		out[i] = harness.InputOf(c)
	}
	return out
}

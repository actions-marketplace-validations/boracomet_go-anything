package recording

import (
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// splitKeywordOnly moves Python keyword-only arguments (after `*`) from args into kwargs; an
// omitted (undefined) one is left out.
func splitKeywordOnly(f core.Export, args []jsonv.Value) Input { return split(f, args, -1) }

// SplitNamed is a generated call of a function as a caller in its language writes it:
// splitKeywordOnly, and in Python every argument after a positional parameter that has a default
// and is left out (undefined) is passed by name too. Python cannot leave out an argument before
// another one, and the driver passed None in its place, so `pformat(x, 2, <undefined>, 3)` tried
// `width=None` and not width's default (rust-anything's `split_named`). A positional-only
// parameter (before `/`) cannot be named: a left-out one before another argument is still None.
// Not for methods: the driver calls a method with positional arguments only.
func SplitNamed(l core.Lang, f core.Export, args []jsonv.Value) Input {
	if l != core.LangPython {
		return splitKeywordOnly(f, args)
	}
	return split(f, args, firstOmitted(f.Params, args))
}

// firstOmitted is the first positional parameter with a default that args leaves out while a later
// positional argument is given; -1 for none.
func firstOmitted(params []core.Param, args []jsonv.Value) int {
	for i, v := range args {
		if i >= len(params) {
			break
		}
		if p := params[i]; !p.Optional || p.KeywordOnly || p.PositionalOnly || p.Rest || !isUndefined(v) {
			continue
		}
		for j := i + 1; j < len(args) && j < len(params); j++ {
			if !params[j].KeywordOnly && !isUndefined(args[j]) {
				return i
			}
		}
	}
	return -1
}

// split moves the keyword-only arguments, and every argument from namedFrom on (-1 for none),
// into kwargs.
func split(f core.Export, args []jsonv.Value, namedFrom int) Input {
	in := Input{Fn: f.Name, Args: args}
	any := namedFrom >= 0
	for _, p := range f.Params {
		any = any || p.KeywordOnly
	}
	if !any {
		return in
	}
	var positional []jsonv.Value
	kwargs := []jsonv.Member{}
	for i, v := range args {
		if i < len(f.Params) && (f.Params[i].KeywordOnly || namedFrom >= 0 && i >= namedFrom) {
			if !isUndefined(v) {
				kwargs = append(kwargs, jsonv.Member{Key: f.Params[i].Name, Value: v})
			}
			continue
		}
		positional = append(positional, v)
	}
	kw := jsonv.ObjectValue(kwargs...)
	in.Args, in.Kwargs = positional, &kw
	if in.Args == nil {
		in.Args = []jsonv.Value{}
	}
	return in
}

// joined is a call's arguments as one positional list, the reverse of SplitNamed: each parameter
// after the positional ones takes its named argument or undefined. false for a call that names
// something else, or passes one parameter twice.
func joined(l core.Lang, params []core.Param, args []jsonv.Value, kwargs *jsonv.Value) ([]jsonv.Value, bool) {
	if kwargs == nil || len(kwargs.Members()) == 0 {
		return args, true
	}
	if l != core.LangPython || len(args) > len(params) {
		return nil, false
	}
	out := append([]jsonv.Value(nil), args...)
	left := len(kwargs.Members())
	for _, p := range params[len(args):] {
		if v, ok := kwargs.Get(p.Name); ok {
			out = append(out, v)
			left--
		} else {
			out = append(out, undefinedValue())
		}
	}
	return out, left == 0
}

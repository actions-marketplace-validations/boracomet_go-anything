package recording

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Input is one call to make: a function and its arguments, with Python keyword arguments.
type Input struct {
	Fn     string
	Args   []jsonv.Value
	Kwargs *jsonv.Value
}

// Value is the input as a line of the `--inputs` format.
func (in Input) Value() jsonv.Value {
	members := []jsonv.Member{{Key: "fn", Value: jsonv.StringValue(in.Fn)}, {Key: "args", Value: jsonv.ArrayValue(in.Args...)}}
	if in.Kwargs != nil {
		members = append(members, jsonv.Member{Key: "kwargs", Value: *in.Kwargs})
	}
	return jsonv.ObjectValue(members...)
}

// Generated is what `record` will run.
type Generated struct {
	Inputs []Input
	// Traps counts the inputs from the semantic traps, added to the generated ones.
	Traps int
	// FromFile counts the `--inputs` lines.
	FromFile int
	// RegexFunctions are functions in files that use regexes: their string parameters got the
	// regex traps too.
	RegexFunctions []string
}

// Plan is every input `record` runs for a port module: `count` generated per function plus its
// traps, then the `--inputs` lines (rust-anything's `generate_cases_salted` with salt 0).
func Plan(m *core.Manifest, root string, count int, inputsFile string) (*Generated, error) {
	if count == 0 && inputsFile == "" {
		return nil, fmt.Errorf("`--cases 0` records nothing: pass --cases 1 or more, or give cases with --inputs")
	}
	g := &Generated{}
	regexFiles := map[string]bool{}
	for _, f := range m.Exports {
		regex, seen := regexFiles[f.File]
		if !seen {
			text, _ := os.ReadFile(filepath.Join(root, f.File))
			regex = UsesRegex(m.Language, string(text))
			regexFiles[f.File] = regex
		}
		hasString := false
		for _, p := range f.Params {
			hasString = hasString || strings.TrimSpace(p.TSType) == "string"
		}
		if regex && hasString {
			g.RegexFunctions = append(g.RegexFunctions, f.Name)
		}
		all := Generate(f.Params, f.Name, count, 0)
		seenArgs := map[string]bool{}
		for _, a := range all {
			seenArgs[jsonv.ArrayValue(a...).String()] = true
		}
		var base []jsonv.Value
		if len(all) > 0 {
			base = all[0]
		}
		for _, args := range TrapArgs(f.Params, base, regex) {
			key := jsonv.ArrayValue(args...).String()
			if !seenArgs[key] {
				seenArgs[key] = true
				all = append(all, args)
				g.Traps++
			}
		}
		for i, args := range all {
			if m.Language == core.LangPython && i%4 == 3 {
				Intify(f.Params, args)
			}
			g.Inputs = append(g.Inputs, splitKeywordOnly(f, args))
		}
	}
	if inputsFile != "" {
		text, err := os.ReadFile(inputsFile)
		if err != nil {
			return nil, fmt.Errorf("reading --inputs: %w", err)
		}
		lines, err := ParseInputs(m, text, func(n int) string { return fmt.Sprintf("%s:%d", inputsFile, n) })
		if err != nil {
			return nil, err
		}
		g.Inputs = append(g.Inputs, lines...)
		g.FromFile = len(lines)
	}
	return g, nil
}

// splitKeywordOnly moves Python keyword-only arguments (after `*`) from args into kwargs; an
// omitted (undefined) one is left out.
func splitKeywordOnly(f core.Export, args []jsonv.Value) Input {
	in := Input{Fn: f.Name, Args: args}
	any := false
	for _, p := range f.Params {
		any = any || p.KeywordOnly
	}
	if !any {
		return in
	}
	var positional []jsonv.Value
	kwargs := []jsonv.Member{}
	for i, v := range args {
		if i < len(f.Params) && f.Params[i].KeywordOnly {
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

// ParseInputs reads `--inputs` lines: `{"fn": name, "args": [..]}`, with `"kwargs": {..}` for
// Python. Values use the record codec's markers. at(n) names line n (from 1) in errors.
func ParseInputs(m *core.Manifest, text []byte, at func(int) string) ([]Input, error) {
	text = bytes.TrimPrefix(text, []byte("\uFEFF"))
	var out []Input
	for i, line := range bytes.Split(text, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		v, err := jsonv.Parse(line)
		if err != nil {
			return nil, fmt.Errorf(`%s: %v (values use the record codec: {"$undefined": true}, {"$num": "NaN"}, and {"$utf16": [code units]} for strings with lone surrogates)`, at(i+1), err)
		}
		if v.Kind() != jsonv.Object {
			return nil, fmt.Errorf("%s: a line is a JSON object", at(i+1))
		}
		if _, ok := v.Get("class"); ok {
			return nil, fmt.Errorf("%s: class lines need classes, which cross the bridge in a later milestone", at(i+1))
		}
		fnV, _ := v.Get("fn")
		name := fnV.Str()
		if name == "" {
			return nil, fmt.Errorf(`%s: "fn" is missing`, at(i+1))
		}
		known := false
		for _, e := range m.Exports {
			known = known || e.Name == name
		}
		if !known {
			return nil, fmt.Errorf("%s: %s", at(i+1), unknownFunction(m, name))
		}
		args, ok := v.Get("args")
		if !ok || args.Kind() != jsonv.Array {
			return nil, fmt.Errorf(`%s: "args" must be an array of arguments`, at(i+1))
		}
		in := Input{Fn: name, Args: args.Items()}
		if kw, ok := v.Get("kwargs"); ok && kw.Kind() != jsonv.Null {
			if kw.Kind() != jsonv.Object {
				return nil, fmt.Errorf(`%s: "kwargs" must be an object of argument names to values`, at(i+1))
			}
			if len(kw.Members()) > 0 && m.Language != core.LangPython {
				return nil, fmt.Errorf(`%s: "kwargs" is only for Python, and this unit is %s: pass these arguments in "args"`, at(i+1), m.Language.DisplayName())
			}
			if m.Language == core.LangPython {
				in.Kwargs = &kw
			}
		}
		out = append(out, in)
	}
	return out, nil
}

func unknownFunction(m *core.Manifest, name string) string {
	for _, k := range m.Kept {
		if k.Name == name {
			return fmt.Sprintf("`%s` stays in the original (%s), so it is not recorded", name, k.Reason)
		}
	}
	var names []string
	for _, e := range m.Exports {
		names = append(names, e.Name)
	}
	sort.Strings(names)
	return fmt.Sprintf("`%s` is not a function of this port module (it has: %s)", name, strings.Join(names, ", "))
}

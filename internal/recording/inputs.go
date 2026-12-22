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
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/ts"
)

// Input is one call to make: a function and its arguments, with Python keyword arguments; or a
// class scenario: construct with Ctor, then make Calls in turn.
type Input struct {
	Fn     string
	Args   []jsonv.Value
	Kwargs *jsonv.Value

	Class string
	Ctor  []jsonv.Value
	Calls []jsonv.Value // each {"args": [..], "method": name}
	// Snapshot asks the driver for the instance's own fields before call Snapshot (after the
	// last call when it equals len(Calls)), as the line's "state": state exploration reads it.
	// Ignore are fields left out of that state.
	Snapshot *int
	Ignore   []string
}

// Name is the function, or the class of a scenario.
func (in Input) Name() string {
	if in.Class != "" {
		return in.Class
	}
	return in.Fn
}

// Value is the input as a line of the `--inputs` format.
func (in Input) Value() jsonv.Value {
	if in.Class != "" {
		return jsonv.ObjectValue(
			jsonv.Member{Key: "class", Value: jsonv.StringValue(in.Class)},
			jsonv.Member{Key: "ctor", Value: jsonv.ArrayValue(in.Ctor...)},
			jsonv.Member{Key: "calls", Value: jsonv.ArrayValue(in.Calls...)},
		)
	}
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
	// Nested counts the calls made from `--inputs` lines by changing a value inside an argument
	// that holds JSON or base64 of JSON (NestedCases).
	Nested int
	// RegexFunctions are functions in files that use regexes: their string parameters got the
	// regex traps too.
	RegexFunctions []string
	// Decoded are the TS/JS functions that decode a parameter (`payloadDate (`raw`)`): generated
	// strings rarely reach what the decoded content decides, so `record` points them at
	// `--inputs` (rust-anything's `Generated::decoded`).
	Decoded []string
	// Boundaries counts the inputs at the constants the original compares with, and Found is
	// those constants.
	Boundaries int
	Found      *Boundaries
}

// Plan is every input `record` runs for a port module: `count` generated per function plus its
// traps, then the `--inputs` lines (rust-anything's `generate_cases_salted` with salt 0).
func Plan(m *core.Manifest, root string, count int, inputsFile string) (*Generated, error) {
	if count == 0 && inputsFile == "" {
		return nil, fmt.Errorf("`--cases 0` records nothing: pass --cases 1 or more, or give cases with --inputs or --from-tests")
	}
	if err := needSource(m); err != nil {
		return nil, err
	}
	g := &Generated{Found: FindBoundaries(m, root)}
	bases := map[string][][]jsonv.Value{}
	regexFiles := map[string]bool{}
	decodedFiles := map[string][]lang.Decoded{}
	pyTypes := map[string][]LocalType{}
	for _, f := range m.Exports {
		regex, seen := regexFiles[f.File]
		if !seen {
			text, _ := os.ReadFile(filepath.Join(root, f.File))
			regex = UsesRegex(m.Language, string(text))
			regexFiles[f.File] = regex
			if m.Language == core.LangTS {
				decodedFiles[f.File] = ts.ScanFile(f.File, string(text)).Decoded
			}
		}
		var decoded []string
		for _, d := range decodedFiles[f.File] {
			if d.Function == f.Name {
				decoded = append(decoded, "`"+d.Param+"`")
			}
		}
		if len(decoded) > 0 {
			g.Decoded = append(g.Decoded, f.Name+" ("+strings.Join(decoded, ", ")+")")
		}
		hasString := false
		for _, p := range f.Params {
			hasString = hasString || strings.TrimSpace(p.TSType) == "string"
		}
		if regex && hasString {
			g.RegexFunctions = append(g.RegexFunctions, f.Name)
		}
		var types []LocalType
		if m.Language == core.LangPython {
			if _, ok := pyTypes[f.File]; !ok {
				pyTypes[f.File] = PythonTypes(root, f.File)
			}
			types = pyTypes[f.File]
		}
		all := GenerateTyped(f.Params, f.Name, count, 0, types)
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
			ShapeArgs(m.Language, i, f.Params, args)
			bases[f.Name] = append(bases[f.Name], args)
			g.Inputs = append(g.Inputs, splitKeywordOnly(f, args))
		}
	}
	for _, c := range m.Classes {
		for _, sc := range Scenarios(c, max(count, 20), 0) {
			g.Inputs = append(g.Inputs, sc)
		}
	}
	var lines []Input
	if inputsFile != "" {
		text, err := os.ReadFile(inputsFile)
		if err != nil {
			return nil, fmt.Errorf("reading --inputs: %w", err)
		}
		lines, err = ParseInputs(m, text, func(n int) string { return fmt.Sprintf("%s:%d", inputsFile, n) })
		if err != nil {
			return nil, err
		}
		g.Inputs = append(g.Inputs, lines...)
		g.FromFile = len(lines)
		// Calls with one leaf changed inside a JSON or base64-JSON argument of an input line.
		nested := NestedCases(lines, count)
		g.Inputs = append(g.Inputs, nested...)
		g.Nested = len(nested)
	}
	if count > 0 {
		g.addBoundaries(m, lines, bases)
	}
	return g, nil
}

// addBoundaries adds the inputs at the constants each function compares with, after every other
// input: the `--inputs` calls of the function are the first arguments they are put into, since
// those are calls a person knows to be real, then the generated ones.
func (g *Generated) addBoundaries(m *core.Manifest, lines []Input, bases map[string][][]jsonv.Value) {
	for _, f := range m.Exports {
		if len(g.Found.Functions[f.Name].Constants) == 0 {
			continue
		}
		seen := map[string]bool{}
		for _, in := range g.Inputs {
			if in.Fn == f.Name {
				seen[in.Value().String()] = true
			}
		}
		var from [][]jsonv.Value
		for _, in := range lines {
			if in.Fn == f.Name && len(in.Args) > 0 && (in.Kwargs == nil || len(in.Kwargs.Members()) == 0) && len(from) < boundaryBases-1 {
				from = append(from, in.Args)
			}
		}
		for _, args := range g.Found.Args(f, append(from, bases[f.Name]...), maxBoundaryInputs) {
			in := splitKeywordOnly(f, args)
			if key := in.Value().String(); !seen[key] {
				seen[key] = true
				g.Inputs = append(g.Inputs, in)
				g.Boundaries++
			}
		}
	}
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

// SplitKeywordOnly is the call of f an argument list makes: its keyword-only arguments, after the
// positional ones in args, go by name.
func SplitKeywordOnly(f core.Export, args []jsonv.Value) Input { return splitKeywordOnly(f, args) }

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
		if class, ok := v.Get("class"); ok {
			in, err := scenarioLine(m, v, class.Str())
			if err != nil {
				return nil, fmt.Errorf("%s: %s", at(i+1), err)
			}
			out = append(out, in)
			continue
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
			// Any kwargs but null or {} is refused on a language without keyword arguments first,
			// whatever its shape, then a shape other than an object (rust-anything's
			// harness.rs:438-460).
			if (kw.Kind() != jsonv.Object || len(kw.Members()) > 0) && !keywordArguments(m.Language) {
				return nil, fmt.Errorf(`%s: "kwargs" is only for %s, and this unit is %s: pass these arguments in "args"`, at(i+1), keywordLanguages(), m.Language.DisplayName())
			}
			if kw.Kind() != jsonv.Object {
				return nil, fmt.Errorf(`%s: "kwargs" must be an object of argument names to values`, at(i+1))
			}
			if keywordArguments(m.Language) {
				in.Kwargs = &kw
			}
		}
		out = append(out, in)
	}
	return out, nil
}

// scenarioLine reads a class line of `--inputs`: {"class", "ctor": [..], "calls": [{"method",
// "args"}]}. The drivers read ctor and calls as arrays; a line without them would record the
// driver's own error as if the original had thrown it.
func scenarioLine(m *core.Manifest, v jsonv.Value, class string) (Input, error) {
	var c *core.Class
	for i := range m.Classes {
		if m.Classes[i].Name == class {
			c = &m.Classes[i]
		}
	}
	if c == nil {
		return Input{}, fmt.Errorf("%s", unknownClass(m, class))
	}
	ctor, ok := v.Get("ctor")
	if !ok || ctor.Kind() != jsonv.Array {
		return Input{}, fmt.Errorf(`"ctor" must be an array of constructor arguments`)
	}
	calls, ok := v.Get("calls")
	if !ok || calls.Kind() != jsonv.Array {
		return Input{}, fmt.Errorf(`"calls" must be an array of {"method": name, "args": [..]} calls`)
	}
	in := Input{Class: class, Ctor: ctor.Items(), Calls: []jsonv.Value{}}
	if in.Ctor == nil {
		in.Ctor = []jsonv.Value{}
	}
	for n, call := range calls.Items() {
		name, _ := call.Get("method")
		args, hasArgs := call.Get("args")
		if call.Kind() != jsonv.Object || name.Kind() != jsonv.String || name.Str() == "" || !hasArgs || args.Kind() != jsonv.Array {
			return Input{}, fmt.Errorf(`"calls"[%d] must be {"method": name, "args": [..]}`, n)
		}
		known := false
		for _, e := range c.Methods {
			known = known || e.Name == name.Str()
		}
		if !known {
			var names []string
			for _, e := range c.Methods {
				names = append(names, e.Name)
			}
			return Input{}, fmt.Errorf("\"calls\"[%d]: `%s` is not a method of %s (methods: %s)", n, name.Str(), class, strings.Join(names, ", "))
		}
		in.Calls = append(in.Calls, callValue(name.Str(), args.Items()))
	}
	return in, nil
}

// callValue is one step of a scenario, {"args", "method"}, in the order rust-anything's
// recordings write it.
func callValue(method string, args []jsonv.Value) jsonv.Value {
	return jsonv.ObjectValue(
		jsonv.Member{Key: "args", Value: jsonv.ArrayValue(args...)},
		jsonv.Member{Key: "method", Value: jsonv.StringValue(method)},
	)
}

// keptMessage says that name stays in the original, with the reason when there is one: never an
// empty `()` (rust-anything's `unknown_function`).
func keptMessage(name, reason string) string {
	if reason == "" {
		return fmt.Sprintf("`%s` stays in the original, so it is not recorded", name)
	}
	return fmt.Sprintf("`%s` stays in the original (%s), so it is not recorded", name, reason)
}

// unknownFunction says why an `--inputs` line names a function the unit cannot record: it stays
// in the original, or it is not there, with what the unit does have (exports, classes), and
// never an empty list (rust-anything's `unknown_function`).
func unknownFunction(m *core.Manifest, name string) string {
	for _, k := range m.Kept {
		if k.Name == name {
			return keptMessage(name, k.Reason)
		}
	}
	var exports, classes []string
	for _, e := range m.Exports {
		exports = append(exports, e.Name)
	}
	for _, c := range m.Classes {
		classes = append(classes, c.Name)
	}
	sort.Strings(exports)
	sort.Strings(classes)
	var has []string
	if len(exports) > 0 {
		has = append(has, "exports: "+strings.Join(exports, ", "))
	}
	if len(classes) > 0 {
		has = append(has, "classes: "+strings.Join(classes, ", ")+`; a class goes in as {"class": name, "ctor": [..], "calls": [..]}`)
	}
	if len(has) == 0 {
		return fmt.Sprintf("`%s` is not an export of this unit, which has no exports or ported classes", name)
	}
	return fmt.Sprintf("`%s` is not an export of this unit (%s)", name, strings.Join(has, "; "))
}

// unknownClass says why an `--inputs` line names a class the unit has not ported, with the
// classes it has.
func unknownClass(m *core.Manifest, class string) string {
	for _, k := range m.Kept {
		if k.Name == class {
			return keptMessage(class, k.Reason)
		}
	}
	seen := map[string]bool{}
	var known []string
	for _, c := range m.Classes {
		if !seen[c.Name] {
			seen[c.Name] = true
			known = append(known, c.Name)
		}
	}
	sort.Strings(known)
	if len(known) == 0 {
		return fmt.Sprintf("`%s` is not a ported class of this unit, which has no ported classes", class)
	}
	return fmt.Sprintf("`%s` is not a ported class of this unit (classes: %s)", class, strings.Join(known, ", "))
}

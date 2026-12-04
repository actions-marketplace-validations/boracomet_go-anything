package gate

// Parity with the held-out half of rust-anything's src/fuzz.rs unit tests (`perturb_value`,
// `perturb_args`, `call_conforms`, `perturbed_cases`): in this tool the held-out inputs are
// gate's (heldout.go). Test-only: written by the parity slice of internal/fuzz. A difference
// from the reference ends its test in a PENDING skip that names it.

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func pfzJ(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func pfzGen(seed uint64) *gen { return &gen{r: rand.New(rand.NewPCG(seed, 1))} }

// pfzDiffer fails a test whose differences from the reference were collected, naming them.
func pfzDiffer(t *testing.T, ref string, diffs []string) {
	t.Helper()
	if len(diffs) > 0 {
		t.Errorf("%s; %s", strings.Join(diffs, "; "), ref)
	}
}

func pfzManifest(params ...core.Param) *core.Manifest {
	return &core.Manifest{Language: core.LangPython, Exports: []core.Export{{Name: "f", Params: params}}}
}

func pfzCase(t *testing.T, args, kwargs string) core.Case {
	t.Helper()
	c := core.Case{Fn: "f", Args: pfzJ(t, args).Items()}
	if kwargs != "" {
		v := pfzJ(t, kwargs)
		c.Kwargs = &v
	}
	return c
}

// perturbed are the held-out inputs made by changing a recorded call (the fresh ones left out).
func pfzPerturbed(m *core.Manifest, cases []core.Case, n int, seed uint64) []core.Case {
	inputs, fresh, _ := heldOutInputs(m, cases, n, seed)
	return inputs[fresh:]
}

// The reference's `each_perturbation_changes_the_value_and_keeps_its_type`.
func TestParityEachPerturbationChangesTheValueAndKeepsItsType(t *testing.T) {
	var diffs []string
	g := pfzGen(1)
	for i := 0; i < 200; i++ {
		s, ok := g.perturb(parseType("string"), jsonv.StringValue("Hello"))
		rs := []rune(s.Str())
		if !ok {
			t.Fatalf("the string was not perturbed: %s", s)
		}
		if s.Str() == "Hello" && !strings.Contains(strings.Join(diffs, ";"), "unchanged") {
			diffs = append(diffs, "a perturbed string can come back unchanged (a character replaced by itself)")
		}
		if len(rs) != 5 && !strings.Contains(strings.Join(diffs, ";"), "length") {
			diffs = append(diffs, fmt.Sprintf("a perturbed string changes its length (%q from \"Hello\"), the reference changes one character in place", s.Str()))
		}
		if len(rs) == 5 {
			differ := 0
			for i, r := range []rune("Hello") {
				if rs[i] != r {
					differ++
				}
			}
			if differ != 1 {
				t.Errorf("%q changes %d characters of \"Hello\"", s.Str(), differ)
			}
		}
		for _, c := range []struct{ ty, in, want string }{
			{"number", "7", "-7"}, {"int", "7", "-7"}, {"number", "-2.5", "2.5"}, {"boolean", "true", "false"},
		} {
			got, ok := g.perturb(parseType(c.ty), pfzJ(t, c.in))
			want, _ := pfzJ(t, c.want).Float()
			if f, isNum := got.Float(); !ok || (isNum && f != want) || (!isNum && got.String() != c.want) {
				t.Errorf("%s %s: %s", c.ty, c.in, got)
			}
		}
		list := pfzJ(t, `["a","b","c"]`)
		changed, ok := g.perturb(parseType("string[]"), list)
		if !ok || changed.String() == list.String() || len(changed.Items()) < 2 || len(changed.Items()) > 4 {
			t.Errorf("list: %s", changed)
		}
		for _, item := range changed.Items() {
			if item.Kind() != jsonv.String {
				t.Errorf("list item changed type: %s", changed)
			}
		}
	}
	pfzDiffer(t, "src/fuzz.rs each_perturbation_changes_the_value_and_keeps_its_type", diffs)
}

// The reference's `a_value_is_not_perturbed_when_that_would_change_its_type`.
func TestParityAValueIsNotPerturbedWhenThatWouldChangeItsType(t *testing.T) {
	var diffs []string
	g := pfzGen(2)
	for _, c := range []struct{ in, ty string }{
		{`{"a":1}`, "Record<string, number>"}, {`null`, "string | undefined"}, {`{"$num":"NaN"}`, "number"},
		{`{"$undefined":true}`, "number | undefined"}, {`"7"`, "number"},
	} {
		if v, ok := g.perturb(parseType(c.ty), pfzJ(t, c.in)); ok {
			t.Errorf("%s as %s became %s", c.in, c.ty, v)
		}
	}
	if v, ok := g.perturb(parseType("string[]"), pfzJ(t, `[]`)); ok {
		diffs = append(diffs, fmt.Sprintf("an empty list gains an item (%s), the reference leaves it as recorded", v))
	}
	if v, ok := g.perturb(parseType("string"), jsonv.StringValue("")); !ok || v.Str() != "a" {
		t.Errorf("an empty string gains one character: %s", v)
	}
	if v, ok := g.perturb(parseType("int"), pfzJ(t, "0")); !ok || v.String() != "1" {
		t.Errorf("0: %s", v)
	}
	same := pfzJ(t, `["x","x"]`)
	for i := 0; i < 50; i++ {
		if v, ok := g.perturb(parseType("string[]"), same); !ok {
			t.Fatal("a list of equal items can lose or gain one, and was left alone")
		} else if v.String() == same.String() {
			diffs = append(diffs, "swapping two equal items is taken as a change (the reference only removes or adds one)")
			break
		}
	}
	pfzDiffer(t, "src/fuzz.rs a_value_is_not_perturbed_when_that_would_change_its_type", diffs)
}

// The reference's `a_call_outside_its_declared_types_is_not_a_held_out_input`.
func TestParityACallOutsideItsDeclaredTypesIsNotAHeldOutInput(t *testing.T) {
	p := func(ty string) core.Param { return core.Param{Name: "p", TSType: ty} }
	vals := func(args ...string) []jsonv.Value {
		var vs []jsonv.Value
		for _, a := range args {
			vs = append(vs, pfzJ(t, a))
		}
		return vs
	}
	fits := func(params []core.Param, args ...string) bool { return fitsSignature(params, vals(args...), nil) }
	// The demo fixture's signature, `normalize(entries: readonly Entry[], prefix?: string)`: an
	// interface the unit declares is checked by its properties.
	types := []recording.LocalType{{Name: "Entry", Text: "export interface Entry { readonly key: string; readonly value: string | null }"}}
	entries := []core.Param{p("readonly Entry[]"), {Name: "prefix", TSType: "string", Optional: true}}
	ok := func(args ...string) bool { return fitsSignature(entries, vals(args...), types) }
	entry := `{"key":"k","value":null}`
	for _, good := range [][]string{
		{`[]`, `"p"`}, {`[` + entry + `,{"key":"a","value":"b"}]`, `"p"`},
		{`[` + entry + `]`, `{"$undefined":true}`}, {`[]`, `null`},
	} {
		if !ok(good...) {
			t.Errorf("%v was left out", good)
		}
	}
	// A non-list for a list, a list of things that are not entries, a number for a string.
	for _, bad := range []string{`0`, `true`, `{}`, `"x"`, `null`, `["a", 1]`, `[null]`, `[1]`, `[{"key": 1, "value": null}]`} {
		if ok(bad, `"p"`) {
			t.Errorf("%s passes for readonly Entry[]", bad)
		}
	}
	if ok(`[{"value": "v"}]`, `"p"`) {
		t.Error("a required property is missing")
	}
	if ok(`[]`, `3`) {
		t.Error("a number for an optional string")
	}
	for _, c := range []struct {
		ty, arg string
		want    bool
	}{
		{"'fast' | 'safe'", `"fast"`, true}, {"'fast' | 'safe'", `"slow"`, false},
		{"number", `{"$num":"NaN"}`, true}, {"string", `{"$utf16":[55357]}`, true},
		{"string", `{"$num":"NaN"}`, false}, {"string", `{"$undefined":true}`, false},
		{"number[]", `[1,"2"]`, false}, {"unknown", `0`, true}, {"Unknown", `0`, true},
		{"readonly Unknown[]", `[0,"x",null]`, true}, {"readonly Unknown[]", `0`, false},
	} {
		if got := fits([]core.Param{p(c.ty)}, c.arg); got != c.want {
			t.Errorf("%s for %s: %v", c.arg, c.ty, got)
		}
	}
	// A rest parameter and extra arguments are not judged.
	if !fits([]core.Param{{Name: "p", TSType: "number", Rest: true}}, `"anything"`) || !fits([]core.Param{p("string")}, `"a"`, `1`) {
		t.Error("a rest parameter or an extra argument was judged")
	}
}

// The reference's `lists_of_structured_values_and_literal_typed_strings_are_left_alone`.
func TestParityListsOfStructuredValuesAndLiteralTypedStringsAreLeftAlone(t *testing.T) {
	g := pfzGen(5)
	if v, ok := g.perturb(parseType("Opts[]"), pfzJ(t, `[{"id":1},{"id":2}]`)); ok {
		t.Errorf("a list of objects changed: %s", v)
	}
	if _, ok := g.perturb(parseType("string[][]"), pfzJ(t, `[["a","b"],["c"]]`)); !ok {
		t.Error("a list of lists of strings was left alone")
	}
	for _, lit := range []string{"'fast' | 'safe'", `"a" | "b"`, "`id-${number}`"} {
		m := pfzManifest(core.Param{Name: "mode", TSType: lit})
		for seed := uint64(0); seed < 20; seed++ {
			if got := pfzPerturbed(m, []core.Case{pfzCase(t, `["fast"]`, "")}, 5, seed); len(got) != 0 {
				t.Fatalf("%s: %s", lit, showCall(got[0]))
			}
		}
	}
	m := pfzManifest(core.Param{Name: "text", TSType: "string"})
	if got := pfzPerturbed(m, []core.Case{pfzCase(t, `["fast"]`, "")}, 5, 1); len(got) == 0 {
		t.Error("a string was left alone")
	}
}

// The reference's `a_call_keeps_its_arity_and_changes_one_argument`.
func TestParityACallKeepsItsArityAndChangesOneArgument(t *testing.T) {
	m := pfzManifest(core.Param{Name: "a", TSType: "string"}, core.Param{Name: "b", TSType: "number[]"}, core.Param{Name: "c", TSType: "Opts"})
	recorded := pfzCase(t, `["abc",[1,2,3],{"k":1}]`, "")
	touched := map[int]bool{}
	for seed := uint64(0); seed < 100; seed++ {
		got := pfzPerturbed(m, []core.Case{recorded}, 1, seed)
		if len(got) != 1 || len(got[0].Args) != 3 {
			t.Fatalf("seed %d: %v", seed, got)
		}
		var differing []int
		for i := range got[0].Args {
			if got[0].Args[i].String() != recorded.Args[i].String() {
				differing = append(differing, i)
			}
		}
		if len(differing) != 1 {
			t.Fatalf("seed %d: %s", seed, showCall(got[0]))
		}
		touched[differing[0]] = true
	}
	if len(touched) != 2 || !touched[0] || !touched[1] {
		t.Errorf("the object argument is left alone, the others both change: %v", touched)
	}
	only := pfzManifest(core.Param{Name: "c", TSType: "Opts"})
	if got := pfzPerturbed(only, []core.Case{pfzCase(t, `[{"k":1}]`, "")}, 1, 3); len(got) != 0 {
		t.Errorf("an argument that cannot change: %s", showCall(got[0]))
	}
}

// The reference's `perturbing_is_a_function_of_the_seed`.
func TestParityPerturbingIsAFunctionOfTheSeed(t *testing.T) {
	m := pfzManifest(core.Param{Name: "a", TSType: "string"}, core.Param{Name: "b", TSType: "number"})
	cases := []core.Case{pfzCase(t, `["some text",41]`, ""), pfzCase(t, `["other",2]`, ""), pfzCase(t, `["x",0]`, "")}
	show := func(seed uint64) string {
		var out []string
		for _, c := range pfzPerturbed(m, cases, 10, seed) {
			out = append(out, showCall(c))
		}
		return strings.Join(out, "\n")
	}
	if show(9) != show(9) {
		t.Error("one seed gave two sets")
	}
	if show(9) == show(10) {
		t.Error("seeds 9 and 10 gave one set")
	}
}

// The reference's `perturbed_cases_deduplicates_with_case_id_and_keeps_kwargs_separate`.
func TestParityPerturbedCasesDeduplicateAndKeepKwargsSeparate(t *testing.T) {
	m := pfzManifest(core.Param{Name: "flag", TSType: "boolean"})
	recorded := pfzCase(t, `[true]`, "")
	both := []core.Case{recorded, pfzCase(t, `[false]`, "")}
	if got, _, _ := heldOutInputs(m, both, 1, 7); len(got) != 0 {
		t.Errorf("a call the recording holds was made again: %s", showCall(got[0]))
	}
	// As the reference does: the recording holds [true], and the calls already made (seen)
	// [true] and [false] with keyword arguments; [false] without them is another call.
	have := map[string]bool{callKeyOf(recorded): true, callKeyOf(pfzCase(t, `[false]`, `{"k":1}`)): true}
	got := perturbedInputs(m, signaturesOf(m, ""), []core.Case{recorded}, 1, 7, have)
	if len(got) != 1 || len(got[0].Args) != 1 || got[0].Args[0].String() != "false" || got[0].Kwargs != nil {
		t.Errorf("[false] without kwargs is another call than [false] with them: %v", got)
	}
	// An empty kwargs object is no kwargs.
	empty := []core.Case{recorded, pfzCase(t, `[false]`, `{}`)}
	for _, c := range func() []core.Case { g, _, _ := heldOutInputs(m, empty, 1, 7); return g }() {
		if c.Args[0].String() == "false" {
			t.Errorf("a recorded call with empty kwargs ({}) is another call than one without, so it is made again: %s", showCall(c))
		}
	}
}

func pfzTag(suffix core.Param) *core.Manifest {
	return &core.Manifest{Language: core.LangPython, Exports: []core.Export{{Name: "f", Params: []core.Param{{Name: "text", TSType: "string"}, suffix}}}}
}

// The reference's `perturbed_cases_preserves_kwargs_and_perturbs_a_keyword_only_function`.
func TestParityPerturbedCasesPreserveKwargsAndPerturbAKeywordOnlyFunction(t *testing.T) {
	m := pfzTag(core.Param{Name: "suffix", TSType: "string", Optional: true, KeywordOnly: true})
	recorded := pfzCase(t, `["hi"]`, `{"suffix":"!"}`)
	var diffs []string
	for seed := uint64(0); seed < 20; seed++ {
		got := pfzPerturbed(m, []core.Case{recorded}, 1, seed)
		if len(got) != 1 || got[0].Fn != "f" || got[0].Kwargs == nil {
			t.Fatalf("seed %d: %v", seed, got)
		}
		if got[0].Kwargs.String() != `{"suffix":"!"}` || got[0].Args[0].Str() == "hi" {
			diffs = append(diffs, fmt.Sprintf("the keyword argument is perturbed and the positional one kept (%s); the reference keeps the keyword binding and changes the positional argument", showCall(got[0])))
			break
		}
	}
	pfzDiffer(t, "src/fuzz.rs perturbed_cases_preserves_kwargs_and_perturbs_a_keyword_only_function", diffs)
}

// The reference's `perturbed_cases_skip_a_call_whose_keyword_argument_is_outside_its_parameter`.
func TestParityPerturbedCasesSkipACallWhoseKeywordArgumentIsOutsideItsParameter(t *testing.T) {
	m := pfzTag(core.Param{Name: "suffix", TSType: "string", Optional: true, KeywordOnly: true})
	var diffs []string
	if got := pfzPerturbed(m, []core.Case{pfzCase(t, `["hi"]`, `{"suffix":5}`)}, 1, 7); len(got) != 0 {
		diffs = append(diffs, fmt.Sprintf("a recorded call whose keyword argument is outside its type (suffix 5 for a string) is perturbed into %s", showCall(got[0])))
	}
	if got := pfzPerturbed(m, []core.Case{pfzCase(t, `["hi"]`, `{"suffix":"!"}`)}, 1, 7); len(got) != 1 {
		t.Errorf("a fitting call: %d perturbed", len(got))
	}
	pfzDiffer(t, "src/fuzz.rs perturbed_cases_skip_a_call_whose_keyword_argument_is_outside_its_parameter", diffs)
}

// The reference's `all_keyword_calls_change_one_named_binding_and_keep_the_others`.
func TestParityAllKeywordCallsChangeOneNamedBindingAndKeepTheOthers(t *testing.T) {
	var diffs []string
	for _, c := range []struct{ ty, value, want string }{
		{"string", `"hi"`, ""}, {"number", `3`, "-3"}, {"int", `3`, "-3"}, {"boolean", `true`, "false"},
	} {
		m := &core.Manifest{Language: core.LangPython, Exports: []core.Export{{Name: "f", Params: []core.Param{
			{Name: "suffix", TSType: "'!'", KeywordOnly: true}, {Name: "text", TSType: c.ty, KeywordOnly: true},
		}}}}
		base := pfzCase(t, `[]`, `{"text":`+c.value+`,"suffix":"!","extra":9}`)
		got := pfzPerturbed(m, []core.Case{base}, 1, 7)
		if len(got) != 1 {
			t.Fatalf("%s: %d perturbed", c.ty, len(got))
		}
		kw := got[0].Kwargs
		suffix, _ := kw.Get("suffix")
		text, _ := kw.Get("text")
		if len(got[0].Args) != 0 || suffix.Str() != "!" || text.String() == c.value {
			t.Errorf("%s: %s", c.ty, showCall(got[0]))
		}
		if c.want != "" {
			want, _ := pfzJ(t, c.want).Float()
			if f, ok := text.Float(); (ok && f != want) || (!ok && text.String() != c.want) {
				t.Errorf("%s: text %s, want %s", c.ty, text, c.want)
			}
		}
		if extra, ok := kw.Get("extra"); (!ok || extra.String() != "9") && len(diffs) == 0 {
			diffs = append(diffs, "a keyword argument the signature does not name (`extra`) is dropped from the perturbed call; the reference keeps every other binding")
		}
		if len(kw.Members()) != 3 {
			t.Errorf("%s: %s keeps %d bindings", c.ty, kw, len(kw.Members()))
		}
		// These types have exactly one sign or boolean perturbation: with it made, none is left.
		if c.ty != "string" {
			have := map[string]bool{callKeyOf(base): true, callKeyOf(got[0]): true}
			if again := perturbedInputs(m, signaturesOf(m, ""), []core.Case{base}, 1, 7, have); len(again) != 0 {
				t.Errorf("%s: made again %s", c.ty, showCall(again[0]))
			}
		}
	}
	// The rest parameter is left out here: see TestParityHeldOutInputsOfALoneRestParameterDoNotCrash.
	for _, p := range []core.Param{{TSType: "'hi'"}, {TSType: "Opts"}} {
		p.Name, p.KeywordOnly = "text", true
		m := &core.Manifest{Language: core.LangPython, Exports: []core.Export{{Name: "f", Params: []core.Param{p}}}}
		for _, kwargs := range []string{`{}`, `{"unknown":"hi"}`, `{"text":"hi"}`} {
			if got := pfzPerturbed(m, []core.Case{pfzCase(t, `[]`, kwargs)}, 1, 7); len(got) != 0 {
				t.Errorf("%s %s: %s", p.TSType, kwargs, showCall(got[0]))
			}
		}
	}
	pfzDiffer(t, "src/fuzz.rs all_keyword_calls_change_one_named_binding_and_keep_the_others", diffs)
}

// The rest-parameter row of the reference's
// `all_keyword_calls_change_one_named_binding_and_keep_the_others`: a function whose one
// parameter is `...text: string`. The fresh draws for it (recording.Generate with salt
// splitmix(7)|0x100, as gate's held-out check calls it for seed 7) once recursed without end
// (recording.paramType made the rest slice its own element); the reference makes no input and
// goes on.
func TestParityHeldOutInputsOfALoneRestParameterDoNotCrash(t *testing.T) {
	p := core.Param{Name: "text", TSType: "string", Rest: true, KeywordOnly: true}
	m := &core.Manifest{Language: core.LangPython, Exports: []core.Export{{Name: "f", Params: []core.Param{p}}}}
	var diffs []string
	for _, kwargs := range []string{`{}`, `{"unknown":"hi"}`, `{"text":"hi"}`} {
		if got := pfzPerturbed(m, []core.Case{pfzCase(t, `[]`, kwargs)}, 1, 7); len(got) != 0 {
			diffs = append(diffs, fmt.Sprintf("a call with kwargs %s to a lone keyword rest parameter is perturbed into %s; the reference makes no input", kwargs, showCall(got[0])))
		}
	}
	pfzDiffer(t, "src/fuzz.rs all_keyword_calls_change_one_named_binding_and_keep_the_others", diffs)
}

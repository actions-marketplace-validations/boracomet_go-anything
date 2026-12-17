package recording

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// planFor plans the inputs of one function of a file, with and without its boundaries.
func planFor(t *testing.T, lang core.Lang, file, source string, count int, inputs string, params ...core.Param) (*Generated, []string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, file), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	inputsFile := ""
	if inputs != "" {
		inputsFile = filepath.Join(root, "inputs.jsonl")
		if err := os.WriteFile(inputsFile, []byte(inputs), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := &core.Manifest{Language: lang, Unit: file, Exports: []core.Export{{Name: "f", File: file, Line: 1, Params: params}}}
	g, err := Plan(m, root, count, inputsFile)
	if err != nil {
		t.Fatal(err)
	}
	var added []string
	for _, in := range g.Inputs[len(g.Inputs)-g.Boundaries:] {
		added = append(added, jsonv.ArrayValue(in.Args...).String())
	}
	return g, added
}

func TestPlanAddsTheBoundariesOfEachType(t *testing.T) {
	p := func(name, ts string) core.Param { return core.Param{Name: name, TSType: ts} }
	for _, c := range []struct {
		name         string
		lang         core.Lang
		file, source string
		param        core.Param
		want         []string
	}{
		{"number", core.LangTS, "a.ts", "export function f(a: number) { return a >= 7350 }", p("a", "number"), []string{"[7350.0]", "[7349.0]", "[7351.0]"}},
		{"a fraction steps by its last digit", core.LangTS, "a.ts", "export function f(a: number) { return a >= 12.25 }", p("a", "number"), []string{"[12.25]", "[12.24]", "[12.26]"}},
		{"int", core.LangPython, "a.py", "def f(a): return a > 7350", p("a", "int"), []string{"[7350]", "[7349]", "[7351]"}},
		{"int against a fraction stays an int", core.LangPython, "a.py", "def f(a): return a > 77.5", p("a", "int"), []string{"[77]", "[78]"}},
		{"uint is never negative", core.LangRust, "a.rs", "pub fn f(a: u64) -> bool { a > 0 || a < 18446744073709551615 }", p("a", "uint"), nil},
		{"int does not leave int32", core.LangJava, "A.java", "class A { static boolean f(int a) { return a == 2147483646 || a < 2147483647; } }", p("a", "int"), []string{"[2147483646]", "[2147483645]"}},
		{"a C char keeps its width", core.LangC, "a.c", "int f(signed char a) { return a >= 126 || a == 127 || a < 300; }", p("a", "int"), []string{"[126]", "[127]", "[125]"}},
		{"string", core.LangTS, "a.ts", "export function f(a: string) { return a === 'gift-card' || a.length > 41 }", p("a", "string"),
			[]string{`["gift-card"]`, `["` + strings.Repeat("a", 41) + `"]`, `["` + strings.Repeat("a", 40) + `"]`, `["` + strings.Repeat("a", 42) + `"]`}},
		{"an untyped parameter gets what it is compared with", core.LangPython, "a.py", "def f(a): return a > 7350 or a == 'gift'", p("a", "unknown"), []string{"[7350]", `["gift"]`, "[7349]", "[7351]"}},
		{"an optional one", core.LangTS, "a.ts", "export function f(a?: number) { return a! >= 7350 }", core.Param{Name: "a", TSType: "number", Optional: true}, []string{"[7350.0]", "[7349.0]", "[7351.0]"}},
		{"another type gets nothing", core.LangTS, "a.ts", "export function f(a: boolean) { return a == 7350 }", p("a", "boolean"), nil},
	} {
		_, added := planFor(t, c.lang, c.file, c.source, 20, "", c.param)
		if c.name == "uint is never negative" {
			if !slices.Contains(added, "[18446744073709551614]") || slices.ContainsFunc(added, func(s string) bool { return strings.Contains(s, "-") || s == "[18446744073709551616]" }) {
				t.Errorf("%s: %q", c.name, added)
			}
			continue
		}
		if !slices.Equal(added, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, added, c.want)
		}
	}
}

// What the ported generators make stays first and as it was.
func TestBoundariesComeAfterEveryOtherInput(t *testing.T) {
	params := []core.Param{{Name: "a", TSType: "number"}, {Name: "s", TSType: "string"}}
	inputs := `{"fn":"f","args":[5,"real"]}` + "\n"
	with, added := planFor(t, core.LangTS, "a.ts", "export function f(a: number, s: string) { return a >= 7350 }", 20, inputs, params...)
	without, none := planFor(t, core.LangTS, "a.ts", "export function f(a: number, s: string) { return a }", 20, inputs, params...)
	if len(none) != 0 || without.Boundaries != 0 || with.Boundaries == 0 {
		t.Fatalf("boundaries: %d and %d", with.Boundaries, without.Boundaries)
	}
	if !reflect.DeepEqual(with.Inputs[:len(without.Inputs)], without.Inputs) {
		t.Error("the inputs before the boundaries changed")
	}
	// Another argument can hide the comparison: each value goes into several calls, and first
	// into the ones a person gave.
	if added[0] != `[7350.0,"real"]` || len(added) != 3*boundaryBases {
		t.Errorf("added %q", added)
	}
	if off, _ := planFor(t, core.LangTS, "a.ts", "export function f(a: number, s: string) { return a >= 7350 }", 0, inputs, params...); off.Boundaries != 0 {
		t.Error("--cases 0 generated boundaries")
	}
}

func TestBoundariesOfAField(t *testing.T) {
	m := core.Param{Name: "o", TSType: "{ total: number; kind: string }"}
	_, added := planFor(t, core.LangTS, "a.ts", "export function f(o: {total: number; kind: string}) { return o.total >= 7350 || o.kind === 'gift' }", 20, "", m)
	has := func(text string) bool {
		return slices.ContainsFunc(added, func(s string) bool { return strings.Contains(s, text) })
	}
	if !has(`"total":7350`) || !has(`"total":7351`) || !has(`"kind":"gift"`) {
		t.Errorf("added %q", added)
	}
}

func TestUntested(t *testing.T) {
	root := t.TempDir()
	src := "def f(a, *, s='x'):\n    return a >= 7350 or s == 'gift' or a * 2 > 9\n"
	if err := os.WriteFile(filepath.Join(root, "a.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Language: core.LangPython, Unit: "a.py", Exports: []core.Export{{Name: "f", File: "a.py", Line: 1,
		Params: []core.Param{{Name: "a", TSType: "int"}, {Name: "s", TSType: "string", KeywordOnly: true}}}}}
	kw := mustParse(`{"s":"gift"}`)
	found := FindBoundaries(m, root)
	missed, total := found.Untested(m, []core.Case{{Fn: "f", Args: mustParse(`[7351]`).Items(), Kwargs: &kw}})
	if total != 2 || len(missed) != 1 || missed[0].String() != "f: a = 7350 (a.py:2)" || !missed[0].Direct {
		t.Errorf("total %d, missed %+v", total, missed)
	}
	if missed, _ = found.Untested(m, []core.Case{{Fn: "f", Args: mustParse(`[7350]`).Items(), Kwargs: &kw}}); len(missed) != 0 {
		t.Errorf("missed %+v", missed)
	}
}

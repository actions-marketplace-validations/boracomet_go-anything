package codegen

import (
	"go/token"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestTypesMapToGo(t *testing.T) {
	for ts, want := range map[string]string{
		"string":                          "string",
		"number":                          "float64",
		"int":                             "int64",
		"boolean":                         "bool",
		"pybytes":                         "[]byte",
		"pypath":                          "string",
		"string[]":                        "[]string",
		"Array<int>":                      "[]int64",
		"readonly number[]":               "[]float64",
		"(string | null)[]":               "[]*string",
		"int | undefined":                 "*int64",
		"string | null":                   "*string",
		"'a' | 'b'":                       "string",
		"'a' | 'b' | undefined":           "*string",
		"Record<string, int>":             "*goany.Map[int64]",
		"Record<string, string[]>":        "*goany.Map[[]string]",
		"Record<string, int> | undefined": "*goany.Map[int64]",
		"{ n: number }":                   "goany.Value",
		"string | number":                 "goany.Value",
		"Promise<string>":                 "string",
		"x is Leaf":                       "bool",
		"void":                            "",
		"Map<string, number>":             "goany.Value",
		"unknown":                         "goany.Value",
	} {
		if got := GoType(ParseType(ts)); got != want {
			t.Errorf("GoType(%q) = %q, want %q", ts, got, want)
		}
	}
	if !ParseType("string | null").Null || ParseType("string | undefined").Null || ParseType("string | null | undefined").Null {
		t.Error("only a union with null and no undefined gives JS null for nil")
	}
}

func TestParamTypes(t *testing.T) {
	for _, c := range []struct {
		p    core.Param
		want string
	}{
		{core.Param{Name: "sep", TSType: "string", Optional: true, Default: `"-"`}, "string"},
		{core.Param{Name: "n", TSType: "int", Optional: true, Default: "1"}, "int64"},
		{core.Param{Name: "n", TSType: "int", Optional: true, Default: "DEFAULT"}, "*int64"},
		{core.Param{Name: "n", TSType: "int", Optional: true}, "*int64"},
		{core.Param{Name: "xs", TSType: "number", Rest: true}, "[]float64"},
		{core.Param{Name: "xs", TSType: "number[]", Rest: true}, "[]float64"},
		{core.Param{Name: "d", TSType: "Record<string, int>"}, "goany.Value"},
		{core.Param{Name: "ds", TSType: "Record<string, int>[]"}, "[]goany.Value"},
	} {
		if got := GoType(ParamType(c.p)); got != c.want {
			t.Errorf("ParamType(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
}

func TestLiteralDefaults(t *testing.T) {
	for d, want := range map[string]bool{`"-"`: true, `'x'`: true, "1": true, "1_000": true, "2.5": true, "1e3": true, "-1": true,
		"True": true, "false": true, "None": false, "null": false, "[]": false, `"a\n"`: false, `"it's"`: false, "SEP": false, "f()": false} {
		if got := HasLiteralDefault(core.Param{Optional: true, Default: d}); got != want {
			t.Errorf("HasLiteralDefault(%s) = %v", d, got)
		}
	}
}

func TestGoNames(t *testing.T) {
	for name, want := range map[string]string{"slugify": "Slugify", "word_counts": "WordCounts", "sortInPlace": "SortInPlace", "parseHTTPHeader": "ParseHTTPHeader", "$id": "Id", "_private": "Private", "2fa": "X2fa", "to-snake": "ToSnake", "": "X"} {
		if got := GoExported(name); got != want {
			t.Errorf("GoExported(%q) = %q, want %q", name, got, want)
		}
	}
	// Go exports a name whose first letter is upper case: a letter that has none gets the X.
	for name, want := range map[string]string{"é": "É", "größe": "Größe", "名前": "X名前", "get_名前": "Get名前", "ßeta": "Xßeta", "नाम": "Xनम", "_名": "X名"} {
		got := GoExported(name)
		if got != want || !token.IsIdentifier(got) || !token.IsExported(got) {
			t.Errorf("GoExported(%q) = %q, want the exported name %q", name, got, want)
		}
	}
	c := &core.Manifest{Language: core.LangC, Exports: []core.Export{{Name: "名_a"}, {Name: "名A"}}}
	if a, b := ExportGoName(c, "名_a"), ExportGoName(c, "名A"); a != "X名_a" || b != "X名A" {
		t.Errorf("two C names that meet: %q and %q", a, b)
	}
	for name, want := range map[string]string{"max_length": "maxLength", "text": "text", "type": "type_", "func": "func_", "XMLDoc": "xmlDoc", "1st": "v1st"} {
		if got := GoLocal(name); got != want {
			t.Errorf("GoLocal(%q) = %q, want %q", name, got, want)
		}
	}
}

func manifest(lang core.Lang, exports ...core.Export) *core.Manifest {
	return &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "src/m", Language: lang, Kind: core.BridgeCShared, ModuleName: "m-go", Exports: exports}
}

func TestTwoExportsThatBecomeOneGoNameAreRefused(t *testing.T) {
	_, err := Plan(manifest(core.LangPython, core.Export{Name: "foo_bar"}, core.Export{Name: "fooBar"}))
	if err == nil || !strings.Contains(err.Error(), "FooBar") {
		t.Fatal(err)
	}
	_, err = Plan(manifest(core.LangPython, core.Export{Name: "f", Mutates: []string{"nope"}}))
	if err == nil || !strings.Contains(err.Error(), "not one of its parameters") {
		t.Fatal(err)
	}
}

func TestGeneratedGoIsFormattedAndHoldsTheContract(t *testing.T) {
	m := manifest(core.LangTS,
		core.Export{Name: "push", File: "src/m.ts", Line: 3, Returns: "void", Mutates: []string{"xs"}, Prints: true,
			Params: []core.Param{{Name: "xs", TSType: "number[]"}, {Name: "stdout", TSType: "string"}}},
		core.Export{Name: "count", File: "src/m.ts", Line: 9, Returns: "Record<string, number>", Params: []core.Param{{Name: "type", TSType: "string"}}},
		core.Export{Name: "noop", File: "src/m.ts", Line: 12, Returns: "void"},
	)
	port, err := PortGo(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func Push(xs *[]float64, stdout_ string, stdout *strings.Builder) error {",
		`panic("go-anything: not ported: push")`,
		"func Count(type_ string) (*goany.Map[float64], error) {",
		"func Noop() error {",
		`"m_go/goany"`,
	} {
		if !strings.Contains(string(port), want) {
			t.Errorf("port.go lacks %q:\n%s", want, port)
		}
	}
	wire, err := WireGo(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`callPush,`,
		"err = port.Push(&arg0, arg1, &stdout)",
		`ans := goany.Return(goany.Undefined(), err)`,
		`ans.After("xs", goany.EncSlice(goany.EncFloat)(arg0))`,
		"err := port.Noop()",
		"plainObject(goany.EncMap(goany.EncFloat)(m))",
	} {
		if !strings.Contains(string(wire), want) {
			t.Errorf("wire.go lacks %q:\n%s", want, wire)
		}
	}
	main, err := MainGo(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"//export GoAnythingCall", "//export GoAnythingFree", "C.CBytes(out)"} {
		if !strings.Contains(string(main), want) {
			t.Errorf("main.go lacks %q", want)
		}
	}
	if string(GoMod(m)) != "module m_go\n\ngo 1.25\n" {
		t.Errorf("go.mod: %s", GoMod(m))
	}
}

func TestWrappersKeepTheOriginalSignature(t *testing.T) {
	py := manifest(core.LangPython, core.Export{Name: "slugify", File: "src/m.py", Line: 1, Returns: "string", Params: []core.Param{
		{Name: "text", TSType: "string"},
		{Name: "sep", TSType: "string", Optional: true, Default: `"-"`},
		{Name: "max_length", TSType: "int | undefined", Optional: true, Default: "None", KeywordOnly: true},
		{Name: "flags", TSType: "int", Optional: true, Default: "DEFAULT"},
	}}, core.Export{Name: "join", File: "src/m.py", Returns: "string", Params: []core.Param{{Name: "parts", TSType: "string", Rest: true}}})
	init, err := PythonInit(py, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`def slugify(text, sep="-", *, max_length=None, flags=_MISSING):`,
		`return _call("slugify", (text, sep, max_length, flags), ())`,
		`def join(*parts):`,
		`return _call("join", (list(parts),), ())`,
	} {
		if !strings.Contains(string(init), want) {
			t.Errorf("__init__.py lacks %q", want)
		}
	}
	ts := manifest(core.LangTS, core.Export{Name: "pad", File: "src/m.ts", Returns: "string", IsAsync: true, Mutates: []string{"xs"}, Params: []core.Param{
		{Name: "xs", TSType: "string[]"}, {Name: "width", TSType: "number", Optional: true, Default: "4"}, {Name: "rest", TSType: "string[]", Rest: true}}})
	ts.Kept = []core.Kept{{Name: "helper", File: "src/m.ts", Reason: "generic"}}
	cjs, err := IndexCJS(ts)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"async function pad(xs, width = 4, ...rest) {",
		`return call("pad", [xs, width, rest], [[0, "xs"]])`,
		"exports.pad = pad",
		`const original0 = lazy("../../src/m.ts")`,
		`Object.defineProperty(exports, "helper", { enumerable: true, get: function () { return original0.helper } })`,
	} {
		if !strings.Contains(string(cjs), want) {
			t.Errorf("index.cjs lacks %q:\n%s", want, cjs)
		}
	}
}

package codegen

import (
	"fmt"
	"math"
	"os/exec"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/codegen/goany"
	"github.com/boracomet/go-anything/internal/core"
)

// Ports of rust-anything's unit tests of src/bridge.rs (the type mapping and names), src/codegen.rs,
// src/codegen_py.rs, src/wire.rs and src/codegen_tswire.rs whose promise holds for the Go port
// module (docs/parity/core.md section 1). Each test names the reference test it ports.

// pcgGo is the Go type the dialect type ts becomes in port.go.
func pcgGo(ts string) string { return GoType(ParseType(ts)) }

// maps_ts_types (bridge.rs): the reference's rows, with Go's types for Rust's.
func TestParityMapsTSTypes(t *testing.T) {
	for ts, want := range map[string]string{
		"string":                          "string",
		"readonly string[]":               "[]string",
		"Array<number>":                   "[]float64",
		"string | undefined":              "*string",
		"'a' | 'b'":                       "string",
		"Promise<boolean>":                "bool",
		"Map<string, number>":             "goany.Value",
		"string | number":                 "goany.Value",
		"Record<string, string | number>": "*goany.Map[goany.Value]",
		"(string | undefined)":            "*string",
		"(a) | (b)":                       "goany.Value",
	} {
		if got := pcgGo(ts); got != want {
			t.Errorf("%q is %q in port.go, want %q", ts, got, want)
		}
	}
	// A dictionary the caller passes is a goany.Value, since a caller may pass other shapes; the
	// reference maps both directions to serde_json::Value.
	if got := GoType(ParamType(core.Param{Name: "d", TSType: "Record<string, string | number>"})); got != "goany.Value" {
		t.Errorf("a Record parameter is %q", got)
	}
}

// balanced_wants_parentheses_closed_in_order (bridge.rs).
func TestParityBalancedWantsParenthesesClosedInOrder(t *testing.T) {
	for ts, want := range map[string]bool{"": true, "string | null": true, "(a) | (b)": true, "(() => void)": true, "(a))(": false, "(a": false} {
		if got := balanced(ts); got != want {
			t.Errorf("balanced(%q) = %v, want %v", ts, got, want)
		}
	}
}

// split_top_splits_outside_brackets_only (bridge.rs).
func TestParitySplitTopSplitsOutsideBracketsOnly(t *testing.T) {
	for _, c := range []struct {
		ts   string
		sep  rune
		want []string
	}{
		{"string | null", '|', []string{"string", "null"}},
		{"Map<string, number> | null", '|', []string{"Map<string, number>", "null"}},
		{"Map<string, number>, [a, b], {c: d}", ',', []string{"Map<string, number>", "[a, b]", "{c: d}"}},
		{" | a || ", '|', []string{"a"}},
	} {
		if got := SplitTop(c.ts, c.sep); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("SplitTop(%q, %q) = %q, want %q", c.ts, c.sep, got, c.want)
		}
	}
}

// split_top_does_not_close_a_bracket_at_an_arrow (bridge.rs).
func TestParitySplitTopDoesNotCloseABracketAtAnArrow(t *testing.T) {
	if got := SplitTop("(() => void) | null", '|'); fmt.Sprint(got) != fmt.Sprint([]string{"(() => void)", "null"}) {
		t.Errorf("%q", got)
	}
	if got := SplitTop("Map<string, () => number> | undefined", '|'); fmt.Sprint(got) != fmt.Sprint([]string{"Map<string, () => number>", "undefined"}) {
		t.Errorf("%q", got)
	}
	// The reference's Option<serde_json::Value>: a nullable JSON value, which in Go is a
	// goany.Value that may hold null, and nil crosses back as null.
	if p := ParseType("(() => void) | null"); GoType(p) != "goany.Value" || !p.Null {
		t.Errorf("%+v", p)
	}
}

// makes_rust_names (bridge.rs): the Go names of the same exports. Go escapes no keyword in an
// exported name (`type` is Type), and a PHP method's class joins its name.
func TestParityMakesGoNames(t *testing.T) {
	for name, want := range map[string]string{
		"fuzzyScore": "FuzzyScore", "type": "Type", "toURL": "ToURL", "parseHTMLString": "ParseHTMLString",
		"box": "Box", "yield": "Yield", "try": "Try", "self": "Self", "Super": "Super",
		"Str::length": "StrLength", "Arr::length": "ArrLength", "HTTPClient::getURL": "HTTPClientGetURL",
	} {
		if got := GoExported(name); got != want {
			t.Errorf("GoExported(%q) = %q, want %q", name, got, want)
		}
	}
}

// camel_case_joins_snake_case_words, camel_case_keeps_names_without_underscores_and_drops_a_trailing_one
// (codegen.rs): the reference camel-cases a Rust name; a Go parameter name is camel-cased the same way.
func TestParityCamelCaseJoinsSnakeCaseWords(t *testing.T) {
	for name, want := range map[string]string{"a_b_c": "aBC", "snake_case_name": "snakeCaseName", "parse_http_2_xml": "parseHttp2Xml", "a__b": "aB"} {
		if got := GoLocal(name); got != want {
			t.Errorf("GoLocal(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParityCamelCaseKeepsNamesWithoutUnderscoresAndDropsATrailingOne(t *testing.T) {
	for name, want := range map[string]string{"name": "name", "alreadyCamel": "alreadyCamel", "name_": "name"} {
		if got := GoLocal(name); got != want {
			t.Errorf("GoLocal(%q) = %q, want %q", name, got, want)
		}
	}
	// The reference's camel_case("") is ""; a Go parameter needs a name, so an empty one is `arg`.
	if got := GoLocal(""); got != "arg" {
		t.Errorf("GoLocal(\"\") = %q", got)
	}
}

// none_is_null_only_where_the_source_says_null (codegen.rs): nil crosses back to JS as null only
// where the declared type has null and no undefined. The alias half is in the bridge package
// (TestParityNoneIsNullFollowsAliasesTheTSPluginResolves), where the TS plugin resolves them.
func TestParityNoneIsNullOnlyWhereTheSourceSaysNull(t *testing.T) {
	for ts, want := range map[string]bool{
		`"length" | "other-work" | null`: true,
		"string | null":                  true,
		"Promise<string | null>":         true,
		"string | undefined":             false,
		"string | null | undefined":      false,
		"string":                         false,
		"Promise<string | undefined>":    false,
	} {
		if got := ParseType(ts).Null; got != want {
			t.Errorf("%q: null %v, want %v", ts, got, want)
		}
		if got := none(core.LangTS, ParseType(ts)) == "goany.Null()"; got != want {
			t.Errorf("%q: nil crosses back as null %v, want %v", ts, got, want)
		}
	}
	// A bare `null` result is a goany.Value the port fills with goany.Null(): no pointer, so no
	// nil to map.
	if got := pcgGo("null"); got != "goany.Value" {
		t.Errorf("null is %q", got)
	}
}

// binds_an_option_by_the_source_return_type (codegen.rs): the same port result (`*string`) is
// null in JS where the source returns `string | null` and undefined where it returns
// `string | undefined`, in both wires the wrapper and wire.go use.
func TestParityBindsAnOptionByTheSourceReturnType(t *testing.T) {
	m := &core.Manifest{Schema: core.ManifestSchema, Language: core.LangTS, ModuleName: "m-go", Unit: "m.ts", Exports: []core.Export{
		{Name: "refusal", File: "m.ts", Line: 1, Params: []core.Param{{Name: "raw", TSType: "string"}}, Returns: "string | null"},
		{Name: "maybe", File: "m.ts", Line: 2, Params: []core.Param{{Name: "raw", TSType: "string"}}, Returns: "string | undefined"},
	}}
	wire, err := WireGo(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wire), "goany.EncPtr(goany.EncString, goany.Null())") || !strings.Contains(string(wire), "goany.EncPtr(goany.EncString, goany.Undefined())") {
		t.Errorf("wire.go does not tell null from undefined by the source's result type:\n%s", wire)
	}
}

// reads_fit_the_port_types (wire.rs): what wire.go reads for each port type.
func TestParityReadsFitThePortTypes(t *testing.T) {
	for _, c := range []struct {
		lang core.Lang
		ts   string
		want string
	}{
		{core.LangPython, "string[]", "goany.ReadSlice(r, func(r *goany.Reader) string { return r.String() })"},
		{core.LangPython, "int | undefined", "goany.ReadPtr(r, func(r *goany.Reader) int64 { return r.Int() })"},
		{core.LangPython, "int", "r.Int()"},
		// JS has no integers: an `int` arrives as a float and must be whole.
		{core.LangTS, "int", "r.IntFromFloat()"},
		{core.LangPython, "unknown", "r.Value()"},
	} {
		if got := goRead(c.lang, ParseType(c.ts)); got != c.want {
			t.Errorf("%s %q reads %q, want %q", c.lang, c.ts, got, c.want)
		}
	}
	// What does not fit the wire keeps the JSON wire (the reference's `None` for a port type that
	// does not fit): an argument changed in place, and an optional of nothing.
	f, err := planFunc(core.Export{Name: "f", Params: []core.Param{{Name: "xs", TSType: "int[]"}}, Mutates: []string{"xs"}, Returns: "int"}, "F", nil)
	if err != nil {
		t.Fatal(err)
	}
	if Wired(core.LangPython, f) {
		t.Error("a function that changes its argument crossed the binary wire")
	}
	if wireable(core.LangPython, ParseType("void | undefined"), false) {
		t.Error("an optional of nothing crossed the binary wire")
	}
}

// writes_fit_the_port_types (wire.rs).
func TestParityWritesFitThePortTypes(t *testing.T) {
	want := "goany.WriteSlice(w, out, func(w *goany.Writer, x float64) { w.Float(x) })"
	if got := goWrite(core.LangPython, ParseType("number[]"), "out"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	var w goany.Writer
	goany.WriteSlice(&w, []float64{1.5, -2}, (*goany.Writer).Float)
	r := goany.NewReader(w.Bytes())
	if xs := goany.ReadSlice(r, (*goany.Reader).Float); fmt.Sprint(xs) != "[1.5 -2]" || r.Finish() != nil {
		t.Errorf("%v %v", xs, r.Finish())
	}
}

// a_scalar_float_under_an_untyped_declaration_keeps_nan_and_infinities (wire.rs): a port that
// returns a float64 where the declaration says `unknown` sends NaN and the infinities as
// markers, on both wires, never as null.
func TestParityAScalarFloatUnderAnUntypedDeclarationKeepsNaNAndInfinities(t *testing.T) {
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		v := goany.Float(f)
		if v.Kind() == goany.KindNull || !strings.Contains(v.String(), "$num") {
			t.Errorf("%v is %s on the JSON wire", f, v)
		}
		var w goany.Writer
		w.Float(f)
		r := goany.NewReader(w.Bytes())
		back := r.Float()
		if r.Finish() != nil || !(math.IsNaN(f) && math.IsNaN(back) || back == f) {
			t.Errorf("%v came back from the binary wire as %v", f, back)
		}
	}
	// A port whose result is float64 is encoded with goany.Float, whatever the declaration said
	// (refresh gives an `unknown` result the port's float64 the dialect `number`).
	if enc := encoder(core.LangTS, ParseType("number")); !strings.Contains(enc, "EncFloat") {
		t.Errorf("a float result is encoded with %s", enc)
	}
}

// the_argument_length_has_an_array_buffer_of_its_own (codegen_tswire.rs): the JS wire hands the
// argument length to the library by value, so no small typed array exists for an engine to move.
func TestParityTheArgumentLengthIsPassedByValue(t *testing.T) {
	rt := jsWireRuntime("table")
	if !strings.Contains(rt, "const uint8_t *in, size_t len") || !strings.Contains(rt, "wireFn(op, handle, wIn, at, wOut, wOut.length)") {
		t.Errorf("the length is not passed by value:\n%s", rt)
	}
	if strings.Contains(rt, "new Uint32Array(1)") {
		t.Error("a bare `new Uint32Array(1)` is the shape Bun relocates")
	}
}

// wide_objects_use_dynamic_keys_instead_of_truncating_field_indexes (codegen_tswire.rs): the Go
// binary wire writes an object's keys by name, so an object of 255, 256 or 257 fields comes back
// whole and in order.
func TestParityWideObjectsKeepEveryKey(t *testing.T) {
	for _, n := range []int{255, 256, 257} {
		var b strings.Builder
		b.WriteString("{")
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `"p%d":%d`, i, i)
		}
		b.WriteString("}")
		v, err := goany.Parse([]byte(b.String()))
		if err != nil {
			t.Fatal(err)
		}
		var w goany.Writer
		w.Value(v)
		r := goany.NewReader(w.Bytes())
		back := r.Value()
		if r.Finish() != nil || back.String() != v.String() {
			t.Errorf("an object of %d fields came back as %.80s...", n, back.String())
		}
	}
}

// maps_ts_shapes (codegen_tswire.rs): an object type crosses as a JSON value, a union of string
// literals as a string, unknown as JSON and a Record as an ordered map.
func TestParityMapsTSShapes(t *testing.T) {
	for ts, want := range map[string]string{
		"{ start: number; end: number; label?: string | null }": "goany.Value",
		"'a' | 'b'":              "string",
		"unknown":                "goany.Value",
		"Record<string, number>": "*goany.Map[float64]",
	} {
		if got := pcgGo(ts); got != want {
			t.Errorf("%q is %q, want %q", ts, got, want)
		}
	}
}

// the_cjs_codec_keeps_marker_shaped_data (codegen.rs): the wrapper's codec, run in node.
func TestParityTheCJSCodecKeepsMarkerShapedData(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	script := "const LIBRARY = 'none'\n" + jsRuntime + `
const assert = (ok, what) => { if (!ok) { console.error(what); process.exit(1) } }
const round = v => dec(JSON.parse(JSON.stringify(enc(v))))
const decode = text => dec(JSON.parse(text))
const plain = [
  { $map: [['a', 1]] },
  { $set: [1, 2] },
  { $date: '2024-01-01T00:00:00.000Z' },
  { $undefined: true },
  { $num: '-0' },
  { $bigint: '7' },
  { $utf16: [0xd800] },
  { $bytes: [1, 2] },
  { $buffer: [3, 4] },
  { $object: 'abc' },
  { $object: { $map: [['nested', 2]] } },
]
for (const v of plain) {
  const out = round(v)
  assert(out !== null && typeof out === 'object', 'plain object ' + JSON.stringify(v))
  assert(!(out instanceof Map || out instanceof Set || out instanceof Date || out instanceof Uint8Array || Buffer.isBuffer(out)), 'not revived as marker ' + JSON.stringify(v))
  assert(JSON.stringify(out) === JSON.stringify(v), 'roundtrip mismatch ' + JSON.stringify(v) + ' -> ' + JSON.stringify(out))
}
assert(JSON.stringify(decode('{"$object":"abc"}')) === '{"$object":"abc"}', 'non-object $object is left intact')
const realMap = new Map([[{ $map: [['k', 1]] }, { $object: 2 }]])
const backMap = round(realMap)
assert(backMap instanceof Map && backMap.size === 1, 'real Map preserved')
const [[mk, mv]] = [...backMap.entries()]
assert(!(mk instanceof Map) && JSON.stringify(mk) === '{"$map":[["k",1]]}', 'map key stays plain object')
assert(JSON.stringify(mv) === '{"$object":2}', 'map value stays plain object')
assert(round(new URL('https://example.com/a')) === 'https://example.com/a', 'toJSON is called before object walk')
const withToJson = round({ toJSON() { return { $map: [['k', 1]] } } })
assert(!(withToJson instanceof Map) && JSON.stringify(withToJson) === '{"$map":[["k",1]]}', 'toJSON marker output stays plain')
const keyedToJson = round({ item: [{ toJSON(k) { return k } }] })
assert(keyedToJson.item[0] === '0', 'toJSON receives array index key')
const namedToJson = round({ field: { toJSON(k) { return k } } })
assert(namedToJson.field === 'field', 'toJSON receives object property key')
const nonReentrant = round({ toJSON() { return { toJSON() { throw new Error('nested root toJSON invoked') }, ok: 1 } } })
assert(JSON.stringify(nonReentrant) === '{"ok":1}', 'toJSON replacement is not re-projected at the root')
const dt = new Date('2024-01-01T00:00:00.000Z')
assert(round(dt) instanceof Date && round(dt).toISOString() === dt.toISOString(), 'Date skips string toJSON and stays Date')
assert(Buffer.isBuffer(round(Buffer.from('hi'))) && round(Buffer.from('hi')).toString() === 'hi', 'Buffer skips Buffer.prototype.toJSON')
`
	out, err := exec.Command("node", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// converts_python_literals, integer_defaults_match_the_rust_parameter_type (codegen_py.rs): a
// literal default is written into the Python wrapper as the source spells it, and the port's
// decoders take it for the parameter's type (`-1_000` for a float, `2` for an int).
func TestParityIntegerDefaultsMatchTheParameterType(t *testing.T) {
	m := &core.Manifest{Schema: core.ManifestSchema, Language: core.LangPython, ModuleName: "m-go", Unit: "m.py", Exports: []core.Export{
		{Name: "scale", File: "m.py", Line: 1, Returns: "number", Params: []core.Param{
			{Name: "factor", TSType: "number", Optional: true, Default: "-1_000"},
			{Name: "count", TSType: "int", Optional: true, Default: "2"},
		}},
	}}
	init, err := PythonInit(m, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(init), "def scale(factor=-1_000, count=2):") {
		t.Errorf("__init__.py:\n%s", init)
	}
	port, err := PortGo(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(port), "func Scale(factor float64, count int64) (float64, error)") {
		t.Errorf("port.go:\n%s", port)
	}
	// Python sends the int -1000 for the float parameter: it reads as -1000.0.
	for text, want := range map[string]float64{"-1000": -1000, "2": 2} {
		v, _ := goany.Parse([]byte(text))
		if f, err := goany.Float64(v); err != nil || f != want {
			t.Errorf("%s as a float: %v %v", text, f, err)
		}
	}
	if v, _ := goany.Parse([]byte("2")); func() bool { n, err := goany.Int64(v); return err != nil || n != 2 }() {
		t.Error("2 as an int")
	}
}

// a_parameter_named_like_a_rust_keyword_keeps_its_raw_identifier (codegen_py.rs): the wrapper keeps
// the source's names (`def tag(type, ref=None)`), the port escapes a Go keyword (`type_`).
func TestParityAParameterNamedLikeAGoKeywordKeepsItsSourceName(t *testing.T) {
	m := &core.Manifest{Schema: core.ManifestSchema, Language: core.LangPython, ModuleName: "m-go", Unit: "m.py", Exports: []core.Export{
		{Name: "tag", File: "m.py", Line: 1, Returns: "string", Params: []core.Param{
			{Name: "type", TSType: "string"},
			{Name: "range", TSType: "string | undefined", Optional: true, Default: "None"},
		}},
	}}
	init, err := PythonInit(m, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(init), "def tag(type, range=None):") {
		t.Errorf("__init__.py:\n%s", init)
	}
	port, err := PortGo(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(port), "func Tag(type_ string, range_ *string) (string, error)") {
		t.Errorf("port.go:\n%s", port)
	}
}

// optional_object_params_bind_as_option_bound (codegen_py.rs): an optional structured parameter
// and an optional list take nil for None; a required structured one is a plain goany.Value.
func TestParityOptionalObjectParamsTakeNil(t *testing.T) {
	for _, c := range []struct {
		p    core.Param
		want string
	}{
		{core.Param{Name: "thresholds", TSType: "Record<string, number> | undefined", Optional: true, Default: "None"}, "goany.Value"},
		{core.Param{Name: "readings", TSType: "Record<string, number>"}, "goany.Value"},
		{core.Param{Name: "n", TSType: "int | undefined", Optional: true, Default: "None"}, "*int64"},
		{core.Param{Name: "s", TSType: "string"}, "string"},
		{core.Param{Name: "paths", TSType: "string[]", Optional: true, Default: "()"}, "*[]string"},
		{core.Param{Name: "xs", TSType: "number[] | undefined", Optional: true, Default: "None"}, "*[]float64"},
	} {
		if got := GoType(ParamType(c.p)); got != c.want {
			t.Errorf("%+v is %q, want %q", c.p, got, c.want)
		}
	}
}

// matches_js_indexing (bridge.rs, the reference's UTF16_RS helper module): a port of TS/JS code
// gets helpers that index strings in UTF-16 code units as JS does.
func TestParityAPortOfJSCodeGetsJSStringIndexing(t *testing.T) {
	for _, helper := range []string{"func Units(", "func IndexOf(", "func LastIndexOf(", "func SliceUnits("} {
		if !strings.Contains(string(Runtime), helper) {
			t.Fatalf("the goany runtime a TS/JS port gets has no %s...); bridge.rs:2778 (UTF16_RS)", helper)
		}
	}
	s := goany.Units("a👍b")
	if len(s) != 4 || goany.IndexOf(s, goany.Units("b"), 0) != 3 || goany.LastIndexOf(s, goany.Units("a")) != 0 || goany.SliceText(s, 3, 4) != "b" {
		t.Fatal(s)
	}
	// A cut surrogate pair: JS keeps the half, SliceUnits too, SliceText cannot.
	if half := goany.SliceUnits(goany.Units("😀"), 0, 1); len(half) != 1 || half[0] != 0xD83D {
		t.Fatal(half)
	}
	if goany.SliceText(goany.Units("😀"), 0, 1) != "�" || goany.ByteOffset("a👍b", 3) != 5 || goany.UTF16Offset("a👍b", 5) != 3 {
		t.Fatal("slice or offsets")
	}
}

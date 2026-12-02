package recording

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

func params(pairs ...string) []core.Param {
	var out []core.Param
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, core.Param{Name: pairs[i], TSType: pairs[i+1]})
	}
	return out
}

func text(args [][]jsonv.Value) string {
	var b strings.Builder
	for _, a := range args {
		b.WriteString(jsonv.ArrayValue(a...).String())
		b.WriteByte('\n')
	}
	return b.String()
}

func TestGeneratesDeterministicDistinctInputs(t *testing.T) {
	ps := params("q", "string", "t", "string")
	a, b := Generate(ps, "f", 50, 0), Generate(ps, "f", 50, 0)
	if text(a) != text(b) || len(a) != 50 {
		t.Fatalf("%d inputs, or two runs differ", len(a))
	}
	seen := map[string]bool{}
	for _, args := range a {
		seen[jsonv.ArrayValue(args...).String()] = true
	}
	if len(seen) != 50 {
		t.Fatalf("%d distinct of 50", len(seen))
	}
	if all := text(a); !strings.Contains(all, "😀") && !strings.Contains(all, "👍") {
		t.Fatal("no emoji in 50 string inputs")
	}
	if text(Generate(ps, "f", 50, 7)) == text(a) {
		t.Fatal("a salt gives the same inputs")
	}
}

func TestGeneratesValuesThatFitObjectTypes(t *testing.T) {
	cases := Generate(params("edits", "readonly { range: { start: number, end: number }, text: string }[]"), "f", 60, 0)
	fitting := 0
	for _, args := range cases {
		for _, e := range args[0].Items() {
			r, _ := e.Get("range")
			if s, ok := r.Get("start"); ok && (s.Kind() == jsonv.Number || s.Kind() == jsonv.Object) {
				fitting++
			}
		}
	}
	if fitting <= 20 {
		t.Fatalf("%d edits fit the shape", fitting)
	}
}

func TestCoversNumberEdgeCases(t *testing.T) {
	all := text(Generate(params("n", "number"), "f", 18, 0))
	if !strings.Contains(all, "NaN") || !strings.Contains(all, `"-0"`) {
		t.Fatal(all)
	}
}

func TestIntifyTurnsIntegralFloatsIntoInts(t *testing.T) {
	ps := params("a", "number", "b", "number", "c", "number", "d", "number")
	args := mustParse(`[3.0, -4.0, 0.0, 12345.0]`).Items()
	Intify(ps, args)
	if got := jsonv.ArrayValue(args...).String(); got != "[3,-4,0,12345]" {
		t.Fatal(got)
	}
	ps = params("a", "number", "b", "number", "c", "number", "d", "number", "e", "number")
	args = mustParse(`[2.5, -0.0, 1e15, -1e15, 999999999999999.0]`).Items()
	Intify(ps, args)
	if got := jsonv.ArrayValue(args...).String(); got != "[2.5,-0.0,1e15,-1e15,999999999999999]" {
		t.Fatal(got)
	}
	args = mustParse(`[3.0, 4.0, 5.0]`).Items()
	Intify(params("s", "string", "n", "number", "u", "unknown"), args)
	if got := jsonv.ArrayValue(args...).String(); got != "[3.0,4,5.0]" {
		t.Fatal(got)
	}
	args = mustParse(`["3.0"]`).Items()
	Intify(params("n", "number"), args)
	if got := jsonv.ArrayValue(args...).String(); got != `["3.0"]` {
		t.Fatal(got)
	}
}

func TestSplitKeywordOnly(t *testing.T) {
	kw := func(name, ts string) core.Param { return core.Param{Name: name, TSType: ts, KeywordOnly: true} }
	f := core.Export{Name: "f", Params: []core.Param{{Name: "a", TSType: "number"}, kw("sep", "string"), {Name: "b", TSType: "number"}, kw("end", "string")}}
	in := splitKeywordOnly(f, mustParse(`[1, "-", 2, "!"]`).Items())
	if got := in.Value().String(); got != `{"fn":"f","args":[1,2],"kwargs":{"sep":"-","end":"!"}}` {
		t.Fatal(got)
	}
	f.Params = []core.Param{{Name: "a", TSType: "number"}, kw("sep", "string")}
	in = splitKeywordOnly(f, mustParse(`[1, {"$undefined": true}]`).Items())
	if got := in.Value().String(); got != `{"fn":"f","args":[1],"kwargs":{}}` {
		t.Fatal(got)
	}
	f.Params = []core.Param{{Name: "a", TSType: "number"}, {Name: "b", TSType: "number"}}
	if got := splitKeywordOnly(f, mustParse(`[1, 2]`).Items()).Value().String(); got != `{"fn":"f","args":[1,2]}` {
		t.Fatal(got)
	}
	f.Params = []core.Param{kw("sep", "string")}
	if got := splitKeywordOnly(f, mustParse(`["-", 9]`).Items()).Value().String(); got != `{"fn":"f","args":[9],"kwargs":{"sep":"-"}}` {
		t.Fatal(got)
	}
}

// Floats are written as serde_json writes them, so a recording made by either tool holds the
// same text: integral floats keep ".0", which Python reads as a float.
func TestFloatLiteralIsSerdeJSONs(t *testing.T) {
	for f, want := range map[float64]string{
		0: "0.0", 1: "1.0", -2.5: "-2.5", 1e6: "1000000.0", 2147483648: "2147483648.0",
		9007199254740992: "9007199254740992.0", 1e16: "1e16", 1e21: "1e21", 0.1: "0.1",
		0.30000000000000004: "0.30000000000000004", 1e-7: "1e-7", 0.0001: "0.0001",
		5e-324: "5e-324", 1.7976931348623157e308: "1.7976931348623157e308", -7.5: "-7.5", 123.456: "123.456",
	} {
		if got := FloatLiteral(f); got != want {
			t.Errorf("FloatLiteral(%v) = %s, want %s", f, got, want)
		}
	}
}

func TestTrapsPutEveryTrapInEveryParameter(t *testing.T) {
	ps := params("s", "string", "n", "int", "x", "number", "o", "{ a: string }")
	base := Generate(ps, "f", 1, 0)[0]
	traps := TrapArgs(ps, base, false)
	all := text(traps)
	for _, want := range []string{`"İstanbul"`, "9223372036854775807", "-9223372036854775808", "1e21", `"$num":"-0"`, "5e-324"} {
		if !strings.Contains(all, want) {
			t.Errorf("no trap %s", want)
		}
	}
	for _, args := range traps {
		if !jsonv.Equal(args[3], base[3]) {
			t.Fatalf("a structured parameter got a trap: %s", jsonv.ArrayValue(args...))
		}
	}
	if withRegex := TrapArgs(ps, base, true); len(withRegex) != len(traps)+len(RegexTraps) {
		t.Fatalf("%d traps with regex, %d without", len(withRegex), len(traps))
	}
	if strings.Contains(text(TrapArgs(params("v", "Record<string, number>"), mustParse(`[{}]`).Items(), false)), "zebra") {
		t.Fatal("a Record parameter got the JSON traps")
	}
	if !strings.Contains(text(TrapArgs(params("v", "any"), mustParse(`[null]`).Items(), false)), "zebra") {
		t.Fatal("an any parameter missed the JSON traps")
	}
}

func TestUsesRegex(t *testing.T) {
	for src, want := range map[string]bool{
		"const r = /\\s+/g":                 true,
		"return name.split(/\\s+/)":         true,
		"new RegExp('a')":                   true,
		"// a comment\nconst x = a / b / c": false,
		"const half = n / 2":                false,
	} {
		if got := UsesRegex(core.LangTS, src); got != want {
			t.Errorf("UsesRegex(%q) = %v", src, got)
		}
	}
	if !UsesRegex(core.LangPython, "import re\n") || UsesRegex(core.LangPython, "import requests\n") {
		t.Error("python")
	}
}

func TestParseShape(t *testing.T) {
	s := ParseShape("{ readonly key: string, n?: number, kind: 'a' | 'b' }")
	if s.Kind != ShObject || len(s.Props) != 3 || s.Props[1].Name != "n" || !s.Props[1].Optional || s.Props[2].Shape.Kind != ShUnion {
		t.Fatalf("%+v", s)
	}
	if s := ParseShape("readonly string[]"); s.Kind != ShArray || s.Elem.Kind != ShStr {
		t.Fatalf("%+v", s)
	}
	if s := ParseShape("Record<string, Leaf>"); s.Kind != ShRef || s.Str != "Record" || len(s.Items) != 2 {
		t.Fatalf("%+v", s)
	}
	if s := ParseShape("{ [k: string]: number }"); s.Kind != ShObject || s.Index == nil || s.Index.Kind != ShNum {
		t.Fatalf("%+v", s)
	}
	if s := ParseShape("(a: number) => string"); s.Kind != ShAny {
		t.Fatalf("%+v", s)
	}
	if s := ParseShape("[int, string]"); s.Kind != ShTuple || len(s.Items) != 2 {
		t.Fatalf("%+v", s)
	}
}

func manifest(lang core.Lang) *core.Manifest {
	return &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "src/m.py", Language: lang, ModuleName: "m-go",
		Exports: []core.Export{{Name: "f", File: "src/m.py", Params: params("a", "int")}},
		Kept:    []core.Kept{{Name: "g", File: "src/m.py", Reason: "a generator"}}}
}

func TestParseInputs(t *testing.T) {
	m := manifest(core.LangPython)
	at := func(n int) string { return "in.jsonl:" + string(rune('0'+n)) }
	ins, err := ParseInputs(m, []byte("\uFEFF{\"fn\":\"f\",\"args\":[1],\"kwargs\":{\"b\":{\"$num\":\"NaN\"}}}\n\n{\"fn\":\"f\",\"args\":[]}\n"), at)
	if err != nil || len(ins) != 2 || ins[0].Kwargs == nil {
		t.Fatalf("%v %+v", err, ins)
	}
	for line, want := range map[string]string{
		`{"args":[]}`:                        `"fn" is missing`,
		`{"fn":"g","args":[]}`:               "stays in the original",
		`{"fn":"h","args":[]}`:               "`h` is not an export of this unit (exports: f)",
		`{"fn":"f","args":{}}`:               `"args" must be an array`,
		`{"fn":"f","args":[],"kwargs":[]}`:   `"kwargs" must be an object`,
		`{"class":"C","ctor":[],"calls":[]}`: "`C` is not a ported class of this unit, which has no ported classes",
		`{"fn":"f","args":[NaN]}`:            "record codec",
	} {
		if _, err := ParseInputs(m, []byte(line), at); err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "in.jsonl:1") {
			t.Errorf("%s: %v, want %q", line, err, want)
		}
	}
	if _, err := ParseInputs(manifest(core.LangTS), []byte(`{"fn":"f","args":[],"kwargs":{"a":1}}`), at); err == nil || !strings.Contains(err.Error(), "only for Python") {
		t.Errorf("TS kwargs: %v", err)
	}
}

// Ported from rust-anything's tests/recording.rs
// `record_inputs_says_what_a_kept_function_or_a_class_only_unit_does_have`.
func TestInputsSayWhatAKeptFunctionOrAClassOnlyUnitDoesHave(t *testing.T) {
	m := &core.Manifest{Schema: core.ManifestSchema, Root: ".", Unit: "counter.ts", Language: core.LangTS, ModuleName: "counter-go",
		Classes: []core.Class{{Name: "Counter", File: "counter.ts", Line: 1, Constructor: []core.Param{},
			Methods: []core.Export{{Name: "inc", Params: params("by", "number"), Returns: "number"}}}},
		Kept: []core.Kept{{Name: "whisper", File: "counter.ts", Line: 9, Reason: "uses locale"}}}
	refused := func(line string) string {
		_, err := ParseInputs(m, []byte(line), func(int) string { return "in" })
		if err == nil {
			t.Fatalf("%s was accepted", line)
		}
		return strings.TrimPrefix(err.Error(), "in: ")
	}
	if got := refused(`{"fn":"whisper","args":["Hi"]}`); got != "`whisper` stays in the original (uses locale), so it is not recorded" {
		t.Error(got)
	}
	unknown := refused(`{"fn":"inc","args":[1]}`)
	if !strings.Contains(unknown, "classes: Counter") || !strings.Contains(unknown, `"class": name`) || strings.Contains(unknown, "exports:") {
		t.Error(unknown)
	}
	if got := refused(`{"class":"Cnt","ctor":[],"calls":[]}`); got != "`Cnt` is not a ported class of this unit (classes: Counter)" {
		t.Error(got)
	}
	for line, want := range map[string]string{
		`{"class":"Counter","calls":[]}`:                                     `"ctor" must be an array`,
		`{"class":"Counter","ctor":[],"calls":{}}`:                           `"calls" must be an array`,
		`{"class":"Counter","ctor":[],"calls":[{"method":"inc"}]}`:           `"calls"[0] must be {"method": name, "args": [..]}`,
		`{"class":"Counter","ctor":[],"calls":[{"method":"dec","args":[]}]}`: "`dec` is not a method of Counter (methods: inc)",
	} {
		if got := refused(line); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %q", line, got, want)
		}
	}
	ins, err := ParseInputs(m, []byte(`{"class":"Counter","ctor":[],"calls":[{"method":"inc","args":[2]}]}`), func(int) string { return "in" })
	if err != nil || len(ins) != 1 || ins[0].Class != "Counter" || ins[0].Calls[0].String() != `{"args":[2],"method":"inc"}` {
		t.Fatalf("%v %+v", err, ins)
	}
}

func TestScenariosConstructThenCallAndReuseStrings(t *testing.T) {
	c := core.Class{Name: "LruCache", Constructor: params("capacity", "number"), Methods: []core.Export{
		{Name: "get", Params: params("key", "string"), Returns: "string | undefined"},
		{Name: "set", Params: append(params("key", "string"), params("value", "string")...), Returns: "string[]"},
	}}
	a, b := Scenarios(c, 50, 0), Scenarios(c, 50, 0)
	if len(a) != 50 {
		t.Fatalf("%d scenarios", len(a))
	}
	reused := 0
	for i, sc := range a {
		if sc.Class != "LruCache" || len(sc.Ctor) != 1 || len(sc.Calls) < 1 || len(sc.Calls) > 12 {
			t.Fatalf("%+v", sc)
		}
		if sc.Value().String() != b[i].Value().String() {
			t.Fatal("scenarios are not reproducible")
		}
		seen := map[string]bool{}
		for _, call := range sc.Calls {
			args, _ := call.Get("args")
			for _, x := range args.Items() {
				if x.Kind() == jsonv.String {
					if seen[x.Str()] {
						reused++
					}
					seen[x.Str()] = true
				}
			}
		}
	}
	if reused == 0 {
		t.Error("no scenario calls a method with a string seen earlier in it")
	}
	if Scenarios(c, 5, 0x9e37)[0].Value().String() == a[0].Value().String() {
		t.Error("another salt gave the same scenario")
	}
}

func TestPlanRefusesNothingToRecord(t *testing.T) {
	if _, err := Plan(manifest(core.LangPython), t.TempDir(), 0, ""); err == nil || !strings.Contains(err.Error(), "records nothing") {
		t.Fatal(err)
	}
}

func repoWithModule(t *testing.T) (string, *core.Manifest) {
	t.Helper()
	repo := t.TempDir()
	dir := filepath.Join(repo, "go", "m-go")
	for path, data := range map[string]string{"src/m.py": "def f(a):\n    return a\n", "go/m-go/x": ""} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, path), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, manifest(core.LangPython)
}

func TestAStaleOrAlteredRecordingIsNamed(t *testing.T) {
	dir, m := repoWithModule(t)
	fp, files, ok := Fingerprint(dir, m)
	if !ok || files != 1 || len(fp) != 16 {
		t.Fatalf("%s %d %v", fp, files, ok)
	}
	cases := "{\"fn\":\"f\",\"args\":[1],\"ok\":1,\"post\":true}\n{\"fn\":\"f\",\"args\":[2],\"ok\":2,\"post\":true}\n"
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases), 0o644); err != nil {
		t.Fatal(err)
	}
	m.FloatTolerance = 1e-9
	if err := SaveRecordedFrom(dir, m, fp, files, RecordedFrom{Generated: 2}); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadRecordedFrom(dir)
	if err != nil || saved.Cases != 2 || saved.Loosened.FloatTolerance == nil || saved.Fingerprint != fp {
		t.Fatalf("%v %+v", err, saved)
	}
	if Stale(dir, m) != "" || CasesTampered(dir) != "" {
		t.Fatal("a fresh recording is stale or tampered")
	}
	// Appending cases is fine; editing one is not.
	os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases+"{\"fn\":\"f\",\"args\":[3],\"ok\":3}\n"), 0o644)
	if why := CasesTampered(dir); why != "" {
		t.Fatal(why)
	}
	os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(strings.Replace(cases, `"ok":2`, `"ok":5`, 1)), 0o644)
	if why := CasesTampered(dir); !strings.Contains(why, "edited or removed") {
		t.Fatal(why)
	}
	os.WriteFile(filepath.Join(dir, "..", "..", "src", "m.py"), []byte("def f(a):\n    return a + 1\n"), 0o644)
	if why := Stale(dir, m); !strings.Contains(why, "changed since it was recorded") {
		t.Fatal(why)
	}
}

func TestKnownDiffsNeedAReasonAndAShape(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if e, err := KnownDiffs(dir); err != nil || e != nil {
		t.Fatal("a missing file is no entries")
	}
	write("// accepted\n{\"fn\":\"f\",\"args\":[1],\"actual\":{\"ok\":2},\"reason\":\"rounding\"}\n{\"fn\":\"g\",\"when\":\"int-beyond-i64\",\"reason\":\"big ints\"}\n")
	entries, err := KnownDiffs(dir)
	if err != nil || len(entries) != 2 || EntryLabel(entries[0]) != "f([1])" || EntryLabel(entries[1]) != "g when int-beyond-i64" {
		t.Fatalf("%v %v", err, entries)
	}
	for line, want := range map[string]string{
		`{"fn":"f","args":[1],"actual":{"ok":2}}`:                   "reason",
		`{"fn":"f","args":[1],"reason":"x"}`:                        "`actual`",
		`{"fn":"f","when":"always","reason":"x"}`:                   "can only be",
		`{"fn":"f","when":"int-beyond-i64","args":[],"reason":"x"}`: "drop its",
		`[1]`: "not a JSON object",
	} {
		write(line + "\n")
		if _, err := KnownDiffs(dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", line, err, want)
		}
	}
	if !HoldsIntBeyondInt64(mustParse(`[{"$int":"9223372036854775808"}]`)) || HoldsIntBeyondInt64(mustParse(`{"$int":"12"}`)) || HoldsIntBeyondInt64(mustParse(`{"$int":"x"}`)) {
		t.Error("HoldsIntBeyondInt64")
	}
}

func TestRTypeTreatsRecordsAsJSON(t *testing.T) {
	if got := paramType(core.Param{Name: "d", TSType: "Record<string, int>"}); got.Kind != codegen.JSON {
		t.Fatalf("%v", got)
	}
	if got := paramType(core.Param{Name: "d", TSType: "int", Optional: true, Default: "1"}); got.Kind != codegen.Opt {
		t.Fatalf("%v", got)
	}
}

// Ported from rust-anything's tests/recording.rs `a_changed_helper_makes_the_recording_stale`:
// the fingerprint covers what the unit imports from the rest of the repository.
func TestAChangedHelperMakesTheRecordingStale(t *testing.T) {
	for _, c := range []struct {
		lang                                        core.Lang
		unit, unitText, helper, helperText, changed string
	}{
		{core.LangPython, "calc.py", "from helper import double\n\n\ndef calc(n: int) -> int:\n    return double(n) + 1\n",
			"helper.py", "def double(n: int) -> int:\n    return n * 2\n", "def double(n: int) -> int:\n    return n * 3\n"},
		{core.LangTS, "calc.ts", "import { double } from './helper.ts'\nimport type { T } from './types'\n\nexport function calc(n: number): number {\n  return double(n) + 1\n}\n",
			"helper.ts", "export function double(n: number): number {\n  return n * 2\n}\n", "export function double(n: number): number {\n  return n * 3\n}\n"},
	} {
		root := t.TempDir()
		write := func(name, text string) {
			if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(c.unit, c.unitText)
		write(c.helper, c.helperText)
		write("types.ts", "export type T = number\n")
		write("other.py", "x = 1\n")
		moduleDir := filepath.Join(root, "go", "calc-go")
		if err := os.MkdirAll(moduleDir, 0o755); err != nil {
			t.Fatal(err)
		}
		m := &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: c.unit, Language: c.lang, ModuleName: "calc-go"}
		hash, files, ok := Fingerprint(moduleDir, m)
		if !ok || files != 2 {
			t.Fatalf("%s: %d files hashed, want the unit and its helper (a type-only import is erased)", c.lang, files)
		}
		if err := SaveRecordedFrom(moduleDir, m, hash, files, RecordedFrom{}); err != nil {
			t.Fatal(err)
		}
		write("other.py", "x = 2\n")
		write("types.ts", "export type T = string\n")
		if why := Stale(moduleDir, m); why != "" {
			t.Errorf("%s: a file the unit does not import made it stale: %s", c.lang, why)
		}
		write(c.helper, c.changed)
		if Stale(moduleDir, m) == "" {
			t.Errorf("%s: a changed helper left the recording fresh", c.lang)
		}
	}
}

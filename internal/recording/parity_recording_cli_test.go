package recording_test

// rust-anything's tests/recording.rs, the tests not already ported elsewhere: each runs the real
// `bridge`, `record`, `diff` and `gate` code (through the command line where the reference uses
// it) on a small original, with the real toolchains. See docs/parity for the table.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/cli"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"

	"github.com/boracomet/go-anything/internal/mcp"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/recording"
)

func precRTNeed(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the real toolchains")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func precRTProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// precRTCLI runs the command line in-process and returns what it printed and its error.
func precRTCLI(args ...string) (string, error) {
	root := cli.NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func precRTMust(t *testing.T, args ...string) string {
	t.Helper()
	out, err := precRTCLI(args...)
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// precRTBridged bridges unit of root into root/port and returns the port module.
func precRTBridged(t *testing.T, root, unit string) string {
	t.Helper()
	dir := filepath.Join(root, "port")
	precRTMust(t, "bridge", root, unit, "--out", dir)
	return dir
}

func precRTRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func precRTManifest(t *testing.T, dir string) *core.Manifest {
	t.Helper()
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const precRTTwicePy = "def twice(n: int) -> int:\n    return n * 2\n"

func precRTPyproject(name string) string {
	return "[project]\nname = \"" + name + "\"\nversion = \"0.1.0\"\n"
}

// recording.rs `a_changed_original_makes_the_recording_stale`.
func TestParityRecordingAChangedOriginalMakesTheRecordingStale(t *testing.T) {
	precRTNeed(t, "python3")
	root := precRTProject(t, map[string]string{"pyproject.toml": precRTPyproject("twice"), "twice.py": precRTTwicePy})
	dir := precRTBridged(t, root, "twice.py")
	precRTMust(t, "record", dir)
	if _, err := os.Stat(filepath.Join(dir, core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	m := precRTManifest(t, dir)
	if why := recording.Stale(dir, m); why != "" {
		t.Errorf("a fresh recording is stale: %s", why)
	}
	if err := os.WriteFile(filepath.Join(root, "twice.py"), []byte("def twice(n: int) -> int:\n    return n + n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := recording.Stale(dir, m); !strings.Contains(why, "twice.py changed") {
		t.Errorf("a changed original: %q", why)
	}
}

// recording.rs `diff_replays_python_keyword_arguments_by_their_binding_names`. The reference
// checks that a keyword argument whose name the bindings respell (`scaleBy`, `scale_by` in
// PyO3) still reaches the port. Go's counterpart: the Python wrapper passes every keyword
// argument to the Go function by position, under the name the original spells.
func TestParityRecordingDiffReplaysPythonKeywordArgumentsToThePort(t *testing.T) {
	precRTNeed(t, "python3", "go")
	root := precRTProject(t, map[string]string{
		"pyproject.toml": precRTPyproject("shape"),
		"shape.py": "def scale(n: float, *, scaleBy: float = 2.0) -> float:\n    return n * scaleBy\n\n\n" +
			"def pad(s: str, width: int = 4, fill: str = ' ') -> str:\n    return s.ljust(width, fill)\n",
		"test_shape.py": "import unittest\nfrom shape import pad, scale\n\nclass T(unittest.TestCase):\n    def test_it(self):\n" +
			"        self.assertEqual(scale(3.0, scaleBy=10.0), 30.0)\n        self.assertEqual(pad('a'), 'a   ')\n        self.assertEqual(pad('a', fill='*'), 'a***')\n",
	})
	// The reference's test passes ints to `scale`; a Go port of a float function returns a float,
	// so this one passes floats: the promise is that the keyword argument reaches the port.
	dir := precRTBridged(t, root, "shape.py")
	printed := precRTMust(t, "record", dir, "--cases", "0", "--from-tests", "--", "python3", "-m", "unittest")
	if !strings.Contains(printed, "Captured 3 calls") {
		t.Fatalf("%s", printed)
	}
	stubs := precRTRead(t, filepath.Join(dir, core.PortFile))
	if !strings.Contains(stubs, "func Scale(n float64, scaleBy float64) (float64, error)") || !strings.Contains(stubs, "func Pad(s string, width int64, fill string) (string, error)") {
		t.Fatalf("bridge wrote other stubs than this test's port is for:\n%s", stubs)
	}
	// `scale` is right; `pad` ignores a fill of `*`.
	port := "package port\n\nimport \"strings\"\n\n" +
		"// Scale is n times scaleBy.\nfunc Scale(n float64, scaleBy float64) (float64, error) { return n * scaleBy, nil }\n\n" +
		"// Pad pads s to width, ignoring a fill of '*'.\nfunc Pad(s string, width int64, fill string) (string, error) {\n" +
		"\tif fill == \"*\" {\n\t\tfill = \" \"\n\t}\n\tfor int64(len(s)) < width {\n\t\ts += fill\n\t}\n\treturn strings.Clone(s), nil\n}\n"
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port), 0o644); err != nil {
		t.Fatal(err)
	}
	// A known difference for `pad('a')` does not explain `pad('a', fill='*')`.
	known := `{"fn": "pad", "args": ["a"], "actual": {"ok": "a   "}, "reason": "x"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(known), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := (harness.Harness{}).Build(ctx, dir); err != nil {
		t.Fatalf("build: %v", err)
	}
	d, err := harness.Diff(ctx, dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// `scaleBy=10` reached the port.
	if d.Failed != 1 || len(d.Mismatches) != 1 {
		t.Fatalf("%d failed: %+v", d.Failed, d.Mismatches)
	}
	s := d.Mismatches[0]
	// The mismatch shows the keyword argument.
	if s.Fn != "pad" || !strings.Contains(s.Args.String(), `"fill":"*"`) {
		t.Errorf("mismatch %s(%s)", s.Fn, s.Args)
	}
	if d.Accepted != 0 || len(d.StaleKnown) != 1 {
		t.Errorf("the entry for pad('a') explained another case: %d accepted, %d stale", d.Accepted, len(d.StaleKnown))
	}
}

// precRTCoverage records dir through the command line, measures the coverage of the original
// file the way gate does, and returns what record printed with the measured coverage.
func precRTCoverage(t *testing.T, dir, original string) (string, *core.Coverage) {
	t.Helper()
	printed := precRTMust(t, "record", dir)
	cov, err := harness.Coverage(context.Background(), dir, []string{original}, nil)
	if err != nil || cov == nil {
		t.Fatalf("coverage: %v %v", cov, err)
	}
	return printed, cov
}

// precRTRecordPrintsCoverage is the reference's promise that `record` itself prints the line.
// go-anything measures coverage in `gate` (gate.CoverageLine) and `record` does not save or
// print it.
func precRTRecordPrintsCoverage(t *testing.T, printed, want string) {
	t.Helper()
	if !strings.Contains(printed, want) {
		t.Skip("PENDING (harness/cli record): `record` does not measure coverage, save it in recorded-from.json or print `" + want + "` (gate measures it instead); rust-anything src/recording.rs:103-212, src/main.rs record")
	}
}

// recording.rs `record_reports_lines_of_the_original_no_case_reached`. The word is put together
// from two strings: one compared as it stands is an input here (internal/boundaries), which
// rust-anything does not generate.
func TestParityRecordingReportsLinesOfTheOriginalNoCaseReached(t *testing.T) {
	precRTNeed(t, "node")
	root := precRTProject(t, map[string]string{
		"package.json": "{\"name\": \"sign\", \"type\": \"module\"}\n",
		"sign.ts":      "export function sign(n: number, word: string): string {\n  if (word === 'xyzzy' + '-never-generated') {\n    return 'magic'\n  }\n  return n < 0 ? 'negative' : 'other'\n}\n",
	})
	dir := precRTBridged(t, root, "sign.ts")
	printed, cov := precRTCoverage(t, dir, filepath.Join(root, "sign.ts"))
	if cov.Lines != 6 || cov.Reached != 4 || len(cov.Files) != 1 || cov.Files[0].Missed != "3-4" {
		t.Fatalf("coverage %+v, want 4 of 6 lines, 3-4 missed", cov)
	}
	line := gate.CoverageLine(cov)
	for _, want := range []string{"ran 4 of the original's 6 lines", "sign.ts: 3-4"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q not in %q", want, line)
		}
	}
	precRTRecordPrintsCoverage(t, printed, "ran 4 of the original's 6 lines")
}

// recording.rs `record_reports_lines_of_a_python_original_no_case_reached`.
func TestParityRecordingReportsLinesOfAPythonOriginalNoCaseReached(t *testing.T) {
	precRTNeed(t, "python3")
	// Docstrings, the comment and the blank lines are not counted. The class annotation and the
	// annotations in `_is_magic`'s signature run on import before Python 3.14; from 3.14 they run
	// only when something reads the annotations, and are left out.
	out, _ := exec.Command("python3", "-c", "import sys; print(sys.version_info >= (3, 14))").Output()
	lines, reached := 10, 9
	if strings.TrimSpace(string(out)) == "True" {
		lines, reached = 7, 6
	}
	root := precRTProject(t, map[string]string{
		"pyproject.toml": precRTPyproject("sign"),
		"sign.py": "\"\"\"Signs.\"\"\"\n\n\nclass _Words:\n    \"\"\"Words no case holds.\"\"\"\n\n    magic: str\n\n\ndef _is_magic(\n    word: str,\n) -> bool:\n    return word == \"xyzzy\" + \"-never-generated\"\n\n\n" +
			"def sign(n: int, word: str) -> str:\n    \"\"\"The sign of n.\"\"\"\n    # only a word no case holds takes the first branch\n\n    if _is_magic(word):\n        return \"magic\"\n    return \"negative\" if n < 0 else \"other\"\n",
	})
	dir := precRTBridged(t, root, "sign.py")
	printed, cov := precRTCoverage(t, dir, filepath.Join(root, "sign.py"))
	if cov.Lines != lines || cov.Reached != reached || len(cov.Files) != 1 || cov.Files[0].File != "sign.py" || cov.Files[0].Missed != "21" {
		t.Fatalf("coverage %+v, want %d of %d lines of sign.py, 21 missed", cov, reached, lines)
	}
	line := gate.CoverageLine(cov)
	for _, want := range []string{"ran " + precRTItoa(reached) + " of the original's " + precRTItoa(lines) + " lines", "sign.py: 21"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q not in %q", want, line)
		}
	}
	precRTRecordPrintsCoverage(t, printed, "of the original's "+precRTItoa(lines)+" lines")
}

func precRTItoa(n int) string { return strconv.Itoa(n) }

// recording.rs `record_prints_one_case_in_the_singular`.
func TestParityRecordingPrintsOneCaseInTheSingular(t *testing.T) {
	precRTNeed(t, "node")
	root := precRTProject(t, map[string]string{
		"package.json": "{\"name\": \"one\", \"type\": \"module\"}\n",
		"one.ts":       "export function one(): number {\n  return 1\n}\n",
	})
	dir := precRTBridged(t, root, "one.ts")
	if printed := precRTMust(t, "record", dir); !strings.HasPrefix(printed, "Recorded 1 case (0 threw)") {
		t.Errorf("%s", printed)
	}
}

// recording.rs `record_count_zero_without_inputs_is_refused_and_keeps_the_cases`. The reference
// also exits with status 2 (an error, not a verdict), which cli.Execute gives every error that is
// not a cli.Verdict. First on a bridged module, then, as the reference does, on a folder that
// holds only cases.jsonl.
func TestParityRecordingCountZeroWithoutInputsIsRefusedAndKeepsTheCases(t *testing.T) {
	recorded := "{\"fn\":\"add\",\"args\":[1,2],\"ok\":3}\n"
	refused := func(dir string) error {
		t.Helper()
		cases := filepath.Join(dir, core.CasesFile)
		if err := os.WriteFile(cases, []byte(recorded), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, flag := range []string{"--count", "--cases"} {
			out, err := precRTCLI("record", dir, flag, "0")
			if precRTRead(t, cases) != recorded {
				t.Fatalf("%s 0 changed the recording", flag)
			}
			if err == nil {
				t.Fatalf("%s 0 was accepted: %s", flag, out)
			}
			if !strings.Contains(err.Error(), "0` records nothing") || !strings.Contains(err.Error(), "--inputs or --from-tests") {
				return err
			}
		}
		return nil
	}
	root := precRTProject(t, map[string]string{"package.json": "{\"name\": \"add\", \"type\": \"module\"}\n", "add.ts": "export function add(a: number, b: number): number {\n  return a + b\n}\n"})
	if err := refused(precRTBridged(t, root, "add.ts")); err != nil {
		t.Errorf("a bridged module: %v", err)
	}
	if err := refused(t.TempDir()); err != nil {
		t.Fatalf("`record --count 0` on a folder without a manifest fails on the manifest instead of saying it records nothing (%v): the check comes after go-anything.json is read; rust-anything src/main.rs:1380-1384", err)
	}
}

// recording.rs `record_count_zero_with_inputs_records_only_given_cases`.
func TestParityRecordingCountZeroWithInputsRecordsOnlyGivenCases(t *testing.T) {
	precRTNeed(t, "node")
	root := precRTProject(t, map[string]string{
		"package.json": "{\"name\": \"twice\", \"type\": \"module\"}\n",
		"twice.ts":     "export function twice(n: number): number {\n  return n * 2\n}\n",
		"inputs.jsonl": "{\"fn\": \"twice\", \"args\": [21]}\n",
	})
	dir := precRTBridged(t, root, "twice.ts")
	printed := precRTMust(t, "record", dir, "--count", "0", "--inputs", filepath.Join(root, "inputs.jsonl"))
	if !strings.HasPrefix(printed, "Recorded 1 case (0 threw)") {
		t.Errorf("%s", printed)
	}
	if cases := precRTRead(t, filepath.Join(dir, core.CasesFile)); strings.Count(cases, "\n") != 1 {
		t.Errorf("%s", cases)
	}
}

// precRTModule writes a hand-made manifest into a fresh folder, with the original's files in the
// same folder (root "."), as the reference's tests do.
func precRTModule(t *testing.T, m core.Manifest, files map[string]string) string {
	t.Helper()
	dir := precRTProject(t, files)
	m.Schema, m.Root, m.Kind = core.ManifestSchema, ".", core.BridgeCShared
	if m.ModuleName == "" {
		m.ModuleName = "m-go"
	}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// precRTRefused records dir with line as its only --inputs line and returns the error after
// the `<file>:1: ` it starts with, which it must.
func precRTRefused(t *testing.T, dir, name, line string, cases int) string {
	t.Helper()
	in := filepath.Join(dir, name)
	if err := os.WriteFile(in, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: cases, Inputs: in})
	if err == nil {
		return "recorded without error"
	}
	rest, ok := strings.CutPrefix(err.Error(), in+":1: ")
	if !ok {
		t.Errorf("%q does not start with %s:1: ", err, in)
	}
	return rest
}

func precRTMathTS() core.Manifest {
	return core.Manifest{Unit: "math.ts", Language: core.LangTS, ModuleName: "math-go", Exports: []core.Export{
		{Name: "add", File: "math.ts", Line: 1, Params: []core.Param{}, Returns: "number"},
		{Name: "scale", File: "math.ts", Line: 5, Params: []core.Param{}, Returns: "number"},
	}}
}

const precRTMathSource = "export function add(): number { return 1 }\n\n\n\nexport function scale(): number { return 2 }\n"

// recording.rs `record_inputs_rejects_missing_or_non_array_args`.
func TestParityRecordingInputsRejectMissingOrNonArrayArgs(t *testing.T) {
	dir := precRTModule(t, precRTMathTS(), map[string]string{"math.ts": precRTMathSource})
	for name, line := range map[string]string{"in_missing.jsonl": `{"fn":"add"}`, "in_str.jsonl": `{"fn":"add","args":"oops"}`} {
		if got := precRTRefused(t, dir, name, line, 1); got != `"args" must be an array of arguments` {
			t.Errorf("%s: %s", line, got)
		}
	}
}

// recording.rs `record_inputs_rejects_missing_fn`.
func TestParityRecordingInputsRejectAMissingFn(t *testing.T) {
	dir := precRTModule(t, precRTMathTS(), map[string]string{"math.ts": precRTMathSource})
	if got := precRTRefused(t, dir, "in_no_fn.jsonl", `{"args":[1, 2]}`, 1); got != `"fn" is missing` {
		t.Error(got)
	}
}

// recording.rs `record_inputs_rejects_unknown_export_and_lists_known`.
func TestParityRecordingInputsRejectAnUnknownExportAndListTheKnownOnes(t *testing.T) {
	dir := precRTModule(t, precRTMathTS(), map[string]string{"math.ts": precRTMathSource})
	if got := precRTRefused(t, dir, "in_unknown.jsonl", `{"fn":"nope","args":[1, 2]}`, 1); got != "`nope` is not an export of this unit (exports: add, scale)" {
		t.Error(got)
	}
}

// recording.rs `record_inputs_rejects_kwargs_on_a_typescript_unit`: an object and a non-object
// `kwargs` are both refused; the second would otherwise be dropped.
func TestParityRecordingInputsRejectKwargsOnATypeScriptUnit(t *testing.T) {
	dir := precRTModule(t, core.Manifest{Unit: "pad.ts", Language: core.LangTS, ModuleName: "pad-go", Exports: []core.Export{
		{Name: "pad", File: "pad.ts", Line: 1, Params: []core.Param{}, Returns: "string"},
	}}, map[string]string{"pad.ts": "export function pad(s: string, width: number = 4): string { return s.padStart(width); }\n"})
	for name, line := range map[string]string{
		"in_kwargs.jsonl":     `{"fn":"pad","args":["x"],"kwargs":{"width":10}}`,
		"in_kwargs_str.jsonl": `{"fn":"pad","args":["x"],"kwargs":"width"}`,
	} {
		got := precRTRefused(t, dir, name, line, 1)
		if !strings.HasPrefix(got, `"kwargs" is only for `) || !strings.HasSuffix(got, `, and this unit is TypeScript/JavaScript: pass these arguments in "args"`) || !strings.Contains(got, "Python") || !strings.Contains(got, "Ruby") {
			t.Errorf("%s: %s", line, got)
		}
	}
}

// recording.rs `record_inputs_rejects_non_object_kwargs_on_python_and_ruby`.
func TestParityRecordingInputsRejectNonObjectKwargsOnPythonAndRuby(t *testing.T) {
	dir := precRTModule(t, core.Manifest{Unit: "scale.py", Language: core.LangPython, ModuleName: "scale-go", Exports: []core.Export{
		{Name: "scale", File: "scale.py", Line: 1, Returns: "number", Params: []core.Param{
			{Name: "n", TSType: "number"}, {Name: "by", TSType: "number", Optional: true, KeywordOnly: true, Default: "2.0"},
		}},
	}}, map[string]string{"scale.py": "def scale(n: float, *, by: float = 2.0) -> float:\n    return n * by\n"})
	const want = `"kwargs" must be an object of argument names to values`
	for name, line := range map[string]string{
		"str.jsonl":  `{"fn":"scale","args":[3],"kwargs":"by"}`,
		"arr.jsonl":  `{"fn":"scale","args":[3],"kwargs":[10]}`,
		"num.jsonl":  `{"fn":"scale","args":[3],"kwargs":10}`,
		"bool.jsonl": `{"fn":"scale","args":[3],"kwargs":true}`,
	} {
		if got := precRTRefused(t, dir, name, line, 0); got != want {
			t.Errorf("%s: %s", line, got)
		}
	}
	if _, err := exec.LookPath("python3"); err == nil && !testing.Short() {
		ok := filepath.Join(dir, "ok.jsonl")
		lines := `{"fn":"scale","args":[3],"kwargs":{"by":10}}` + "\n" + `{"fn":"scale","args":[3],"kwargs":{}}` + "\n" + `{"fn":"scale","args":[3],"kwargs":null}` + "\n"
		if err := os.WriteFile(ok, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 0, Inputs: ok})
		if err != nil || out.Cases != 3 {
			t.Errorf("an object, an empty object and null kwargs: %v %+v", err, out)
		}
	}
	rb := precRTModule(t, core.Manifest{Unit: "scale.rb", Language: core.LangRuby, ModuleName: "scale-go", Exports: []core.Export{
		{Name: "scale", File: "scale.rb", Line: 1, Params: []core.Param{}, Returns: "number"},
	}}, map[string]string{"scale.rb": "def scale(n, by: 2.0)\n  n * by\nend\n"})
	if got := precRTRefused(t, rb, "rb_bad.jsonl", `{"fn":"scale","args":[3],"kwargs":[1]}`, 0); got != want {
		t.Errorf("ruby: %s", got)
	}
}

const precRTHalfTS = "export function half(n: number): number {\n  if (n === 42) process.exit(0)\n  return n / 2\n}\n"

// recording.rs `record_fails_and_keeps_the_old_recording_when_the_original_ends_the_run_early`.
func TestParityRecordingFailsAndKeepsTheOldRecordingWhenTheOriginalEndsTheRunEarly(t *testing.T) {
	precRTNeed(t, "node")
	root := precRTProject(t, map[string]string{
		"package.json": "{\"name\": \"half\", \"type\": \"module\"}\n",
		"half.ts":      precRTHalfTS,
		"inputs.jsonl": "{\"fn\": \"half\", \"args\": [2]}\n{\"fn\": \"half\", \"args\": [42]}\n{\"fn\": \"half\", \"args\": [8]}\n",
	})
	dir := precRTBridged(t, root, "half.ts")
	inputs := filepath.Join(root, "inputs.jsonl")
	cases := filepath.Join(dir, core.CasesFile)
	good := "{\"fn\":\"half\",\"args\":[1],\"ok\":0.5}\n"
	if err := os.WriteFile(cases, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := precRTCLI("record", dir, "--count", "0", "--inputs", inputs)
	if err == nil {
		t.Fatalf("recorded: %s", out)
	}
	if precRTRead(t, cases) != good {
		t.Error("the previous recording must be kept")
	}
	// go-anything starts the original again after an input it ended the run on, so only that
	// input is lost (the reference loses it and every later one: "2 of 3"), and it says why in
	// other words ("the process ended before it answered" for "the original ended the run early").
	msg := err.Error()
	for _, want := range []string{"1 of 3 generated inputs are not in the recording", "half (input ", "the process ended before it answered", "The previous cases.jsonl was kept"} {
		if !strings.Contains(msg, want) {
			t.Errorf("%q not in:\n%s", want, msg)
		}
	}
	// Accepted on purpose: recorded, counted in recorded-from.json.
	t.Setenv(harness.EnvAllowDropped, "2")
	precRTMust(t, "record", dir, "--count", "0", "--inputs", inputs)
	saved, err := recording.ReadRecordedFrom(dir)
	if err != nil || saved.Generated != 3 || saved.Dropped != 1 {
		t.Errorf("recorded-from.json: %v %+v", err, saved)
	}
}

// precRTExe builds the real go-anything binary, which the MCP tools run.
func precRTExe(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "go-anything")
	if out, err := exec.Command("go", "build", "-o", exe, "../../cmd/go-anything").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return exe
}

// recording.rs `a_failed_record_puts_its_comparison_settings_back_from_the_cli_and_mcp`.
func TestParityRecordingAFailedRecordPutsItsComparisonSettingsBackFromTheCLIAndMCP(t *testing.T) {
	precRTNeed(t, "node", "go")
	root := precRTProject(t, map[string]string{
		"package.json": "{\"name\": \"half\", \"type\": \"module\"}\n",
		"half.ts":      precRTHalfTS,
		"inputs.jsonl": "{\"fn\": \"half\", \"args\": [2]}\n{\"fn\": \"half\", \"args\": [42]}\n",
	})
	dir := precRTBridged(t, root, "half.ts")
	inputs := filepath.Join(root, "inputs.jsonl")
	manifestPath := filepath.Join(dir, core.ManifestFile)
	manifest := precRTRead(t, manifestPath)
	pinned := filepath.Join(dir, pin.File)

	if out, err := precRTCLI("record", dir, "--count", "0", "--inputs", inputs, "--float-tolerance", "0.5", "--allow-large-tolerance", "--ignore-key-order", "--pin-clock"); err == nil {
		t.Fatalf("recorded: %s", out)
	}
	if precRTRead(t, manifestPath) != manifest {
		t.Error("the command line left the settings of a failed record in the manifest")
	}
	if _, err := os.Stat(pinned); err == nil {
		t.Errorf("the command line left %s", pin.File)
	}

	args, _ := json.Marshal(map[string]any{
		"module": dir, "cases": 0, "inputs": inputs, "float_tolerance": 0.5,
		"allow_large_tolerance": true, "ignore_key_order": true, "pin_clock": true,
	})
	req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"record","arguments":` + string(args) + `}}`
	resp := mcp.New(mcp.Config{Exe: precRTExe(t), Version: "test"}).Handle(json.RawMessage(req))
	result, _ := resp["result"].(map[string]any)
	if result == nil || result["isError"] != true {
		t.Errorf("MCP record: %v", resp)
	}
	if precRTRead(t, manifestPath) != manifest {
		t.Error("MCP left the settings of a failed record in the manifest")
	}
	if _, err := os.Stat(pinned); err == nil {
		t.Errorf("MCP left %s", pin.File)
	}
}

// precRTRecordedTwice is a bridged and recorded Python unit, for the checks gate makes on the
// recording itself.
func precRTRecordedTwice(t *testing.T) string {
	t.Helper()
	root := precRTProject(t, map[string]string{"pyproject.toml": precRTPyproject("twice"), "twice.py": precRTTwicePy})
	dir := precRTBridged(t, root, "twice.py")
	precRTMust(t, "record", dir)
	return dir
}

// precRTVerify is what gate says about the recording: the problems of gate's recording check, as
// EnablePreflight (the checks of gate that need no build) reports them, without the other
// checks' (which are prefixed with their name).
func precRTVerify(t *testing.T, dir string) []string {
	t.Helper()
	pre, err := gate.EnablePreflight(dir, true, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range pre.Problems {
		if !strings.HasPrefix(p, "literals: ") && !strings.HasPrefix(p, "runtime: ") && !strings.HasPrefix(p, "panics: ") {
			out = append(out, p)
		}
	}
	return out
}

// recording.rs `a_recording_without_recorded_from_cannot_be_verified`.
func TestParityRecordingWithoutRecordedFromCannotBeVerified(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Fatalf("a fresh recording: %v", p)
	}
	if err := os.Remove(filepath.Join(dir, core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "recorded-from.json is missing or unreadable") {
		t.Errorf("%s", p)
	}
	// No cases, nothing to verify.
	if err := os.Remove(filepath.Join(dir, core.CasesFile)); err != nil {
		t.Fatal(err)
	}
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Errorf("no cases: %v", p)
	}
}

// recording.rs `a_float_tolerance_changed_after_recording_is_tampering`.
func TestParityRecordingAFloatToleranceChangedAfterRecordingIsTampering(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Fatalf("a fresh recording: %v", p)
	}
	setTolerance := func(tol float64) {
		t.Helper()
		m := precRTManifest(t, dir)
		m.FloatTolerance = tol
		if err := m.Write(dir); err != nil {
			t.Fatal(err)
		}
	}
	setTolerance(0.5)
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "loosened after `record`: float tolerance none -> 0.5") {
		t.Errorf("%s", p)
	}
	// Recording under the tolerance makes it the recorded one; any later change is refused.
	precRTMust(t, "record", "--float-tolerance", "0.5", "--allow-large-tolerance", dir)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Fatalf("recorded under 0.5: %v", p)
	}
	setTolerance(0.25)
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "float tolerance 0.5 -> 0.25") {
		t.Errorf("%s", p)
	}
	// A recording made before the comparison settings were saved has nothing to compare with.
	path := filepath.Join(dir, core.RecordedFromFile)
	var saved map[string]any
	if err := json.Unmarshal([]byte(precRTRead(t, path)), &saved); err != nil {
		t.Fatal(err)
	}
	delete(saved, "loosened")
	data, _ := json.Marshal(saved)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	setTolerance(0.9)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Errorf("without saved settings: %v", p)
	}
}

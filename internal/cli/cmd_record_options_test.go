package cli

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/fromtests"
)

// `record --from-tests`, `--pin-clock` and `--sandbox` through the command line: the tests of
// rust-anything's tests/recording.rs about --from-tests, and tests/sandbox.rs.

func needTools(t *testing.T, tools ...string) {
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

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runBridgeCLI(t, args...)
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// fromTests bridges unit with the language plugin, records with `--from-tests -- <test>`, and
// returns what `record` printed and the captured inputs.
func fromTests(t *testing.T, root, unit string, test ...string) (printed, inputs string) {
	t.Helper()
	dir := filepath.Join(root, "port")
	mustRun(t, "bridge", root, unit, "--out", dir)
	printed = mustRun(t, append([]string{"record", dir, "--count", "5", "--from-tests", "--"}, test...)...)
	return printed, readText(t, filepath.Join(dir, fromtests.TestInputs))
}

const pyproject = "[project]\nname = \"probe\"\nversion = \"0.1.0\"\n"

// recording.rs `records_the_calls_a_python_test_suite_makes`.
func TestRecordFromTestsRecordsTheCallsAPythonTestSuiteMakes(t *testing.T) {
	needTools(t, "python3")
	root := project(t, map[string]string{
		"pyproject.toml": pyproject,
		"twice.py":       "def twice(n: float) -> float:\n    return n * 2\n",
		"test_twice.py": "import math\nimport unittest\nfrom twice import twice\n\nclass T(unittest.TestCase):\n    def test_it(self):\n" +
			"        self.assertEqual(twice(21), 42)\n        self.assertEqual(twice(n=1.5), 3.0)\n        self.assertTrue(math.isnan(twice(float('nan'))))\n",
	})
	printed, inputs := fromTests(t, root, "twice.py", "python3", "-m", "unittest")
	for _, want := range []string{`{"fn": "twice", "args": [21]}`, `"args": [1.5]`, `{"$num": "NaN"}`} {
		if !strings.Contains(inputs, want) {
			t.Errorf("captured inputs lack %s:\n%s", want, inputs)
		}
	}
	if !strings.Contains(printed, "Captured 3 calls from the tests:") {
		t.Errorf("%s", printed)
	}
}

// recording.rs `records_python_test_calls_that_pass_arguments_by_keyword`.
func TestRecordFromTestsKeepsPythonKeywordArguments(t *testing.T) {
	needTools(t, "python3")
	root := project(t, map[string]string{
		"pyproject.toml": pyproject,
		"shape.py": "def scale(n: float, *, by: float = 2.0) -> float:\n    return n * by\n\n\n" +
			"def pad(s: str, width: int = 4, fill: str = ' ') -> str:\n    return s.ljust(width, fill)\n",
		"test_shape.py": "import unittest\nfrom shape import pad, scale\n\nclass T(unittest.TestCase):\n    def test_it(self):\n" +
			"        self.assertEqual(scale(3), 6)\n        self.assertEqual(scale(3, by=10), 30)\n        self.assertEqual(pad('a', fill='*'), 'a***')\n",
	})
	printed, inputs := fromTests(t, root, "shape.py", "python3", "-m", "unittest")
	cases := readText(t, filepath.Join(root, "port", core.CasesFile))
	// The original ran with the keyword arguments when the cases were recorded.
	for _, want := range []string{`"args":[3],"kwargs":{"by":10},"ok":30`, `"args":["a"],"kwargs":{"fill":"*"},"ok":"a***"`} {
		if !strings.Contains(cases, want) {
			t.Errorf("cases lack %s", want)
		}
	}
	// A keyword-only argument, and one passed by name after a skipped default.
	for _, want := range []string{`{"fn": "scale", "args": [3], "kwargs": {"by": 10}}`, `{"fn": "pad", "args": ["a"], "kwargs": {"fill": "*"}}`} {
		if !strings.Contains(inputs, want) {
			t.Errorf("captured inputs lack %s:\n%s", want, inputs)
		}
	}
	if !strings.Contains(printed, "Captured 3 calls") {
		t.Errorf("%s", printed)
	}
}

// recording.rs `from_tests_singular_one_call`.
func TestRecordFromTestsSaysOneCall(t *testing.T) {
	needTools(t, "python3")
	root := project(t, map[string]string{
		"pyproject.toml": pyproject,
		"twice.py":       "def twice(n: float) -> float:\n    return n * 2\n",
		"test_twice.py":  "import unittest\nfrom twice import twice\n\nclass T(unittest.TestCase):\n    def test_one(self):\n        self.assertEqual(twice(21), 42)\n",
	})
	printed, _ := fromTests(t, root, "twice.py", "python3", "-m", "unittest")
	if !strings.Contains(printed, "Captured 1 call from the tests:") {
		t.Errorf("%s", printed)
	}
}

// recording.rs `records_the_calls_a_js_test_suite_makes_and_restores_the_source`.
func TestRecordFromTestsRecordsTheCallsAJSTestSuiteMakesAndRestoresTheSource(t *testing.T) {
	needTools(t, "node")
	source := "export function label(n: number): string {\n  return `${n}u`;\n}\n\nexport const unwrapped = (s: string): string => s;\n"
	root := project(t, map[string]string{
		"package.json": `{"name":"label","version":"0.1.0","type":"module"}`,
		"src/label.ts": source,
		"test.ts":      "import { label, unwrapped } from './src/label.ts'\nif (label(-0) !== '0u' || label(7) !== '7u' || unwrapped('a') !== 'a') process.exit(1)\n",
	})
	printed, inputs := fromTests(t, root, "src/label.ts", "node", "test.ts")
	if readText(t, filepath.Join(root, "src/label.ts")) != source {
		t.Error("src/label.ts was not given back")
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "src")); len(entries) != 1 {
		t.Errorf("a backup stayed: %v", entries)
	}
	for _, want := range []string{"Captured 2 calls from the tests:", "not captured: unwrapped"} {
		if !strings.Contains(printed, want) {
			t.Errorf("%q not in:\n%s", want, printed)
		}
	}
	for _, want := range []string{`{"fn":"label","args":[{"$num":"-0"}]}`, `{"fn":"label","args":[7]}`} {
		if !strings.Contains(inputs, want) {
			t.Errorf("captured inputs lack %s:\n%s", want, inputs)
		}
	}
}

// recording.rs `js_test_calls_are_captured_with_the_codec_record_uses`.
func TestRecordFromTestsCapturesJSCallsWithTheCodecRecordUses(t *testing.T) {
	needTools(t, "node")
	root := project(t, map[string]string{
		"package.json": `{"name":"bin","version":"0.1.0","type":"module"}`,
		"src/bin.ts": "export function hex(b: Buffer): string {\n  return b.toString('hex')\n}\n\n" +
			"export function total(xs: Float64Array): number {\n  let s = 0\n  for (const x of xs) s += x\n  return s\n}\n\n" +
			"export function tag(o: { $date: string }): string {\n  return typeof o.$date\n}\n\n" +
			"export function hole(xs: (number | undefined)[]): boolean {\n  return xs[1] === undefined\n}\n\n" +
			"export function enc(s: string): string {\n  return s + '!'\n}\n\n" +
			"export function looksLikeMarker(s: string): string {\n  return s + '?'\n}\n\n" +
			"export function kind(v: unknown): string {\n  return Object.prototype.toString.call(v)\n}\n\n" +
			"export function Buffer(s: string): string {\n  return s + '#'\n}\n",
		"test.ts": "import { hex, total, tag, hole, enc, looksLikeMarker, kind, Buffer as B } from './src/bin.ts'\n" +
			"class Sub extends Float64Array {}\n" +
			"class Tagged extends Float64Array { get [Symbol.toStringTag]() { return 'Tagged' } }\n" +
			"class T { a = 1; toJSON() { return 1 } }\n" +
			"const cyclic: any = {}\ncyclic.self = cyclic\n" +
			"if (hex(Buffer.from('hi')) !== '6869') process.exit(1)\n" +
			"if (total(new Float64Array([1.5, 2])) !== 3.5) process.exit(1)\n" +
			"if (total(new Sub([1, 2])) !== 3 || total(new Tagged([2, 2])) !== 4) process.exit(1)\n" +
			"if (B('c') !== 'c#') process.exit(1)\n" +
			"if (tag({ $date: 'x' }) !== 'string') process.exit(1)\n" +
			"if (!hole([1, , 3])) process.exit(1)\n" +
			"if (enc('a') !== 'a!' || looksLikeMarker('b') !== 'b?') process.exit(1)\n" +
			"for (const v of [() => 1, Symbol('s'), cyclic, /a/, new Error('e'), { r: /a/ },\n" +
			"  new URL('https://example.com/'), new ArrayBuffer(2), new String('s'), new T()]) kind(v)\n" +
			"if (kind([0]) !== '[object Array]') process.exit(1)\n",
	})
	printed, inputs := fromTests(t, root, "src/bin.ts", "node", "test.ts")
	cases := strings.ReplaceAll(readText(t, filepath.Join(root, "port", core.CasesFile)), `,"post":true`, "")
	// Values `dec` cannot give back (a function, symbol, cycle, RegExp, Error, URL, ArrayBuffer,
	// boxed string, or anything with toJSON, also nested) leave their call out; functions of the
	// unit named like the codec's `enc` and `looksLikeMarker` are still wrapped, and one named
	// `Buffer` does not stop the codec from telling a Buffer.
	if !strings.Contains(printed, "Captured 10 calls") || strings.Count(inputs, `{"fn":"kind"`) != 1 {
		t.Errorf("%s\n%s", printed, inputs)
	}
	for _, line := range []string{
		`{"fn":"hex","args":[{"$buffer":[104,105]}],"ok":"6869"}`,
		`{"fn":"total","args":[{"$typed":{"kind":"Float64Array","values":[1.5,2]}}],"ok":3.5}`,
		`{"fn":"total","args":[{"$typed":{"kind":"Float64Array","values":[1,2]}}],"ok":3}`,
		`{"fn":"total","args":[{"$typed":{"kind":"Float64Array","values":[2,2]}}],"ok":4}`,
		`{"fn":"Buffer","args":["c"],"ok":"c#"}`,
		`{"fn":"tag","args":[{"$object":{"$date":"x"}}],"ok":"string"}`,
		`{"fn":"hole","args":[[1,{"$undefined":true},3]],"ok":true}`,
		`{"fn":"enc","args":["a"],"ok":"a!"}`,
		`{"fn":"looksLikeMarker","args":["b"],"ok":"b?"}`,
		`{"fn":"kind","args":[[0]],"ok":"[object Array]"}`,
	} {
		if !strings.Contains(cases, line) {
			t.Errorf("cases lack %s", line)
		}
	}
}

// recording.rs `record_from_tests_reports_capture_byte_cap_from_env`.
func TestRecordFromTestsReportsTheByteCapFromTheEnvironment(t *testing.T) {
	needTools(t, "python3")
	root := project(t, map[string]string{
		"pyproject.toml": pyproject,
		"echo.py":        "def echo(s: str) -> str:\n    return s\n",
		"test_cap.py":    "from echo import echo\nfor i in range(500):\n    echo(f'item-{i:04d}-xxxxxxxxxxxxxxxxxxxx')\n",
	})
	dir := filepath.Join(root, "port")
	mustRun(t, "bridge", root, "echo.py", "--out", dir)
	t.Setenv(fromtests.EnvMaxBytes, "4096")
	out := mustRun(t, "record", dir, "--count", "0", "--from-tests", "--", "python3", "test_cap.py")
	if !strings.Contains(out, "capture stopped at 4 KiB: later calls were not sampled") {
		t.Errorf("%s", out)
	}
}

func TestRecordRefusesFlagsThatDoNotGoTogether(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"record", ".", "--sandbox", "--from-tests", "--", "pytest"}, "does not combine with `--from-tests`"},
		{[]string{"record", ".", "--", "pytest"}, "add the flag"},
		{[]string{"record", ".", "--from-tests"}, "needs the test command after `--`"},
		{[]string{"record", ".", "--pin-clock", "--no-pin-clock"}, "cannot be used together"},
		{[]string{"record", "a", "b"}, "accepts at most 1 arg"},
	} {
		if _, err := runBridgeCLI(t, c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

// copyTree copies the fixture folder src into dst.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// successes counts the recorded cases of fn that returned, and whether one has the arguments.
func successes(t *testing.T, dir, fn, args string) (int, bool) {
	t.Helper()
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	n, found := 0, false
	for _, c := range cases {
		if c.Fn == fn && c.OK != nil {
			n++
			found = found || strings.Contains(string(c.Line()), `"args":`+args+`,`)
		}
	}
	return n, found
}

// The fixtures in internal/fromtests/testdata parse durations written as text: generated strings
// almost never have that shape, so `record` alone records parseDuration failing; with
// `--from-tests` the recording gains the calls the test suite makes, and they succeed.
func TestFromTestsGivesTheRecordingTheCallsTheTestsMake(t *testing.T) {
	for _, c := range []struct {
		lang, unit, fn string
		test           []string
		tool           string
	}{
		{"python", "durations.py", "parse_duration", []string{"python3", "-m", "unittest"}, "python3"},
		{"ts", "durations.ts", "parseDuration", []string{"node", "--test"}, "node"},
	} {
		t.Run(c.lang, func(t *testing.T) {
			needTools(t, c.tool)
			root := t.TempDir()
			copyTree(t, filepath.Join("..", "fromtests", "testdata", c.lang), root)
			source := readText(t, filepath.Join(root, c.unit))
			dir := filepath.Join(root, "port")
			mustRun(t, "bridge", root, c.unit, "--out", dir)

			mustRun(t, "record", dir, "--count", "50")
			before, had := successes(t, dir, c.fn, `["1h30m"]`)
			out := mustRun(t, append([]string{"record", dir, "--count", "50", "--from-tests", "--"}, c.test...)...)
			after, has := successes(t, dir, c.fn, `["1h30m"]`)
			t.Logf("%s: %d successful calls recorded without the tests, %d with them\n%s", c.fn, before, after, out)
			if had || !has || after < before+4 {
				t.Errorf("%s: %d successful calls before, %d after; the call on \"1h30m\" before %v, after %v", c.fn, before, after, had, has)
			}
			if !strings.Contains(out, "Captured ") || !strings.Contains(out, c.fn+": ") {
				t.Errorf("%s", out)
			}
			if readText(t, filepath.Join(root, c.unit)) != source {
				t.Errorf("%s was not given back", c.unit)
			}
			if _, err := os.Stat(filepath.Join(dir, fromtests.TestInputs)); err != nil {
				t.Error(err)
			}
		})
	}
}

// `record --module` imports the original from the built JavaScript, as `go` suggests when Node
// cannot load the TypeScript source a compiled script came from.
func TestRecordModuleImportsTheOriginalFromTheBuiltScript(t *testing.T) {
	needTools(t, "node")
	root := project(t, map[string]string{
		"package.json": `{"name":"twice","version":"0.1.0"}`,
		"src/twice.ts": "export function twice(n: number): number {\n  return n * 2\n}\n",
		"dist/twice.js": "\"use strict\";\nObject.defineProperty(exports, \"__esModule\", { value: true });\n" +
			"exports.twice = twice;\nfunction twice(n) {\n    return n * 3;\n}\n",
	})
	dir := filepath.Join(root, "port")
	mustRun(t, "bridge", root, "src/twice.ts", "--out", dir)
	// The source no longer loads (a build step it needed): the compiled script does.
	if err := os.WriteFile(filepath.Join(root, "src/twice.ts"), []byte("throw new Error('the source is not loadable');\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runBridgeCLI(t, "record", dir, "--count", "5"); err == nil {
		t.Fatalf("recording from the broken source must fail:\n%s", out)
	}
	mustRun(t, "record", dir, "--count", "5", "--module", filepath.Join(root, "dist/twice.js"))
	cases := readText(t, filepath.Join(dir, core.CasesFile))
	// twice(3) is 9 in the built script (the source would say 6): the cases are its answers.
	if !strings.Contains(cases, `"args":[3.0],"ok":9`) {
		t.Errorf("the cases hold what the built script returned:\n%s", cases)
	}
	if out, err := runBridgeCLI(t, "record", dir, "--module", filepath.Join(root, "dist/missing.js")); err == nil || !strings.Contains(out+err.Error(), "resolving") {
		t.Errorf("a missing module is named: %v\n%s", err, out)
	}
}

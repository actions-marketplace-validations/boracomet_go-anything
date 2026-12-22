package harness_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func pyArgs(t *testing.T, text string) []jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v.Items()
}

func pyParam(name, ts string) core.Param { return core.Param{Name: name, TSType: ts} }

// pyExports is what the Python plugin reads from testdata/fixtures/port/python/src/textkit,
// written by hand until that plugin is merged.
func pyExports() *core.UnitExports {
	words, effects := "src/textkit/words.py", "src/textkit/effects.py"
	return &core.UnitExports{
		Files: []string{words, effects},
		Exports: []core.Export{
			{Name: "word_counts", File: words, Line: 21, Returns: "Record<string, int>", Params: []core.Param{
				pyParam("text", "string"), {Name: "min_length", TSType: "int", Optional: true, Default: "1"}}},
			{Name: "chunk", File: words, Line: 31, Returns: "int[][]", Params: []core.Param{pyParam("items", "int[]"), pyParam("size", "int")}},
			{Name: "page_count", File: words, Line: 38, Returns: "int", Params: []core.Param{pyParam("total", "int"), pyParam("per_page", "int")}},
			{Name: "sort_in_place", File: effects, Line: 10, Returns: "None", Params: []core.Param{pyParam("xs", "int[]")}, Mutates: []string{"xs"}},
			{Name: "bump", File: effects, Line: 14, Returns: "int", Params: []core.Param{pyParam("d", "Record<string, int>")}, Mutates: []string{"d"}},
			{Name: "shout", File: effects, Line: 19, Returns: "string", Params: []core.Param{pyParam("s", "string")}, Prints: true},
			{Name: "total", File: effects, Line: 24, Returns: "int", Params: []core.Param{pyParam("xs", "int[]")}},
			{Name: "tally", File: effects, Line: 28, Returns: "Record<string, int>", Params: []core.Param{pyParam("words", "string[]")}},
			{Name: "first", File: effects, Line: 36, Returns: "string", Params: []core.Param{pyParam("xs", "string[]")}},
		},
		Kept: []core.Kept{
			{Name: "slugify", File: words, Line: 10, Reason: "needs Unicode normalization tables (NFKD)"},
			{Name: "walk", File: words, Line: 68, Reason: "a generator: values produced one at a time cross no bridge"},
		},
	}
}

const pyInputs = `{"fn": "word_counts", "args": ["a a b ccc"], "kwargs": {"min_length": 2}}
{"fn": "chunk", "args": [[1, 2, 3], 0]}
{"fn": "page_count", "args": [-9223372036854775808, -1]}
`

func TestPythonEndToEnd(t *testing.T) {
	need(t, "python3", "go")
	repo := copyFixture(t, "python")
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "src/textkit/", Lang: core.LangPython}, pyExports())
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if dir != filepath.Join(repo, "go", "textkit-go") {
		t.Fatalf("module at %s", dir)
	}
	stub, err := os.ReadFile(filepath.Join(dir, core.PortFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`func WordCounts(text string, minLength int64) (*goany.Map[int64], error) {`,
		`func SortInPlace(xs *[]int64) error {`,
		`func Bump(d *goany.Value) (int64, error) {`,
		`func Shout(s string, stdout *strings.Builder) (string, error) {`,
		`panic("go-anything: not ported: chunk")`,
	} {
		if !strings.Contains(string(stub), want) {
			t.Errorf("port.go lacks %q:\n%s", want, stub)
		}
	}

	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(pyInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 40, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if rec.FromFile != 3 || rec.Traps == 0 || rec.Cases < 9*40 {
		t.Fatalf("recorded %+v", rec)
	}
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	var sawAfter, sawStdout, sawKwargs bool
	for _, c := range cases {
		sawAfter = sawAfter || (c.Fn == "sort_in_place" && c.ArgsAfter != nil)
		sawStdout = sawStdout || (c.Fn == "shout" && c.Stdout != nil)
		sawKwargs = sawKwargs || c.Kwargs != nil
		if !c.Post {
			t.Fatalf("a recorded line without post: %s", c.Line())
		}
	}
	if !sawAfter || !sawStdout || !sawKwargs {
		t.Fatalf("recording lacks args_after (%v), stdout (%v) or kwargs (%v)", sawAfter, sawStdout, sawKwargs)
	}

	// The stubs build, and every case that reaches one fails on its panic.
	mustBuild(t, dir)
	d := diff(t, dir)
	if refused := wideRefusals(t, dir); d.Passed != refused || d.Failed != d.Total-refused {
		t.Fatalf("stubs passed %d of %d", d.Passed, d.Total)
	}
	t.Logf("stub: %s", describe(d))
}

// pyPort is a correct port of the Python fixture, with the traps the recording holds: Python's
// lower() (İ, final sigma), split() (\x1c-\x1f are spaces), floor division, upper() (ß).
var pyPort = readFixture("python.port.go.tmpl")

// pyPortWith is pyPort with its placeholders filled; a change replaces one of them.
func pyPortWith(changes map[string]string) string {
	fill := map[string]string{
		"OFFSET":   "",
		"SORT":     "sort.Slice(*xs, func(i, j int) bool { return (*xs)[i] < (*xs)[j] })",
		"PRINT":    `stdout.WriteString(s + "\n")`,
		"KEYORDER": "",
	}
	for k, v := range changes {
		fill[k] = v
	}
	src := pyPort
	for k, v := range fill {
		src = strings.ReplaceAll(src, "{{"+k+"}}", v)
	}
	return src
}

// pyCaller calls the wrapper as the original's callers call the original.
const pyCaller = `import sys
sys.path[:0] = ["go/textkit-go/python", "src"]
import textkit_go as t, textkit.effects as orig
xs = [3, 1, 2]; t.sort_in_place(xs); print("sorted", xs)
d = {"a": 1}; print("bump", t.bump(d), d)
print("shout", t.shout("straße"))
print("word_counts", t.word_counts("a a bb ccc", min_length=2), t.word_counts("ΣΑΣ σας"))
try: t.first([])
except orig.EmptyError as e: print("raised", type(e).__module__ + "." + type(e).__name__, e)
try: t.word_counts()
except TypeError as e: print("TypeError", e)
print("kept", t.slugify("Héllo Wörld", max_length=8))
`

// wideRefusals counts the recorded errors of calls with an integer outside int64: an int64
// parameter refuses it before the port runs, and a refused argument agrees with any error.
func wideRefusals(t *testing.T, dir string) int {
	t.Helper()
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range cases {
		if c.Error != nil && (recording.HoldsIntBeyondInt64(jsonv.ArrayValue(c.Args...)) || c.Kwargs != nil && recording.HoldsIntBeyondInt64(*c.Kwargs)) {
			n++
		}
	}
	return n
}

// The integers Python sums past int64: the port cannot return them, and says so. word_counts and
// page_count also take an integer outside int64, which the port's int64 parameter refuses, as
// chunk does. Both spellings of the entry are read.
const pyKnownDiffs = `{"fn": "word_counts", "when": "int-beyond-int64", "reason": "a word is never that long"}
{"fn": "chunk", "when": "int-beyond-int64", "reason": "a list is never that long"}
{"fn": "total", "when": "int-beyond-i64", "reason": "Python ints are unbounded; the Go port's int64 wraps"}
{"fn": "page_count", "when": "int-beyond-i64", "reason": "Python ints are unbounded; the Go port's int64 wraps"}
`

func TestPythonPortedMatchesAndWrongPortsFail(t *testing.T) {
	need(t, "python3", "go")
	repo := copyFixture(t, "python")
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "src/textkit/", Lang: core.LangPython}, pyExports())
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(pyInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 200, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(pyKnownDiffs), 0o644); err != nil {
		t.Fatal(err)
	}
	writePort(t, dir, pyPortWith(nil))
	mustBuild(t, dir)
	d := diff(t, dir)
	expectAllMatch(t, d)
	if d.Accepted == 0 {
		t.Fatalf("no case needed the known differences; the recording holds no int past int64")
	}
	callerView(t, repo, "python3", "-c", pyCaller)

	// Replay (what gate and fuzz call through core.Harness) runs fresh inputs through both sides.
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	report, err := h.Replay(context.Background(), dir, []core.Case{
		{Fn: "chunk", Args: pyArgs(t, `[[1, 2, 3, 4, 5], 2]`)},
		{Fn: "word_counts", Args: pyArgs(t, `["Straße straße ΣΑΣ"]`)},
		{Fn: "first", Args: pyArgs(t, `[[]]`)},
	}, core.DiffOptions{})
	if err != nil || !report.OK() || report.Total != 3 {
		t.Fatalf("replay: %v %+v", err, report)
	}

	t.Run("off by one", func(t *testing.T) {
		plant(t, dir, pyPortWith(map[string]string{"OFFSET": " + 1"}), "page_count", "return", "value")
	})
	t.Run("wrong error class", func(t *testing.T) {
		plant(t, dir, strings.Replace(pyPortWith(nil), `"EmptyError: no items"`, `"ValueError: no items"`, 1), "first", "throw", "error class")
	})
	t.Run("forgets to change its argument", func(t *testing.T) {
		plant(t, dir, pyPortWith(map[string]string{"SORT": "_ = xs"}), "sort_in_place", "arguments after the call", "value|type")
	})
	t.Run("prints nothing", func(t *testing.T) {
		plant(t, dir, pyPortWith(map[string]string{"PRINT": "_ = stdout"}), "shout", "stdout", "value")
	})
	t.Run("different key order", func(t *testing.T) {
		sorted := goSortKeys
		plant(t, dir, pyPortWith(map[string]string{"KEYORDER": sorted}), "tally", "return", "key order")
	})
	t.Run("messages", func(t *testing.T) {
		// Recorded with --messages, an error must say what the original said. The port says
		// "integer division or modulo by zero", which Python said before 3.14.
		yes := true
		if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 200, Inputs: inputs, Messages: &yes}); err != nil {
			t.Fatal(err)
		}
		said, err := exec.Command("python3", "-c", "try: 1 // 0\nexcept ZeroDivisionError as e: print(e, end='')").Output()
		if err != nil {
			t.Fatal(err)
		}
		writePort(t, dir, strings.Replace(pyPortWith(nil), "integer division or modulo by zero", string(said), 1))
		mustBuild(t, dir)
		expectAllMatch(t, diff(t, dir))
		plant(t, dir, strings.Replace(pyPortWith(nil), "integer division or modulo by zero", "cannot divide by zero", 1), "page_count", "throw", "value")
	})
}

// goSortKeys rebuilds the map with its keys sorted: a port that lost the insertion order.
const goSortKeys = `keys := counts.Keys()
	sort.Strings(keys)
	ordered := goany.NewMap[int64]()
	for _, k := range keys {
		n, _ := counts.Get(k)
		ordered.Set(k, n)
	}
	counts = ordered`

// The exports files `bridge --exports` reads next to the fixtures say what the Go literals say.
func TestExportsFilesMatchTheTests(t *testing.T) {
	for name, want := range map[string]*core.UnitExports{"python.exports.json": pyExports(), "ts.exports.json": tsExports()} {
		got, err := bridge.ReadExports(filepath.Join("..", "..", "testdata", "fixtures", "port", name))
		if err != nil {
			t.Fatal(err)
		}
		normal := func(ux *core.UnitExports) []byte {
			for i := range ux.Exports {
				if ux.Exports[i].TypeParams == nil {
					ux.Exports[i].TypeParams = []string{}
				}
			}
			data, _ := json.Marshal(bridge.ExportsFile{Files: ux.Files, Exports: ux.Exports, Kept: ux.Kept})
			return data
		}
		a, b := normal(got), normal(want)
		if string(a) != string(b) || len(got.Classes) != len(want.Classes) {
			t.Errorf("%s differs from the test's exports:\n%s\n%s", name, a, b)
		}
	}
}

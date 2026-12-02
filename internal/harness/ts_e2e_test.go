package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// tsExports is what the TS plugin reads from testdata/fixtures/port/ts/src, written by hand
// until that plugin is merged.
// extendsError is the blocker the TS plugin gives `class EmptyError extends Error`.
var extendsError = "extends another class"

func tsExports() *core.UnitExports {
	text, nums, effects := "src/text.ts", "src/nums.ts", "src/effects.ts"
	p := func(name, ts string) core.Param { return core.Param{Name: name, TSType: ts} }
	return &core.UnitExports{
		Files: []string{text, nums, effects},
		Exports: []core.Export{
			{Name: "shout", File: text, Line: 1, Returns: "string", Params: []core.Param{p("text", "string")}},
			{Name: "clamp", File: nums, Line: 1, Returns: "number", Params: []core.Param{p("n", "number"), p("low", "number"), p("high", "number")}},
			{Name: "sortInPlace", File: effects, Line: 4, Returns: "void", Params: []core.Param{p("xs", "number[]")}, Mutates: []string{"xs"}},
			{Name: "bump", File: effects, Line: 5, Returns: "number", Params: []core.Param{p("o", "{ n: number }")}, Mutates: []string{"o"}},
			{Name: "loud", File: effects, Line: 6, Returns: "string", Params: []core.Param{p("s", "string")}, Prints: true},
			{Name: "total", File: effects, Line: 7, Returns: "number", Params: []core.Param{p("xs", "number[]")}},
			{Name: "tally", File: effects, Line: 9, Returns: "Record<string, number>", Params: []core.Param{p("words", "string[]")}},
			{Name: "divide", File: effects, Line: 15, Returns: "number", Params: []core.Param{p("a", "number"), p("b", "number")}},
			{Name: "first", File: effects, Line: 27, Returns: "string", Params: []core.Param{p("xs", "string[]")}},
		},
		Classes: []core.Class{{Name: "EmptyError", File: effects, Line: 21, Blocker: &extendsError}},
		Kept:    []core.Kept{{Name: "initials", File: text, Line: 5, Reason: "returns the first UTF-16 unit of each word, which may be half a surrogate pair"}},
	}
}

const tsInputs = `{"fn": "divide", "args": [1, 0]}
{"fn": "tally", "args": [["b", "10", "2", "b"]]}
`

// tsPort is a correct port of the TS fixture, with the traps the recording holds: toUpperCase
// (ß), V8's sort with a comparator that answers NaN, property writes on what is not an object.
// Integer-like keys need nothing: JS puts them first itself when the wrapper parses the answer.
var tsPort = readFixture("ts.port.go.tmpl")

const v8Sort = `s := *xs
	for i := 1; i < len(s); i++ {
		pivot := s[i]
		left, right := 0, i
		for left < right {
			mid := (left + right) / 2
			if pivot-s[mid] < 0 {
				right = mid
			} else {
				left = mid + 1
			}
		}
		copy(s[left+1:i+1], s[left:i])
		s[left] = pivot
	}`

// tsCaller imports the wrapper as the original's callers import the original.
const tsCaller = `import { sortInPlace, loud, first, divide, bump, initials } from './go/strlib-go/index.cjs'
const xs = [3, 1, 2]; sortInPlace(xs); console.log('sorted', xs)
const o = { n: 1 }; console.log('bump', bump(o), o)
console.log('loud', loud('straße'))
try { divide(1, 0) } catch (e) { console.log('threw', e.constructor.name, e.message) }
try { first([]) } catch (e) { console.log('threw', e.name, e.message) }
console.log('kept', initials('ada lovelace'))
`

func tsPortWith(changes map[string]string) string {
	fill := map[string]string{"SORT": v8Sort, "PRINT": `stdout.WriteString(s + "\n")`, "OFFSET": "", "KEYORDER": ""}
	for k, v := range changes {
		fill[k] = v
	}
	src := tsPort
	for k, v := range fill {
		src = strings.ReplaceAll(src, "{{"+k+"}}", v)
	}
	return src
}

func TestTSEndToEnd(t *testing.T) {
	need(t, "node", "npm", "go")
	repo := copyFixture(t, "ts")
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "src/", Name: "strlib-go", Lang: core.LangTS}, tsExports())
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	stub, err := os.ReadFile(filepath.Join(dir, core.PortFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`func SortInPlace(xs *[]float64) error {`,
		`func Bump(o *goany.Value) (float64, error) {`,
		`func Loud(s string, stdout *strings.Builder) (string, error) {`,
		`func Tally(words []string) (*goany.Map[float64], error) {`,
	} {
		if !strings.Contains(string(stub), want) {
			t.Errorf("port.go lacks %q:\n%s", want, stub)
		}
	}
	kept := 0
	for _, k := range out.Manifest.Kept {
		if k.Name == "EmptyError" || k.Name == "initials" {
			kept++
		}
	}
	if kept != 2 {
		t.Errorf("kept %+v", out.Manifest.Kept)
	}

	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(tsInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 200, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if rec.FromFile != 2 || rec.Traps == 0 {
		t.Fatalf("recorded %+v", rec)
	}
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	var sawAfter, sawStdout, sawType bool
	for _, c := range cases {
		sawAfter = sawAfter || (c.Fn == "sortInPlace" && c.ArgsAfter != nil)
		sawStdout = sawStdout || (c.Fn == "loud" && c.Stdout != nil)
		sawType = sawType || (c.Fn == "first" && c.ErrorType != nil && *c.ErrorType == "EmptyError")
	}
	if !sawAfter || !sawStdout || !sawType {
		t.Fatalf("recording lacks args_after (%v), stdout (%v) or error_type (%v)", sawAfter, sawStdout, sawType)
	}

	// The stubs build (koffi installs), and every case fails on the stub's panic.
	mustBuild(t, dir)
	d := diff(t, dir)
	if d.Passed != 0 {
		t.Fatalf("stubs passed %d of %d:%s", d.Passed, d.Total, describe(d))
	}

	writePort(t, dir, tsPortWith(nil))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))
	if err := os.WriteFile(filepath.Join(repo, "caller.mjs"), []byte(tsCaller), 0o644); err != nil {
		t.Fatal(err)
	}
	callerView(t, repo, "node", "caller.mjs")

	t.Run("off by one", func(t *testing.T) {
		plant(t, dir, tsPortWith(map[string]string{"OFFSET": "+ 1"}), "total", "return", "value")
	})
	t.Run("wrong error class", func(t *testing.T) {
		plant(t, dir, strings.Replace(tsPortWith(nil), `"RangeError: division by zero"`, `"TypeError: division by zero"`, 1), "divide", "throw", "error class")
	})
	t.Run("forgets to change its argument", func(t *testing.T) {
		plant(t, dir, tsPortWith(map[string]string{"SORT": "_ = xs"}), "sortInPlace", "arguments after the call", "value|type")
	})
	t.Run("prints nothing", func(t *testing.T) {
		plant(t, dir, tsPortWith(map[string]string{"PRINT": "_ = stdout"}), "loud", "stdout", "value")
	})
	t.Run("different key order", func(t *testing.T) {
		// Insertion order alone is right: JS puts integer-like keys first itself when the wrapper
		// parses the answer. Sorted keys are not.
		plant(t, dir, tsPortWith(map[string]string{"KEYORDER": strings.ReplaceAll(goSortKeys, "int64", "float64")}), "tally", "return", "key order")
	})
}

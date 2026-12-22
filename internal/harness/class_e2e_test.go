package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
)

// The class tests bridge a class with the real language plugin, record scenarios of it
// (construct, then call methods) with the real python3 or node, and diff a correct Go port and
// planted wrong ones: an object that loses its state between calls, a method that answers wrong
// on the third call, and a constructor that accepts what the original rejects. Each wrong port
// must be refused, and the scenario the test gives with --inputs must be refused at the call
// where it goes wrong.

// classModule bridges unit of the fixture with the language plugin and records it with the
// scenarios of inputs on top of the generated ones.
func classModule(t *testing.T, fixture, unit, inputs string) (string, *core.Manifest) {
	t.Helper()
	repo := copyFixture(t, fixture)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: unit})
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(repo, "scenarios.jsonl")
	if err := os.WriteFile(in, []byte(inputs), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 60, Inputs: in})
	if err != nil {
		t.Fatal(err)
	}
	if rec.FromFile != strings.Count(inputs, "\n") || rec.Cases < 60 {
		t.Fatalf("recorded %+v", rec)
	}
	cases, err := core.ReadCases(out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if !c.IsScenario() || len(c.Results) == 0 {
			t.Fatalf("not a scenario: %s", c.Line())
		}
	}
	return out.ModuleDir, out.Manifest
}

// refusedAt fails unless diff refused only cases of class, and the scenario of `inputs` line
// `line` (from 0) at channel `call N` with one of the kinds.
func refusedAt(t *testing.T, d *harness.Outcome, class string, scenario string, channel, kind string) {
	t.Helper()
	if d.Failed == 0 {
		t.Fatalf("diff passed a wrong port of %s", class)
	}
	found := false
	for _, m := range d.Mismatches {
		if m.Fn != class {
			t.Fatalf("a wrong port of %s also failed %s:%s", class, m.Fn, describe(d))
		}
		if !strings.HasPrefix(m.At.Channel, "call ") {
			t.Fatalf("a scenario located at %q:%s", m.At.Channel, describe(d))
		}
		if m.Args.String() == scenario {
			found = true
			if m.At.Channel != channel || !strings.Contains("|"+kind+"|", "|"+m.At.Kind+"|") {
				t.Fatalf("%s refused at %s (%s), want %s (%s):%s", scenario, m.At.Channel, m.At.Kind, channel, kind, describe(d))
			}
		}
	}
	if !found && scenario != "" {
		t.Fatalf("the scenario %s was not refused:%s", scenario, describe(d))
	}
}

// expectRefusedClass fails unless diff refused cases of class, and only those.
func expectRefusedClass(t *testing.T, d *harness.Outcome, class string) {
	t.Helper()
	if d.Failed == 0 {
		t.Fatalf("diff passed a wrong port of %s", class)
	}
	for _, m := range d.Mismatches {
		if m.Fn != class || !strings.HasPrefix(m.At.Channel, "call ") {
			t.Fatalf("a wrong port of %s failed %s at %s:%s", class, m.Fn, m.At.Channel, describe(d))
		}
	}
}

const pyScenarios = `{"class": "Stack", "ctor": [3], "calls": [{"method": "push", "args": ["a"]}, {"method": "push", "args": ["b"]}, {"method": "size", "args": []}]}
{"class": "Stack", "ctor": [0], "calls": [{"method": "push", "args": ["a"]}]}
{"class": "Stack", "ctor": [1], "calls": [{"method": "push", "args": ["a"]}, {"method": "push", "args": ["b"]}, {"method": "pop", "args": []}, {"method": "pop", "args": []}]}
`

func TestPythonClassEndToEnd(t *testing.T) {
	need(t, "python3", "go")
	dir, m := classModule(t, "python", "src/textkit/stack.py", pyScenarios)
	if len(m.Classes) != 1 || m.Classes[0].Name != "Stack" || len(m.Classes[0].Methods) != 4 {
		t.Fatalf("%+v", m.Classes)
	}
	cases, _ := core.ReadCases(dir)
	// The recording keeps each step: the full stack refuses the second push and keeps going.
	want := `{"class":"Stack","ctor":[1],"calls":[{"args":["a"],"method":"push"},{"args":["b"],"method":"push"},{"args":[],"method":"pop"},{"args":[],"method":"pop"}],"results":[{"ok":true},{"ok":1},{"error":"OverflowError: stack is full"},{"ok":"a"},{"ok":null}]}`
	if !recordedLine(cases, want) {
		t.Fatalf("no recorded case is\n%s", want)
	}

	// The stubs never match: a Go panic is no error of the original's.
	mustBuild(t, dir)
	if d := diff(t, dir); d.Passed != 0 {
		t.Fatalf("unported stubs matched %d cases", d.Passed)
	}

	correct := readFixture("python.classes.port.go.tmpl")
	writePort(t, dir, correct)
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	first := `[[3],[{"args":["a"],"method":"push"},{"args":["b"],"method":"push"},{"args":[],"method":"size"}]]`
	for _, c := range []struct{ name, from, to, scenario, channel, kind string }{
		// A value receiver: each push lands on a copy, so the stack is empty again at the next call.
		{"state lost between calls", "func (s *Stack) Push(", "func (s Stack) Push(", first, "call 2", "value"},
		// Right twice, wrong the third time.
		{"wrong on the third call", "func (s *Stack) Size() (int64, error) {\n\treturn int64(len(s.items)), nil",
			"func (s *Stack) Size() (int64, error) {\n\tif len(s.items) == 2 {\n\t\treturn 3, nil\n\t}\n\treturn int64(len(s.items)), nil", first, "call 3", "value"},
		// The original raises ValueError for capacity 0.
		{"constructor accepts what the original rejects", "if capacity < 1 {", "if capacity < 0 {",
			`[[0],[{"args":["a"],"method":"push"}]]`, "call 0", "type"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(correct, c.from) {
				t.Fatalf("the correct port has no %q", c.from)
			}
			writePort(t, dir, strings.Replace(correct, c.from, c.to, 1))
			mustBuild(t, dir)
			refusedAt(t, diff(t, dir), "Stack", c.scenario, c.channel, c.kind)
		})
	}

	// The caller's objects live in Go until the caller drops them.
	writePort(t, dir, correct)
	mustBuild(t, dir)
	script := `
import gc, sys
sys.path.insert(0, sys.argv[1])
import stack_go as m
kept = m.Stack(2)
kept.push("x")
for _ in range(500):
    s = m.Stack(4)
    s.push("a")
del s
gc.collect()
print(m._live(), kept.size(), kept.pop(), kept.pop())
try:
    m.Stack(0)
except ValueError as e:
    print("ValueError", e)
print(m._live())
`
	out, err := exec.Command("python3", "-c", script, filepath.Join(dir, "python")).CombinedOutput()
	if err != nil || string(out) != "1 1 x None\nValueError capacity must be at least 1\n1\n" {
		t.Fatalf("%v\n%s", err, out)
	}

	// bench times a class by whole scenarios.
	rows, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 1})
	if err != nil || len(rows) != 1 || rows[0].Fn != "class Stack" || rows[0].Failing || rows[0].Cases != len(cases) {
		t.Fatalf("%v %+v", err, rows)
	}
}

const tsScenarios = `{"class": "LruCache", "ctor": [2], "calls": [{"method": "set", "args": ["a", "1"]}, {"method": "set", "args": ["b", "2"]}, {"method": "keys", "args": []}]}
{"class": "LruCache", "ctor": [0], "calls": [{"method": "keys", "args": []}]}
{"class": "TextStats", "ctor": [], "calls": [{"method": "add", "args": ["a b"]}, {"method": "add", "args": ["c"]}, {"method": "add", "args": ["dd ee"]}, {"method": "longestWord", "args": []}]}
`

func TestTSClassEndToEnd(t *testing.T) {
	need(t, "node", "go")
	dir, m := classModule(t, "ts", "src/stats.ts", tsScenarios)
	if len(m.Classes) != 2 {
		t.Fatalf("%+v", m.Classes)
	}
	kept := false
	for _, k := range m.Kept {
		kept = kept || (k.Name == "Blocked" && k.Reason == "class: extends another class")
	}
	if !kept {
		t.Fatalf("Blocked crossed the bridge: %+v", m.Kept)
	}
	cases, _ := core.ReadCases(dir)
	want := `{"class":"LruCache","ctor":[0],"calls":[{"args":[],"method":"keys"}],"results":[{"error":"capacity must be at least 1","error_type":"RangeError"}]}`
	if !recordedLine(cases, want) {
		t.Fatalf("no recorded case is\n%s", want)
	}

	mustBuild(t, dir)
	if d := diff(t, dir); d.Passed != 0 {
		t.Fatalf("unported stubs matched %d cases", d.Passed)
	}

	correct := strings.ReplaceAll(readFixture("ts.classes.port.go.tmpl"), "{{lib}}", codegen.LibName(m))
	writePort(t, dir, correct)
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	for _, c := range []struct{ class, name, from, to, scenario, channel, kind string }{
		{"LruCache", "state lost between calls", "func (l *LruCache) Set(", "func (l LruCache) Set(",
			`[[2],[{"args":["a","1"],"method":"set"},{"args":["b","2"],"method":"set"},{"args":[],"method":"keys"}]]`, "call 3", "length"},
		{"TextStats", "wrong on the third call", "\treturn t.words, nil", "\tif t.lines == 3 {\n\t\treturn t.words + 1, nil\n\t}\n\treturn t.words, nil",
			`[[],[{"args":["a b"],"method":"add"},{"args":["c"],"method":"add"},{"args":["dd ee"],"method":"add"},{"args":[],"method":"longestWord"}]]`, "call 3", "value"},
		{"LruCache", "constructor accepts what the original rejects", "if !(capacity >= 1) {", "if capacity < 0 {",
			`[[0],[{"args":[],"method":"keys"}]]`, "call 0", "type"},
		// rust-anything's `classes_are_bridged_recorded_and_replayed`: get does not refresh recency.
		{"LruCache", "get does not refresh recency", "\tl.remove(key)\n\tl.keys = append(l.keys, key)\n\treturn &value, nil", "\treturn &value, nil", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(correct, c.from) {
				t.Fatalf("the correct port has no %q", c.from)
			}
			writePort(t, dir, strings.Replace(correct, c.from, c.to, 1))
			mustBuild(t, dir)
			d := diff(t, dir)
			if c.scenario == "" {
				expectRefusedClass(t, d, c.class)
				return
			}
			refusedAt(t, d, c.class, c.scenario, c.channel, c.kind)
		})
	}

	// The caller's objects live in Go until the caller drops them; the error keeps its class.
	writePort(t, dir, correct)
	mustBuild(t, dir)
	script := `
const m = require(process.argv[1])
const kept = new m.LruCache(2)
kept.set('k', 'v')
for (let i = 0; i < 500; i++) new m.TextStats(' ').add('a b')
let error
try { new m.LruCache(0) } catch (e) { error = e }
const settle = async () => {
  for (let i = 0; i < 50 && m.__goAnythingLive() > 1; i++) {
    globalThis.gc()
    await new Promise(r => setTimeout(r, 10))
  }
  console.log(m.__goAnythingLive(), kept.get('k'), error instanceof RangeError, error.message)
}
settle()
`
	out, err := exec.Command("node", "--expose-gc", "-e", script, filepath.Join(dir, "index.cjs")).CombinedOutput()
	if err != nil || string(out) != "1 v true capacity must be at least 1\n" {
		t.Fatalf("%v\n%s", err, out)
	}

	// A method's result type changed in port.go: refresh rebinds it, and the port still matches.
	changed := strings.Replace(correct, "func (t *TextStats) LongestWord() (string, error) {\n\treturn string(utf16.Decode(t.longest)), nil",
		"func (t *TextStats) LongestWord() (goany.Value, error) {\n\treturn goany.Str(string(utf16.Decode(t.longest))), nil", 1)
	if changed == correct {
		t.Fatal("the correct port has no LongestWord to change")
	}
	writePort(t, dir, changed)
	r, err := bridge.Refresh(dir)
	if err != nil || len(r.Changes) != 1 || r.Changes[0] != "`longestWord` returns unknown (was string)" {
		t.Fatalf("%v %v", err, r)
	}
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))
}

// recordedLine reports whether one of the cases records as want. record adds the scenarios state
// exploration finds after the given ones, so a given scenario is found by its line, not its place.
func recordedLine(cases []core.Case, want string) bool {
	for _, c := range cases {
		if string(c.Line()) == want {
			return true
		}
	}
	return false
}

// Coverage runs the scenarios too: it once ran the functions' cases alone, and every line of a
// class's methods read as never run.
func TestCoverageCountsTheLinesTheScenariosRan(t *testing.T) {
	for _, c := range []struct{ fixture, unit, inputs, runtime string }{
		{"python", "src/textkit/stack.py", pyScenarios, "python3"},
		{"ts", "src/stats.ts", tsScenarios, "node"},
	} {
		t.Run(c.fixture, func(t *testing.T) {
			need(t, c.runtime)
			dir, m := classModule(t, c.fixture, c.unit, c.inputs)
			root, err := m.OriginalRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			cov, err := harness.Coverage(context.Background(), dir, []string{filepath.Join(root, c.unit)}, nil)
			if err != nil || cov == nil || cov.Lines == 0 || cov.Reached != cov.Lines {
				t.Fatalf("coverage: %+v, %v, want every line of %s", cov, err, c.unit)
			}
		})
	}
}

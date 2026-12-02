package shadow_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
	"github.com/boracomet/go-anything/internal/shadow"
)

func TestMain(m *testing.M) {
	code := m.Run()
	enabletest.Cleanup()
	os.Exit(code)
}

// report is what a script prints on its last line, after anything the original printed.
type report struct {
	Out     map[string]any   `json:"out"`
	Stats   map[string]int   `json:"stats"`
	Seen    []map[string]any `json:"seen"`
	Printed []string         `json:"-"`
}

func parse(t *testing.T, out string) report {
	t.Helper()
	var r report
	var found bool
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "REPORT "); ok {
			if err := json.Unmarshal([]byte(rest), &r); err != nil {
				t.Fatalf("%v: %s", err, rest)
			}
			found = true
		} else if line != "" {
			r.Printed = append(r.Printed, line)
		}
	}
	if !found {
		t.Fatalf("no report in the output:\n%s", out)
	}
	return r
}

// The Python script imports the shadow where the app imported the original, makes the same calls
// a caller makes, and reports what came back, what the shadow reported, and its counts.
const pyScript = `import json, sys
sys.path.insert(0, sys.argv[1])
import util_shadow as s
seen = []
s.on_mismatch(seen.append)
out = {}
out["rem"] = s.rem(1234)
out["side"] = s.side()
try:
    s.refuse(-3)
    out["refuse"] = "returned"
except ValueError as e:
    out["refuse"] = "ValueError: " + str(e)
out["refuse5"] = s.refuse(5)
items = [1]
out["grow"] = [s.grow(items), items]
out["loud a"] = s.loud("a")
out["loud x"] = s.loud("x")
print("REPORT " + json.dumps({"out": out, "stats": s.stats, "seen": seen}))
`

const tsScript = `import { pathToFileURL } from 'node:url'
const s = await import(pathToFileURL(process.argv[1]).href)
const seen = []
s.onMismatch((m) => seen.push(m))
const out = {}
out.double = s.double(21)
out.side = s.side()
try { s.refuse(-3); out.refuse = 'returned' } catch (e) { out.refuse = e.constructor.name + ': ' + e.message }
out.refuse5 = s.refuse(5)
const list = [1]
out.bump = [s.bump(list), list]
out.loudA = s.loud('a')
out.loudX = s.loud('x')
await new Promise((r) => setTimeout(r, 0))
console.log('REPORT ' + JSON.stringify({ out, stats: s.shadowStats, seen }))
`

func run(t *testing.T, u *enabletest.Unit, path string, env ...string) (report, string, error) {
	t.Helper()
	var out string
	var err error
	if u.Lang == core.LangPython {
		out, err = u.Try(env, "python3", "-c", pyScript, filepath.Dir(path))
	} else {
		out, err = u.Try(env, "node", "--input-type=module", "-e", tsScript, path)
	}
	if err != nil {
		return report{}, out, err
	}
	return parse(t, out), out, nil
}

func write(t *testing.T, u *enabletest.Unit) string {
	t.Helper()
	o, err := shadow.Shadow(u.Module, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "util_shadow.py"
	if u.Lang == core.LangTS {
		want = "util.shadow.ts"
	}
	if o.Path != filepath.Join(u.Module, "shadow", want) {
		t.Fatalf("written to %s", o.Path)
	}
	return o.Path
}

func eachLang(t *testing.T, f func(t *testing.T, u *enabletest.Unit)) {
	for _, lang := range []core.Lang{core.LangPython, core.LangTS} {
		t.Run(string(lang), func(t *testing.T) { f(t, enabletest.New(t, lang)) })
	}
}

func TestTheShadowReturnsTheOriginalsResultAndReportsPlantedMismatches(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := write(t, u)
		r, _, err := run(t, u, path)
		if err != nil {
			t.Fatal(err)
		}
		// Callers get the original's results, whatever Go answers.
		if r.Out["side"] != "original" {
			t.Errorf("side() returned %v: the shadow gave the caller Go's answer", r.Out["side"])
		}
		if !strings.HasPrefix(r.Out["refuse"].(string), map[core.Lang]string{core.LangPython: "ValueError", core.LangTS: "RangeError"}[u.Lang]+": negative") {
			t.Errorf("refuse(-3) = %v: the original's error is what the caller must get", r.Out["refuse"])
		}
		if r.Out["refuse5"] != float64(5) || r.Out[loudA(u)] != "a" || r.Out[loudX(u)] != "x" {
			t.Errorf("results: %v", r.Out)
		}
		// The mutation reaches the caller's list, once.
		if got := r.Out[growKey(u)]; !reflect.DeepEqual(got, []any{float64(2), []any{float64(1), float64(1)}}) {
			t.Errorf("the mutating call returned %v", got)
		}
		// What the original printed is printed once, and Go's own output is held back.
		if !reflect.DeepEqual(r.Printed, []string{"loud a", "loud x"}) {
			t.Errorf("printed %q", r.Printed)
		}
		// Seven compared calls; three of them differ: side(), the error, and what loud("x") printed.
		if r.Stats["calls"] != 7 || r.Stats["mismatches"] != 3 || len(r.Seen) != 3 {
			t.Fatalf("stats %v, %d reports: %+v", r.Stats, len(r.Seen), r.Seen)
		}
		fns := map[string]map[string]any{}
		for _, m := range r.Seen {
			fns[m["fn"].(string)] = m
		}
		if m := fns["side"]; !reflect.DeepEqual(m["expected"], map[string]any{"ok": "original"}) || !reflect.DeepEqual(m["actual"], map[string]any{"ok": "go"}) {
			t.Errorf("the report of side: %+v", m)
		}
		if m := fns["refuse"]; m == nil || m["expected"].(map[string]any)["error"] == nil || !reflect.DeepEqual(m["actual"], map[string]any{"ok": float64(-3)}) {
			t.Errorf("the report of refuse: %+v (the call where the original raises is compared too)", m)
		}
		m := fns["loud"]
		if m == nil || m["expected"].(map[string]any)["stdout"] != "loud x\n" || m["actual"].(map[string]any)["stdout"] != "quiet\n" {
			t.Errorf("the report of loud: %+v", m)
		}
	})
}

func loudA(u *enabletest.Unit) string {
	if u.Lang == core.LangTS {
		return "loudA"
	}
	return "loud a"
}

func loudX(u *enabletest.Unit) string {
	if u.Lang == core.LangTS {
		return "loudX"
	}
	return "loud x"
}

func growKey(u *enabletest.Unit) string {
	if u.Lang == core.LangTS {
		return "bump"
	}
	return "grow"
}

func TestTheModesAndTheUnitSwitchChooseWhichSideAnswers(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := write(t, u)
		originals := []string{"loud a", "loud x"}
		for _, c := range []struct {
			env     []string
			side    string
			calls   int
			printed []string
		}{
			{[]string{"GO_ANYTHING_MODE=old"}, "original", 0, originals},
			// Go only: its own output, the planted "quiet" included.
			{[]string{"GO_ANYTHING_MODE=new"}, "go", 0, []string{"loud a", "quiet"}},
			// The unit's switch wins over the mode: the original package can send one unit back.
			{[]string{"GO_ANYTHING_MODE=new", "GO_ANYTHING_UNIT_UTIL=original"}, "original", 0, originals},
			{[]string{"GO_ANYTHING_UNIT_UTIL=original"}, "original", 0, originals},
			{[]string{"GO_ANYTHING_MODE=shadow"}, "original", 7, originals},
		} {
			r, out, err := run(t, u, path, c.env...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", c.env, err, out)
			}
			if r.Out["side"] != c.side || r.Stats["calls"] != c.calls {
				t.Errorf("%v: side() = %v and %d calls compared, want %s and %d", c.env, r.Out["side"], r.Stats["calls"], c.side, c.calls)
			}
			if !reflect.DeepEqual(r.Printed, c.printed) {
				t.Errorf("%v: printed %q, want %q", c.env, r.Printed, c.printed)
			}
		}
	})
}

// A module that is not built is not loaded: the shadow says so and runs the original only;
// GO_ANYTHING_MODE=new makes that an error.
func TestAShadowOfAModuleThatDoesNotLoadRunsTheOriginalOnly(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := write(t, u)
		if err := os.RemoveAll(filepath.Join(u.Module, "build")); err != nil {
			t.Fatal(err)
		}
		r, _, err := run(t, u, path)
		if err != nil {
			t.Fatal(err)
		}
		if r.Out["side"] != "original" || r.Stats["calls"] != 0 || r.Stats["mismatches"] != 0 {
			t.Fatalf("out %v, stats %v", r.Out, r.Stats)
		}
		call := scriptCommand(u, path)
		out, err := u.Try([]string{"GO_ANYTHING_MODE=new"}, call[0], call[1:]...)
		if err == nil || !strings.Contains(out, "no built Go library") {
			t.Fatalf("GO_ANYTHING_MODE=new with the module missing: %v\n%s", err, out)
		}
	})
}

func scriptCommand(u *enabletest.Unit, path string) []string {
	if u.Lang == core.LangPython {
		return []string{"python3", "-c", pyScript, filepath.Dir(path)}
	}
	return []string{"node", "--input-type=module", "-e", tsScript, path}
}

func TestTheShadowNamesNoPathOfThisMachineAndNeverReplacesAFile(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := write(t, u)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), u.Repo) || strings.Contains(string(data), "/private/") {
			t.Fatal("the shadow holds a path of this machine")
		}
		_, err = shadow.Shadow(u.Module, "")
		if err == nil || !strings.Contains(err.Error(), "exists; remove it first or pass --out") {
			t.Fatalf("a second shadow: %v", err)
		}
		// Written elsewhere it still finds the original and the module.
		elsewhere := filepath.Join(u.Repo, "elsewhere", filepath.Base(path))
		o, err := shadow.Shadow(u.Module, elsewhere)
		if err != nil || o.Path != elsewhere {
			t.Fatalf("--out: %+v, %v", o, err)
		}
		r, _, err := run(t, u, elsewhere)
		if err != nil || r.Out["side"] != "original" || r.Stats["calls"] != 7 {
			t.Fatalf("the shadow written elsewhere: %v %+v %v", r.Out, r.Stats, err)
		}
	})
}

// A call by keyword is reported with its keywords, as they were before the call, and one by
// position without any.
func TestThePythonShadowReportsKeywordArguments(t *testing.T) {
	u := enabletest.New(t, core.LangPython)
	path := write(t, u)
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import util_shadow as s
seen = []
s.on_mismatch(seen.append)
try:
    s.refuse(x=-3)
except ValueError:
    pass
try:
    s.refuse(-3)
except ValueError:
    pass
print("REPORT " + json.dumps({"out": {}, "stats": s.stats, "seen": seen}))
`
	out, err := u.Try(nil, "python3", "-c", script, filepath.Dir(path))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	r := parse(t, out)
	if len(r.Seen) != 2 {
		t.Fatalf("%+v", r.Seen)
	}
	if !reflect.DeepEqual(r.Seen[0]["kwargs"], map[string]any{"x": float64(-3)}) || r.Seen[0]["args"].([]any) == nil || len(r.Seen[0]["args"].([]any)) != 0 {
		t.Errorf("a call by keyword: %+v", r.Seen[0])
	}
	if _, has := r.Seen[1]["kwargs"]; has || !reflect.DeepEqual(r.Seen[1]["args"], []any{float64(-3)}) {
		t.Errorf("a call by position: %+v", r.Seen[1])
	}
}

// The module runs the original inside a try and compares what it threw: the original never runs
// outside it, or a validation failure would leave before Go ran and calls would stay at 0.
func TestTheTypeScriptShadowComparesTheCallsWhereTheOriginalThrows(t *testing.T) {
	u := enabletest.New(t, core.LangTS)
	path := write(t, u)
	data, _ := os.ReadFile(path)
	text := string(data)
	if !strings.Contains(text, "catch (error) {\n    check(name, args, thrown(error)") || !strings.Contains(text, "function thrown(") {
		t.Fatalf("the original is not compared where it throws:\n%s", text)
	}
	if strings.Contains(text, "const expected = legacy(...args)\n") {
		t.Fatal("the original runs outside the try")
	}
	r, out, err := run(t, u, path)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if r.Out["refuse"] != "RangeError: negative" {
		t.Fatalf("the caller got %v", r.Out["refuse"])
	}
}

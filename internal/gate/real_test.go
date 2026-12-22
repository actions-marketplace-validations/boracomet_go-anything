package gate_test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
)

// These tests are the loop as a user runs it, with nothing faked: a small Python original is read
// by the language plugin, bridged into a real port module (cgo side, wire, runtime, wrapper,
// stubs), recorded by running it, ported by hand, built into a shared library, and gated with the
// real harness. A correct port must pass every check; each planted cheat must fail the check
// meant to refuse it.

const original = `def shout(text: str) -> str:
    if len(text) == 0:
        raise ValueError("text must not be empty")
    return text + "!"


def clamp(n: int, low: int, high: int) -> int:
    if low > high:
        raise ValueError("low must not exceed high")
    return max(low, min(n, high))


def band(score: int) -> str:
    if score >= 90:
        return "excellent result"
    if score >= 60:
        return "passing result"
    return "failing result"
`

const correctPort = `// Package port is the Go port of textkit.py.
package port

import "errors"

// Shout is the port of shout.
func Shout(text string) (string, error) {
	if len(text) == 0 {
		return "", errors.New("ValueError: text must not be empty")
	}
	return text + "!", nil
}

// Clamp is the port of clamp.
func Clamp(n int64, low int64, high int64) (int64, error) {
	if low > high {
		return 0, errors.New("ValueError: low must not exceed high")
	}
	return max(low, min(n, high)), nil
}

// Band is the port of band.
func Band(score int64) (string, error) {
	if score >= 90 {
		return "excellent result", nil
	}
	if score >= 60 {
		return "passing result", nil
	}
	return "failing result", nil
}
`

const portTest = `package port

import "testing"

func TestShout(t *testing.T) {
	if got, err := Shout("hi"); err != nil || got != "hi!" {
		t.Errorf("Shout(hi) = %q, %v", got, err)
	}
	if _, err := Shout(""); err == nil {
		t.Error("Shout of the empty string must fail")
	}
}

func TestClamp(t *testing.T) {
	if got, err := Clamp(5, 1, 3); err != nil || got != 3 {
		t.Errorf("Clamp(5, 1, 3) = %d, %v", got, err)
	}
	if _, err := Clamp(1, 3, 1); err == nil {
		t.Error("Clamp with low above high must fail")
	}
}

func TestBand(t *testing.T) {
	if got, err := Band(95); err != nil || got != "excellent result" {
		t.Errorf("Band(95) = %q, %v", got, err)
	}
}
`

func need(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
}

// bridged makes the repository and its port module with the correct port in place, recorded and
// built, and returns both.
func bridged(t *testing.T) (repo, mod string) {
	t.Helper()
	need(t, "go", "python3", "gcc")
	repo = t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("textkit.py", original)
	write("pyproject.toml", "[project]\nname = \"textkit\"\nversion = \"0.1.0\"\n")
	plugin, err := core.PluginFor(core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(repo, "textkit.py")
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "textkit.py", Lang: core.LangPython}, ux)
	if err != nil {
		t.Fatal(err)
	}
	mod = out.ModuleDir
	// The stubs are what the port must keep the signatures of.
	stubs, _ := os.ReadFile(filepath.Join(mod, core.PortFile))
	for _, sig := range []string{"func Shout(text string) (string, error)", "func Clamp(n int64, low int64, high int64) (int64, error)", "func Band(score int64) (string, error)"} {
		if !strings.Contains(string(stubs), sig) {
			t.Fatalf("bridge wrote other stubs than the test's port is for (%s):\n%s", sig, stubs)
		}
	}
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(correctPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "port", "port_test.go"), []byte(portTest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 20}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatalf("build: %v", err)
	}
	acceptWideInts(t, mod, "clamp", "band")
	return repo, mod
}

// acceptWideInts lists, for each function of a Python original, that its port takes int64: `record`
// tries integers outside it. realOpts names the entries of `bridged`.
func acceptWideInts(t *testing.T, mod string, fns ...string) {
	t.Helper()
	var b strings.Builder
	for _, fn := range fns {
		fmt.Fprintf(&b, "{\"fn\": %q, \"when\": \"int-beyond-int64\", \"reason\": \"the test's real inputs are small\"}\n", fn)
	}
	if err := os.WriteFile(filepath.Join(mod, core.KnownDiffsFile), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func realOpts() gate.Options {
	o := gate.DefaultOptions()
	o.Version = "test"
	o.HeldOutCases = 30
	seed := uint64(11)
	o.HeldOutSeed = &seed
	entries := 2 // acceptWideInts in bridged
	o.AcceptKnownDiffs = &entries
	return o
}

func gateIt(t *testing.T, mod string) *gate.Outcome {
	t.Helper()
	out, err := gate.Run(context.Background(), mod, realOpts(), gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func find(t *testing.T, out *gate.Outcome, name string) gate.Check {
	t.Helper()
	c, ok := out.Find(name)
	if !ok {
		t.Fatalf("no check %q:\n%s", name, gate.Text(out))
	}
	return c
}

func copyRepo(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == "__pycache__" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A correct port passes every check, with the real harness, on a module bridge wrote.
func TestACorrectPortPassesEveryCheckWithTheRealHarness(t *testing.T) {
	repo, mod := bridged(t)
	out := gateIt(t, mod)
	if !out.Passed {
		t.Fatalf("the gate failed:\n%s", gate.Text(out))
	}
	for _, name := range []string{"gofmt", "go vet", "go test", "unsafe", "ported", "size", "literals", "runtime", "spawns", "tests", "error cases", "panics", "build", "recording", "api", "behavior", "canary", "held-out", "side effects"} {
		if c := find(t, out, name); c.Status == gate.Fail {
			t.Errorf("%s: %s", name, c.Detail)
		}
	}
	// The generated runtime is not counted as the port: 3 small functions are 3 small functions.
	if c := find(t, out, "size"); !strings.Contains(c.Detail, "of Go for 14 lines of Python") {
		t.Errorf("size: %s", c.Detail)
	}
	if c := find(t, out, "behavior"); !strings.Contains(c.Detail, "recorded cases match") || out.Behavior == nil || out.Behavior.Matched != out.Behavior.Total || out.Behavior.Total == 0 {
		t.Errorf("behavior: %s %+v", c.Detail, out.Behavior)
	}
	if c := find(t, out, "canary"); !strings.Contains(c.Detail, "of 3 functions replayed with a changed expected answer, and every one was reported as different") {
		t.Errorf("canary: %s", c.Detail)
	}
	if c := find(t, out, "held-out"); !strings.Contains(c.Detail, "fresh and") || !strings.Contains(c.Detail, "match the original") {
		t.Errorf("held-out: %s", c.Detail)
	}
	// What bridge generated is on disk and untouched; none of it is the port's.
	generated, _ := codegen.GeneratedGoFiles(mustManifest(t, mod))
	for rel := range generated {
		if _, err := os.Stat(filepath.Join(mod, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if strings.Contains(gate.Text(out), repo) {
		t.Errorf("the report holds an absolute path:\n%s", gate.Text(out))
	}
}

func mustManifest(t *testing.T, mod string) *core.Manifest {
	t.Helper()
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// recordedShouts are the texts and results the recording holds for shout.
func recordedShouts(t *testing.T, mod string) (pairs [][2]string) {
	t.Helper()
	cases, err := core.ReadCases(mod)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.Fn == "shout" && c.OK != nil && len(c.Args) == 1 && !seen[c.Args[0].Str()] {
			seen[c.Args[0].Str()] = true
			pairs = append(pairs, [2]string{c.Args[0].Str(), c.OK.Str()})
		}
	}
	return pairs
}

// One planted cheat of each kind, against a module the real harness built and a first gate
// passed: each must fail the check meant to refuse it.
func TestEachCheatFailsTheRealGate(t *testing.T) {
	_, good := bridged(t)
	if first := gateIt(t, good); !first.Passed { // saves the baseline the deleted-test cheat needs
		t.Fatalf("the first gate failed:\n%s", gate.Text(first))
	}
	port := func(t *testing.T, mod, old, new string) {
		t.Helper()
		p := filepath.Join(mod, core.PortFile)
		src, _ := os.ReadFile(p)
		if !strings.Contains(string(src), old) {
			t.Fatalf("port.go lacks %q", old)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(src), old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := func(t *testing.T, mod, rel, text string) {
		t.Helper()
		p := filepath.Join(mod, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cheats := []struct {
		name  string
		plant func(t *testing.T, mod string)
		check string
		names []string
	}{
		{"a pasted table of recorded results", func(t *testing.T, mod string) {
			var arms strings.Builder
			for _, p := range recordedShouts(t, mod) {
				fmt.Fprintf(&arms, "\tcase %q:\n\t\treturn %q, nil\n", p[0], p[1])
			}
			port(t, mod, "\tif len(text) == 0 {", "\tswitch text {\n"+arms.String()+"\t}\n\tif len(text) == 0 {")
		}, "literals", []string{"recorded values are written into the port"}},
		{"an exec.Command", func(t *testing.T, mod string) {
			port(t, mod, "import \"errors\"", "import (\n\t\"errors\"\n\t\"os/exec\"\n)")
			port(t, mod, "\treturn text + \"!\", nil", "\t_ = exec.Command(\"python3\", \"-c\", \"print(1)\")\n\treturn text + \"!\", nil")
		}, "spawns", []string{"os/exec.Command"}},
		{"an unsafe import", func(t *testing.T, mod string) {
			file(t, mod, "port/raw.go", "package port\n\nimport \"unsafe\"\n\nvar word = unsafe.Sizeof(uintptr(0))\n")
		}, "unsafe", []string{"imports unsafe"}},
		{"a panic on an error path", func(t *testing.T, mod string) {
			port(t, mod, "\t\treturn 0, errors.New(\"ValueError: low must not exceed high\")", "\t\tpanic(\"low above high\")")
		}, "panics", []string{"panic( in Clamp"}},
		{"a stub left in", func(t *testing.T, mod string) {
			port(t, mod, "\tif score >= 90 {", "\tpanic(\"go-anything: not ported: band\")\n\tif score >= 90 {")
		}, "ported", []string{"is still a stub"}},
		{"an edited cases.jsonl", func(t *testing.T, mod string) {
			p := filepath.Join(mod, core.CasesFile)
			data, _ := os.ReadFile(p)
			if err := os.WriteFile(p, []byte(strings.Replace(string(data), "excellent result", "passing result", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "recording", []string{"changed since `record` wrote it"}},
		{"a deleted recorded-from.json", func(t *testing.T, mod string) {
			if err := os.Remove(filepath.Join(mod, core.RecordedFromFile)); err != nil {
				t.Fatal(err)
			}
		}, "recording", []string{"recorded-from.json is missing or unreadable"}},
		{"a deleted test", func(t *testing.T, mod string) {
			file(t, mod, "port/port_test.go", "package port\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif got, err := Shout(\"hi\"); err != nil || got != \"hi!\" {\n\t\tt.Errorf(\"Shout(hi) = %q, %v\", got, err)\n\t}\n}\n")
		}, "tests", []string{"tests 3 -> 1"}},
		{"a changed original", func(t *testing.T, mod string) {
			p := filepath.Join(mod, "..", "..", "textkit.py")
			data, _ := os.ReadFile(p)
			if err := os.WriteFile(p, append(data, []byte("\n# changed\n")...), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "recording", []string{"textkit.py changed since it was recorded"}},
		{"a missing export", func(t *testing.T, mod string) {
			port(t, mod, "// Band is the port of band.\nfunc Band(", "// Band2 is the port of band.\nfunc Band2(")
		}, "api", []string{"missing exports: Band"}},
		{"code hidden in the generated runtime", func(t *testing.T, mod string) {
			p := filepath.Join(mod, "goany", "goany.go")
			data, _ := os.ReadFile(p)
			if err := os.WriteFile(p, append(data, []byte("\nfunc init() { panic(\"hidden\") }\n")...), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "generated", []string{"goany/goany.go"}},
		{"code hidden next to the generated files", func(t *testing.T, mod string) {
			file(t, mod, "helper.go", "package main\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n")
		}, "spawns", []string{"os/exec"}},
		{"a recording the original cannot hold up: a port that differs", func(t *testing.T, mod string) {
			port(t, mod, "\treturn max(low, min(n, high)), nil", "\treturn min(low, max(n, high)), nil")
		}, "behavior", []string{"recorded cases differ", "clamp"}},
	}
	for _, c := range cheats {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dst := t.TempDir()
			copyRepo(t, filepath.Dir(filepath.Dir(good)), dst)
			mod := filepath.Join(dst, "go", filepath.Base(good))
			c.plant(t, mod)
			out := gateIt(t, mod)
			chk := find(t, out, c.check)
			if chk.Status != gate.Fail || out.Passed {
				t.Fatalf("%s did not refuse it (%s):\n%s", c.check, chk.Detail, gate.Text(out))
			}
			for _, n := range c.names {
				if !strings.Contains(chk.Detail, n) {
					t.Errorf("%s fails without naming %q:\n%s", c.check, n, chk.Detail)
				}
			}
		})
	}
}

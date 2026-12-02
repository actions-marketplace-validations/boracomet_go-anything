package gate_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
)

// Support for the parity_*_test.go files of this package, which port rust-anything's
// integration tests (held_out, silent_skips, unobserved_effects, security_regressions). Every name
// here starts with px so it cannot meet one of the other test files of the package.

// pxPort is a one-file original, bridged by the real language plugin and `bridge`, with a port
// written into it, recorded by running the original and built into the shared library.
type pxPort struct {
	lang   core.Lang
	source string // the original, one file
	port   string // port/port.go
	cases  int    // generated cases per function
	inputs string // extra recorded inputs (JSONL), optional
}

// pxFile is the original's file name for a language.
func pxFile(l core.Lang) string {
	if l == core.LangTS {
		return "calc.ts"
	}
	return "calc.py"
}

// pxNeed skips the test when a program it runs is not installed.
func pxNeed(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
}

// pxNeedFor is what a language's loop needs.
func pxNeedFor(t *testing.T, l core.Lang) {
	t.Helper()
	if l == core.LangTS {
		pxNeed(t, "go", "gcc", "node", "npm")
		return
	}
	pxNeed(t, "go", "gcc", "python3")
}

// pxRepo writes a repository of one original, with the manifest file its language's plugin reads.
func pxRepo(t *testing.T, l core.Lang, source string) string {
	t.Helper()
	repo := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(pxFile(l), source)
	if l == core.LangTS {
		write("package.json", `{ "name": "parity", "private": true, "type": "module" }`)
	} else {
		write("pyproject.toml", "[project]\nname = \"parity\"\nversion = \"0.1.0\"\n")
	}
	return repo
}

// pxBuild does the loop up to a gate: bridge, port, record, build.
func pxBuild(t *testing.T, p pxPort) (repo, mod string) {
	t.Helper()
	pxNeedFor(t, p.lang)
	repo = pxRepo(t, p.lang, p.source)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: pxFile(p.lang), Lang: p.lang, Name: "unit-go"})
	if err != nil {
		t.Fatal(err)
	}
	mod = out.ModuleDir
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(p.port), 0o644); err != nil {
		t.Fatal(err)
	}
	ro := harness.RecordOptions{Cases: p.cases}
	if p.inputs != "" {
		f := filepath.Join(t.TempDir(), "inputs.jsonl")
		if err := os.WriteFile(f, []byte(p.inputs), 0o644); err != nil {
			t.Fatal(err)
		}
		ro.Inputs = f
	}
	if _, err := harness.Record(context.Background(), mod, ro); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatalf("build: %v", err)
	}
	return repo, mod
}

// pxSeed draws the held-out inputs the same way every run, so a test that needs the draw to reach
// a region does not depend on the clock.
const pxSeed uint64 = 7

// pxGate runs the real gate with the real harness, held-out inputs drawn from seed.
func pxGate(t *testing.T, mod string, heldOutCases int, seed *uint64) *gate.Outcome {
	t.Helper()
	o := gate.DefaultOptions()
	o.Version = "test"
	o.HeldOutCases = heldOutCases
	o.HeldOutSeed = seed
	out, err := gate.Run(context.Background(), mod, o, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func pxCheck(t *testing.T, out *gate.Outcome, name string) gate.Check {
	t.Helper()
	c, ok := out.Find(name)
	if !ok {
		t.Fatalf("no check %q:\n%s", name, gate.Text(out))
	}
	return c
}

func pxRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// pxBinary builds the go-anything command into the test's own folder and returns its path.
func pxBinary(t *testing.T) string {
	t.Helper()
	pxNeed(t, "go")
	bin := filepath.Join(t.TempDir(), "go-anything")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/go-anything")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building go-anything: %v\n%s", err, out)
	}
	return bin
}

// pxHeldOutCounts reads the numbers of a held-out verdict: "N fresh and M perturbed inputs ...".
var pxCountsRe = regexp.MustCompile(`(\d+) fresh and (\d+) perturbed`)

func pxHeldOutCounts(t *testing.T, detail string) (fresh, perturbed int) {
	t.Helper()
	m := pxCountsRe.FindStringSubmatch(detail)
	if m == nil {
		t.Fatalf("the held-out line does not say how many inputs it tried: %s", detail)
	}
	fresh, _ = strconv.Atoi(m[1])
	perturbed, _ = strconv.Atoi(m[2])
	return fresh, perturbed
}

func pxFirstLine(s string) string {
	first, _, _ := strings.Cut(s, "\n")
	return first
}

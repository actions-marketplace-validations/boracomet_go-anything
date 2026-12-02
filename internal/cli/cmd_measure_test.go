package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/measuretest"
)

func measureRun(t *testing.T, args ...string) (stdout string, err error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), err
}

func TestTheMeasuringCommandsAreRegisteredWithTheirFlags(t *testing.T) {
	root := NewRoot()
	for name, flags := range map[string][]string{
		"fuzz":   {"cases", "seed", "time", "keep", "generator", "json"},
		"report": {"out", "json"},
		"map":    {"modules", "write", "check", "json"},
		"clean":  {"dry-run", "go-cache", "force", "json"},
	} {
		cmd, _, err := root.Find([]string{name})
		if err != nil || cmd.Name() != name {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, f := range flags {
			if cmd.Flags().Lookup(f) == nil {
				t.Errorf("%s has no --%s", name, f)
			}
		}
	}
	cmd, _, _ := root.Find([]string{"fuzz"})
	if def := cmd.Flags().Lookup("cases").DefValue; def != "200" {
		t.Errorf("--cases defaults to %s", def)
	}
}

func TestFuzzRefusesWhatItCannotRun(t *testing.T) {
	for args, want := range map[string]string{
		"fuzz . --cases 0":          "--cases",
		"fuzz . --time -1":          "`--time` must be 0 or more seconds",
		"fuzz . --keep=nothing":     "`--keep` is `--keep`",
		"fuzz /no/such/module-go":   "bridge",
		"report /no/such/module-go": "bridge",
	} {
		if _, err := measureRun(t, strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v (want %q)", args, err, want)
		}
	}
}

// The four commands on a real port, through the command line.
func TestMeasuringCommandsOnARealPort(t *testing.T) {
	measuretest.Need(t, "go", "python3", "gcc")
	repo := measuretest.CopyDemo(t, "py-textkit")
	mod := filepath.Join(repo, "go", "textkit-go")
	if _, err := measureRun(t, "build", mod); err != nil {
		t.Fatal(err)
	}

	out, err := measureRun(t, "fuzz", mod, "--seed", "42", "--cases", "50")
	if err != nil || !strings.Contains(out, "Seed 42 (replay with --seed 42)") || !strings.Contains(out, "fresh cases match") {
		t.Fatalf("fuzz: %v\n%s", err, out)
	}
	out, err = measureRun(t, "fuzz", mod, "--seed", "42", "--cases", "50", "--json", "--keep=all")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Seed       uint64
		Rounds     int
		Cases      int
		Passed     int
		Failed     int
		Kept       int
		Mismatches []any
		Recording  string
	}
	if err := json.Unmarshal([]byte(out), &f); err != nil || f.Seed != 42 || f.Rounds != 1 || f.Cases == 0 || f.Failed != 0 || f.Kept != f.Cases || f.Recording != filepath.Join(mustReal(t, mod), core.CasesFile) {
		t.Fatalf("fuzz --json: %v %+v\n%s", err, f, out)
	}
	// What was kept is in the recording now, so the same seed has nothing fresh left.
	out, err = measureRun(t, "fuzz", mod, "--seed", "42", "--cases", "50")
	if err != nil || !strings.Contains(out, "No fresh cases (1 round)") {
		t.Fatalf("fuzz again: %v\n%s", err, out)
	}

	out, err = measureRun(t, "report", mod)
	if err != nil || !strings.Contains(out, "## `textkit-go` in Go") || !strings.Contains(out, "Wrote ") {
		t.Fatalf("report: %v\n%s", err, out)
	}
	for _, f := range []string{"REPORT.md", "card.svg", "report.json"} {
		if _, err := os.Stat(filepath.Join(mod, "report", f)); err != nil {
			t.Error(err)
		}
	}
	out, err = measureRun(t, "report", mod, "--json", "--out", filepath.Join(t.TempDir(), "o"))
	var card struct{ Schema, Module string }
	if err != nil || json.Unmarshal([]byte(out), &card) != nil || card.Schema != "go-anything/report@1" || card.Module != "textkit-go" {
		t.Fatalf("report --json: %v\n%s", err, out)
	}

	out, err = measureRun(t, "map", repo)
	if err != nil || !strings.Contains(out, "| `textkit.py` | `go/textkit-go` |") || strings.Contains(out, "Commit this file") {
		t.Fatalf("map: %v\n%s", err, out)
	}
	out, err = measureRun(t, "map", repo, "--json")
	var m struct {
		Schema string
		Ports  []struct{ Unit, Module string }
	}
	if err != nil || json.Unmarshal([]byte(out), &m) != nil || m.Schema != "go-anything/map@1" || len(m.Ports) != 1 || m.Ports[0].Module != "go/textkit-go" {
		t.Fatalf("map --json: %v\n%s", err, out)
	}
	if _, err := measureRun(t, "map", repo, "--check"); err != nil {
		t.Errorf("map --check on a port nothing changed under: %v", err)
	}
	out, err = measureRun(t, "map", repo, "--write")
	written, rerr := os.ReadFile(filepath.Join(repo, "go", "PORT_MAP.md"))
	if err != nil || rerr != nil || !strings.Contains(out, "Wrote ") || !strings.Contains(string(written), "Regenerate with `go-anything map "+repo+" --write`. Commit this file:") {
		t.Fatalf("map --write: %v %v\n%s\n%s", err, rerr, out, written)
	}
	if _, err := measureRun(t, "map", repo, "--write", "--json"); err == nil {
		t.Error("--write and --json were accepted together")
	}
	// An original that changed since it was recorded fails --check, and the map says so.
	src := filepath.Join(repo, "textkit.py")
	data, _ := os.ReadFile(src)
	if err := os.WriteFile(src, append(data, []byte("\nX = 1\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := measureRun(t, "map", repo, "--check"); err == nil || !strings.Contains(out, "changed upstream") {
		t.Errorf("map --check after a change: %v\n%s", err, out)
	}

	out, err = measureRun(t, "clean", repo, "--dry-run")
	if err != nil || !strings.Contains(out, "would remove ") || !strings.Contains(out, "build") {
		t.Fatalf("clean --dry-run: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(mod, "build")); err != nil {
		t.Fatal("clean --dry-run removed the build")
	}
	out, err = measureRun(t, "clean", repo, "--json")
	var cleaned struct {
		Modules int
		Removed bool
		Items   []struct{ Path, What string }
	}
	if err != nil || json.Unmarshal([]byte(out), &cleaned) != nil || cleaned.Modules != 1 || !cleaned.Removed || len(cleaned.Items) == 0 {
		t.Fatalf("clean --json: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(mod, "build")); err == nil {
		t.Error("clean left the build")
	}
}

func mustReal(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

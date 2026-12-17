package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func runBridgeCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestBridgeRecordFlagsThroughTheCommandLine(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil || testing.Short() {
		t.Skip("needs python3")
	}
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "m.py"), []byte("def f(n: int) -> int:\n    if n < 0:\n        raise ValueError('negative')\n    return n * 2\n"), 0o644)
	exports := filepath.Join(repo, "exports.json")
	os.WriteFile(exports, []byte(`{"files":["m.py"],"exports":[{"name":"f","file":"m.py","line":1,"params":[{"name":"n","ts_type":"int","optional":false,"rest":false}],"returns":"int","is_async":false,"is_generator":false,"type_params":[],"uses_instanceof":false}]}`), 0o644)

	if core.Plugins() == nil {
		_, err := runBridgeCLI(t, "bridge", repo, "m.py")
		if err == nil || !strings.Contains(err.Error(), "the language plugin is missing") {
			t.Fatalf("bridge without a plugin: %v", err)
		}
	}
	out, err := runBridgeCLI(t, "bridge", repo, "m.py", "--exports", exports)
	if err != nil || !strings.Contains(out, "Port these in port/port.go: f") {
		t.Fatalf("%v\n%s", err, out)
	}
	dir := filepath.Join(repo, "go", "m-go")
	out, err = runBridgeCLI(t, "record", dir, "--cases", "5", "--ignore-key-order", "--messages", "--float-tolerance", "1e-9")
	if err != nil || !strings.Contains(out, "Recorded ") || !strings.Contains(out, "comparison loosened: float tolerance 1e-09, key order ignored; error messages compared") {
		t.Fatalf("%v\n%s", err, out)
	}
	m, _ := core.ReadManifest(dir)
	if !m.IgnoreKeyOrder || !m.Messages || m.FloatTolerance != 1e-9 {
		t.Fatalf("settings not saved: %+v", m)
	}
	if _, err := runBridgeCLI(t, "record", dir, "--cases", "5", "--no-messages", "--no-ignore-key-order", "--float-tolerance", "0"); err != nil {
		t.Fatal(err)
	}
	m, _ = core.ReadManifest(dir)
	if m.IgnoreKeyOrder || m.Messages || m.FloatTolerance != 0 {
		t.Fatalf("--no- flags not saved: %+v", m)
	}
	if _, err := runBridgeCLI(t, "record", dir, "--float-tolerance", "0.01"); err == nil || !strings.Contains(err.Error(), "--allow-large-tolerance") {
		t.Fatalf("a large tolerance: %v", err)
	}
	if _, err := runBridgeCLI(t, "diff", dir); err == nil || !strings.Contains(err.Error(), "go-anything build") {
		t.Fatalf("diff before build: %v", err)
	}
	if _, err := runBridgeCLI(t, "record", dir, "--cases", "5", "--allow-dropped", "2"); err != nil {
		t.Fatal(err)
	}
	// 5.2.0 (#1661): --node-arg is for TS/JS modules; on this Python one it is refused, not ignored.
	if _, err := runBridgeCLI(t, "record", dir, "--cases", "5", "--node-arg=--no-warnings"); err == nil || !strings.Contains(err.Error(), "--node-arg is for TS/JS modules") {
		t.Fatalf("--node-arg on a Python module: %v", err)
	}

	// refresh, build, diff and bench on a port.
	port := "package port\n\nimport \"errors\"\n\nfunc F(n int64) (int64, error) {\n\tif n < 0 {\n\t\treturn 0, errors.New(\"ValueError: negative\")\n\t}\n\treturn n * 2, nil\n}\n"
	os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port), 0o644)
	os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(`{"fn": "f", "when": "int-beyond-i64", "reason": "Python ints are unbounded"}`+"\n"), 0o644)
	out, err = runBridgeCLI(t, "refresh", dir)
	if err != nil || !strings.Contains(out, "Regenerated ") || !strings.Contains(out, " for f\n") || strings.Contains(out, "Changed:") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runBridgeCLI(t, "build", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runBridgeCLI(t, "diff", dir); err != nil || !strings.Contains(out, "cases match") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = runBridgeCLI(t, "bench", dir, "--min-ms", "1", "--json")
	if err != nil || !strings.Contains(out, `"fn": "f"`) || !strings.Contains(out, `"go_ns": `) || !strings.Contains(out, `"original_ns": `) {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = runBridgeCLI(t, "bench", dir, "--min-ms", "1")
	if err != nil || !strings.Contains(out, "orig ns/call   Go ns/call") || !strings.Contains(out, "Timed as callers call it, crossing included.") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := runBridgeCLI(t, "bench", dir, "--min-ms", "0"); err == nil || !strings.Contains(err.Error(), "--min-ms") {
		t.Fatalf("--min-ms 0: %v", err)
	}
}

func TestBenchCompareCLI(t *testing.T) {
	dir := t.TempDir()
	before := filepath.Join(dir, "before.json")
	after := filepath.Join(dir, "after.json")
	if err := os.WriteFile(before, []byte(`[{"fn":"f","cases":4,"original_ns":100,"go_ns":20,"speedup":5}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(after, []byte(`[{"fn":"f","cases":4,"original_ns":100,"go_ns":10,"speedup":10},{"fn":"g","cases":2,"original_ns":50,"go_ns":25,"speedup":2}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Positional second path form: `bench --compare before.json after.json`
	out, err := runBridgeCLI(t, "bench", "--compare", before, after)
	if err != nil {
		t.Fatalf("bench --compare failed: %v", err)
	}
	if !strings.Contains(out, "f  -50.0% Go time") || !strings.Contains(out, "g  added") {
		t.Fatalf("unexpected text output:\n%s", out)
	}
	// Repeated flag form + --json (as MCP invokes it).
	outJSON, err := runBridgeCLI(t, "bench", "--compare", before, "--compare", after, "--json")
	if err != nil {
		t.Fatalf("bench --compare --json failed: %v", err)
	}
	if !strings.Contains(outJSON, `"status": "compared"`) || !strings.Contains(outJSON, `"change_pct": -50`) {
		t.Fatalf("unexpected JSON output:\n%s", outJSON)
	}
	// Conflicting flags are refused.
	if _, err := runBridgeCLI(t, "bench", "--compare", before, after, "--min-ms", "10"); err == nil || !strings.Contains(err.Error(), "--compare cannot be used with --min-ms") {
		t.Fatalf("expected conflict error, got %v", err)
	}
}

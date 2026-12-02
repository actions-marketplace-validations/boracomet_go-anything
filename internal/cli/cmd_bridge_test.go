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
}

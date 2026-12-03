package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rust-anything's tests/spec.rs through the command line.

func TestTheCLIStartsAnAppOnceAndCheckFailsUntilDone(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real app")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "mytool")
	if out, stderr, status := appRun(t, root, "new", dir); status != 0 || !strings.Contains(out, "Made mytool in ") {
		t.Fatalf("%d %s %s", status, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "spec", "SPEC.md")); err != nil {
		t.Fatal(err)
	}
	if _, stderr, status := appRun(t, root, "new", dir); status != 2 || !strings.Contains(stderr, "has files") {
		t.Fatalf("new never writes over files: %d %s", status, stderr)
	}

	out, _, status := appRun(t, root, "spec", "check", "--json", dir)
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if status != 1 || got["schema"] != "go-anything/spec-check@1" || got["done"] != false {
		t.Fatalf("%d %v", status, got)
	}

	if out, stderr, status := appRun(t, dir, "spec", "approve"); status != 0 || !strings.Contains(out, "Approved hello: world\n    Hello, world!\n") {
		t.Fatalf("%d %s %s", status, out, stderr)
	}
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"Hello, world!\") }\n"), 0o644)
	if out, stderr, status := appRun(t, dir, "spec", "check"); status != 0 || !strings.HasPrefix(out, "mytool: done\n  approved cases: 1 of 1 pass\n") {
		t.Fatalf("%d %s %s", status, out, stderr)
	}

	if _, stderr, status := appRun(t, root, "rules", dir, "--add", "Names keep their case."); status != 0 {
		t.Fatalf("%d %s", status, stderr)
	}
	rules, _ := os.ReadFile(filepath.Join(dir, "spec", "RULES.md"))
	if !strings.Contains(string(rules), "- Names keep their case.") {
		t.Fatal(string(rules))
	}
	if _, err := os.Stat(filepath.Join(dir, "go")); err == nil {
		t.Fatal("a go/ folder was made in the new app")
	}
}

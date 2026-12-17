package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/deps"
)

func TestDepsCLIModes(t *testing.T) {
	// Single package lookup (Markdown).
	out, err := runCLI(t, "deps", "axios")
	if err != nil {
		t.Fatalf("deps axios: %v", err)
	}
	if !strings.Contains(out, "net/http") || !strings.Contains(out, "[evidence: run (TestBehaviorHTTPNon2xxNotError)]") {
		t.Fatalf("unexpected deps axios output:\n%s", out)
	}

	// Single package lookup with --ecosystem and --json.
	outJSON, err := runCLI(t, "deps", "requests", "--ecosystem", "pypi", "--json")
	if err != nil {
		t.Fatalf("deps requests --ecosystem pypi --json: %v", err)
	}
	var rep deps.Report
	if err := json.Unmarshal([]byte(outJSON), &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, outJSON)
	}
	if rep.Schema != deps.Schema || rep.Mode != "lookup" || !rep.Found || len(rep.Entries) != 1 || rep.Entries[0].Name != "requests" {
		t.Fatalf("unexpected lookup JSON report: %+v", rep)
	}

	// List mode.
	listJSON, err := runCLI(t, "deps", "--list", "--json")
	if err != nil {
		t.Fatalf("deps --list --json: %v", err)
	}
	var listRep deps.Report
	if err := json.Unmarshal([]byte(listJSON), &listRep); err != nil {
		t.Fatalf("invalid list JSON: %v", err)
	}
	if listRep.Mode != "list" || listRep.Counts == nil || listRep.Counts.NPM < 55 || listRep.Counts.PyPI < 45 {
		t.Fatalf("unexpected list counts: %+v", listRep.Counts)
	}

	// Repository scan mode.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"axios":"^1.0.0","mystery-lib":"^2.0.0"},"devDependencies":{"jest":"^29.0.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	scanOut, err := runCLI(t, "deps", dir)
	if err != nil {
		t.Fatalf("deps <dir>: %v", err)
	}
	if !strings.Contains(scanOut, "axios") || !strings.Contains(scanOut, "jest") || !strings.Contains(scanOut, "dev, package.json") || !strings.Contains(scanOut, "mystery-lib") {
		t.Fatalf("unexpected scan markdown:\n%s", scanOut)
	}

	// Error handling: missing target without --list, invalid ecosystem, and --list with target.
	if _, err := runCLI(t, "deps"); err == nil {
		t.Fatal("expected error when neither target nor --list is provided")
	}
	if _, err := runCLI(t, "deps", "axios", "--ecosystem", "ruby"); err == nil {
		t.Fatal("expected error for invalid --ecosystem")
	}
	if _, err := runCLI(t, "deps", "axios", "--list"); err == nil {
		t.Fatal("expected error for --list combined with target")
	}
}

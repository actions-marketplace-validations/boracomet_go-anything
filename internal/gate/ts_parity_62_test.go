package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

func TestParity62GateErrorCasesIgnoresEnableBlock(t *testing.T) {
	dir := t.TempDir()
	orig := "export function add(a: number, b: number): number {\n  return a + b\n}\n"
	enabled := orig + "\n" + block.Start + " calc-go is on.\nfunction __wrap() { throw new Error('fallback') }\n" + block.End + " calc-go\n"
	if err := os.WriteFile(filepath.Join(dir, "calc.ts"), []byte(enabled), 0o644); err != nil {
		t.Fatal(err)
	}
	portDir := filepath.Join(dir, "go", "calc-go")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{
		Language: core.LangTS,
		Root:     "../..",
		Exports:  []core.Export{{Name: "add", File: "calc.ts", Line: 1}},
	}
	sites, err := (SourceOriginal{}).RaiseSites(m, portDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 0 {
		t.Fatalf("expected 0 raise sites after stripping enable block, got %+v", sites)
	}
	_ = strings.Contains
}

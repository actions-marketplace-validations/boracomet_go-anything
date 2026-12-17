package harness

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func TestParity62TSDriverUnencodableAndLoneSurrogates(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	src := strings.Join([]string{
		"export function badGetter(x) {",
		"  return { get boom() { throw new Error('getter failed') } }",
		"}",
		"export function surrogateThrow(x) {",
		"  throw new Error('half ' + String.fromCharCode(0xd83d))",
		"}",
		"export function surrogatePrint(x) {",
		"  console.log('half ' + String.fromCharCode(0xd83d))",
		"  return x",
		"}",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "m.mjs"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	portDir := filepath.Join(dir, "go", "m-go")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{
		Schema:   core.ManifestSchema,
		Language: core.LangTS,
		Root:     "../..",
		Exports: []core.Export{
			{Name: "badGetter", File: "m.mjs"},
			{Name: "surrogateThrow", File: "m.mjs"},
			{Name: "surrogatePrint", File: "m.mjs"},
		},
	}
	inputs := []recording.Input{
		{Fn: "badGetter", Args: []jsonv.Value{jsonv.IntValue(1)}},
		{Fn: "surrogateThrow", Args: []jsonv.Value{jsonv.IntValue(1)}},
		{Fn: "surrogatePrint", Args: []jsonv.Value{jsonv.IntValue(1)}},
	}
	outs, err := runSide(context.Background(), portDir, m, original, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(outs[0].Left, "could not encode result") {
		t.Fatalf("unencodable result should be Left, got %+v", outs[0])
	}
	if e, ok := outs[1].Result.Get("error"); !ok || !strings.Contains(e.Str(), "\ufffd") {
		t.Fatalf("surrogate error should contain U+FFFD, got %+v", outs[1])
	}
	if s, ok := outs[2].Result.Get("stdout"); !ok || !strings.Contains(s.Str(), "\ufffd") {
		t.Fatalf("surrogate stdout should contain U+FFFD, got %+v", outs[2])
	}
}

func TestParity62TSCoverageAccountsForBOM(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	// UTF-8 BOM before a 2-line JS file.
	bomSrc := append([]byte{0xef, 0xbb, 0xbf}, []byte("export function add(a, b) {\n  return a + b\n}\n")...)
	file := filepath.Join(dir, "bom.mjs")
	if err := os.WriteFile(file, bomSrc, 0o644); err != nil {
		t.Fatal(err)
	}
	portDir := filepath.Join(dir, "go", "bom-go")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{
		Schema:   core.ManifestSchema,
		Language: core.LangTS,
		Root:     "../..",
		Unit:     "bom.mjs",
		Exports:  []core.Export{{Name: "add", File: "bom.mjs"}},
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(portDir, core.ManifestFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(portDir, core.CasesFile), []byte(`{"fn":"add","args":[1,2],"ok":3}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cov, err := Coverage(context.Background(), portDir, []string{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cov == nil || cov.Lines == 0 || cov.Reached != cov.Lines {
		t.Fatalf("BOM JS coverage should reach all lines, got %+v", cov)
	}
}

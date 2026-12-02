package fuzz_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/harness"
)

// copyDemo copies a demo (its tracked files; not what a build makes) into a temporary folder.
func copyDemo(t *testing.T, name string) string {
	t.Helper()
	from := filepath.Join("..", "..", "demo", name)
	to := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "build", ".go-anything", "__pycache__":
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
	return to
}

// The TS/JS side, on the real demo port: fuzz through node and koffi finds nothing on the correct
// port, and finds a planted wrong port.
func TestFuzzOnTheTSDemoPort(t *testing.T) {
	need(t, "go", "node", "npm", "gcc")
	repo := copyDemo(t, "ts-textkit")
	mod := filepath.Join(repo, "go", "textkit-go")
	build(t, mod)
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(42)})
	if out.Cases == 0 || out.Failed != 0 {
		t.Fatalf("a correct port: %s", out.Text())
	}
	// Plant a wrong port: ß becomes "ss" in a slug, which JavaScript's toLowerCase does not do.
	path := filepath.Join(mod, core.PortFile)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	planted := strings.Replace(string(src), "lowered := cases.Lower(language.Und).String(decomposed)", "lowered := strings.ReplaceAll(cases.Lower(language.Und).String(decomposed), \"ß\", \"ss\")", 1)
	if planted == string(src) {
		t.Fatal("the demo port changed: plant the bug elsewhere")
	}
	if err := os.WriteFile(path, []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	build(t, mod)
	found := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(42)})
	if found.Failed == 0 {
		t.Fatalf("the planted bug was not found: %s", found.Text())
	}
	fn, _ := found.Mismatches[0].Get("fn")
	if fn.Str() != "slugify" {
		t.Errorf("%s", found.Mismatches[0])
	}
	// --keep on this recording, and the recording replays with the same seed.
	kept := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(42), Keep: fuzz.KeepMismatches})
	if kept.Kept != found.Failed {
		t.Errorf("kept %d of %d mismatches", kept.Kept, found.Failed)
	}
	d, err := harness.Diff(context.Background(), mod, core.DiffOptions{})
	if err != nil || len(d.Problems) != 0 {
		t.Fatalf("diff after --keep: %+v %v", d, err)
	}
}

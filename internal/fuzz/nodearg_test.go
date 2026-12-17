package fuzz_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/harness"
)

// --node-arg reaches the original in every round: it only answers when node preloads a module,
// so a run without the argument sees every fresh case differ, and one with it sees none.
func TestFuzzNodeArgsReachTheOriginal(t *testing.T) {
	need(t, "node", "go")
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name": "scale", "type": "module"}`), 0o644)
	os.WriteFile(filepath.Join(repo, "preload.mjs"), []byte("globalThis.FACTOR = 3\n"), 0o644)
	src := "export function scale(n: number): number {\n  const factor = (globalThis as any).FACTOR\n  if (typeof factor !== 'number') throw new Error('no FACTOR')\n  return n * factor\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "scale.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "scale.ts"})
	if err != nil {
		t.Fatal(err)
	}
	mod := out.ModuleDir
	nodeArgs := []string{"--import=" + filepath.Join(repo, "preload.mjs")}
	if _, err := harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 2, NodeArgs: nodeArgs}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte("package port\n\nfunc Scale(n float64) (float64, error) { return n * 3, nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	build(t, mod)
	with := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(1), NodeArgs: nodeArgs})
	if with.Cases == 0 || with.Failed != 0 {
		t.Fatalf("with the preload: %s", with.Text())
	}
	without := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(1)})
	if without.Failed == 0 {
		t.Fatalf("without the preload nothing differed: %s", without.Text())
	}
}

package harness_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// The wasm bridge (rust-anything's wasm-bindgen kind) end to end: the TS fixture bridged with
// --kind wasm builds a WASI module (GOOS=wasip1) with no koffi installed, record and diff run
// against it through index.cjs, the correct port matches every case, wrong ports are refused
// where they go wrong, and the original's callers run it unchanged.
func TestTSWasmEndToEnd(t *testing.T) {
	need(t, "node", "go")
	repo := copyFixture(t, "ts")
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "src/", Name: "strlib-go", Lang: core.LangTS, Kind: core.BridgeWasm}, tsExports())
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if out.Manifest.Kind != core.BridgeWasm {
		t.Fatalf("kind %q", out.Manifest.Kind)
	}
	main, err := os.ReadFile(filepath.Join(dir, "main_wasip1.go"))
	if err != nil || !bytes.Contains(main, []byte("//go:wasmexport GoAnythingCall")) {
		t.Fatalf("main_wasip1.go: %v\n%s", err, main)
	}
	pkg, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	if bytes.Contains(pkg, []byte("koffi")) {
		t.Fatalf("a wasm module depends on koffi:\n%s", pkg)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(tsInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 100, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Diff(context.Background(), dir, core.DiffOptions{}); err == nil || !strings.Contains(err.Error(), "no built library in") {
		t.Fatalf("diff before build: %v", err)
	}
	writePort(t, dir, tsPortWith(nil))
	mustBuild(t, dir)
	if _, err := os.Stat(filepath.Join(dir, "build", "strlib_go.wasm")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "koffi")); err == nil {
		t.Fatal("the wasm build installed koffi")
	}
	expectAllMatch(t, diff(t, dir))
	if err := os.WriteFile(filepath.Join(repo, "caller.mjs"), []byte(tsCaller), 0o644); err != nil {
		t.Fatal(err)
	}
	callerView(t, repo, "node", "caller.mjs")

	t.Run("off by one", func(t *testing.T) {
		plant(t, dir, tsPortWith(map[string]string{"OFFSET": "+ 1"}), "total", "return", "value")
	})
	t.Run("wrong error class", func(t *testing.T) {
		plant(t, dir, strings.Replace(tsPortWith(nil), `"RangeError: division by zero"`, `"TypeError: division by zero"`, 1), "divide", "throw", "error class")
	})
	t.Run("forgets to change its argument", func(t *testing.T) {
		plant(t, dir, tsPortWith(map[string]string{"SORT": "_ = xs"}), "sortInPlace", "arguments after the call", "value|type")
	})
	t.Run("prints nothing", func(t *testing.T) {
		plant(t, dir, tsPortWith(map[string]string{"PRINT": "_ = stdout"}), "loud", "stdout", "value")
	})
	t.Run("a stale module", func(t *testing.T) {
		writePort(t, dir, tsPortWith(nil))
		if _, err := harness.Diff(context.Background(), dir, core.DiffOptions{}); err == nil || !strings.Contains(err.Error(), "strlib_go.wasm is older than the port's sources") {
			t.Fatalf("diff of a stale module: %v", err)
		}
	})
}

// --kind wasm is for TS/JS units only, as rust-anything's is.
func TestWasmKindIsForTSUnits(t *testing.T) {
	repo := copyFixture(t, "python")
	_, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "textkit/", Lang: core.LangPython, Kind: core.BridgeWasm}, &core.UnitExports{})
	if err == nil || err.Error() != "--kind wasm is for TS/JS units; this unit is Python and is bridged with the C shared library" {
		t.Fatal(err)
	}
	_, err = bridge.Scaffold(bridge.Options{Root: repo, Unit: "textkit/", Lang: core.LangPython, Kind: "jni"}, &core.UnitExports{})
	if err == nil || err.Error() != `invalid --kind "jni": use cshared or wasm` {
		t.Fatal(err)
	}
}

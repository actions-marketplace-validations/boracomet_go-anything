package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/rust"
)

// The loop end to end on a Rust original, testdata/fixtures/rust (a library crate), with the
// real cargo, rustc and Go: bridge src/math.rs, record it, port it, build, diff and gate; then
// plant a port that wraps where the original panics on overflow, and one that returns Ok where
// the original returns Err, and expect diff to refuse each.

func rustModule(t *testing.T) string {
	t.Helper()
	need(t, "cargo", "rustc", "go")
	// The tests' own cargo home and target folder: never the user's.
	cargo := t.TempDir()
	t.Setenv("CARGO_HOME", filepath.Join(cargo, "home"))
	t.Setenv("CARGO_TARGET_DIR", filepath.Join(cargo, "target"))
	repo := filepath.Join(t.TempDir(), "textstat")
	src := filepath.Join("..", "..", "testdata", "fixtures", "rust")
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "ports" || d.Name() == "target" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/math.rs"})
	if err != nil {
		t.Fatal(err)
	}
	return out.ModuleDir
}

func rustPort(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "rust", "ports", "math.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRustEndToEnd(t *testing.T) {
	dir := rustModule(t)
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Language != core.LangRust || len(m.Exports) != 4 || len(m.Kept) != 1 {
		t.Fatalf("manifest: %+v", m)
	}
	if _, err := os.Stat(filepath.Join(dir, "rust", "src", "lib.rs")); err != nil {
		t.Fatal("no wrapper crate:", err)
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 40})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases < 4*40 || rec.Errors == 0 {
		t.Fatalf("recorded %+v", rec)
	}
	cases := readFile(t, filepath.Join(dir, core.CasesFile))
	for _, want := range []string{`"error":"panic: attempt to add with overflow"`, `"error":"Err: mean of no values"`, `"error":"TypeError: argument 'a': `} {
		if !strings.Contains(cases, want) {
			t.Errorf("the recording lacks %s", want)
		}
	}

	// The stubs build, and every case fails on the stub's panic, the original's own panics
	// included (a Go panic never passes for one); only the arguments the driver refuses before
	// any call (TypeError, the same on both sides) pass.
	mustBuild(t, dir)
	if d, refused := diff(t, dir), strings.Count(cases, `"error":"TypeError: `); d.Passed != refused {
		t.Fatalf("stubs passed %d of %d; %d arguments are refused before the call", d.Passed, d.Total, refused)
	}

	// A correct port matches every case and passes gate.
	right := rustPort(t)
	writePort(t, dir, right)
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))
	g, err := gate.Run(context.Background(), dir, gate.DefaultOptions(), gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	if !g.Passed {
		t.Errorf("gate refused the correct port:\n%s", gate.Text(g))
	}

	// Wraps where the original panics on overflow.
	wraps := strings.Replace(right, `	sum := a + b
	if sum < math.MinInt32 || sum > math.MaxInt32 {
		return 0, errors.New("panic: attempt to add with overflow")
	}
	return sum, nil`, `	return int64(int32(a + b)), nil`, 1)
	if wraps == right {
		t.Fatal("the wrapping plant did not apply")
	}
	plant(t, dir, wraps, "checked_sum", "return vs throw", "type")

	// Ok where the original returns Err.
	okForErr := strings.Replace(right, `		return 0, errors.New("Err: mean of no values")`, `		return math.NaN(), nil`, 1)
	if okForErr == right {
		t.Fatal("the Ok-for-Err plant did not apply")
	}
	plant(t, dir, okForErr, "mean", "return vs throw", "type")
}

func TestRustRecordRefusesFromTestsAndPinClock(t *testing.T) {
	dir := rustModule(t)
	on := true
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5, PinClock: &on}); err == nil || !strings.Contains(err.Error(), "Rust") {
		t.Errorf("--pin-clock on a Rust unit: %v", err)
	}
}

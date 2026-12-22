package mutate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

type fakeHarness struct {
	buildFn func(ctx context.Context, dir string) error
	diffFn  func(ctx context.Context, dir string, opts core.DiffOptions) (*core.DiffReport, error)
}

func (f fakeHarness) Replay(context.Context, string, []core.Case, core.DiffOptions) (*core.DiffReport, error) {
	return nil, core.ErrNotImplemented
}
func (f fakeHarness) Coverage(context.Context, string, []string, core.DiffOptions) (*core.Coverage, error) {
	return nil, nil
}
func (f fakeHarness) Build(ctx context.Context, dir string) error {
	if f.buildFn != nil {
		return f.buildFn(ctx, dir)
	}
	return nil
}
func (f fakeHarness) Diff(ctx context.Context, dir string, opts core.DiffOptions) (*core.DiffReport, error) {
	if f.diffFn != nil {
		return f.diffFn(ctx, dir, opts)
	}
	return &core.DiffReport{Total: 3, Matched: 3}, nil
}

func makeModule(t *testing.T, portSrc string) string {
	t.Helper()
	dir := t.TempDir()
	orig := filepath.Join(dir, "orig")
	mod := filepath.Join(dir, "go", "sample-go")
	if err := os.MkdirAll(filepath.Join(mod, "port"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(orig, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema":"go-anything/bridge@1","language":"python","kind":"cshared","root":"../..","unit":"orig/sample.py","module_name":"sample-go","exports":[{"name":"f"}]}`
	if err := os.WriteFile(filepath.Join(mod, core.ManifestFile), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module sample-go\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.CasesFile), []byte(`{"fn":"f","args":[1],"ok":2}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(portSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	return mod
}

const samplePort = `package port

func F(n int64, flag bool) int64 {
	if n < 0 {
		return -n
	}
	if !flag {
		return n + 1
	}
	if flag {
		return 0
	}
	s := "hi"
	if len(s) == 2 && true {
		return n + 5
	}
	return n
}
`

func TestDiscoverEditsCoversAllMutationKindsAndProducesValidGo(t *testing.T) {
	mod := makeModule(t, samplePort)
	edits, err := DiscoverEdits(mod)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[Kind]int{}
	src, _ := os.ReadFile(filepath.Join(mod, core.PortFile))
	fset := token.NewFileSet()
	for _, e := range edits {
		kinds[e.Kind]++
		if e.File != "port/port.go" || e.Line <= 0 {
			t.Fatalf("bad location: %+v", e)
		}
		mutated := e.Apply(src)
		if _, err := parser.ParseFile(fset, e.File, mutated, 0); err != nil {
			t.Errorf("edit %+v produced unparseable Go: %v\n%s", e, err, mutated)
		}
	}
	for _, want := range []Kind{KindComparison, KindOffByOne, KindNegation, KindConstant, KindEarlyReturn} {
		if kinds[want] == 0 {
			t.Errorf("missing mutation kind %q (counts=%v)", want, kinds)
		}
	}
}

func TestMutateRefusesToStartUnlessUnchangedPortPassesDiff(t *testing.T) {
	mod := makeModule(t, samplePort)
	h := fakeHarness{
		diffFn: func(_ context.Context, _ string, _ core.DiffOptions) (*core.DiffReport, error) {
			return &core.DiffReport{
				Total:      3,
				Matched:    2,
				Mismatches: []core.Mismatch{{Fn: "f"}},
			}, nil
		},
	}
	if _, err := Run(context.Background(), Options{ModuleDir: mod, Harness: h, NoSave: true}); err == nil || !strings.Contains(err.Error(), "does not pass diff") {
		t.Fatalf("expected refusal when baseline diff fails, got %v", err)
	}
}

func TestMutateNeverTouchesUserFilesAndReportsKilledAndSurvived(t *testing.T) {
	mod := makeModule(t, samplePort)
	portPath := filepath.Join(mod, core.PortFile)
	origBytes, _ := os.ReadFile(portPath)
	origSum := sha256.Sum256(origBytes)

	// Fake harness: unchanged port passes; any mutant that still contains `"hi"` is killed except
	// mutants that change `"hi"` to `""` (simulating an untested constant that survives).
	h := fakeHarness{
		diffFn: func(_ context.Context, dir string, _ core.DiffOptions) (*core.DiffReport, error) {
			if dir == mod {
				t.Errorf("harness ran directly in user's module dir instead of temporary copy")
			}
			cur, err := os.ReadFile(filepath.Join(dir, core.PortFile))
			if err != nil {
				return nil, err
			}
			if string(cur) == string(origBytes) {
				return &core.DiffReport{Total: 4, Matched: 4}, nil
			}
			// Simulate the `"hi"` -> `""` mutation surviving every recorded case.
			if strings.Contains(string(cur), `s := ""`) {
				return &core.DiffReport{Total: 4, Matched: 4}, nil
			}
			return &core.DiffReport{
				Total:      4,
				Matched:    2,
				Mismatches: []core.Mismatch{{Fn: "f"}, {Fn: "f"}},
			}, nil
		},
	}

	seed := uint64(42)
	rep1, err := Run(context.Background(), Options{ModuleDir: mod, Limit: 30, Seed: &seed, Harness: h, NoSave: true})
	if err != nil {
		t.Fatal(err)
	}
	rep2, err := Run(context.Background(), Options{ModuleDir: mod, Limit: 30, Seed: &seed, Harness: h, NoSave: true})
	if err != nil {
		t.Fatal(err)
	}

	// Deterministic by seed: exact same sequence of mutants.
	if len(rep1.Mutants) != len(rep2.Mutants) {
		t.Fatalf("non-deterministic count: %d vs %d", len(rep1.Mutants), len(rep2.Mutants))
	}
	for i := range rep1.Mutants {
		if rep1.Mutants[i] != rep2.Mutants[i] {
			t.Fatalf("non-deterministic mutant %d: %+v vs %+v", i, rep1.Mutants[i], rep2.Mutants[i])
		}
	}

	// Survived mutant must fail the verdict and report file:line.
	if rep1.Survived != 1 || rep1.Killed == 0 || rep1.Passed {
		t.Fatalf("expected 1 survived, >0 killed, passed=false; got %+v", rep1)
	}
	txt := Text(rep1)
	if !strings.Contains(txt, "survived") || !strings.Contains(txt, "port/port.go:") {
		t.Fatalf("text output missing survived/file:line:\n%s", txt)
	}

	// User's port file is byte-for-byte untouched.
	afterBytes, _ := os.ReadFile(portPath)
	afterSum := sha256.Sum256(afterBytes)
	if hex.EncodeToString(origSum[:]) != hex.EncodeToString(afterSum[:]) {
		t.Fatal("user port file was modified!")
	}
}

func TestMutateBoundedByLimitAndTimeout(t *testing.T) {
	mod := makeModule(t, samplePort)
	hLimit := fakeHarness{
		diffFn: func(_ context.Context, _ string, _ core.DiffOptions) (*core.DiffReport, error) {
			return &core.DiffReport{Total: 2, Matched: 2}, nil
		},
	}
	rep, err := Run(context.Background(), Options{ModuleDir: mod, Limit: 3, Harness: hLimit, NoSave: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Tested != 3 {
		t.Fatalf("expected 3 tested (limit=3), got %d", rep.Tested)
	}

	// Timeout stops early when trials take longer than the budget.
	calls := 0
	hSlow := fakeHarness{
		diffFn: func(ctx context.Context, _ string, _ core.DiffOptions) (*core.DiffReport, error) {
			calls++
			if calls == 1 {
				return &core.DiffReport{Total: 2, Matched: 2}, nil
			}
			select {
			case <-time.After(40 * time.Millisecond):
				return &core.DiffReport{Total: 2, Matched: 2}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	repSlow, err := Run(context.Background(), Options{
		ModuleDir: mod,
		Limit:     20,
		Timeout:   50 * time.Millisecond,
		Harness:   hSlow,
		NoSave:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !repSlow.TimedOut || repSlow.Tested >= 20 {
		t.Fatalf("expected early timeout stop, got timedOut=%v tested=%d", repSlow.TimedOut, repSlow.Tested)
	}
}

func TestMutateMarksCompileErrorsAsInvalidNotSurvived(t *testing.T) {
	mod := makeModule(t, samplePort)
	builds := 0
	h := fakeHarness{
		buildFn: func(_ context.Context, _ string) error {
			builds++
			if builds == 1 {
				return nil // unchanged port builds
			}
			return errors.New("compile error")
		},
		diffFn: func(_ context.Context, _ string, _ core.DiffOptions) (*core.DiffReport, error) {
			return &core.DiffReport{Total: 2, Matched: 2}, nil
		},
	}
	rep, err := Run(context.Background(), Options{ModuleDir: mod, Limit: 2, Harness: h, NoSave: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Invalid != 2 || rep.Survived != 0 || rep.Killed != 0 || rep.Passed {
		t.Fatalf("expected 2 invalid and passed=false, got %+v", rep)
	}
}

// A changed port that never returns is stopped on its own limit and counted as inconclusive, as a
// case past its time limit is; the changes after it are still tested.
func TestAMutantThatNeverReturnsDoesNotUseUpTheOthersTime(t *testing.T) {
	defer func(d time.Duration) { minReplay = d }(minReplay)
	minReplay = 20 * time.Millisecond
	calls := 0
	h := fakeHarness{
		diffFn: func(ctx context.Context, _ string, _ core.DiffOptions) (*core.DiffReport, error) {
			calls++
			switch calls {
			case 2: // the first changed port
				<-ctx.Done()
				return nil, ctx.Err()
			case 3:
				return &core.DiffReport{Total: 2, Matched: 1, TimedOut: 1, Mismatches: []core.Mismatch{{Kind: "no response"}}}, nil
			}
			return &core.DiffReport{Total: 2, Matched: 2}, nil
		},
	}
	rep, err := Run(context.Background(), Options{ModuleDir: makeModule(t, samplePort), Limit: 5, Timeout: time.Minute, Harness: h, NoSave: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.TimedOut || rep.Tested != 5 || rep.Inconclusive != 2 || rep.Survived != 3 || rep.Passed {
		t.Fatalf("%s", Text(rep))
	}
	if first, second := rep.Mutants[0], rep.Mutants[1]; !strings.HasPrefix(first.Detail, "timed out: its replay was stopped after") || second.Detail != "timed out on 1 of 2 recorded cases" {
		t.Errorf("%q, %q", first.Detail, second.Detail)
	}
}

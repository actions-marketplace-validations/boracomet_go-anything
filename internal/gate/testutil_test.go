package gate

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The fixture is a hand-made repository: textkit.py, and its port module go/textkit-go with a
// real Go port, its own tests, a recording and recorded-from.json.
const fixtureRepo = "../../testdata/fixtures/gate/repo"

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// newPort copies the fixture into a temporary repository and returns the repository and the
// port module.
func newPort(t *testing.T) (repo, mod string) {
	t.Helper()
	repo = t.TempDir()
	copyTree(t, fixtureRepo, repo)
	return repo, filepath.Join(repo, "go", "textkit-go")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// edit rewrites a file of the module.
func edit(t *testing.T, mod, rel string, change func(string) string) {
	t.Helper()
	p := filepath.Join(mod, filepath.FromSlash(rel))
	old := readFile(t, p)
	next := change(old)
	if next == old {
		t.Fatalf("the edit of %s changed nothing", rel)
	}
	writeFile(t, p, next)
}

// replace swaps text in a file of the module; the text must be there.
func replace(t *testing.T, mod, rel, old, new string) {
	t.Helper()
	edit(t, mod, rel, func(s string) string {
		if !strings.Contains(s, old) {
			t.Fatalf("%s does not contain %q", rel, old)
		}
		return strings.Replace(s, old, new, 1)
	})
}

// rerecord does what `record` does to recorded-from.json: it fingerprints the original and
// hashes the cases as they stand, so a deliberate change to either is a re-recording and not
// tampering.
func rerecord(t *testing.T, mod string) {
	t.Helper()
	if err := SaveRecordedFrom(mod, nil); err != nil {
		t.Fatal(err)
	}
}

// TestRegenerateFixtureRecording rewrites the fixture's recorded-from.json after the original or
// the cases of the fixture were changed on purpose:
//
//	GATE_WRITE_FIXTURE=1 go test ./internal/gate -run TestRegenerateFixtureRecording
func TestRegenerateFixtureRecording(t *testing.T) {
	if os.Getenv("GATE_WRITE_FIXTURE") == "" {
		t.Skip("set GATE_WRITE_FIXTURE=1 to rewrite the fixture's recorded-from.json")
	}
	mod, _ := filepath.Abs(filepath.Join(fixtureRepo, "go", "textkit-go"))
	rerecord(t, mod)
}

// fakeHarness answers for the two sides: a replay of the recorded cases and of held-out inputs.
type fakeHarness struct {
	mu       sync.Mutex
	buildErr error
	diff     func(moduleDir string) (*core.DiffReport, error)
	replay   func(inputs []core.Case) (*core.DiffReport, error)
	// replayCtx, when set, answers Replay instead of replay and sees the context.
	replayCtx func(ctx context.Context, inputs []core.Case) (*core.DiffReport, error)
	// against answers ReplayAgainst; nil is a port that computes its results, so every case given
	// (each holds a changed answer) is a mismatch.
	against   func(moduleDir string, cases []core.Case) (*core.DiffReport, error)
	builds    int
	replayed  []core.Case
	diffCalls int
	// coverage answers Coverage; nil measures nothing.
	coverage      func() (*core.Coverage, error)
	coverageCalls int
	// replayOpts, when set, receives the options of the last Replay; seenNodeArgs the node
	// arguments the context carried to Diff or Replay.
	replayOpts   *core.DiffOptions
	seenNodeArgs []string
}

func (h *fakeHarness) Build(ctx context.Context, moduleDir string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.builds++
	return h.buildErr
}

func (h *fakeHarness) Diff(ctx context.Context, moduleDir string, opts core.DiffOptions) (*core.DiffReport, error) {
	h.mu.Lock()
	h.diffCalls++
	h.mu.Unlock()
	if h.diff != nil {
		return h.diff(moduleDir)
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	return &core.DiffReport{Total: len(cases), Matched: len(cases)}, nil
}

func (h *fakeHarness) Coverage(ctx context.Context, moduleDir string, files []string, opts core.DiffOptions) (*core.Coverage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.coverageCalls++
	if h.coverage != nil {
		return h.coverage()
	}
	return nil, nil
}

func (h *fakeHarness) Replay(ctx context.Context, moduleDir string, inputs []core.Case, opts core.DiffOptions) (*core.DiffReport, error) {
	h.mu.Lock()
	h.replayed = append([]core.Case(nil), inputs...)
	h.seenNodeArgs = opts.NodeArgs
	if h.replayOpts != nil {
		*h.replayOpts = opts
	}
	h.mu.Unlock()
	if h.replayCtx != nil {
		return h.replayCtx(ctx, inputs)
	}
	if h.replay != nil {
		return h.replay(inputs)
	}
	return &core.DiffReport{Total: len(inputs), Matched: len(inputs)}, nil
}

func (h *fakeHarness) ReplayAgainst(ctx context.Context, moduleDir string, cases []core.Case, opts core.DiffOptions) (*core.DiffReport, error) {
	if h.against != nil {
		return h.against(moduleDir, cases)
	}
	return allDifferent(cases), nil
}

// allDifferent is the report of a replay in which no case matched.
func allDifferent(cases []core.Case) *core.DiffReport {
	rep := &core.DiffReport{Total: len(cases)}
	for i, c := range cases {
		rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return"})
	}
	return rep
}

// missingHarness is what TheHarness answers before the harness area is merged.
func missingHarness() (core.Harness, error) {
	return nil, fmt.Errorf("the record and diff harness: %w", core.ErrNotImplemented)
}

func withHarness(h core.Harness) Deps {
	return Deps{Harness: func() (core.Harness, error) { return h, nil }}
}

// gateOpts are the options of a test run: a seed, so held-out draws replay.
func gateOpts() Options {
	o := DefaultOptions()
	seed := uint64(7)
	o.HeldOutSeed = &seed
	o.Version = "test"
	return o
}

func runGate(t *testing.T, mod string, opts Options, deps Deps) *Outcome {
	t.Helper()
	out, err := Run(context.Background(), mod, opts, deps)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out
}

func checkOf(t *testing.T, out *Outcome, name string) Check {
	t.Helper()
	c, ok := out.Find(name)
	if !ok {
		var names []string
		for _, c := range out.Checks {
			names = append(names, c.Name)
		}
		t.Fatalf("no check %q in %v", name, names)
	}
	return c
}

// wantRefused asserts a check failed and its detail names what it refused.
func wantRefused(t *testing.T, out *Outcome, name string, mentions ...string) {
	t.Helper()
	c := checkOf(t, out, name)
	if c.Status != Fail {
		t.Fatalf("check %q did not fail: %s", name, c.Detail)
	}
	for _, m := range mentions {
		if !strings.Contains(c.Detail, m) {
			t.Errorf("check %q fails without naming %q:\n%s", name, m, c.Detail)
		}
	}
	if out.Passed {
		t.Errorf("the gate passed with %q failing", name)
	}
}

func wantPassed(t *testing.T, out *Outcome, name string) {
	t.Helper()
	if c := checkOf(t, out, name); c.Status == Fail {
		t.Errorf("check %q failed: %s", name, c.Detail)
	}
}

// loadFiles parses the module's Go files as a check sees them.
func loadFiles(t *testing.T, mod string) []*goFile {
	t.Helper()
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	expected, _ := generatedFiles(m)
	files := loadGoFiles(mod, expected)
	if p := parseProblems(files); len(p) > 0 {
		t.Fatalf("the module does not parse: %v", p)
	}
	return files
}

func fixtureCases(t *testing.T, mod string) []core.Case {
	t.Helper()
	cases, err := core.ReadCases(mod)
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

func originalText(t *testing.T, repo string) string {
	return readFile(t, filepath.Join(repo, "textkit.py"))
}

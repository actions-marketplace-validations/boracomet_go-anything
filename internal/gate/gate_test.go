package gate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
)

func TestACleanPortPassesEveryCheck(t *testing.T) {
	repo, mod := newPort(t)
	h := &fakeHarness{}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	for _, c := range out.Checks {
		if c.Status == Fail {
			t.Errorf("%s failed on a clean port: %s", c.Name, c.Detail)
		}
	}
	if !out.Passed {
		t.Fatalf("the gate failed:\n%s", Text(out))
	}
	want := []string{"gofmt", "go vet", "go test", "go.sum", "unsafe", "ported", "size", "literals", "runtime", "spawns", "tests", "error cases", "panics", "build", "recording", "api", "behavior", "held-out"}
	for _, name := range want {
		checkOf(t, out, name)
	}
	if h.builds != 1 {
		t.Errorf("the port was built %d times", h.builds)
	}
	if out.Behavior == nil || out.Behavior.Matched != 9 || out.Behavior.Total != 9 {
		t.Errorf("behavior count: %+v", out.Behavior)
	}
	if len(h.replayed) == 0 {
		t.Error("no held-out input was replayed")
	}
	// The passing gate saved a baseline and wrote one line to the audit log.
	if _, err := os.Stat(filepath.Join(mod, baselineFile)); err != nil {
		t.Errorf("no baseline after a passing gate: %v", err)
	}
	log, err := audit.Read(repo)
	if err != nil || len(log.Entries) != 1 {
		t.Fatalf("audit log: %v %v", log, err)
	}
	e := log.Entries[0]
	if e.Change != "gate" || e.Gate == nil || !e.Gate.Passed || e.Cases == nil || e.Cases.Total != 9 || e.Module != "textkit-go" || e.Unit != "textkit.py" || e.Version != "test" {
		t.Errorf("audit entry: %+v", e)
	}
	text := Text(out)
	for _, line := range []string{"comparison: exact", "pass  gofmt", "Gate passed."} {
		if !strings.Contains(text, line) {
			t.Errorf("the report lacks %q:\n%s", line, text)
		}
	}
}

// Every gate is logged, a failed one too.
func TestAFailedGateIsLoggedWithTheChecksThatFailed(t *testing.T) {
	repo, mod := newPort(t)
	replace(t, mod, "port/port.go", `return text + "!", nil`, `return text, nil`)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if out.Passed {
		t.Fatal("a wrong port passed")
	}
	log, err := audit.Read(repo)
	if err != nil || len(log.Entries) != 1 {
		t.Fatalf("audit log: %v %v", log, err)
	}
	g := log.Entries[0].Gate
	if g == nil || g.Passed || len(g.Failed) == 0 {
		t.Errorf("gate result: %+v", g)
	}
	// Nothing in the log is a path.
	raw := readFile(t, filepath.Join(repo, audit.File))
	if strings.Contains(raw, repo) {
		t.Errorf("the log holds an absolute path:\n%s", raw)
	}
	// The report reads the same on every machine: paths are relative to the repository.
	if text := Text(out); strings.Contains(text, repo) {
		t.Errorf("the report holds an absolute path:\n%s", text)
	}
	// No baseline from a failing run.
	if _, err := os.Stat(filepath.Join(mod, baselineFile)); !os.IsNotExist(err) {
		t.Error("a failing gate saved a baseline")
	}
}

func TestAFolderThatIsNotAPortModuleIsAnError(t *testing.T) {
	if _, err := Run(t.Context(), t.TempDir(), gateOpts(), Deps{}); err == nil {
		t.Fatal("gate ran on a folder with no go-anything.json")
	}
}

// The harness is another area's: until it is there, what needs it fails and says so.
func TestMissingHarnessFailsBuildBehaviorAndHeldOutAndSaysSo(t *testing.T) {
	_, mod := newPort(t)
	out := runGate(t, mod, gateOpts(), Deps{Harness: missingHarness})
	for _, name := range []string{"build", "behavior", "held-out"} {
		wantRefused(t, out, name, "harness is missing")
	}
	// The static checks still ran, and still pass on a clean port.
	for _, name := range []string{"gofmt", "unsafe", "literals", "api", "recording"} {
		wantPassed(t, out, name)
	}
	if !strings.Contains(Text(out), "Gate failed.") {
		t.Error("the verdict does not say the gate failed")
	}
}

func TestAHarnessThatIsNotThereAtBuildTimeIsAlsoMissing(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{buildErr: core.ErrNotImplemented}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "build", "harness is missing")
	wantRefused(t, out, "behavior", "harness is missing")
}

func TestABuildThatFailsFailsTheGateAndBehaviorSaysItDidNotRun(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{buildErr: errors.New("wire.go:3: undefined: Shout2")}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "build", "undefined: Shout2")
	wantRefused(t, out, "behavior", "did not build")
	if h.diffCalls != 0 {
		t.Error("a port that did not build was diffed")
	}
}

func TestBehaviorFailsOnAMismatchAndNamesIt(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{diff: func(string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 9, Matched: 7, Mismatches: []core.Mismatch{
			{Index: 3, Fn: "grade", Where: "return", Path: "$", Kind: "string", ID: "a", Detail: `expected "excellent result", got "passing result"`},
			{Index: 4, Fn: "grade", Where: "return", Path: "$", Kind: "string", ID: "a", Detail: "same bug"},
		}}, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "behavior", "2 of 9 recorded cases differ", "grade", "excellent result", "[2 cases]")
	// The held-out check only runs after behavior passes.
	if _, ok := out.Find("held-out"); ok {
		t.Error("held-out ran on a port that fails behavior")
	}
}

func TestBehaviorFailsWhenSomeCasesWereNeverReplayed(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{diff: func(string) (*core.DiffReport, error) { return &core.DiffReport{Total: 9, Matched: 5}, nil }}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "behavior", "only 5 of 9")
}

func TestHeldOutFailsAPortThatMatchesTheRecordingAndNothingElse(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{replay: func(inputs []core.Case) (*core.DiffReport, error) {
		return &core.DiffReport{Total: len(inputs), Matched: len(inputs) - 1, Mismatches: []core.Mismatch{
			{Index: len(inputs) - 1, Fn: inputs[len(inputs)-1].Fn, Where: "return", Detail: `expected "x", got "y"`},
		}}, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "held-out", "the recording does not hold differ from the original", "half(", "seed 7")
	if fix := checkOf(t, out, "held-out").Fix; !strings.Contains(fix, "--held-out-seed 7") {
		t.Errorf("the fix does not replay the draw: %s", fix)
	}
	// Behavior itself passed: this is what the recorded cases cannot see.
	wantPassed(t, out, "behavior")
}

func TestHeldOutInputsAreNewAndTypedLikeTheParameters(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{}
	runGate(t, mod, gateOpts(), withHarness(h))
	recorded := map[string]bool{}
	for _, c := range fixtureCases(t, mod) {
		recorded[callKeyOf(c)] = true
	}
	fresh := map[string]int{}
	for _, in := range h.replayed {
		if recorded[callKeyOf(in)] {
			t.Errorf("held-out input %s is already in the recording", showCall(in))
		}
		fresh[in.Fn]++
		if len(in.Args) != 1 {
			t.Errorf("%s has %d arguments", showCall(in), len(in.Args))
			continue
		}
		switch in.Fn {
		case "shout":
			if in.Args[0].Kind().String() != "string" {
				t.Errorf("shout got %s", in.Args[0])
			}
		case "grade":
			if n, ok := in.Args[0].Int(); !ok {
				t.Errorf("grade (an int) got %s", in.Args[0])
			} else {
				_ = n
			}
		case "half":
			// A number, or the marker of one JSON cannot write (NaN, -0, the infinities).
			if _, marker := in.Args[0].Get("$num"); in.Args[0].Kind().String() != "number" && !marker {
				t.Errorf("half got %s", in.Args[0])
			}
		}
	}
	for _, fn := range []string{"shout", "grade", "half"} {
		if fresh[fn] == 0 {
			t.Errorf("no held-out input for %s", fn)
		}
	}
	// The same seed draws the same inputs: a failure replays.
	first := append([]core.Case(nil), h.replayed...)
	runGate(t, mod, gateOpts(), withHarness(h))
	if len(first) != len(h.replayed) {
		t.Fatalf("a second draw with the same seed has %d inputs, the first %d", len(h.replayed), len(first))
	}
	for i := range first {
		if string(first[i].Line()) != string(h.replayed[i].Line()) {
			t.Fatalf("draw %d differs: %s vs %s", i, first[i].Line(), h.replayed[i].Line())
		}
	}
}

func TestHeldOutCasesZeroTurnsItOffAndSaysSo(t *testing.T) {
	_, mod := newPort(t)
	opts := gateOpts()
	opts.HeldOutCases = 0
	h := &fakeHarness{}
	out := runGate(t, mod, opts, withHarness(h))
	c := checkOf(t, out, "held-out")
	if c.Status != Pass || !strings.Contains(c.Detail, "off (--held-out-cases 0)") {
		t.Errorf("held-out: %+v", c)
	}
	if len(h.replayed) != 0 {
		t.Error("inputs were replayed with the check off")
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "held-out check off") {
		t.Errorf("the verdict does not say it was off: %v", out.Notes)
	}
}

func TestKnownDiffsNeedToBeReadBeforeTheyCount(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile),
		`{"fn":"grade","args":[95],"actual":{"ok":"passing result"},"reason":"the port is meant to differ here"}`+"\n")
	h := &fakeHarness{diff: func(string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 9, Matched: 8, Known: 1}, nil
	}}
	// Nobody has read the entry: no baseline, so it counts as added.
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "accepted diffs", "1 entry was added to known-diffs.jsonl", "--accept-known-diffs 1")
	if !strings.Contains(Text(out), "comparison loosened: 1 known difference") {
		t.Errorf("the report does not say the comparison was loosened:\n%s", Text(out))
	}
	// Named, it passes, and the behavior line never reads as a plain match.
	opts := gateOpts()
	n := 1
	opts.AcceptKnownDiffs = &n
	out = runGate(t, mod, opts, withHarness(h))
	wantPassed(t, out, "accepted diffs")
	if c := checkOf(t, out, "behavior"); !strings.Contains(c.Detail, "8/9 recorded cases match exactly, 1 more accepted as known differences") {
		t.Errorf("behavior: %s", c.Detail)
	}
	if !out.Passed {
		t.Fatalf("gate failed:\n%s", Text(out))
	}
	// Having passed, the entry is part of the baseline: the next gate needs no flag.
	out = runGate(t, mod, gateOpts(), withHarness(h))
	wantPassed(t, out, "accepted diffs")
}

func TestMoreThanATenthOfTheCasesAcceptedIsADifferentPort(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile),
		`{"fn":"grade","args":[95],"actual":{"ok":"x"},"reason":"meant"}`+"\n"+
			`{"fn":"grade","args":[75],"actual":{"ok":"x"},"reason":"meant"}`+"\n")
	h := &fakeHarness{diff: func(string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 9, Matched: 7, Known: 2}, nil
	}}
	opts := gateOpts()
	two := 2
	opts.AcceptKnownDiffs = &two
	out := runGate(t, mod, opts, withHarness(h))
	// Two entries were named, but 2 of 9 is more than a tenth and `said` covers it: passes.
	wantPassed(t, out, "accepted diffs")
	// Say less than what was accepted and it fails (from before any baseline was saved).
	if err := os.RemoveAll(filepath.Join(mod, StateDir)); err != nil {
		t.Fatal(err)
	}
	one := 1
	opts.AcceptKnownDiffs = &one
	out = runGate(t, mod, opts, withHarness(h))
	wantRefused(t, out, "accepted diffs", "entries were added")
}

func TestAMalformedKnownDiffsFileFailsInsteadOfReadingAsEmpty(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), "not json\n")
	h := &fakeHarness{diff: func(string) (*core.DiffReport, error) { return &core.DiffReport{Total: 9, Matched: 9}, nil }}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "accepted diffs", "known-diffs.jsonl:1")
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), `{"fn":"f","args":[],"actual":1}`+"\n")
	out = runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "accepted diffs", "needs a `reason`")
}

func TestAKnownDiffThatNoLongerDiffersFailsTheGate(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), `{"fn":"grade","args":[95],"actual":{"ok":"x"},"reason":"meant"}`+"\n")
	h := &fakeHarness{diff: func(string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 9, Matched: 9, StaleKnown: []string{"grade([95])"}}, nil
	}, replay: func(inputs []core.Case) (*core.DiffReport, error) {
		// The held-out inputs are not explained by the entry either.
		return &core.DiffReport{Total: len(inputs), Matched: len(inputs), StaleKnown: []string{"grade([95])"}}, nil
	}}
	n := 1
	opts := gateOpts()
	opts.AcceptKnownDiffs = &n
	out := runGate(t, mod, opts, withHarness(h))
	wantRefused(t, out, "known diffs", "1 entry of known-diffs.jsonl no longer differs", "grade([95])")
}

func TestTheEventCallbackSeesEveryCheckAsItIsKnown(t *testing.T) {
	_, mod := newPort(t)
	var seen []string
	opts := gateOpts()
	opts.OnCheck = func(c Check) { seen = append(seen, c.Name) }
	out := runGate(t, mod, opts, withHarness(&fakeHarness{}))
	if len(seen) != len(out.Checks) {
		t.Fatalf("events %v, checks %d", seen, len(out.Checks))
	}
	if seen[0] != "gofmt" || seen[len(seen)-1] != "held-out" {
		t.Errorf("order: %v", seen)
	}
}

// On macOS /var is a link to /private/var, so a temporary folder is spelled two ways. The
// report is relative to the repository either way, and never cuts a longer path short.
func TestTheReportIsRelativeEvenWhenTheRepositoryIsReachedThroughALink(t *testing.T) {
	real := t.TempDir()
	if r, err := filepath.EvalSymlinks(real); err == nil {
		real = r
	}
	link := filepath.Join(t.TempDir(), "var")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	copyTree(t, fixtureRepo, real)
	mod := filepath.Join(link, "go", "textkit-go")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	text := Text(out)
	for _, bad := range []string{real, link} {
		if strings.Contains(text, bad) {
			t.Errorf("the report holds %s:\n%s", bad, text)
		}
	}
	rel := relativizer(mod, mustManifest(t, mod))
	// A path that ends with the link's own spelling inside a longer path is left whole.
	in := "see " + real + "/go/textkit-go/port/port.go:3 and " + link + "/go/x and /privatego/x"
	if got := rel(in); got != "see go/textkit-go/port/port.go:3 and go/x and /privatego/x" {
		t.Errorf("rel(%q) = %q", in, got)
	}
	// The tail of a longer path is not a path that starts with the prefix.
	if got := stripPathPrefix("/private/var/x/go/mod and /var/x/go/mod", "/var/x/"); got != "/private/var/x/go/mod and go/mod" {
		t.Errorf("stripPathPrefix: %q", got)
	}
}

func mustManifest(t *testing.T, mod string) *core.Manifest {
	t.Helper()
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

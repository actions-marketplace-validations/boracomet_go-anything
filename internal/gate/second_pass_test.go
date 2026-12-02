package gate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// What the second pass over `gate` added: the coverage check, `--accept-dropped`, known
// differences that explain held-out inputs, `--node-arg`, and the tests baseline of a fresh
// checkout.

func TestCoverageLineSaysHowMuchRanAndWhereTheCasesDidNotReach(t *testing.T) {
	cov := &core.Coverage{Lines: 20, Reached: 15, Files: []core.FileCoverage{
		{File: "a.py", Lines: 10, Reached: 10},
		{File: "b.py", Lines: 10, Reached: 5, Missed: "3, 7-9"},
	}}
	got := CoverageLine(cov)
	want := "the recorded cases ran 15 of the original's 20 lines (75%); never ran: b.py: 3, 7-9 (add inputs that reach them with `go-anything record --inputs`)"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := CoverageLine(&core.Coverage{Lines: 1, Reached: 1}); got != "the recorded cases ran 1 of the original's 1 line (100%)" {
		t.Errorf("one line reads %q", got)
	}
	// 999 of 1000 is 99%, never 100%: a line that never ran must not read as full coverage.
	if got := CoverageLine(&core.Coverage{Lines: 1000, Reached: 999}); !strings.Contains(got, "(99%)") {
		t.Errorf("999 of 1000 reads %q", got)
	}
	if CoverageLine(&core.Coverage{}) != "" || CoverageLine(nil) != "" {
		t.Error("nothing measured must give no line")
	}
	var many []core.FileCoverage
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		many = append(many, core.FileCoverage{File: n + ".py", Lines: 4, Reached: 3, Missed: "2"})
	}
	if got := CoverageLine(&core.Coverage{Lines: 24, Reached: 18, Files: many}); !strings.Contains(got, "2 more files, listed in the `coverage` of `gate --json`") {
		t.Errorf("more than four files: %s", got)
	}
}

func TestTheCoverageCheckPutsTheMeasuredLineInTheVerdict(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{coverage: func() (*core.Coverage, error) {
		return &core.Coverage{Lines: 11, Reached: 10, Files: []core.FileCoverage{{File: "textkit.py", Lines: 11, Reached: 10, Missed: "6"}}}, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	c := checkOf(t, out, "coverage")
	if c.Status != Pass || !strings.Contains(c.Detail, "the recorded cases ran 10 of the original's 11 lines (90%); never ran: textkit.py: 6") {
		t.Errorf("coverage: %+v", c)
	}
	if out.Coverage == nil || out.Coverage.Reached != 10 {
		t.Errorf("the report does not carry the coverage: %+v", out.Coverage)
	}
	if h.coverageCalls != 1 {
		t.Errorf("coverage was measured %d times", h.coverageCalls)
	}
}

func TestACoverageThatCannotBeMeasuredIsSaidAndDoesNotFailTheCheck(t *testing.T) {
	_, mod := newPort(t)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	c := checkOf(t, out, "coverage")
	if c.Status != Pass || c.Detail != "every export has a recorded case" {
		t.Errorf("coverage: %+v", c)
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "coverage not measured") {
		t.Errorf("a figure that could not be measured is not said: %v", out.Notes)
	}
	// With no harness at all the same: the check is about the exports, the line is a bonus.
	out = runGate(t, mod, gateOpts(), Deps{Harness: missingHarness})
	if c := checkOf(t, out, "coverage"); c.Status != Pass {
		t.Errorf("coverage with no harness: %+v", c)
	}
}

func TestAnExportWithNoRecordedCaseFailsCoverage(t *testing.T) {
	_, mod := newPort(t)
	edit(t, mod, "cases.jsonl", func(s string) string {
		var keep []string
		for _, l := range strings.Split(s, "\n") {
			if !strings.Contains(l, `"fn":"half"`) {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	})
	rerecord(t, mod)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "coverage", "1 of the unit's exports have no recorded case: half")
}

func droppedRecording(t *testing.T, mod string, dropped int) {
	t.Helper()
	replace(t, mod, "recorded-from.json", `"dropped": 0`, `"dropped": `+itoa(dropped))
}

func TestDroppedCasesFailUntilTheirNumberIsAccepted(t *testing.T) {
	_, mod := newPort(t)
	droppedRecording(t, mod, 2)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "`record` could not record 2 of the 9 cases it generated", "`go-anything gate", "--accept-dropped 2` says so in the verdict and the audit log")

	// A smaller number than what was dropped is not enough.
	opts := gateOpts()
	one := uint64(1)
	opts.AcceptDropped = &one
	out = runGate(t, mod, opts, withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "could not record 2 of the 9")

	// Named, it passes, the verdict says so, and the baseline remembers it.
	two := uint64(2)
	opts.AcceptDropped = &two
	out = runGate(t, mod, opts, withHarness(&fakeHarness{}))
	wantPassed(t, out, "recording")
	if !strings.Contains(strings.Join(out.Notes, "\n"), "record could not record 2 generated cases: accepted with --accept-dropped") {
		t.Errorf("the verdict does not say the dropped cases were accepted: %v", out.Notes)
	}
	if !out.Passed {
		t.Fatalf("gate failed:\n%s", Text(out))
	}
	b := readBaseline(mod)
	if b == nil || b.DroppedAccepted == nil || *b.DroppedAccepted != 2 {
		t.Errorf("the baseline does not hold the accepted number: %+v", b)
	}
	if c := out.Comparison.Line(); !strings.Contains(c, "2 inputs left out of the recording") {
		t.Errorf("the comparison does not say inputs were left out: %s", c)
	}
}

func TestAKnownDifferenceThatExplainsAHeldOutInputIsAcceptedAndNotStale(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile),
		`{"fn":"grade","args":[95],"actual":{"ok":"x"},"reason":"meant"}`+"\n"+
			`{"fn":"half","args":[5],"actual":{"ok":2},"reason":"meant"}`+"\n")
	var asked core.DiffOptions
	h := &fakeHarness{
		diff: func(string) (*core.DiffReport, error) {
			return &core.DiffReport{Total: 9, Matched: 9 - 2, Known: 2, StaleKnown: []string{}}, nil
		},
	}
	h.replayOpts = &asked
	h.replay = func(inputs []core.Case) (*core.DiffReport, error) {
		// One of the two entries explained a held-out input; the other explained none.
		return &core.DiffReport{Total: len(inputs), Matched: len(inputs) - 1, Known: 1, StaleKnown: []string{"half([5])"}}, nil
	}
	// The recorded cases report both entries stale (nothing differs there), held-out explains one.
	h.diff = func(string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 9, Matched: 9, StaleKnown: []string{"grade([95])", "half([5])"}}, nil
	}
	n := 2
	opts := gateOpts()
	opts.AcceptKnownDiffs = &n
	out := runGate(t, mod, opts, withHarness(h))
	if !asked.KnownDiffs {
		t.Error("the held-out replay was not asked to read known-diffs.jsonl")
	}
	c := checkOf(t, out, "held-out")
	if c.Status != Pass || !strings.Contains(c.Detail, "1 accepted as known differences in known-diffs.jsonl") {
		t.Errorf("held-out: %+v", c)
	}
	wantRefused(t, out, "known diffs", "1 entry of known-diffs.jsonl no longer differs", "half([5])")
	if k := checkOf(t, out, "known diffs"); strings.Contains(k.Detail, "grade([95])") {
		t.Errorf("an entry that explained a held-out input was called stale: %s", k.Detail)
	}
}

func TestHeldOutInputsThatNoneCouldBeRecordedOnFailInsteadOfPassing(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{replay: func(inputs []core.Case) (*core.DiffReport, error) { return &core.DiffReport{}, nil }}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "held-out", "generated, and none could be recorded", "nothing was compared, so this is not a pass", "seed 7")
	if fix := checkOf(t, out, "held-out").Fix; !strings.Contains(fix, "GO_ANYTHING_CASE_TIMEOUT") || !strings.Contains(fix, "--held-out-seed 7") {
		t.Errorf("fix: %s", fix)
	}
}

func TestHeldOutSaysHowManyInputsTheOriginalCouldNotAnswer(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{replay: func(inputs []core.Case) (*core.DiffReport, error) {
		return &core.DiffReport{Total: len(inputs) - 3, Matched: len(inputs) - 3}, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	c := checkOf(t, out, "held-out")
	if c.Status != Pass || !strings.Contains(c.Detail, "3 inputs of the original's answers could not be recorded") {
		t.Errorf("held-out: %+v", c)
	}
}

func TestTheShortestFailingHeldOutInputIsShownFirst(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{replay: func(inputs []core.Case) (*core.DiffReport, error) {
		// Fail the input with the longest arguments and the one with the shortest.
		long, short := 0, 0
		for i, c := range inputs {
			if len(showCall(c)) > len(showCall(inputs[long])) {
				long = i
			}
			if len(showCall(c)) < len(showCall(inputs[short])) {
				short = i
			}
		}
		return &core.DiffReport{Total: len(inputs), Matched: len(inputs) - 2, Mismatches: []core.Mismatch{
			{Index: long, Fn: inputs[long].Fn, Where: "return", Detail: "LONG"},
			{Index: short, Fn: inputs[short].Fn, Where: "return", Detail: "SHORT"},
		}}, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	c := checkOf(t, out, "held-out")
	first, _, _ := strings.Cut(c.Detail, "\n")
	if !strings.HasSuffix(first, "SHORT") || !strings.Contains(c.Detail, "also: ") || !strings.Contains(c.Detail, "LONG") {
		t.Errorf("held-out:\n%s", c.Detail)
	}
}

func TestNodeArgsReachTheHarnessAndTheReplayCommand(t *testing.T) {
	_, mod := newPort(t)
	h := &fakeHarness{}
	h.replay = func(inputs []core.Case) (*core.DiffReport, error) {
		return &core.DiffReport{Total: len(inputs), Matched: len(inputs) - 1, Mismatches: []core.Mismatch{{Index: 0, Fn: inputs[0].Fn, Where: "return", Detail: "x"}}}, nil
	}
	opts := gateOpts()
	opts.NodeArgs = []string{"--import=tsx", "--max-old-space-size=4096 x"}
	out, err := Run(context.Background(), mod, opts, withHarness(h))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.seenNodeArgs; len(got) != 2 || got[0] != "--import=tsx" {
		t.Errorf("the harness saw node args %v", got)
	}
	fix := checkOf(t, out, "held-out").Fix
	if !strings.Contains(fix, "--node-arg=--import=tsx") || !strings.Contains(fix, "--node-arg='--max-old-space-size=4096 x'") {
		t.Errorf("the replay command lacks the node args: %s", fix)
	}
}

// `.go-anything/` is not committed, so a fresh clone of a port that passed gate before has the
// audit log and no baseline: the verdict says so once, and the next gate has the baseline.
func TestAFreshCheckoutOfAPortThatPassedBeforeSaysItsTestsBaselineIsMissing(t *testing.T) {
	_, mod := newPort(t)
	const note = "the tests baseline is missing although this module passed gate before"
	first := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if !first.Passed {
		t.Fatalf("gate failed:\n%s", Text(first))
	}
	if strings.Contains(strings.Join(first.Notes, "\n"), note) {
		t.Errorf("the note on a first gate: %v", first.Notes)
	}
	again := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if strings.Contains(strings.Join(again.Notes, "\n"), note) {
		t.Errorf("the note with a baseline: %v", again.Notes)
	}
	// A fresh checkout: the audit log is committed, `.go-anything/` is not.
	if err := os.RemoveAll(filepath.Join(mod, StateDir)); err != nil {
		t.Fatal(err)
	}
	fresh := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if !strings.Contains(strings.Join(fresh.Notes, "\n"), note) {
		t.Errorf("a clone with the audit log and no baseline says nothing: %v", fresh.Notes)
	}
	if c := checkOf(t, fresh, "tests"); !strings.Contains(c.Detail, "saved as the baseline once gate passes") {
		t.Errorf("tests: %s", c.Detail)
	}
	if !fresh.Passed {
		t.Fatalf("a fresh checkout does not pass:\n%s", Text(fresh))
	}
	if readBaseline(mod) == nil {
		t.Error("the passing gate of a fresh checkout saved no baseline")
	}
}

func TestThePreflightOfEnableRefusesWhatGateRefusesWithoutBuilding(t *testing.T) {
	_, mod := newPort(t)
	pre, err := EnablePreflight(mod, true, Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pre.Problems) != 0 {
		t.Fatalf("a clean port has problems: %v", pre.Problems)
	}
	// An embedded recording, and a recording that shrank since the last passing gate.
	if out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{})); !out.Passed {
		t.Fatalf("gate failed:\n%s", Text(out))
	}
	writeFile(t, filepath.Join(mod, "port", "embed.go"), "package port\n\nimport _ \"embed\"\n\n//go:embed cases.jsonl\nvar table string\n")
	writeFile(t, filepath.Join(mod, "port", "cases.jsonl"), readFile(t, filepath.Join(mod, "cases.jsonl")))
	pre, err = EnablePreflight(mod, true, Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(pre.Problems, "\n"), "runtime: ") {
		t.Errorf("the preflight does not refuse the embedded recording: %v", pre.Problems)
	}
	edit(t, mod, "cases.jsonl", func(s string) string { return strings.SplitAfter(s, "\n")[0] })
	rerecord(t, mod)
	pre, _ = EnablePreflight(mod, true, Deps{})
	joined := strings.Join(pre.Problems, "\n")
	if !strings.Contains(joined, "the recording shrank: 9 cases at the last passing gate, 1 now") || !strings.Contains(joined, "no recorded case for grade, half") {
		t.Errorf("preflight problems: %v", pre.Problems)
	}
	// With --partial, a function without a case is not a problem.
	pre, _ = EnablePreflight(mod, false, Deps{})
	if strings.Contains(strings.Join(pre.Problems, "\n"), "no recorded case for") {
		t.Errorf("a partial switch needs no case for every export: %v", pre.Problems)
	}
}

func TestKnownDiffsProblemSaysWhyASwitchOnIsRefused(t *testing.T) {
	_, mod := newPort(t)
	if KnownDiffsProblem(mod, 0, 9) != "" {
		t.Error("no entries, no problem")
	}
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), `{"fn":"grade","args":[95],"actual":{"ok":"x"},"reason":"meant"}`+"\n")
	if got := KnownDiffsProblem(mod, 1, 9); !strings.Contains(got, "1 entry was added to known-diffs.jsonl since the last passing gate") {
		t.Errorf("got %q", got)
	}
}

func TestAPortThatNeverReturnsOnAHeldOutInputFailsInsteadOfHangingTheGate(t *testing.T) {
	_, mod := newPort(t)
	t.Setenv("GO_ANYTHING_CASE_TIMEOUT", "0.01") // twelve of them: 120ms
	h := &fakeHarness{replayCtx: func(ctx context.Context, inputs []core.Case) (*core.DiffReport, error) {
		<-ctx.Done() // the port loops
		return nil, ctx.Err()
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "held-out", "was stopped after 120ms (twelve case timeouts)", "loops on an input")
}

func TestAnEmbedDirectiveThatNamesTheRecordingFailsLiterals(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "embed.go"), "package port\n\nimport _ \"embed\"\n\n//go:embed cases.jsonl\nvar table string\n")
	writeFile(t, filepath.Join(mod, "port", "cases.jsonl"), readFile(t, filepath.Join(mod, "cases.jsonl")))
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "literals", "the port names the recording", "port/embed.go:5")
	wantRefused(t, out, "runtime", "embeds the recording")
}

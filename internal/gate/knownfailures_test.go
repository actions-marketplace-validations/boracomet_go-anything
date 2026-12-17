package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/knownfail"
)

const (
	caseA = "00000000000000aa"
	caseB = "00000000000000bb"
)

// harnessFailing replays 9 cases of which the ones in cases (all of `grade`) differ.
func harnessFailing(cases ...string) *fakeHarness {
	return &fakeHarness{diff: func(string) (*core.DiffReport, error) {
		r := &core.DiffReport{Total: 9, Matched: 9 - len(cases)}
		for i, c := range cases {
			r.Mismatches = append(r.Mismatches, core.Mismatch{Index: i, Fn: "grade", Where: "return", Path: "$", Kind: "string", ID: c, Case: c, Detail: "x"})
		}
		return r, nil
	}}
}

func listFailures(t *testing.T, mod string, lines ...string) {
	t.Helper()
	writeFile(t, filepath.Join(mod, knownfail.File), strings.Join(lines, "\n")+"\n")
}

func knownOpts(n int) Options {
	o := gateOpts()
	o.HeldOutSeed = nil
	o.AcceptKnownFailures = &n
	return o
}

// Without the flag the list changes nothing: any mismatch fails the gate.
func TestWithoutTheFlagAListedFailureStillFailsTheGate(t *testing.T) {
	_, mod := newPort(t)
	listFailures(t, mod, "grade "+caseA)
	out := runGate(t, mod, gateOpts(), withHarness(harnessFailing(caseA)))
	wantRefused(t, out, "behavior", "1 of 9 recorded cases differ")
	if out.Result != "failed" || out.KnownFailures != nil {
		t.Errorf("result %q, known failures %+v", out.Result, out.KnownFailures)
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "none counts") {
		t.Errorf("no note that the list was left out: %v", out.Notes)
	}
}

// With it the verdict says so in text, JSON and the audit log, and is never a clean pass.
func TestAcceptedKnownFailuresPassWithKnownFailuresNeverCleanly(t *testing.T) {
	repo, mod := newPort(t)
	listFailures(t, mod, "grade "+caseA+"  # grade(95)")
	out := runGate(t, mod, knownOpts(1), withHarness(harnessFailing(caseA)))
	if out.Passed || len(out.Failed) != 0 {
		t.Fatalf("Passed %v, failed checks %v:\n%s", out.Passed, out.Failed, Text(out))
	}
	if out.Result != "passed with 1 known failure" {
		t.Errorf("result %q", out.Result)
	}
	text := Text(out)
	for _, want := range []string{"passed with 1 known failure", "not a clean pass", "comparison loosened"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Gate passed.") {
		t.Errorf("read as a clean pass:\n%s", text)
	}
	wantPassed(t, out, "behavior")
	if c := checkOf(t, out, "behavior"); !strings.Contains(c.Detail, "1 more fail as listed") {
		t.Errorf("behavior: %s", c.Detail)
	}
	if c := checkOf(t, out, "held-out"); !strings.Contains(c.Detail, "skipped") {
		t.Errorf("held-out: %s", c.Detail)
	}
	log, err := audit.Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	g := log.Entries[len(log.Entries)-1].Gate
	if g == nil || g.Passed || g.KnownFailures != 1 {
		t.Errorf("audit gate result %+v", g)
	}
	if !strings.Contains(audit.Summary(log.Entries[len(log.Entries)-1]), "gate passed with 1 known failure") {
		t.Errorf("audit summary: %s", audit.Summary(log.Entries[len(log.Entries)-1]))
	}
	if passedBefore(mod, "textkit-go") {
		t.Error("a gate with known failures counts as a passing gate")
	}
	// The counts are kept for `gate --history`.
	runs, _ := knownfail.ReadHistory(mod)
	if len(runs) != 1 || runs[0].KnownFailing != 1 || runs[0].Passing != 8 || runs[0].Result != "passed with 1 known failure" {
		t.Errorf("history %+v", runs)
	}
}

// The list is keyed by case: a listed case never hides another failing case of the function.
func TestAListedCaseDoesNotHideAnotherCaseOfTheSameFunction(t *testing.T) {
	_, mod := newPort(t)
	listFailures(t, mod, "grade "+caseA)
	out := runGate(t, mod, knownOpts(1), withHarness(harnessFailing(caseA, caseB)))
	wantRefused(t, out, "behavior", "1 of 8 recorded cases differ")
	if out.Result != "failed" {
		t.Errorf("result %q", out.Result)
	}
	// Nor does a listing under another function.
	listFailures(t, mod, "other "+caseA)
	out = runGate(t, mod, knownOpts(1), withHarness(harnessFailing(caseA)))
	wantRefused(t, out, "behavior")
}

// A listed case that now passes fails the gate with the line to delete.
func TestAListedCaseThatNowPassesIsReportedForPruning(t *testing.T) {
	_, mod := newPort(t)
	listFailures(t, mod, "# a comment", "grade "+caseA, "grade "+caseB)
	out := runGate(t, mod, knownOpts(2), withHarness(harnessFailing(caseA)))
	wantRefused(t, out, knownFailuresName, "known-failures.txt:3:", "no longer fails", "delete this line")
	if c := checkOf(t, out, knownFailuresName); !strings.Contains(c.Fix, "--prune-known-failures") {
		t.Errorf("fix: %s", c.Fix)
	}
	if out.Result != "failed" {
		t.Errorf("result %q", out.Result)
	}
}

// An edited list cannot add entries by itself: the number is the caller's, and must match.
func TestEntriesAddedSinceTheLastGateNeedTheirCount(t *testing.T) {
	_, mod := newPort(t)
	listFailures(t, mod, "grade "+caseA)
	// No baseline of the list yet: the count must be the whole list.
	wantRefused(t, runGate(t, mod, knownOpts(0), withHarness(harnessFailing(caseA))), knownFailuresName, "--accept-known-failures 1")
	wantRefused(t, runGate(t, mod, knownOpts(2), withHarness(harnessFailing(caseA))), knownFailuresName, "--accept-known-failures 1")
	if out := runGate(t, mod, knownOpts(1), withHarness(harnessFailing(caseA))); out.Result != "passed with 1 known failure" {
		t.Fatalf("%s", Text(out))
	}
	// Now it is the baseline; one more entry is new again and any other number fails,
	// a larger one too: it would let later regressions in unread.
	listFailures(t, mod, "grade "+caseA, "grade "+caseB)
	out := runGate(t, mod, knownOpts(0), withHarness(harnessFailing(caseA, caseB)))
	wantRefused(t, out, knownFailuresName, "1 entry added to known-failures.txt since the last passing gate", "--accept-known-failures 1")
	wantRefused(t, runGate(t, mod, knownOpts(5), withHarness(harnessFailing(caseA, caseB))), knownFailuresName, "--accept-known-failures 1")
	if out := runGate(t, mod, knownOpts(1), withHarness(harnessFailing(caseA, caseB))); out.Result != "passed with 2 known failures" {
		t.Fatalf("%s", Text(out))
	}
}

// A seed asks for a held-out replay that cannot happen while listed cases fail.
func TestAHeldOutSeedFailsWhileListedCasesStillFail(t *testing.T) {
	_, mod := newPort(t)
	listFailures(t, mod, "grade "+caseA)
	opts := knownOpts(1)
	seed := uint64(7)
	opts.HeldOutSeed = &seed
	out := runGate(t, mod, opts, withHarness(harnessFailing(caseA)))
	wantRefused(t, out, "held-out", "--held-out-seed 7 cannot be replayed")
}

// Once the list is empty again the gate is clean and the list no longer counts.
func TestAGateWithNothingLeftToListIsAPlainPass(t *testing.T) {
	_, mod := newPort(t)
	listFailures(t, mod, "grade "+caseA)
	if out := runGate(t, mod, knownOpts(1), withHarness(harnessFailing(caseA))); out.Passed {
		t.Fatal("passed cleanly with a known failure")
	}
	if err := os.Remove(filepath.Join(mod, knownfail.File)); err != nil {
		t.Fatal(err)
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if !out.Passed || out.Result != "passed" || !strings.Contains(Text(out), "Gate passed.") {
		t.Fatalf("%s", Text(out))
	}
}

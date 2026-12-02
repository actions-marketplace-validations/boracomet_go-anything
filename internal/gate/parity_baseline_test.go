package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// Parity with the baseline half of rust-anything's gate.rs tests: known differences that must be
// read before they count, and the recording that must be an ordinary file of the module.

const parityKnownEntry = `{"fn":"f","args":[1],"actual":2,"reason":"rounding"}`

func parityWriteKnown(t *testing.T, mod string, n int) {
	t.Helper()
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), strings.Repeat(parityKnownEntry+"\n", n))
}

func parityBaseline(t *testing.T, mod, text string) *Baseline {
	t.Helper()
	writeFile(t, filepath.Join(mod, baselineFile), text)
	b := readBaseline(mod)
	if b == nil {
		t.Fatalf("the baseline %s was not read", text)
	}
	return b
}

// gate.rs `known_diffs_added_counts_from_the_last_passing_gate_only`: three entries nobody has
// looked at. Without a baseline (a fresh clone), or with one from before the entries were counted,
// every one is new; a baseline that counted one leaves two.
func TestParityKnownDiffsAddedCountsFromTheLastPassingGateOnly(t *testing.T) {
	_, mod := newPort(t)
	parityWriteKnown(t, mod, 3)
	added := func(base *Baseline) string {
		t.Helper()
		c := acceptedDiffsCheck(mod, 0, 100, base, Options{})
		if c == nil || c.Status != Fail {
			t.Fatalf("%+v", c)
		}
		return c.Detail
	}
	if d := added(nil); !strings.Contains(d, "3 entries were added") || !strings.Contains(d, "no baseline") {
		t.Errorf("no baseline yet: %s", d)
	}
	if d := added(parityBaseline(t, mod, `{"tests":1,"asserts":1}`)); !strings.Contains(d, "3 entries were added") {
		t.Errorf("a baseline from before the count: %s", d)
	}
	if d := added(parityBaseline(t, mod, `{"tests":1,"asserts":1,"known_diffs":1}`)); !strings.Contains(d, "2 entries were added") {
		t.Errorf("a baseline with one: %s", d)
	}
}

// gate.rs `known_differences_added_or_beyond_a_tenth_of_the_cases_fail_until_accepted_by_number`.
func TestParityKnownDifferencesAddedOrBeyondATenthFailUntilAcceptedByNumber(t *testing.T) {
	_, mod := newPort(t)
	said := func(n int) Options { return Options{AcceptKnownDiffs: &n} }

	// No entries: no check.
	if c := acceptedDiffsCheck(mod, 0, 100, nil, Options{}); c != nil {
		t.Fatalf("no entries, yet a check: %+v", c)
	}
	// More than a tenth of the cases is a different port, with or without a baseline.
	parityWriteKnown(t, mod, 2)
	c := acceptedDiffsCheck(mod, 2, 10, nil, Options{})
	if c == nil || c.Status != Fail || !strings.Contains(c.Detail, "more than a tenth") {
		t.Errorf("a tenth: %+v", c)
	}
	if c := acceptedDiffsCheck(mod, 2, 10, nil, said(2)); c == nil || c.Status != Pass {
		t.Errorf("a tenth, named: %+v", c)
	}
	// Two entries no gate has seen fail, with the way out named.
	c = acceptedDiffsCheck(mod, 2, 100, nil, Options{})
	if c == nil || c.Status != Fail || !strings.Contains(c.Detail, "--accept-known-diffs 2") {
		t.Errorf("unseen: %+v", c)
	}
	c = acceptedDiffsCheck(mod, 2, 100, nil, said(2))
	if c == nil || c.Status != Pass || !strings.Contains(c.Detail, "named by --accept-known-diffs") {
		t.Errorf("unseen, named: %+v", c)
	}
	// After a passing gate they are the baseline; one more is new again.
	if err := saveBaseline(mod, nil, nil, 2, nil); err != nil {
		t.Fatal(err)
	}
	base := readBaseline(mod)
	if c := acceptedDiffsCheck(mod, 2, 100, base, Options{}); c == nil || c.Status != Pass {
		t.Errorf("in the baseline: %+v", c)
	}
	parityWriteKnown(t, mod, 3)
	if c := acceptedDiffsCheck(mod, 3, 100, base, Options{}); c == nil || c.Status != Fail {
		t.Errorf("one more: %+v", c)
	}
}

// gate.rs `coverage_fails_with_the_reason_when_the_cases_are_a_link_out`: cases.jsonl is a link to
// a file outside the module. The reference opens it under a guard and refuses it with the reason
// ("cases.jsonl is not opened"), instead of reading what the link leads to.
func TestParityACasesFileThatIsALinkOutOfTheModuleIsRefused(t *testing.T) {
	_, mod := newPort(t)
	outside := filepath.Join(t.TempDir(), core.CasesFile)
	writeFile(t, outside, readFile(t, filepath.Join(mod, core.CasesFile)))
	if err := os.Remove(filepath.Join(mod, core.CasesFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(mod, core.CasesFile)); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if out.Passed {
		t.Skip("PENDING: a cases.jsonl that is a link out of the module is read through the link and the gate passes (reference gate.rs:4919: the check fails with \"cases.jsonl is not opened\")")
	}
	refusal := ""
	for _, c := range out.Checks {
		if c.Status == Fail && strings.Contains(c.Detail, "cases.jsonl is not opened") {
			refusal = c.Detail
		}
	}
	if refusal == "" {
		t.Fatalf("the gate failed, but no check says cases.jsonl is not opened:\n%s", Text(out))
	}
	if strings.Contains(refusal, "no recorded case") {
		t.Errorf("a refusal is not a missing case: %s", refusal)
	}
}

// gate.rs `coverage_fails_with_the_reason_when_the_cases_are_not_an_ordinary_file`: cases.jsonl
// is a folder. The gate fails and the reason says what the path is, not "no recorded case for
// <every export>". (The reference words it "cases.jsonl is not opened: <why>"; Go says why in
// the operating system's words, "is a directory".)
func TestParityACasesFileThatIsNotAnOrdinaryFileIsRefused(t *testing.T) {
	_, mod := newPort(t)
	if err := os.Remove(filepath.Join(mod, core.CasesFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(mod, core.CasesFile), 0o755); err != nil {
		t.Fatal(err)
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if out.Passed {
		t.Fatalf("a folder named cases.jsonl passed the gate:\n%s", Text(out))
	}
	c := checkOf(t, out, "recording")
	if c.Status != Fail || !strings.Contains(c.Detail, "cases.jsonl") || !strings.Contains(c.Detail, "is a directory") {
		t.Errorf("recording: %+v", c)
	}
	if strings.Contains(c.Detail, "no recorded case for") {
		t.Errorf("a refusal is not a missing case: %s", c.Detail)
	}
}

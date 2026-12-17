package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// outcomeWith is a replay of 5 cases in which `grade` differs on the cases with these arguments
// and `gone` is missing from the port.
func outcomeWith(t *testing.T, grade []string, gone bool) *Outcome {
	t.Helper()
	o := &Outcome{Total: 5}
	for _, a := range grade {
		o.Mismatches = append(o.Mismatches, Shown{Fn: "grade", Args: j(t, a), Expected: j(t, `{"ok":1}`), Actual: j(t, `{"ok":2}`)})
	}
	if gone {
		o.Missing = []string{"gone"}
		o.Mismatches = append(o.Mismatches, Shown{Fn: "gone", Args: j(t, `[1]`), Expected: j(t, `{"ok":1}`), Actual: j(t, `{"missing":true}`)})
	}
	o.Failed = len(o.Mismatches)
	o.Passed = o.Total - o.Failed
	return o
}

func TestReportKeysACaseByTheHashOfItsArguments(t *testing.T) {
	o := outcomeWith(t, []string{`[95]`}, true)
	r := o.Report()
	if got, want := r.Mismatches[0].Case, mismatch.Hash(jsonv.ArrayValue(j(t, `95`))); got != want {
		t.Errorf("case %q, want %q", got, want)
	}
	if r.Mismatches[1].Case != "" {
		t.Errorf("a missing function has a case key: %q", r.Mismatches[1].Case)
	}
}

func TestDiffWritesReportsAndPrunesKnownFailuresButNeverCountsThemAsPassing(t *testing.T) {
	dir := t.TempDir()
	d := outcomeWith(t, []string{`[95]`, `[40]`}, false)
	if err := ApplyKnownFailures(dir, d, KnownFailuresWrite); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, knownfail.File))
	for _, want := range []string{"grade " + mismatch.Hash(j(t, `[95]`)), "grade(95)", "grade(40)"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the list lacks %q:\n%s", want, text)
		}
	}
	if k := d.KnownFailures; k == nil || k.Listed != 2 || k.KnownFailing != 2 || k.Failing != 0 || d.Failed != 2 || d.Passed != 3 {
		t.Fatalf("%+v failed %d passed %d", d.KnownFailures, d.Failed, d.Passed)
	}
	// One case is fixed, another one breaks: the new one is failing, the fixed one is reported.
	d = outcomeWith(t, []string{`[95]`, `[7]`}, false)
	if err := ApplyKnownFailures(dir, d, KnownFailuresRead); err != nil {
		t.Fatal(err)
	}
	k := d.KnownFailures
	if k.KnownFailing != 1 || k.Failing != 1 || len(k.Fixed) != 1 || !strings.Contains(k.Fixed[0].Entry, "grade "+mismatch.Hash(j(t, `[40]`))) {
		t.Fatalf("%+v", k)
	}
	if err := ApplyKnownFailures(dir, d, KnownFailuresPrune); err != nil {
		t.Fatal(err)
	}
	if after, _ := knownfail.Read(dir); len(after) != 1 || len(d.KnownFailures.Fixed) != 0 {
		t.Fatalf("after the prune: %v %+v", after, d.KnownFailures)
	}
}

// What cannot be trusted cannot replace the list.
func TestKnownFailuresAreNotWrittenFromAnIncompleteDiff(t *testing.T) {
	dir := t.TempDir()
	if err := ApplyKnownFailures(dir, outcomeWith(t, []string{`[95]`}, true), KnownFailuresWrite); err == nil || !strings.Contains(err.Error(), "the port lacks gone") {
		t.Fatalf("missing export: %v", err)
	}
	d := outcomeWith(t, []string{`[95]`}, false)
	d.Problems = []string{"stale"}
	if err := ApplyKnownFailures(dir, d, KnownFailuresPrune); err == nil || !strings.Contains(err.Error(), "cannot be trusted") {
		t.Fatalf("untrusted recording: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, knownfail.File)); err == nil {
		t.Error("a list was written")
	}
	// A listed case does not count as fixed when the diff was incomplete.
	if err := os.WriteFile(filepath.Join(dir, knownfail.File), []byte("grade 00000000000000aa\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ApplyKnownFailures(dir, outcomeWith(t, nil, true), KnownFailuresRead); err != nil {
		t.Fatal(err)
	}
}

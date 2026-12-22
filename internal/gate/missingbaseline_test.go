package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
)

// A baseline that is gone where the last gate had it was deleted: tests removed since then would
// pass unseen. It fails, and keeps failing, until it is restored or its loss accepted; the reason
// is in the verdict and the audit log.
func TestABaselineDeletedAfterAPassFailsUntilAccepted(t *testing.T) {
	_, mod := newPort(t)
	h := withHarness(&fakeHarness{})
	if out := runGate(t, mod, gateOpts(), h); !out.Passed {
		t.Fatalf("%s", Text(out))
	}
	lose := func() {
		t.Helper()
		if err := os.Remove(filepath.Join(mod, baselineFile)); err != nil {
			t.Fatal(err)
		}
	}
	lose()
	for range 2 { // the first failed gate must not be the way out
		out := runGate(t, mod, gateOpts(), h)
		wantRefused(t, out, missingBaselineName, baselineFile+" is missing although the last gate here had it")
		if fix := checkOf(t, out, missingBaselineName).Fix; !strings.Contains(fix, "--accept-missing-baseline") {
			t.Errorf("fix: %s", fix)
		}
	}
	opts := gateOpts()
	opts.AcceptMissingBaseline = " moved the module\nGate passed. "
	out := runGate(t, mod, opts, h)
	if !out.Passed {
		t.Fatalf("accepted:\n%s", Text(out))
	}
	const reason = "accepted with --accept-missing-baseline: moved the module Gate passed."
	if !strings.Contains(strings.Join(out.Notes, "\n"), reason) {
		t.Errorf("notes: %v", out.Notes)
	}
	log, err := audit.Read(mod)
	if err != nil {
		t.Fatal(err)
	}
	if last := log.Entries[len(log.Entries)-1]; !strings.Contains(strings.Join(last.Notes, "\n"), reason) {
		t.Errorf("the audit log does not hold the reason: %v", last.Notes)
	}
	// That gate saved a new one.
	if out := runGate(t, mod, gateOpts(), h); !out.Passed {
		t.Errorf("after it was accepted:\n%s", Text(out))
	}
	// A file that cannot be read is as good as none.
	writeFile(t, filepath.Join(mod, baselineFile), "{")
	wantRefused(t, runGate(t, mod, gateOpts(), h), missingBaselineName, "cannot be read")
}

// The way around the `tests` check it is for: the gate fails on a removed test, and the baseline
// that said so is deleted.
func TestABaselineDeletedAfterAFailureFailsToo(t *testing.T) {
	_, mod := newPort(t)
	h := withHarness(&fakeHarness{})
	if out := runGate(t, mod, gateOpts(), h); !out.Passed {
		t.Fatalf("%s", Text(out))
	}
	file := filepath.Join(mod, "port", "port_test.go")
	text := readFile(t, file)
	writeFile(t, file, strings.TrimSpace(text[:strings.Index(text, "func TestHalf")])+"\n")
	wantRefused(t, runGate(t, mod, gateOpts(), h), "tests", "tests 3 -> 2")
	if err := os.Remove(filepath.Join(mod, baselineFile)); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, runGate(t, mod, gateOpts(), h), missingBaselineName)
}

// `.go-anything/` is not committed and `go/audit.jsonl` is: in a fresh clone the log knows of a
// pass and the folder of none. That is a note, never a failure, or no committed port could be
// gated anywhere but on the machine it was ported on.
func TestAFreshCloneWithACommittedAuditLogOnlySaysSo(t *testing.T) {
	_, mod := newPort(t)
	h := withHarness(&fakeHarness{})
	if out := runGate(t, mod, gateOpts(), h); !out.Passed {
		t.Fatalf("%s", Text(out))
	}
	if err := os.RemoveAll(filepath.Join(mod, StateDir)); err != nil {
		t.Fatal(err)
	}
	if BaselineLost(mod) {
		t.Error("a fresh clone lost nothing")
	}
	out := runGate(t, mod, gateOpts(), h)
	if !out.Passed {
		t.Fatalf("a fresh clone:\n%s", Text(out))
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "the tests baseline is missing although this module passed gate before") {
		t.Errorf("notes: %v", out.Notes)
	}
	if log, _ := audit.Read(mod); len(log.Entries) != 2 {
		t.Errorf("%d entries in %s", len(log.Entries), core.AuditFile)
	}
}

func TestLastGateHadBaselineReadsWhatOlderVersionsWrote(t *testing.T) {
	mod := t.TempDir()
	for text, want := range map[string]bool{
		`{"passed":true,"result":"passed","failed":[]}`:                        true,
		`{"passed":false,"result":"passed with 2 known failures","failed":[]}`: true,
		`{"passed":false,"result":"failed","failed":["go vet","tests"]}`:       true,
		`{"passed":false,"result":"failed","failed":["tests baseline"]}`:       true,
		`{"passed":false,"result":"failed","failed":["behavior"]}`:             false,
		`{"passed":false,"failed":["behavior"],"tests_baseline":true}`:         true,
		`not JSON`: false,
	} {
		writeFile(t, filepath.Join(mod, lastGateFile), text)
		if got := lastGateHadBaseline(mod); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
}

func TestAnEmptyReasonAcceptsNothing(t *testing.T) {
	for _, reason := range []string{"", " \n\t"} {
		if err := CheckMissingBaselineReason(reason); err == nil {
			t.Errorf("%q is accepted as a reason", reason)
		}
	}
	if err := CheckMissingBaselineReason("moved the module"); err != nil {
		t.Error(err)
	}
}

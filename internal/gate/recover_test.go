package gate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// fuzz.rs `recover_interrupted`: a `fuzz` or `held-out` run that is killed cannot put its files
// back (a SIGINT or a CI timeout runs no Drop), so the copy it kept in
// `.go-anything/fuzz-restore/` is put back by `gate` before it reads the recording. The test
// leaves what such a killed `fuzz --keep` left: the copy, the list of the files it held, and a
// recording replaced by the half-written one the run was making.
func TestGateRestoresTheRecordingAnInterruptedFuzzLeft(t *testing.T) {
	_, mod := newPort(t)
	cases := filepath.Join(mod, core.CasesFile)
	saved := readFile(t, cases)

	restore := filepath.Join(mod, ".go-anything", "fuzz-restore")
	writeFile(t, filepath.Join(restore, core.CasesFile), saved)
	writeFile(t, filepath.Join(restore, "present.txt"), core.CasesFile+"\n")
	// The killed run had begun to write its kept cases over the recording.
	writeFile(t, cases, "{\"fn\": \"half-written\"\n")

	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))

	if got := readFile(t, cases); got != saved {
		t.Fatalf("gate did not put the recording back:\n%s", got)
	}
	if _, err := os.Stat(restore); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy an interrupted `fuzz` left is still there: %v", err)
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "restored "+core.CasesFile) {
		t.Errorf("the verdict does not say the recording was restored: %v", out.Notes)
	}
	if !out.Passed {
		t.Fatalf("the gate failed after restoring the recording:\n%s", Text(out))
	}
}

// A copy without `present.txt` was still being made when the run was killed, so the recording
// was never touched: gate removes the copy and says nothing.
func TestACopyWithoutItsListIsDroppedWithoutTouchingTheRecording(t *testing.T) {
	_, mod := newPort(t)
	cases := filepath.Join(mod, core.CasesFile)
	saved := readFile(t, cases)

	restore := filepath.Join(mod, ".go-anything", "fuzz-restore")
	writeFile(t, filepath.Join(restore, core.CasesFile), "only half a copy\n")

	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if got := readFile(t, cases); got != saved {
		t.Fatalf("gate wrote the recording although the copy had no list:\n%s", got)
	}
	if _, err := os.Stat(restore); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the half-made copy is still there: %v", err)
	}
	if strings.Contains(strings.Join(out.Notes, "\n"), "restored") {
		t.Errorf("gate says it restored a copy that was never finished: %v", out.Notes)
	}
	if !out.Passed {
		t.Fatalf("the gate failed:\n%s", Text(out))
	}
}

package gate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Ports of the lifted-unit tests of rust-anything's src/gate.rs: a port module that `app lift`
// folded into the app is gated on what it still has (its source and recording), and the lifted
// flag is believed only while the app has no way back to the original.

func plAppState(t *testing.T, repo string, lifted bool, unitPath string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, "go", "app", "go-anything.json"),
		`{"schema": "go-anything/app@1", "name": "tool", "commands": ["go"], "lifted": `+strconv.FormatBool(lifted)+`,
		  "units": [{"name": "tool", "module": "tool_go", "path": "`+unitPath+`", "commands": ["go"], "switch": "GO_ANYTHING_UNIT_TOOL"}]}`)
}

func TestParityAUnitLiftedIntoTheAppIsKnownByItsName(t *testing.T) {
	repo := t.TempDir()
	unit := filepath.Join(repo, "go", "tool-go")
	os.MkdirAll(unit, 0o755)
	plAppState(t, repo, false, "../tool-go")
	if got := liftedInto(unit); got != "" {
		t.Errorf("not lifted: %q", got)
	}
	plAppState(t, repo, true, "../tool-go")
	if got := liftedInto(unit); got != "tool" {
		t.Errorf("lifted: %q, want tool", got)
	}
	other := filepath.Join(repo, "go", "other-go")
	os.MkdirAll(other, 0o755)
	if got := liftedInto(other); got != "" {
		t.Errorf("a module that is not one of the app's units: %q", got)
	}
}

func TestParityALiftedFlagIsBelievedOnlyWhileTheAppHasNoWayBackToTheOriginal(t *testing.T) {
	repo := t.TempDir()
	unit := filepath.Join(repo, "go", "tool-go")
	os.MkdirAll(filepath.Join(repo, "go", "app", "units"), 0o755)
	os.MkdirAll(unit, 0o755)
	if p := liftedProblems(unit); len(p) != 0 {
		t.Fatalf("%v", p)
	}
	os.MkdirAll(filepath.Join(repo, "go", "app", "original"), 0o755)
	if p := liftedProblems(unit); len(p) == 0 || !strings.Contains(p[0], "original still exists") {
		t.Errorf("%v", p)
	}
	os.RemoveAll(filepath.Join(repo, "go", "app", "original"))
	writeFile(t, filepath.Join(repo, "go", "app", "units", "units.go"), "package units\n\nfunc Go() { original.Run() }\n")
	if p := liftedProblems(unit); len(p) == 0 || !strings.Contains(p[0], "`original.`") {
		t.Errorf("%v", p)
	}
}

// a_failed_fmt_check_on_a_lifted_crate_has_its_fix_line, on the fixture port lifted into an app:
// the static checks run, build and behavior do not, and a failed gofmt has its fix line.
func TestParityAFailedGofmtCheckOnALiftedUnitHasItsFixLine(t *testing.T) {
	repo, mod := newPort(t)
	plAppState(t, repo, true, "../"+filepath.Base(mod))
	replace(t, mod, "port/port.go", "func Half(x float64) (float64, error) {", "func Half(x float64)  (float64,error) {")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	c := checkOf(t, out, "gofmt")
	if c.Status != Fail || !strings.HasPrefix(c.Fix, "gofmt -w") {
		t.Errorf("gofmt: %+v", c)
	}
	l := checkOf(t, out, "lifted")
	if l.Status != Pass || !strings.Contains(l.Detail, "lifted into go/app (tool)") || !strings.Contains(l.Detail, "Ran: ") {
		t.Errorf("lifted: %+v", l)
	}
	for _, c := range out.Checks {
		if c.Name == "build" || c.Name == "behavior" || c.Name == "api" {
			t.Errorf("%s ran on a lifted unit: %+v", c.Name, c)
		}
	}
}

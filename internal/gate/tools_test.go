package gate

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRunner is the real toolchain, except for the programs a test overrides.
type fakeRunner struct {
	ExecRunner
	has map[string]bool                                  // overrides Has
	run func(name string, args []string) ([]byte, error) // returns handled=false by returning errSkip
}

var errSkip = errors.New("not overridden")

func (f fakeRunner) Has(name string) bool {
	if v, ok := f.has[name]; ok {
		return v
	}
	return f.ExecRunner.Has(name)
}

func (f fakeRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	if f.run != nil {
		if out, err := f.run(name, args); !errors.Is(err, errSkip) {
			return out, err
		}
	}
	return f.ExecRunner.Run(ctx, dir, env, name, args...)
}

func exitError(t *testing.T) error {
	t.Helper()
	err := exec.Command("sh", "-c", "exit 3").Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("no exit error: %v", err)
	}
	return err
}

func TestStaticcheckIsACheckWhenInstalledAndANoteWhenNot(t *testing.T) {
	_, mod := newPort(t)
	absent := fakeRunner{has: map[string]bool{"staticcheck": false}}
	var notes []string
	var seen []Check
	toolChecks(t.Context(), absent, mod, &notes, func(c Check) { seen = append(seen, c) })
	for _, c := range seen {
		if c.Name == "staticcheck" {
			t.Error("staticcheck ran although it is not installed")
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "staticcheck is not installed, so it did not run") {
		t.Errorf("notes: %v", notes)
	}

	failing := fakeRunner{
		has: map[string]bool{"staticcheck": true},
		run: func(name string, args []string) ([]byte, error) {
			if name == "staticcheck" {
				return []byte("port/port.go:9:2: this value of err is never used (SA4006)\n"), exitError(t)
			}
			return nil, errSkip
		},
	}
	_, mod = newPort(t)
	deps := withHarness(&fakeHarness{})
	deps.Runner = failing
	out := runGate(t, mod, gateOpts(), deps)
	wantRefused(t, out, "staticcheck", "SA4006")
	if c := checkOf(t, out, "go vet"); c.Status != Pass {
		t.Errorf("go vet: %+v", c)
	}
}

func TestGovulncheckFindingsOnlyWarn(t *testing.T) {
	_, mod := newPort(t)
	r := fakeRunner{
		has: map[string]bool{"govulncheck": true},
		run: func(name string, args []string) ([]byte, error) {
			if name == "govulncheck" {
				return []byte("Vulnerability #1: GO-2024-0001\n"), exitError(t)
			}
			return nil, errSkip
		},
	}
	deps := withHarness(&fakeHarness{})
	deps.Runner = r
	out := runGate(t, mod, gateOpts(), deps)
	c := checkOf(t, out, "govulncheck")
	if c.Status != Warn || !strings.Contains(c.Detail, "GO-2024-0001") {
		t.Errorf("govulncheck: %+v", c)
	}
	if !out.Passed {
		t.Errorf("a warning failed the gate:\n%s", Text(out))
	}
	if text := Text(out); !strings.Contains(text, "warn  govulncheck") {
		t.Errorf("the report does not show the warning:\n%s", text)
	}
}

func TestAMissingGoSumOnlyWarns(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "go.mod"), "module textkit_go\n\ngo 1.25\n\nrequire example.com/dep v1.0.0\n")
	c := goSumCheck(t.Context(), ExecRunner{}, mod)
	if c.Status != Warn || !strings.Contains(c.Detail, "no go.sum yet") {
		t.Errorf("%+v", c)
	}
	writeFile(t, filepath.Join(mod, "go.sum"), "")
	c = goSumCheck(t.Context(), ExecRunner{}, mod)
	if c.Status != Warn || !strings.Contains(c.Detail, "out of date") {
		t.Errorf("an empty go.sum for a dependency: %+v", c)
	}
}

func TestAToolThatCannotStartFailsItsCheckWithAnInstallHint(t *testing.T) {
	_, mod := newPort(t)
	r := fakeRunner{
		has: map[string]bool{"gofmt": true},
		run: func(name string, args []string) ([]byte, error) {
			if name == "gofmt" {
				return nil, &exec.Error{Name: "gofmt", Err: exec.ErrNotFound}
			}
			return nil, errSkip
		},
	}
	var seen []Check
	toolChecks(t.Context(), r, mod, new([]string), func(c Check) { seen = append(seen, c) })
	if seen[0].Name != "gofmt" || seen[0].Status != Fail || !strings.Contains(seen[0].Fix, "install `gofmt`") {
		t.Errorf("%+v", seen[0])
	}
}

// The bridge's convention is an error text of "Class: message", and a plain JavaScript Error has
// the class `Error`: a port that follows it must not fail staticcheck's ST1005, while every other
// finding still fails.
func TestStaticcheckLeavesOutST1005ButKeepsEveryOtherFinding(t *testing.T) {
	if !(ExecRunner{}).Has("staticcheck") {
		t.Skip("staticcheck is not installed (go install honnef.co/go/tools/cmd/staticcheck@latest): the ST1005 exception cannot be tested")
	}
	_, mod := newPort(t)
	replace(t, mod, "port/port.go", `errors.New("ValueError: text must not be empty")`, `errors.New("Error: boom")`)
	var seen []Check
	toolChecks(t.Context(), ExecRunner{}, mod, new([]string), func(c Check) { seen = append(seen, c) })
	find := func(name string) Check {
		for _, c := range seen {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("no check %s", name)
		return Check{}
	}
	if c := find("staticcheck"); c.Status != Pass {
		t.Errorf("a port with errors.New(\"Error: boom\") failed staticcheck: %s", c.Detail)
	}
	// Without the exception the same port is refused, so the test is about the flag.
	out, err := ExecRunner{}.Run(t.Context(), mod, nil, "staticcheck", "./...")
	if err == nil || !strings.Contains(string(out), "ST1005") {
		t.Fatalf("plain staticcheck does not flag the capitalized error (%v): %s", err, out)
	}
	// Any other finding still fails: an unused function (U1000) and a useless comparison (SA4000).
	writeFile(t, filepath.Join(mod, "port", "finding.go"), "package port\n\nfunc unused() {}\n\nfunc same(x int) bool { return x == x }\n")
	seen = nil
	toolChecks(t.Context(), ExecRunner{}, mod, new([]string), func(c Check) { seen = append(seen, c) })
	c := find("staticcheck")
	if c.Status != Fail || !strings.Contains(c.Detail, "SA4000") || strings.Contains(c.Detail, "ST1005") {
		t.Errorf("a real finding: %+v", c)
	}
}

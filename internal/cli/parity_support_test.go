package cli

// Support for the parity_*_test.go files of the `cli` slice: the ports of rust-anything's
// tests/error_messages.rs, error_resolution.rs, diff_before_build.rs, diff_missing_folder.rs,
// missing_crate.rs, json_output.rs, cli_help.rs and tools.rs. docs/parity/_cli.md says what each
// reference test became.
//
// Every identifier starts with `pcli` so that parity files written for other slices in this
// package cannot collide with these.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

// pcliRequired is whether GO_ANYTHING_REQUIRE (comma-separated: `node,python3,go`) names the
// runtime: then a test that cannot find it fails instead of skipping, so CI notices when a
// language suite stops running (rust-anything's RUST_ANYTHING_REQUIRE).
func pcliRequired(tool string) bool {
	for _, r := range strings.Split(os.Getenv("GO_ANYTHING_REQUIRE"), ",") {
		if strings.EqualFold(strings.TrimSpace(r), tool) {
			return true
		}
	}
	return false
}

// pcliNeed skips the test (or fails it when the runtime is required) when a tool is missing, and
// skips it under -short: these tests run the original and build the port.
func pcliNeed(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			if pcliRequired(tool) {
				t.Fatalf("%s is required (GO_ANYTHING_REQUIRE) but was not found", tool)
			}
			t.Skipf("skipped: %s was not found", tool)
		}
	}
	if testing.Short() {
		t.Skip("runs the original and builds the port: not in -short")
	}
	// macOS ships `javac` and `java` that only ask for a JDK to be installed; kotlinc runs on java.
	var jdk []string
	for _, tool := range tools {
		switch tool {
		case "javac", "java":
			jdk = append(jdk, tool)
		case "kotlinc":
			jdk = append(jdk, "java")
		}
	}
	if len(jdk) > 0 {
		if why := doctor.JDKTooOld(jdk...); why != "" {
			t.Skip(why)
		}
	}
}

// pcliCLI runs the command line through the real cobra root and returns what it printed to
// stdout and stderr, and the error the root returned (which `Execute` turns into status 1). A
// verdict that exits through `exit` is caught, so a failed gate does not end the test binary.
func pcliCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	old := exit
	exit = func(int) {}
	defer func() { exit = old }()
	root := NewRoot()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), errb.String(), err
}

var pcliProcessMu sync.Mutex

// pcliExecute runs `Execute`, the entry point the binary's main calls, with this process's
// arguments, standard output and standard error replaced, and returns the exit status it
// answers: what a person's shell sees. A verdict that goes through `exit` counts as its status.
func pcliExecute(t *testing.T, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	pcliProcessMu.Lock()
	defer pcliProcessMu.Unlock()
	oldArgs, oldOut, oldErr, oldExit := os.Args, os.Stdout, os.Stderr, exit
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(&outBuf, outR) }()
	go func() { defer wg.Done(); _, _ = io.Copy(&errBuf, errR) }()

	verdict := 0
	os.Args = append([]string{core.Name}, args...)
	os.Stdout, os.Stderr = outW, errW
	exit = func(code int) { verdict = code }
	status = Execute()
	os.Args, os.Stdout, os.Stderr, exit = oldArgs, oldOut, oldErr, oldExit
	_ = outW.Close()
	_ = errW.Close()
	wg.Wait()
	_ = outR.Close()
	_ = errR.Close()
	if status == 0 {
		status = verdict
	}
	return outBuf.String(), errBuf.String(), status
}

// pcliPending collects the places where go-anything differs from the reference so that a test
// keeps checking everything else, then ends as a skip that names each difference.
type pcliPending struct{ why []string }

// ensure records `why` unless ok.
func (p *pcliPending) ensure(ok bool, why string) {
	if !ok {
		p.why = append(p.why, why)
	}
}

// skip ends the test with the PENDING line when anything was recorded.
func (p *pcliPending) skip(t *testing.T) {
	t.Helper()
	if len(p.why) > 0 {
		t.Skip("PENDING: " + strings.Join(p.why, "; "))
	}
}

// pcliWrite writes a file, creating its folder.
func pcliWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pcliProject writes a repository of files (path to text) in a fresh temporary folder.
func pcliProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		pcliWrite(t, filepath.Join(root, path), text)
	}
	return root
}

// pcliBridge bridges a unit of the repository, through the real command and the real language
// plugin, into <root>/port, and returns the port module's folder.
func pcliBridge(t *testing.T, root, unit, name string) string {
	t.Helper()
	dir := filepath.Join(root, "port")
	out, stderr, err := pcliCLI(t, "bridge", root, unit, "--out", dir, "--name", name)
	if err != nil {
		t.Fatalf("bridge %s: %v\n%s%s", unit, err, out, stderr)
	}
	return dir
}

// pcliWritePort replaces the stubs of a port module with the Go source of the port.
func pcliWritePort(t *testing.T, dir, src string) {
	t.Helper()
	pcliWrite(t, filepath.Join(dir, core.PortFile), src)
}

// pcliBuild builds the port module through the real command. A TS/JS wrapper needs koffi from
// npm: without a network and a cache that is a skip, not a failure of what is tested.
func pcliBuild(t *testing.T, dir string) {
	t.Helper()
	out, stderr, err := pcliCLI(t, "build", dir)
	if err != nil {
		if strings.Contains(err.Error(), "npm install") {
			t.Skipf("skipped: koffi could not be installed: %.200s", err)
		}
		t.Fatalf("build: %v\n%s%s", err, out, stderr)
	}
}

// pcliRecord records the original on the inputs file alone (no generated cases), as the
// reference's `record --count 0 --inputs`.
func pcliRecord(t *testing.T, dir, inputs string, extra ...string) {
	t.Helper()
	args := append([]string{"record", dir, "--cases", "0", "--inputs", inputs}, extra...)
	out, stderr, err := pcliCLI(t, args...)
	if err != nil {
		t.Fatalf("record: %v\n%s%s", err, out, stderr)
	}
}

// pcliVerdict is `diff --json` of a port module.
type pcliVerdict struct {
	Report         map[string]any
	Passed, Failed int
}

// pcliDiffJSON runs `diff --json`. The exit status is not looked at: a port that differs fails
// the command, and the report is on stdout all the same.
func pcliDiffJSON(t *testing.T, dir string) pcliVerdict {
	t.Helper()
	out, stderr, _ := pcliCLI(t, "diff", dir, "--json")
	var report map[string]any
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("diff --json is not JSON: %v\n%s\n%s", err, out, stderr)
	}
	passed, _ := report["passed"].(float64)
	failed, _ := report["failed"].(float64)
	return pcliVerdict{Report: report, Passed: int(passed), Failed: int(failed)}
}

// pcliDiffText is what `diff` prints, and the error it ends with.
func pcliDiffText(t *testing.T, dir string) (string, error) {
	t.Helper()
	out, _, err := pcliCLI(t, "diff", dir)
	return out, err
}

// pcliComparison is the `comparison` object of a diff report.
func pcliComparison(v pcliVerdict) map[string]any {
	c, _ := v.Report["comparison"].(map[string]any)
	return c
}

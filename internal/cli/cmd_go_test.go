package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// switch.rs `go_accepts_its_root_either_way_and_checks_rounds`: the root as an argument or as
// --root, not both; --rounds of at least 1, and only with --agent.
func TestGoReadsItsArguments(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	parse := func(args ...string) string {
		_, stderr, _ := run(t, args...)
		return stderr
	}
	for _, args := range [][]string{{"go", ".", "--", "true"}, {"go", "--root", ".", "--", "true"}} {
		if err := parse(args...); strings.Contains(err, "unexpected argument") || strings.Contains(err, "takes the repository") {
			t.Errorf("%v: %s", args, err)
		}
	}
	if err := parse("go", "a", "--root", "b", "--", "true"); !strings.Contains(err, "cannot be used with") {
		t.Errorf("both: %s", err)
	}
	if err := parse("go", ".", "--rounds", "0", "--", "true"); !strings.Contains(err, "`--rounds` must be at least 1") {
		t.Errorf("rounds 0: %s", err)
	}
	if err := parse("go", ".", "--rounds", "2", "--", "true"); !strings.Contains(err, "rounds are agent turns") {
		t.Errorf("rounds without an agent: %s", err)
	}
	if err := parse("go", "."); !strings.Contains(err, "after `--`") {
		t.Errorf("no workload: %s", err)
	}
}

// runGo runs a command line as the binary does: what it printed on each stream, and its exit
// status (1 for a verdict that says no, 2 for an error).
func runGo(t *testing.T, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	root := NewRoot()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	err := root.Execute()
	var v verdict
	switch {
	case err == nil:
	case errors.As(err, &v):
		status = 1
	default:
		status = 2
	}
	if err != nil {
		errb.WriteString(err.Error())
	}
	return out.String(), errb.String(), status
}

// The outcome of `go --json`, and the exit status: 1 when the run stops at an answer of "no"
// (here, a port that never matches), 0 when it waits for a port.
func TestGoPrintsItsOutcomeAndExitsOneForANo(t *testing.T) {
	needTools(t, "python3", "go", "sh")
	repo := t.TempDir()
	copyTree(t, filepath.Join("..", "..", "testdata", "fixtures", "loop", "python"), repo)
	os.RemoveAll(filepath.Join(repo, "ports"))
	wrong, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "fixtures", "loop", "python", "ports", "wrong.go.txt"))
	agent := filepath.Join(t.TempDir(), "agent.sh")
	os.WriteFile(agent, []byte("cat > /dev/null\ncp '"+wrong+"' port/port.go\n"), 0o755)

	stdout, stderr, status := runGo(t, "go", repo, "--json", "--agent", "sh "+agent, "--rounds", "1", "--", "python3", "app.py")
	if status != 1 {
		t.Fatalf("status %d\n%s\n%s", status, stdout, stderr)
	}
	var out struct {
		Stage        string   `json:"stage"`
		ModuleDir    string   `json:"module_dir"`
		FailedChecks []string `json:"failed_checks"`
		Steps        []string `json:"steps"`
		Pick         struct {
			Function string `json:"function"`
		} `json:"pick"`
		Recording struct {
			Cases    int  `json:"cases"`
			Captured *int `json:"captured"`
		} `json:"recording"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	if _, _, status := runGo(t, "go", filepath.Join(repo, "missing"), "--", "python3", "app.py"); status != 2 {
		t.Errorf("a missing repository is an error, status %d", status)
	}
	if out.Stage != "mismatch" || out.Pick.Function != "count_primes" || len(out.FailedChecks) != 1 || out.Recording.Captured == nil || *out.Recording.Captured != 60 {
		t.Errorf("%+v", out)
	}
	if !strings.Contains(stderr, "go: handing the port to `sh ") {
		t.Errorf("the steps are not on stderr:\n%s", stderr)
	}

	// Without an agent, the same run waits for the port: not a "no".
	os.WriteFile(filepath.Join(out.ModuleDir, "port", "port.go"), []byte("package port\n\nfunc CountPrimes(limit int64) (int64, error) {\n\tpanic(\"go-anything: not ported: count_primes\")\n}\n"), 0o644)
	stdout, stderr, status = runGo(t, "go", "--root", repo, "--", "python3", "app.py")
	if status != 0 || !strings.Contains(stdout, "as "+filepath.Join(out.ModuleDir, "TASK.md")+" says (or pass --agent claude)") {
		t.Errorf("status %d\n%s\n%s", status, stdout, stderr)
	}
}

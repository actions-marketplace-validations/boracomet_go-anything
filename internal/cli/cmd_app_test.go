package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// appRun runs the command line and returns what it printed and the exit status Execute gives:
// 0, 1 for a verdict that says no, 2 for an error.
func appRun(t *testing.T, dir string, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	root := NewRoot()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	err := root.Execute()
	switch {
	case err == nil:
		return out.String(), errb.String(), 0
	case errors.As(err, new(verdict)):
		return out.String(), errb.String() + err.Error(), 1
	}
	return out.String(), errb.String() + err.Error(), 2
}

func appRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	for path, text := range files {
		full := filepath.Join(repo, path)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func appNeed(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs real programs")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// tests/app.rs `the_command_exits_non_zero_on_a_mismatch`.
func TestAppReplayExitsOneOnAMismatch(t *testing.T) {
	appNeed(t, "python3")
	fixture := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "app", "python", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	tcli := fixture("tcli.py")
	repo := appRepo(t, map[string]string{
		"tcli.py":     tcli,
		"README.md":   fixture("README.md"),
		"input.txt":   fixture("input.txt"),
		"tcli_bug.py": strings.ReplaceAll(tcli, "division by zero", "divide by zero"),
		"inputs.jsonl": `{"name": "stamped", "args": ["upper", "at 2026-11-16T10:00:00Z"]}
{"args": ["copy", "a.txt", "b.txt"], "files": {"a.txt": "x"}}
{"args": ["div", "1", "0"]}
`,
	})
	out, errOut, status := appRun(t, repo, "app", "record", repo, "--no-traps", "--inputs", "inputs.jsonl", "--normalize", "timestamps", "--", "python3", "tcli.py")
	if status != 0 {
		t.Fatalf("record: %d\n%s%s", status, out, errOut)
	}
	dir := filepath.Join(repo, "go", "app-cases")
	if got, _ := os.ReadFile(filepath.Join(dir, "stamped.stdout")); string(got) != "AT [..]\n" {
		t.Errorf("%q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "input-002-copy.out", "b.txt")); string(got) != "X" {
		t.Errorf("%q", got)
	}
	if config, _ := os.ReadFile(filepath.Join(dir, "go-anything.json")); !strings.Contains(string(config), `"timestamps"`) {
		t.Error(string(config))
	}
	good, _, status := appRun(t, repo, "app", "replay", repo)
	if status != 0 || !strings.HasPrefix(good, "10/10 cases passed") {
		t.Errorf("%d: %s", status, good)
	}
	bad, _, status := appRun(t, repo, "app", "replay", repo, "--build", "python3 tcli_bug.py")
	if status != 1 || !strings.HasPrefix(bad, "9/10 cases passed") || !strings.Contains(bad, "- input-003-div: stderr") {
		t.Errorf("%d: %s", status, bad)
	}
	redacted, _, status := appRun(t, repo, "app", "replay", repo, "--build", "python3 tcli_bug.py", "--redact")
	report, _ := os.ReadFile(filepath.Join(dir, "replay-report.md"))
	if status != 1 || strings.Contains(string(report), "divide by zero") || !strings.Contains(redacted, "9/10") {
		t.Errorf("%d: %s\n%s", status, redacted, report)
	}
	asJSON, _, status := appRun(t, repo, "app", "replay", repo, "--build", "python3 tcli_bug.py", "--json")
	var parsed struct {
		Passed, Total int
		Failures      []struct{ Case string }
	}
	if status != 1 || json.Unmarshal([]byte(asJSON), &parsed) != nil || parsed.Passed != 9 || parsed.Total != 10 || parsed.Failures[0].Case != "input-003-div" {
		t.Errorf("%d: %s", status, asJSON)
	}
	if _, errOut, status := appRun(t, repo, "app", "replay", repo, "--build", "no-such-program-go-anything"); status != 2 {
		t.Errorf("a build that cannot start: %d %s", status, errOut)
	}
}

func TestAppRecordPrintsOneCaseInTheSingularAndTheNoArgumentsRun(t *testing.T) {
	appNeed(t, "node", "python3")
	repo := appRepo(t, map[string]string{"up.mjs": "console.log(process.argv[2].toUpperCase())\n", "inputs.jsonl": "{\"args\": [\"hi\"]}\n"})
	out, errOut, status := appRun(t, repo, "app", "record", ".", "--no-traps", "--inputs", "inputs.jsonl", "--", "node", "up.mjs")
	if status != 0 || !strings.HasPrefix(out, "Recorded 1 case in ") {
		t.Errorf("%d %s%s", status, out, errOut)
	}
	repo = appRepo(t, map[string]string{"cli.py": "import sys\nprint(\"args:\", sys.argv[1:])\n"})
	out, _, status = appRun(t, repo, "app", "record", ".", "--", "python3", "cli.py")
	if status != 0 || !strings.HasPrefix(out, "Recorded 1 case in ") || !strings.Contains(out, "(0 from examples, 0 from inputs, 1 run with no arguments, 0 traps)") {
		t.Errorf("%d %s", status, out)
	}
	out, _, status = appRun(t, repo, "app", "record", ".", "--json", "--", "python3", "cli.py")
	var parsed map[string]any
	if status != 0 || json.Unmarshal([]byte(out), &parsed) != nil || parsed["cases"] != 1.0 || parsed["no_args"] != 1.0 {
		t.Errorf("%d %s", status, out)
	}
	// `false` exits 1 with no output: one case, two differences, counted once.
	if _, err := exec.LookPath("false"); err == nil {
		out, _, status = appRun(t, repo, "app", "replay", ".", "--build", "false")
		if status != 1 || !strings.HasPrefix(out, "0/1 cases passed") || !strings.Contains(out, "2 distinct differences in 1 case:") ||
			strings.Contains(out, "in 2 cases") || !strings.Contains(out, "- no-args: status") || !strings.Contains(out, "stdout") {
			t.Errorf("%d %s", status, out)
		}
	}
}

func TestAppRecordAndReplayRefuseBadSettingsWithoutTouchingTheCases(t *testing.T) {
	repo := appRepo(t, map[string]string{
		"cli.py":                        "print('hi')\n",
		"go/app-cases/go-anything.json": "{\"schema\":\"go-anything/app-cases@1\",\"name\":\"app\",\"run\":[\"python3\",\"cli.py\"],\"timeout_secs\":30,\"recorded\":[\"no-args\"]}\n",
		"go/app-cases/no-args.toml":     "stdout = \"hi\\n\"\n",
	})
	config := filepath.Join(repo, "go", "app-cases", "go-anything.json")
	before, _ := os.ReadFile(config)
	for _, args := range [][]string{
		{"app", "record", ".", "--timeout", "0", "--", "missing-command"},
		{"app", "replay", ".", "--timeout", "0"},
	} {
		if _, errOut, status := appRun(t, repo, args...); status != 2 || !strings.Contains(errOut, "--timeout") || !strings.Contains(errOut, "1 second") {
			t.Errorf("%v: %d %s", args, status, errOut)
		}
	}
	if _, errOut, status := appRun(t, repo, "app", "replay", ".", "--port", "9"); status != 2 || !strings.Contains(errOut, "--port") || !strings.Contains(errOut, "server recordings (`app record --http`)") {
		t.Errorf("%d %s", status, errOut)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app-cases", "replay-report.md")); err == nil {
		t.Error("a report was written")
	}
	for _, tol := range []string{"-0.5", "2"} {
		if _, errOut, status := appRun(t, repo, "app", "record", ".", "--float-tolerance", tol, "--", "true"); status != 2 || !strings.Contains(errOut, "--float-tolerance must be at least 0 and below 1") {
			t.Errorf("%s: %d %s", tol, status, errOut)
		}
	}
	if _, errOut, status := appRun(t, repo, "app", "record", ".", "--float-tolerance", "0.5", "--", "true"); status != 2 || !strings.Contains(errOut, "--allow-large-tolerance") {
		t.Errorf("%d %s", status, errOut)
	}
	if _, errOut, status := appRun(t, repo, "app", "record", ".", "--http", "--", "python3", "no-such-server.py"); status != 2 || !strings.Contains(errOut, "before listening") {
		t.Errorf("%d %s", status, errOut)
	}
	if after, _ := os.ReadFile(config); !bytes.Equal(before, after) {
		t.Errorf("the configuration changed:\n%s", after)
	}
}

// `app record --http` and `app replay --http -- <command>` on tserve: 0 when every case passes,
// 1 when one differs, 2 for an error; curl lines the recorder cannot read are named on stderr.
func TestAppReplayHTTPExitsOneOnAMismatchAndTwoOnAnError(t *testing.T) {
	appNeed(t, "python3")
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "app", "http", "python", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	server := read("server.py")
	repo := appRepo(t, map[string]string{
		"server.py":     server,
		"server_bug.py": strings.ReplaceAll(server, "division by zero", "divide by zero"),
		"README.md":     read("README.md") + "\n```sh\ncurl --frobnicate http://localhost:8080/hello\n```\n",
	})
	out, errOut, status := appRun(t, repo, "app", "record", "--http", "--no-traps", ".", "--", "python3", "server.py")
	if status != 0 || !strings.Contains(out, "Recorded 6 cases") || !strings.Contains(errOut, "skipped 1 curl example") || !strings.Contains(errOut, "--frobnicate") {
		t.Fatalf("%d %s %s", status, out, errOut)
	}
	if out, errOut, status := appRun(t, repo, "app", "replay", "--http", ".", "--", "python3", "server.py"); status != 0 || !strings.Contains(out, "6/6 cases passed") {
		t.Errorf("%d %s %s", status, out, errOut)
	}
	if out, errOut, status := appRun(t, repo, "app", "replay", "--http", ".", "--", "python3", "server_bug.py"); status != 1 || !strings.Contains(out, "5/6 cases passed") || !strings.Contains(out, "example-004-get-div: body (text)") {
		t.Errorf("%d %s %s", status, out, errOut)
	}
	if _, errOut, status := appRun(t, repo, "app", "replay", "--http", "--build", "python3 server.py", ".", "--", "python3", "server.py"); status != 2 || !strings.Contains(errOut, "not both") {
		t.Errorf("%d %s", status, errOut)
	}
	if _, errOut, status := appRun(t, repo, "app", "replay", "--http", ".", "--", "python3", "missing.py"); status != 2 || !strings.Contains(errOut, "before listening") {
		t.Errorf("%d %s", status, errOut)
	}
	if _, errOut, status := appRun(t, t.TempDir(), "app", "replay", "--http", ".", "--", "python3", "server.py"); status != 2 || !strings.Contains(errOut, "app record --http") {
		t.Errorf("%d %s", status, errOut)
	}
}

func TestAppHandoffExitsOneOnADifferenceAndTwoWhenNothingWasHandedOver(t *testing.T) {
	appNeed(t, "python3")
	counter := `import sys
kept = open("n.txt").read()
if sys.argv[1] == "add":
    open("n.txt", "w").write(str(int(kept) + 1))
elif sys.argv[1] == "show":
    print(kept)
`
	repo := appRepo(t, map[string]string{
		"counter.py":   counter,
		"padded.py":    strings.Replace(counter, "str(int(kept) + 1)", "str(int(kept) + 1).zfill(3)", 1),
		"n.txt":        "1",
		"inputs.jsonl": "{\"name\": \"add\", \"args\": [\"add\"]}\n{\"name\": \"show\", \"args\": [\"show\"]}\n",
		"only.jsonl":   "{\"name\": \"add\", \"args\": [\"add\"]}\n",
	})
	recorded := []string{"app", "record", "--no-traps", "--fresh", "n.txt", "--inputs"}
	if _, stderr, status := appRun(t, repo, append(recorded, "inputs.jsonl", "--", "python3", "counter.py")...); status != 0 {
		t.Fatalf("%d: %s", status, stderr)
	}
	if out, stderr, status := appRun(t, repo, "app", "handoff"); status != 0 || !strings.Contains(out, "(a rollback): 1 of 1 answers the same") {
		t.Errorf("the original against itself: %d\n%s%s", status, out, stderr)
	}
	out, stderr, status := appRun(t, repo, "app", "handoff", ".", "--build", "python3 padded.py")
	if status != 1 || !strings.Contains(out, "- add writes, show reads: stdout differs") {
		t.Errorf("another format: %d\n%s%s", status, out, stderr)
	}
	out, _, status = appRun(t, repo, "app", "handoff", ".", "--build", "python3 padded.py", "--json")
	var doc struct {
		Build []any `json:"build_reads_original"`
		Back  []any `json:"original_reads_build"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || status != 1 || doc.Build == nil || len(doc.Build) != 0 || len(doc.Back) != 1 {
		t.Errorf("--json: %d, %v\n%s", status, err, out)
	}
	if _, stderr, status := appRun(t, repo, append(recorded, "only.jsonl", "--", "python3", "counter.py")...); status != 0 {
		t.Fatalf("%d: %s", status, stderr)
	}
	if _, stderr, status := appRun(t, repo, "app", "handoff"); status != 2 || !strings.Contains(stderr, "nothing was handed over") {
		t.Errorf("nothing reads it back: %d, %s", status, stderr)
	}
}

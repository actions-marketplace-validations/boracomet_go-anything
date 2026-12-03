package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rust-anything's `app drift` tests through the command line (tests/app.rs): what it prints, and
// its exit statuses.

const driftGreet = `import sys
args = sys.argv[1:]
if args[:1] == ["hello"]:
    print("hello, " + args[1])
else:
    print("usage: greet hello NAME", file=sys.stderr)
    sys.exit(2)
`

func TestAppDriftPrintsAndExits(t *testing.T) {
	appNeed(t, "python3")
	repo := appRepo(t, map[string]string{
		"greet.py":  driftGreet,
		"copy.py":   driftGreet,
		"README.md": "```console\n$ greet hello ada\n$ greet nope\n```\n",
	})
	if _, stderr, status := appRun(t, repo, "app", "record", "--no-traps", ".", "--", "python3", "greet.py"); status != 0 {
		t.Fatalf("record: %d %s", status, stderr)
	}

	stdout, stderr, status := appRun(t, repo, "app", "drift", ".", "--build", "python3 copy.py")
	if status != 0 || !strings.Contains(stdout, "2 cases; build: python3 copy.py\nNo drift.\nReport: ") {
		t.Fatalf("%d\n%s\n%s", status, stdout, stderr)
	}
	if !strings.Contains(stdout, filepath.Join("go", "app-cases", "drift-report.md")) {
		t.Fatal(stdout)
	}

	data, _ := os.ReadFile(filepath.Join(repo, "greet.py"))
	os.WriteFile(filepath.Join(repo, "greet.py"), []byte(strings.Replace(string(data), `"hello, "`, `"hi, "`, 1)), 0o644)
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("```console\n$ greet hello ada\n$ greet nope\n$ greet hello bob\n```\n"), 0o644)
	stdout, stderr, status = appRun(t, repo, "app", "drift", ".", "--", "python3", "copy.py")
	want := "Changed upstream:\n- example-001-hello: stdout (original changed, port still old)\nNew examples, not recorded:\n- greet hello bob\n"
	if status != 1 || !strings.Contains(stdout, want) || strings.Contains(stdout, "No drift") {
		t.Fatalf("%d\n%s\n%s", status, stdout, stderr)
	}

	stdout, _, status = appRun(t, repo, "app", "drift", "--json")
	var out struct {
		Build   []string `json:"build"`
		Cases   int      `json:"cases"`
		Changed []struct {
			Case, Verdict string
			Fields        []string
		} `json:"changed"`
		Failing []any    `json:"failing"`
		New     []string `json:"new"`
		Drifted bool     `json:"drifted"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	if status != 1 || out.Build != nil || out.Cases != 2 || !out.Drifted || out.Failing == nil || len(out.Changed) != 1 || out.Changed[0].Verdict != "original changed" || len(out.New) != 1 {
		t.Fatalf("%d %+v", status, out)
	}

	if _, stderr, status = appRun(t, repo, "app", "drift", ".", "--build", "x", "--", "y"); status != 2 || !strings.Contains(stderr, "not both") {
		t.Fatalf("%d %s", status, stderr)
	}
}

func TestAppDriftPrintsOneCaseInTheSingularAndFailsWithoutARecording(t *testing.T) {
	appNeed(t, "python3")
	repo := appRepo(t, map[string]string{"greet.py": driftGreet, "inputs.jsonl": `{"args": ["hello", "x"]}` + "\n"})
	if _, stdout, status := appRun(t, t.TempDir(), "app", "drift"); status != 2 || !strings.Contains(stdout, "app record` first") {
		t.Fatalf("%d %s", status, stdout)
	}
	if _, stderr, status := appRun(t, repo, "app", "record", "--no-traps", "--inputs", "inputs.jsonl", ".", "--", "python3", "greet.py"); status != 0 {
		t.Fatalf("record: %d %s", status, stderr)
	}
	stdout, _, status := appRun(t, repo, "app", "drift", ".", "--build", "python3 greet.py")
	if status != 0 || !strings.Contains(stdout, "1 case; build: python3 greet.py\n") {
		t.Fatalf("%d %s", status, stdout)
	}
}

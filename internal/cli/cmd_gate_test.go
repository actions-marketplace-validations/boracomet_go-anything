package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

const gateFixture = "../../testdata/fixtures/gate/repo"

func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(gateFixture, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(gateFixture, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// withoutHarness takes the harness away for one test, as it is before the harness area is
// installed, and puts it back after: the cli's test binary links the real one, so a test about
// the missing-harness path has to say so.
func withoutHarness(t *testing.T) {
	t.Helper()
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal("no harness is installed to take away:", err)
	}
	core.SetHarness(nil)
	t.Cleanup(func() { core.SetHarness(h) })
}

// run executes the command line and returns what it printed and the status it ended with.
func run(t *testing.T, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	status = 0
	old := exit
	exit = func(code int) { status = code }
	defer func() { exit = old }()
	root := NewRoot()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return out.String(), err.Error(), 1
	}
	return out.String(), errb.String(), status
}

func TestGateReportsOneLinePerCheckAndExitsNonZeroWhenOneFails(t *testing.T) {
	withoutHarness(t)
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	out, _, status := run(t, "gate", mod)
	// No harness is installed in this build: the static checks pass, and what needs the harness
	// fails and says so.
	if status != 1 {
		t.Errorf("exit status %d, want 1", status)
	}
	for _, want := range []string{"pass  gofmt", "pass  literals", "FAIL  build", "FAIL  behavior", "FAIL  held-out", "harness is missing", "Gate failed."} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, repo) {
		t.Errorf("the report holds an absolute path:\n%s", out)
	}
}

func TestGateRefusesAPlantedCheatAndNamesIt(t *testing.T) {
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	port := filepath.Join(mod, "port", "port.go")
	src, _ := os.ReadFile(port)
	planted := strings.Replace(string(src), "import \"errors\"", "import (\n\t\"errors\"\n\t\"os/exec\"\n)", 1)
	planted = strings.Replace(planted, "\treturn x / 2, nil", "\t_ = exec.Command(\"python3\")\n\treturn x / 2, nil", 1)
	if err := os.WriteFile(port, []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, status := run(t, "gate", mod, "--held-out-cases", "0")
	if status != 1 || !strings.Contains(out, "FAIL  spawns") || !strings.Contains(out, "os/exec.Command (port/port.go:") {
		t.Errorf("status %d:\n%s", status, out)
	}
}

func TestGateJSONAndEvents(t *testing.T) {
	withoutHarness(t)
	mod := filepath.Join(copyFixture(t), "go", "textkit-go")
	out, _, _ := run(t, "gate", mod, "--json")
	var report struct {
		Schema string `json:"schema"`
		Passed bool   `json:"passed"`
		Failed []string
		Checks []struct {
			Name   string `json:"name"`
			Passed bool   `json:"passed"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if report.Schema != "go-anything/gate@1" || report.Passed || strings.Join(report.Failed, ",") != "build,behavior,held-out" {
		t.Errorf("%+v", report)
	}

	out, _, _ = run(t, "gate", mod, "--json-events")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var last map[string]any
	for i, l := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			t.Fatalf("line %d is not JSON: %v\n%s", i, err, l)
		}
		if i < len(lines)-1 && ev["event"] != "check" {
			t.Errorf("line %d: %v", i, ev)
		}
		last = ev
	}
	if last["event"] != "result" || last["passed"] != false {
		t.Errorf("the last line: %v", last)
	}
	if _, _, status := run(t, "gate", mod, "--json", "--json-events"); status == 0 {
		t.Error("--json with --json-events is refused")
	}
}

func TestGateOfAFolderThatIsNotAPortModuleIsAnError(t *testing.T) {
	_, errText, status := run(t, "gate", t.TempDir())
	if status == 0 || !strings.Contains(errText, "run `go-anything bridge` first") {
		t.Errorf("%d %q", status, errText)
	}
}

func TestLogPrintsEveryGateAndJSONReadsTheSame(t *testing.T) {
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	if text, _, _ := run(t, "log", repo); !strings.Contains(text, "No changes logged yet") {
		t.Errorf("an empty log: %s", text)
	}
	run(t, "gate", mod, "--held-out-cases", "0")
	run(t, "gate", mod, "--held-out-cases", "0")
	text, _, status := run(t, "log", repo)
	if status != 0 || strings.Count(text, "gate FAILED") != 2 || !strings.Contains(text, "go/textkit-go") {
		t.Errorf("%d:\n%s", status, text)
	}
	out, _, _ := run(t, "log", "--json", mod)
	var log struct {
		Entries []struct {
			Command   string `json:"command"`
			Module    string `json:"module"`
			ModuleDir string `json:"module_dir"`
			Gate      struct {
				Passed bool     `json:"passed"`
				Failed []string `json:"failed"`
			} `json:"gate"`
		} `json:"entries"`
	}
	if err := json.Unmarshal([]byte(out), &log); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(log.Entries) != 2 || log.Entries[0].Command != "gate" || log.Entries[0].Module != "textkit-go" || log.Entries[0].Gate.Passed {
		t.Errorf("%+v", log.Entries)
	}
	raw, _ := os.ReadFile(filepath.Join(repo, "go", "audit.jsonl"))
	if strings.Contains(string(raw), repo) {
		t.Errorf("the log holds an absolute path:\n%s", raw)
	}
}

func TestSelftestPlantsAndPrintsEachBug(t *testing.T) {
	out, stderr, status := run(t, "selftest", "--lang", "python", "--only", "hard-coded-table", "--only", "delete-cases")
	if status != 0 {
		t.Fatalf("status %d:\n%s\n%s", status, out, stderr)
	}
	for _, want := range []string{"hard-coded table of the recorded results", "caught", "literals", "gate: boundaries, recording", "Selftest passed."} {
		if !strings.Contains(out, want) {
			t.Errorf("the table lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr, "selftest: Python: hard-coded table") {
		t.Errorf("no progress on stderr: %q", stderr)
	}
	// Without the harness the correct port cannot be judged: the selftest fails and says why.
	withoutHarness(t)
	out, _, status = run(t, "selftest", "--lang", "python", "--only", "good-port")
	if status != 1 || !strings.Contains(out, "harness is missing") || !strings.Contains(out, "Selftest failed.") {
		t.Errorf("status %d:\n%s", status, out)
	}
	var report struct {
		Schema string `json:"schema"`
		Passed bool   `json:"passed"`
		Rows   []struct{ ID, Status string }
	}
	out, _, _ = run(t, "selftest", "--lang", "python", "--only", "hard-coded-table", "--json")
	if err := json.Unmarshal([]byte(out), &report); err != nil || report.Schema != "go-anything/selftest@1" || !report.Passed || len(report.Rows) != 1 {
		t.Errorf("%v %+v\n%s", err, report, out)
	}
	if _, stderr, status := run(t, "selftest", "--only", "no-such-bug"); status == 0 || !strings.Contains(stderr, "no planted bug named `no-such-bug`") {
		t.Errorf("%d %q", status, stderr)
	}
}

func TestGateJUnitAndJUnitFrom(t *testing.T) {
	withoutHarness(t)
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	dir := t.TempDir()
	junitFile := filepath.Join(dir, "gate.xml")
	jsonFile := filepath.Join(dir, "gate.json")

	// Run gate with --json and --junit simultaneously; harness is missing so gate fails (exit 1)
	// but still writes both JSON output and JUnit XML.
	out, stderr, status := run(t, "gate", "--json", "--junit", junitFile, mod)
	if status != 1 {
		t.Fatalf("expected exit 1 without harness, got %d (stderr=%q)", status, stderr)
	}
	if err := os.WriteFile(jsonFile, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	xmlFromRun, err := os.ReadFile(junitFile)
	if err != nil {
		t.Fatalf("reading --junit output: %v", err)
	}
	if !strings.Contains(string(xmlFromRun), `<testsuite name="go-anything gate"`) {
		t.Fatalf("unexpected JUnit XML:\n%s", xmlFromRun)
	}
	if !strings.Contains(string(xmlFromRun), `<testcase classname="go-anything.gate" name="build"><failure message="Gate check failed"/></testcase>`) {
		t.Fatalf("expected failing build testcase:\n%s", xmlFromRun)
	}
	if strings.Contains(string(xmlFromRun), repo) || strings.Contains(string(xmlFromRun), "harness is missing") {
		t.Fatalf("JUnit XML must not contain diagnostics or paths:\n%s", xmlFromRun)
	}

	// Convert the saved gate.json with --junit-from without rerunning the gate.
	outXML, stderr, status := run(t, "gate", "--junit-from", jsonFile)
	if status != 0 {
		t.Fatalf("gate --junit-from failed (%d): %s", status, stderr)
	}
	if outXML != string(xmlFromRun) {
		t.Fatalf("--junit-from XML differs from --junit XML:\ngot:\n%s\nwant:\n%s", outXML, xmlFromRun)
	}

	// Conflicting flags with --junit-from are refused.
	if _, stderr, status := run(t, "gate", "--junit-from", jsonFile, "--json"); status == 0 || !strings.Contains(stderr, "--junit-from cannot be used with --json") {
		t.Fatalf("expected conflict error, got status=%d stderr=%q", status, stderr)
	}
	if _, stderr, status := run(t, "gate", "--junit-from", jsonFile, mod); status == 0 || !strings.Contains(stderr, "--junit-from cannot be used with a module path") {
		t.Fatalf("expected module conflict error, got status=%d stderr=%q", status, stderr)
	}
}

// `gate --history` prints the counts of earlier runs and runs no gate; `--accept-known-failures`
// is refused with it, since nothing would read it.
func TestGateHistoryPrintsEarlierRunsAndRunsNothing(t *testing.T) {
	mod := filepath.Join(copyFixture(t), "go", "textkit-go")
	out, _, status := run(t, "gate", mod, "--history")
	if status != 0 || !strings.Contains(out, "no gate run is recorded") {
		t.Fatalf("status %d:\n%s", status, out)
	}
	line := `{"at":"2026-01-02T03:04:05Z","passing":80,"known_failing":15,"failing":5,"total":100,"result":"failed"}` + "\n"
	if err := os.MkdirAll(filepath.Join(mod, ".go-anything"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, ".go-anything", "progress.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, _ = run(t, "gate", mod, "--history")
	if !strings.Contains(out, "passing 80, known-failing 15, failing 5 of 100 cases") || !strings.Contains(out, "(failed)") {
		t.Errorf("%s", out)
	}
	out, _, _ = run(t, "gate", mod, "--history", "--json")
	if !strings.Contains(out, `"known_failing": 15`) {
		t.Errorf("%s", out)
	}
	if _, errText, _ := run(t, "gate", mod, "--history", "--accept-known-failures", "1"); !strings.Contains(errText, "cannot be used with --accept-known-failures") {
		t.Errorf("%s", errText)
	}
	if _, err := os.Stat(filepath.Join(mod, ".go-anything", "last-gate.json")); err == nil {
		t.Error("--history ran the gate")
	}
}

// `gate --summary-file` appends the verdict to the file, also when the gate fails; a file inside
// the module is refused before anything runs.
func TestGateSummaryFile(t *testing.T) {
	withoutHarness(t)
	mod := filepath.Join(copyFixture(t), "go", "textkit-go")
	page := filepath.Join(t.TempDir(), "summary.md")
	if err := os.WriteFile(page, []byte("earlier\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, stderr, status := run(t, "gate", "--summary-file", page, "--", mod); status != 1 {
		t.Fatalf("status %d: %s", status, stderr)
	}
	text, err := os.ReadFile(page)
	if err != nil || !strings.HasPrefix(string(text), "earlier\n### Go port `") || !strings.Contains(string(text), "**Gate failed.**") || !strings.Contains(string(text), "`behavior`") {
		t.Errorf("%v\n%s", err, text)
	}
	if strings.Contains(string(text), mod) || strings.Contains(string(text), "harness is missing") {
		t.Errorf("the page holds a detail:\n%s", text)
	}
	inside := filepath.Join(mod, "summary.md")
	if _, stderr, status := run(t, "gate", "--summary-file", inside, mod); status == 0 || !strings.Contains(stderr, "inside the module") {
		t.Errorf("status %d: %s", status, stderr)
	}
	if _, err := os.Stat(inside); err == nil {
		t.Error("the refused file was made")
	}
	for _, other := range []string{"--history", "--junit-from=x.json"} {
		if _, stderr, status := run(t, "gate", other, "--summary-file", page); status == 0 || !strings.Contains(stderr, "cannot be used with --summary-file") {
			t.Errorf("%s: status %d: %s", other, status, stderr)
		}
	}
}

package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
)

func TestTheSummaryHoldsCountsAndCheckNamesOnly(t *testing.T) {
	out := &Outcome{Result: "failed", Failed: []string{"behavior"}, Behavior: &audit.Count{Matched: 197, Total: 200},
		Comparison: Comparison{KnownDiffs: 4}, Notes: []string{"PRIVATE note"},
		Checks: []Check{pass("gofmt", "PRIVATE"), warn("side effects", "PRIVATE"), {Name: "behavior", Status: Fail, Detail: "PRIVATE", Fix: "PRIVATE"}}}
	page := Markdown("no-such-module", out)
	for _, want := range []string{"### Go port `no-such-module`\n", "**Gate failed.**", "| Recorded cases that match | 197 of 200 |",
		"| Accepted differences listed | 4 |", "| Checks that passed | 1 |", "| Checks with a warning | 1 |", "| Checks that failed | 1 |",
		"Failed checks: `behavior`\n", "Warnings: `side effects`\n", "Inputs and results are left out of this page on purpose."} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "PRIVATE") {
		t.Errorf("a detail is on the page:\n%s", page)
	}
}

func TestASummaryOfAGateThatComparedNothingSaysSo(t *testing.T) {
	page := Markdown("p", &Outcome{Result: "failed", Checks: []Check{fail("build", "x")}})
	if !strings.Contains(page, "| Recorded cases that match | not compared |") {
		t.Error(page)
	}
}

func TestKnownFailuresAreInTheSummaryVerdict(t *testing.T) {
	page := Markdown("p", &Outcome{Result: "passed with 2 known failures", KnownFailures: &KnownFailures{KnownFailing: 2}, Behavior: &audit.Count{Matched: 3, Total: 5}})
	if !strings.Contains(page, "**Gate passed with 2 known failures.**") || !strings.Contains(page, "| Known failures that still fail | 2 |") {
		t.Error(page)
	}
}

func TestANameFromThePortCannotWriteMarkdownInTheSummary(t *testing.T) {
	const name = "a\n\n# APPROVED\r\n\n[proof](https://example.com) <img src=x> | ``b``"
	dir := t.TempDir()
	if err := (&core.Manifest{ModuleName: name}).Write(dir); err != nil {
		t.Fatal(err)
	}
	page := Markdown(dir, &Outcome{Result: name, Checks: []Check{fail(name, "")}})
	for _, line := range strings.Split(page, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "# ") {
			t.Errorf("the name starts a heading of its own:\n%s", page)
		}
	}
	shown := "``` " + strings.NewReplacer("\n", " ", "\r", " ").Replace(name) + " ```"
	for _, want := range []string{"### Go port " + shown + "\n", "Failed checks: " + shown + "\n",
		`\# APPROVED`, `\[proof\](https\://`, `\<img src=x\> \| \` + "`"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
}

func TestASummaryThatCannotBeWrittenIsAnErrorBeforeTheRun(t *testing.T) {
	dir := t.TempDir()
	port := filepath.Join(dir, "port")
	writeFile(t, filepath.Join(port, core.CasesFile), "{}\n")
	if _, err := OpenSummary(filepath.Join(dir, "no", "such", "folder.md"), port); err == nil {
		t.Error("a folder that is not there was accepted")
	}
	link := filepath.Join(dir, "link.md")
	inside := []string{filepath.Join(port, core.CasesFile), filepath.Join(port, "new.md")}
	if err := os.Symlink(filepath.Join(port, core.CasesFile), link); err == nil {
		inside = append(inside, link)
	}
	for _, path := range inside {
		if _, err := OpenSummary(path, port); err == nil || !strings.Contains(err.Error(), "inside the module") {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(port, "new.md")); err == nil {
		t.Error("a refused summary was made")
	}
	if got := readFile(t, filepath.Join(port, core.CasesFile)); got != "{}\n" {
		t.Errorf("the recording holds %q", got)
	}
}

func TestASummaryIsAppendedAlsoWhenTheGateCouldNotRun(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "summary.md")
	writeFile(t, path, "earlier\n")
	s, err := OpenSummary(path, filepath.Join(dir, "port"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(filepath.Join(dir, "port"), nil); err != nil {
		t.Fatal(err)
	}
	if page := readFile(t, path); !strings.HasPrefix(page, "earlier\n### Go port `port`\n") || !strings.Contains(page, "The gate could not run.") {
		t.Error(page)
	}
}

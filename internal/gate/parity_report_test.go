package gate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// Parity with the report half of rust-anything's gate.rs tests: what the verdict says and how it
// lines up (`text_*`), the fix line of each failed check (`failed_checks_say_what_to_run`), the
// behavior line and the size advice.

// gate.rs `the_behavior_line_never_counts_an_accepted_case_as_a_plain_match`. The Go function
// takes the exactly-matching cases first (rep.Matched), the reference takes all of them.
func TestParityTheBehaviorLineNeverCountsAnAcceptedCaseAsAPlainMatch(t *testing.T) {
	if got, want := behaviorDetail(10, 10, 0), "10/10 recorded cases match"; got != want {
		t.Errorf("plain: %q, want %q", got, want)
	}
	want := "7/10 recorded cases match exactly, 3 more accepted as known differences (known-diffs.jsonl)"
	if got := behaviorDetail(7, 10, 3); got != want {
		t.Errorf("accepted: %q, want %q", got, want)
	}
}

// gate.rs `text_aligns_all_check_details_including_error_cases_and_known_diffs`: every detail
// starts in the column after the longest check name, whatever the check.
func TestParityTextAlignsAllCheckDetails(t *testing.T) {
	out := &Outcome{Passed: true, Checks: []Check{
		pass("tests", "0 tests, 0 assertions; saved as the baseline once gate passes"),
		pass("error cases", "the 1 function that fails in the original has a recorded failing case"),
		pass("panics", "no panic and no dropped error where the original returns an error"),
		pass("known diffs", "all recorded diffs match"),
	}}
	lines := strings.Split(Text(out), "\n")
	if lines[0] != "comparison: exact" {
		t.Fatalf("first line: %q", lines[0])
	}
	col := len("pass  error cases ")
	if col != 18 {
		t.Fatalf("column %d", col)
	}
	for i, want := range []string{"0 ", "th", "no", "al"} {
		line := lines[1+i]
		if len(line) <= col {
			t.Errorf("line too short: %q", line)
			continue
		}
		if got := line[col : col+2]; got != want {
			t.Errorf("detail of %q starts %q at column %d, want %q", line, got, col, want)
		}
	}
	if !strings.Contains(Text(out), "Gate passed.") {
		t.Errorf("no verdict:\n%s", Text(out))
	}
}

// gate.rs `text_says_when_error_messages_were_not_compared`.
func TestParityTextSaysWhenErrorMessagesWereNotCompared(t *testing.T) {
	outcome := func(n int) *Outcome {
		return &Outcome{Passed: true, Comparison: Comparison{UncheckedMessages: n}}
	}
	lines := strings.Split(Text(outcome(2)), "\n")
	want := "error messages not compared: 2 recorded errors checked by class only (`record --messages` compares the text too)"
	if lines[1] != want {
		t.Errorf("second line %q, want %q", lines[1], want)
	}
	if strings.Contains(Text(outcome(0)), "messages") {
		t.Errorf("the line is there with nothing unchecked:\n%s", Text(outcome(0)))
	}
}

// gate.rs `text_aligns_continuation_and_fix_lines_with_the_detail`.
func TestParityTextAlignsContinuationAndFixLines(t *testing.T) {
	out := &Outcome{Checks: []Check{
		{Name: "ported", Status: Fail, Detail: "1 place in port/ still a stub\nsecond line of the detail", Fix: "port the functions still stubbed in port/port.go"},
		pass("error cases", "every failing function has a recorded failing case"),
	}}
	col := len("FAIL  error cases ")
	pad := strings.Repeat(" ", col)
	lines := strings.Split(strings.TrimRight(Text(out), "\n"), "\n")[1:]
	if len(lines) != 5 {
		t.Fatalf("%d lines:\n%s", len(lines), Text(out))
	}
	for i, want := range []string{
		"1 place in port/ still a stub",
		pad + "second line of the detail",
		pad + "fix: port the functions still stubbed in port/port.go",
		"every failing function has a recorded failing case",
	} {
		got := lines[i]
		if i != 1 && i != 2 {
			got = got[col:]
		}
		if got != want {
			t.Errorf("line %d: %q, want %q", i, got, want)
		}
	}
	if lines[4] != "Gate failed." {
		t.Errorf("verdict %q", lines[4])
	}
}

// gate.rs `a_failed_size_check_gives_its_advice_once_in_the_fix_line`: the detail ends after the
// explanation; the advice is the fix line, once.
func TestParityAFailedSizeCheckGivesItsAdviceOnceInTheFixLine(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(repo, "tiny.py"), "def add(): return 1\n")
	var b strings.Builder
	b.WriteString("package port\n\n")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "func f%d() int { return %d }\n", i, i)
	}
	writeFile(t, filepath.Join(mod, "port", "port.go"), b.String())
	m := mustManifest(t, mod)
	m.Unit = "tiny.py"
	src, err := SourceOriginal{}.SourceFiles(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	c := sizeCheck(loadFiles(t, mod), m, src, nil, repo, new([]string))
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	text := Text(&Outcome{Checks: []Check{c}})
	lines := strings.Split(text, "\n")
	if !strings.HasSuffix(lines[1], "or a case handled one by one") {
		t.Errorf("the detail line: %q", lines[1])
	}
	if n := strings.Count(text, "fold repeated code"); n != 1 {
		t.Errorf("the advice is given %d times:\n%s", n, text)
	}
	found := false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "fix: use the modules") {
			found = true
		}
	}
	if !found {
		t.Errorf("no fix line:\n%s", text)
	}
}

// gate.rs `failed_checks_say_what_to_run`: a failed check says which command or edit clears it.
// (The `coverage` and `batch` fixes are obligations and batch checks: later milestones.)
func TestParityFailedChecksSayWhatToRun(t *testing.T) {
	dir := "port"
	if got, want := fixFor("recording", dir), core.Name+" record port"; got != want {
		t.Errorf("recording: %q, want %q", got, want)
	}
	if got := fixFor("gofmt", dir); !strings.HasPrefix(got, "gofmt -w") {
		t.Errorf("gofmt: %q", got)
	}
	if got := fixFor("behavior", dir); !strings.HasPrefix(got, core.Name+" diff port") || !strings.Contains(got, core.KnownDiffsFile) {
		t.Errorf("behavior mismatch: %q", got)
	}
	if got := fixFor("build", dir); !strings.HasPrefix(got, "fix the compile error above") {
		t.Errorf("build: %q", got)
	}

	// With nothing recorded `behavior` says to record, not to diff.
	_, mod := newPort(t)
	for _, f := range []string{core.CasesFile, core.RecordedFromFile} {
		if err := os.Remove(filepath.Join(mod, f)); err != nil {
			t.Fatal(err)
		}
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if fix := checkOf(t, out, "behavior").Fix; !strings.HasPrefix(fix, core.Name+" record") {
		t.Errorf("behavior with nothing recorded: %q", fix)
	}

	// A tool that did not start is not a compile error: the fix is to install it, in one line.
	missing := spawnFix("gofmt", &exec.Error{Name: "gofmt", Err: exec.ErrNotFound})
	if strings.Contains(missing, "fix the compile error above") || !strings.Contains(missing, "gofmt") || !strings.Contains(missing, core.Name+" doctor") || strings.Contains(missing, "\n") {
		t.Errorf("a missing tool: %q", missing)
	}
	// One that ran and failed has no such advice: its own output says what is wrong.
	if got := spawnFix("go", exitError(t)); got != "" {
		t.Errorf("a tool that ran and failed: %q", got)
	}
}

// A failed gofmt check has its fix line, which is the only advice (the detail does not repeat
// it). gate.rs `a_failed_fmt_check_on_a_lifted_crate_has_its_fix_line` is about a lifted crate
// (M4); this is the Go side of what it guards.
func TestParityAFailedGofmtCheckHasItsFixLine(t *testing.T) {
	_, mod := newPort(t)
	replace(t, mod, "port/port.go", "func Half(x float64) (float64, error) {", "func Half(x float64)  (float64,error) {")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	c := checkOf(t, out, "gofmt")
	if c.Status != Fail || !strings.HasPrefix(c.Fix, "gofmt -w") {
		t.Errorf("%+v", c)
	}
	if strings.Contains(c.Detail, "gofmt -w") {
		t.Errorf("the detail repeats the advice of the fix line: %s", c.Detail)
	}
}

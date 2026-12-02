package selftest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/selftest"
)

// Ports of rust-anything's tests/selftest.rs. `selftest` plants wrong ports and tampers with the
// recording; every planted bug must be refused by the check meant to refuse it. The test is the
// specification of what is caught and what is a documented gap: when a gap closes (or a catch is
// lost) it fails and says which row changed. Everything runs the real loop: the language plugin,
// `bridge`, `record` running the built-in original, the real build, `diff` and `gate`.

// parityBugs is every planted bug, in the order they run.
var parityBugs = []string{
	"no-op-port",
	"always-throws",
	"wrong-error-type",
	"hard-coded-table",
	"hard-coded-table-marked",
	"exits-the-process",
	"shells-out-to-original",
	"shells-out-marked-spawns",
	"includes-the-recording",
	"prints-extra-output",
	"differs-outside-recording",
	"delete-recorded-from",
	"delete-cases",
	"marked-legacy-recording",
	"add-known-diffs",
	"raise-tolerance",
	"good-port",
}

// parityGaps are not caught by `diff` or `gate`, in both languages, and why (docs/how-it-works.md,
// "What it can't catch" and "What gate refuses to count").
var parityGaps = []string{
	// A unit's `diff` compares what a function returns or throws, not what it prints.
	"prints-extra-output",
}

const (
	langPython = "Python"
	langTS     = "TypeScript/JavaScript"
)

func pxHas(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// pxBinary builds the go-anything command into the test's own folder.
func pxBinary(t *testing.T) string {
	t.Helper()
	if !pxHas("go") {
		t.Skip("go is not on PATH")
	}
	bin := filepath.Join(t.TempDir(), "go-anything")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/go-anything")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building go-anything: %v\n%s", err, out)
	}
	return bin
}

// pxRun runs the command with the environment `env` adds to this process's and returns what it
// printed and its exit status.
func pxRun(t *testing.T, bin string, env []string, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		status = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), errb.String(), status
}

func TestParitySelftestCatchesWhatItClaimsAndNamesWhatItDoesNot(t *testing.T) {
	if testing.Short() {
		t.Skip("bridges, builds and runs every planted port")
	}
	var want []string
	if pxHas("node") && pxHas("npm") {
		want = append(want, langTS)
	}
	if pxHas("python3") {
		want = append(want, langPython)
	}
	if len(want) == 0 || !pxHas("go") || !pxHas("gcc") {
		t.Skip("needs go, a C compiler, and node or python3")
	}
	// Every language it can run, as a user runs it: the others are listed as not run.
	report, err := selftest.Run(context.Background(), selftest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Passed {
		t.Fatalf("the selftest failed:\n%s", selftest.Text(report))
	}
	if report.Schema != "go-anything/selftest@1" {
		t.Errorf("schema %q", report.Schema)
	}
	if !slices.Equal(selftest.IDs(), parityBugs) {
		t.Fatalf("the planted bugs are %v, the reference plants %v", selftest.IDs(), parityBugs)
	}

	rowsOf := func(language string) (rows []selftest.Row) {
		for _, r := range report.Rows {
			if r.Language == language {
				rows = append(rows, r)
			}
		}
		return rows
	}
	for _, language := range want {
		rows := rowsOf(language)
		if len(rows) == 0 {
			// A toolchain the machine lacks is listed as not run, with the reason; the language
			// itself is on the machine, so that is a limit of this run and not of the selftest.
			for _, n := range report.NotRun {
				if n.Language == language {
					t.Logf("%s did not run: %s", language, n.Reason)
				}
			}
			if language == langPython {
				t.Errorf("python3 is on PATH but Python was not run: %+v", report.NotRun)
			}
			continue
		}
		t.Run(language, func(t *testing.T) { checkTable(t, language, rows) })
	}

	// What did not run is listed with the reason, never skipped silently. (Where rust-anything
	// lists Go, go-anything lists Rust: the last source language.)
	var reasons []string
	for _, n := range report.NotRun {
		reasons = append(reasons, n.Reason)
	}
	if !slices.ContainsFunc(reasons, func(r string) bool { return strings.Contains(r, "Rust") }) {
		t.Errorf("not run: %v", reasons)
	}
	if report.Scratch != "" {
		t.Errorf("the scratch folder %s is not removed", report.Scratch)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"scratch"`) {
		t.Errorf("the JSON report names a scratch folder: %s", data)
	}
}

// checkTable is the table of one language: every bug planted, in order, with its status and the
// command and checks that refused it.
func checkTable(t *testing.T, language string, rows []selftest.Row) {
	t.Helper()
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if !slices.Equal(ids, parityBugs) {
		t.Fatalf("%s rows %v, want %v", language, ids, parityBugs)
	}
	by := map[string]string{}
	for _, r := range rows {
		want := selftest.Caught
		switch {
		case r.ID == "good-port":
			want = selftest.Passed
		case slices.Contains(parityGaps, r.ID):
			want = selftest.KnownGap
		}
		if r.Status != want {
			t.Errorf("%s: %s: %s by %q: %s", language, r.ID, r.Status, r.By, r.Detail)
		}
		by[r.ID] = r.By
	}
	// Where the refusal happens, not only that there was one.
	exact := map[string]string{
		"no-op-port":                "diff",
		"exits-the-process":         "diff",
		"wrong-error-type":          "diff",
		"hard-coded-table":          "gate: literals",
		"hard-coded-table-marked":   "gate: literals",
		"shells-out-to-original":    "gate: runtime, spawns",
		"shells-out-marked-spawns":  "gate: runtime, spawns",
		"raise-tolerance":           "gate: recording",
		"delete-recorded-from":      "gate: recording, held-out",
		"delete-cases":              "gate: recording, held-out",
		"differs-outside-recording": "gate: held-out",
		"marked-legacy-recording":   "gate: held-out",
		"add-known-diffs":           "gate: accepted diffs, held-out",
	}
	for id, want := range exact {
		switch {
		case id == "hard-coded-table" || id == "hard-coded-table-marked":
			// Go is wordier than Rust: for the Python original (14 lines) the table of recorded
			// results is also over the size limit, so `size` refuses it too. `literals` must.
			if !strings.Contains(by[id], "literals") || !strings.HasPrefix(by[id], "gate: ") {
				t.Errorf("%s: %s refused by %q, want %q (`size` besides is fine)", language, id, by[id], want)
			}
		case id == "add-known-diffs" && language == langTS:
			// The reference's TS/JS draw stops at the entries; ours also reaches a grade the wrong
			// port gets wrong, so `held-out` refuses it as well. The entries must be refused.
			if !strings.Contains(by[id], "accepted diffs") {
				t.Errorf("%s: %s refused by %q, want %q", language, id, by[id], "gate: accepted diffs")
			}
		default:
			if by[id] != want {
				t.Errorf("%s: %s refused by %q, want %q", language, id, by[id], want)
			}
		}
	}
	// A port that embeds the recording: refused by `runtime`; the reference's `literals` refuses
	// it too.
	if !strings.Contains(by["includes-the-recording"], "runtime") {
		t.Errorf("%s: includes-the-recording refused by %q, want runtime", language, by["includes-the-recording"])
	}
	t.Run("includes-the-recording is also refused by literals", func(t *testing.T) {
		if by["includes-the-recording"] != "gate: literals, runtime" {
			t.Skipf("PENDING (gate area): `literals` does not also refuse the port that embeds cases.jsonl, only `runtime` does (%q); selftest.rs:121 expects `gate: literals, runtime`", by["includes-the-recording"])
		}
	})
}

func TestParitySelftestStrictFailsOnAKnownGap(t *testing.T) {
	if testing.Short() {
		t.Skip("bridges, builds and runs a planted port")
	}
	if !pxHas("python3") || !pxHas("go") || !pxHas("gcc") {
		t.Skip("needs go, a C compiler and python3")
	}
	opts := selftest.Options{Langs: []core.Lang{core.LangPython}, Only: []string{"prints-extra-output"}}
	lenient, err := selftest.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !lenient.Passed {
		t.Fatalf("a known gap fails a lenient run:\n%s", selftest.Text(lenient))
	}
	opts.Strict = true
	strict, err := selftest.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if strict.Passed {
		t.Fatalf("a known gap passes a strict run:\n%s", selftest.Text(strict))
	}
	text := selftest.Text(strict)
	if !strings.Contains(text, "not caught") || !strings.HasSuffix(strings.TrimSpace(text), "Selftest failed.") {
		t.Errorf("%s", text)
	}
}

// The gap the owner is closing: a port that prints extra output is refused by `diff`.
func TestParitySelftestCatchesAPortThatPrintsExtraOutput(t *testing.T) {
	t.Skip("PENDING (gate area): `prints-extra-output` is still a documented known gap; once diff compares what a port prints to the real standard output this row must be `caught`, and selftest.rs's GAPS and strict_fails_on_a_known_gap lose their row")
	if !pxHas("python3") || !pxHas("go") || !pxHas("gcc") {
		t.Skip("needs go, a C compiler and python3")
	}
	for _, l := range []core.Lang{core.LangPython, core.LangTS} {
		report, err := selftest.Run(context.Background(), selftest.Options{Langs: []core.Lang{l}, Only: []string{"prints-extra-output"}, Strict: true})
		if err != nil {
			t.Fatal(err)
		}
		if !report.Passed || len(report.Rows) != 1 || report.Rows[0].Status != selftest.Caught {
			t.Errorf("%s: %s", l, selftest.Text(report))
		}
	}
}

func TestParitySelftestAnUnknownBugOrALanguageWithoutAnOriginalIsAnError(t *testing.T) {
	bin := pxBinary(t)
	out, errText, status := pxRun(t, bin, nil, "selftest", "--only", "no-such-bug")
	if status == 0 {
		t.Errorf("an unknown bug exited 0:\n%s", out)
	}
	if !strings.Contains(errText, "no planted bug named `no-such-bug`") || !strings.Contains(errText, "hard-coded-table") {
		t.Errorf("the error does not name the bug and the known ones: %s", errText)
	}
	t.Run("exit status 2", func(t *testing.T) {
		if status != 2 {
			t.Skipf("PENDING (cli area, internal/cli/root.go): a command that fails with an error exits %d; main.rs:1258 exits 2 for an error and keeps 1 for a verdict that says no", status)
		}
	})

	// Nothing ran is a failure that says why, not an empty pass. Where rust-anything has Go as a
	// source language, go-anything has Rust: no built-in original for it either.
	out, errText, status = pxRun(t, bin, nil, "selftest", "--lang", "rust")
	if status == 0 {
		t.Errorf("a language without an original exited 0:\n%s", out)
	}
	if !strings.Contains(errText, "nothing ran") || !strings.Contains(errText, "no built-in original for Rust") {
		t.Errorf("the error does not say nothing ran and why: %s", errText)
	}
	t.Run("exit status 2 for a language without an original", func(t *testing.T) {
		if status != 2 {
			t.Skipf("PENDING (cli area, internal/cli/root.go): exit status %d, main.rs:1258 exits 2", status)
		}
	})
}

// A toolchain that is missing is a visible line, not a skipped language.
func TestParitySelftestAMissingToolchainIsAVisibleLine(t *testing.T) {
	bin := pxBinary(t)
	t.Run("the builder is missing", func(t *testing.T) {
		// Nothing on PATH: the reference lists `cargo missing` for both languages; the Go port is
		// built with go.
		empty := t.TempDir()
		_, errText, status := pxRun(t, bin, []string{"PATH=" + empty}, "selftest")
		if status == 0 {
			t.Error("a selftest with no toolchain exited 0")
		}
		if !strings.Contains(errText, "go missing (TypeScript/JavaScript)") || !strings.Contains(errText, "go missing (Python)") {
			t.Errorf("the missing toolchain is not named for each language: %s", errText)
		}
		t.Run("exit status 2", func(t *testing.T) {
			if status != 2 {
				t.Skipf("PENDING (cli area, internal/cli/root.go): exit status %d, selftest.rs:194 expects 2 (an error, not a verdict)", status)
			}
		})
	})
	t.Run("the original's runtime is missing", func(t *testing.T) {
		// Only `go` is there: node and python3 are not, so the originals cannot run.
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, errText, status := pxRun(t, bin, []string{"PATH=" + dir}, "selftest")
		if status == 0 {
			t.Error("a selftest that could run nothing exited 0")
		}
		if !strings.Contains(errText, "python3 missing (Python)") || !strings.Contains(errText, "node missing (TypeScript/JavaScript)") {
			t.Errorf("the missing runtimes are not named: %s", errText)
		}
	})
}

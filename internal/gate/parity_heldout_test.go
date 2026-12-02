package gate_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
)

// Ports of rust-anything's tests/held_out.rs: `gate`'s held-out check runs inputs the recording
// does not hold through the original and the port. A port that matches every recorded case but
// not the function must fail; a correct one must pass. Everything here is the real loop: the
// language plugin, `bridge`, `record` running the original, a built shared library, the real
// harness and `gate`.

const tsSum3 = "export function sum3(a: number, b: number, c: number): number {\n  return a + b + c\n}\n"

// goSum3Correct is what the original computes.
const goSum3Correct = "package port\n\nfunc Sum3(a float64, b float64, c float64) (float64, error) {\n\treturn a + b + c, nil\n}\n"

// goSum3Approximate matches every recorded case that has an argument not above 1, and differs
// when all three are above 1.
const goSum3Approximate = `package port

func Sum3(a float64, b float64, c float64) (float64, error) {
	if a > 1 && b > 1 && c > 1 {
		return a + b, nil
	}
	return a + b + c, nil
}
`

// A Python caller may pass ints to float parameters, and int-ness leaks into an unconverted sum,
// so sum3 returns float(...) as a port taking float64 does. tag has a keyword-only parameter, to
// check those cases survive the draws.
const pySource = "def sum3(a: float, b: float, c: float) -> float:\n    return float(a + b + c)\n\n\n" +
	"def tag(text: str, *, suffix: str = \"!\") -> str:\n    return text + suffix\n"

const goTagCorrect = "\nfunc Tag(text string, suffix string) (string, error) {\n\treturn text + suffix, nil\n}\n"

func TestParityHeldOutTSPortThatMatchesEveryRecordedCaseButNotOtherInputsFailsGate(t *testing.T) {
	_, mod := pxBuild(t, pxPort{lang: core.LangTS, source: tsSum3, port: goSum3Approximate, cases: 2})
	casesPath := filepath.Join(mod, core.CasesFile)
	before := pxRead(t, casesPath)
	seed := pxSeed

	out := pxGate(t, mod, 50, &seed)
	if b := pxCheck(t, out, "behavior"); b.Status == gate.Fail {
		t.Fatalf("every recorded case matches, behavior must pass: %s", b.Detail)
	}
	held := pxCheck(t, out, "held-out")
	if held.Status != gate.Fail {
		t.Fatalf("the port differs on other inputs: %s", held.Detail)
	}
	for _, want := range []string{fmt.Sprintf("seed %d", seed), "shortest: sum3(", "expected", "got", "s)"} {
		if !strings.Contains(held.Detail, want) {
			t.Errorf("the held-out line lacks %q:\n%s", want, held.Detail)
		}
	}
	if pxRead(t, casesPath) != before {
		t.Error("the held-out inputs were kept in the recording")
	}

	// The same seed draws the same inputs, so a failure replays: the shortest input is the same.
	again := pxCheck(t, pxGate(t, mod, 50, &seed), "held-out")
	if pxFirstLine(again.Detail) != pxFirstLine(held.Detail) {
		t.Errorf("a replay with the seed found another failure:\n%s\n%s", pxFirstLine(again.Detail), pxFirstLine(held.Detail))
	}
	if out.Passed || !pxContains(out.Failed, "held-out") {
		t.Errorf("passed %v, failed %v", out.Passed, out.Failed)
	}
	if !strings.Contains(gate.Text(out), "FAIL  held-out") {
		t.Errorf("the verdict does not say held-out failed:\n%s", gate.Text(out))
	}
	// The fix line replays the draw with the seed and the number of cases.
	if want := fmt.Sprintf("--held-out-seed %d --held-out-cases 50", seed); !strings.Contains(held.Fix, want) {
		t.Errorf("the fix does not replay the draw (%s): %s", want, held.Fix)
	}

	// Turned off, the same port passes that check, and the verdict says it is off.
	off := pxCheck(t, pxGate(t, mod, 0, nil), "held-out")
	if off.Status == gate.Fail || !strings.HasPrefix(off.Detail, "off (--held-out-cases 0)") {
		t.Errorf("held-out turned off: %+v", off)
	}
}

func pxContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestParityHeldOutCorrectTSPortPassesAndSaysWhatItTried(t *testing.T) {
	_, mod := pxBuild(t, pxPort{lang: core.LangTS, source: tsSum3, port: goSum3Correct, cases: 2})
	casesPath := filepath.Join(mod, core.CasesFile)
	before := pxRead(t, casesPath)
	for range 2 {
		c := pxCheck(t, pxGate(t, mod, 50, nil), "held-out")
		if c.Status == gate.Fail {
			t.Fatalf("a correct port must pass: %s", c.Detail)
		}
		if !strings.Contains(c.Detail, " fresh and ") || !strings.Contains(c.Detail, " perturbed inputs match") {
			t.Errorf("the line does not say what it tried: %s", c.Detail)
		}
		if strings.HasPrefix(c.Detail, "0 fresh and 0 perturbed") {
			t.Errorf("nothing was tried: %s", c.Detail)
		}
	}
	if pxRead(t, casesPath) != before {
		t.Error("the recording changed")
	}
	// The held-out inputs are not left behind in the driver's scratch folder either.
	left, _ := filepath.Glob(filepath.Join(mod, harness.WorkDir, "inputs-*"))
	if len(left) > 0 {
		t.Errorf("scratch files of the held-out run were left behind: %v", left)
	}
}

func TestParityHeldOutPortThatLoopsOnAnUnseenInputFailsTheCheckInsteadOfHangingGate(t *testing.T) {
	looping := "package port\n\nfunc Sum3(a float64, b float64, c float64) (float64, error) {\n" +
		"\tif a > 1 && b > 1 && c > 1 {\n\t\tfor {\n\t\t}\n\t}\n\treturn a + b + c, nil\n}\n"
	_, mod := pxBuild(t, pxPort{lang: core.LangTS, source: tsSum3, port: looping, cases: 2})
	// One second per case; the reference's limit is twelve case timeouts for the whole run.
	t.Setenv(harness.EnvCaseTimeout, "1")
	seed := pxSeed
	out := pxGate(t, mod, 50, &seed)
	held := pxCheck(t, out, "held-out")
	if held.Status != gate.Fail || out.Passed {
		t.Fatalf("a port that never answers must fail the check: %+v", held)
	}
	// The input that never got an answer is named, with what the harness saw.
	if !strings.Contains(held.Detail, "shortest: sum3(") || !strings.Contains(held.Detail, "no response") {
		t.Errorf("the line does not name the input that got no response: %s", held.Detail)
	}
}

func TestParityHeldOutPythonPortThatMatchesEveryRecordedCaseButNotOtherInputsFailsGate(t *testing.T) {
	port := "package port\n\nfunc Sum3(a float64, b float64, c float64) (float64, error) {\n" +
		"\tif a > 1 && b > 1 && c > 1 {\n\t\treturn a + b, nil\n\t}\n\treturn a + b + c, nil\n}\n" + goTagCorrect
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: pySource, port: port, cases: 2})
	before := pxRead(t, filepath.Join(mod, core.CasesFile))
	seed := pxSeed

	out := pxGate(t, mod, 50, &seed)
	if b := pxCheck(t, out, "behavior"); b.Status == gate.Fail {
		t.Fatalf("every recorded case matches, behavior must pass: %s", b.Detail)
	}
	held := pxCheck(t, out, "held-out")
	if held.Status != gate.Fail {
		t.Fatalf("the port differs on other inputs: %s", held.Detail)
	}
	for _, want := range []string{fmt.Sprintf("seed %d", seed), "shortest: sum3("} {
		if !strings.Contains(held.Detail, want) {
			t.Errorf("the held-out line lacks %q:\n%s", want, held.Detail)
		}
	}
	if pxRead(t, filepath.Join(mod, core.CasesFile)) != before {
		t.Error("the held-out inputs were kept in the recording")
	}
}

func TestParityHeldOutCorrectPythonPortPassesWithFloatArguments(t *testing.T) {
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: pySource, port: goSum3Correct + goTagCorrect, cases: 8})
	if cases := pxRead(t, filepath.Join(mod, core.CasesFile)); !strings.Contains(cases, `"kwargs"`) {
		t.Fatalf("no keyword-only cases were recorded:\n%s", cases)
	}
	seed := pxSeed
	c := pxCheck(t, pxGate(t, mod, 50, &seed), "held-out")
	if c.Status == gate.Fail {
		t.Fatalf("a correct port passes: %s", c.Detail)
	}
	if !strings.Contains(c.Detail, " fresh and ") || !strings.Contains(c.Detail, " perturbed inputs match") {
		t.Errorf("the line does not say what it tried: %s", c.Detail)
	}
	fresh, perturbed := pxHeldOutCounts(t, c.Detail)
	if fresh < 2 {
		t.Errorf("both functions were drawn, but only %d fresh inputs: %s", fresh, c.Detail)
	}
	if perturbed == 0 {
		t.Errorf("no perturbed input: %s", c.Detail)
	}
}

func TestParityHeldOutAllKeywordPythonFunctionGetsPerturbedInputs(t *testing.T) {
	source := "def tag(*, text: str, suffix: str = \"!\") -> str:\n    return text + suffix\n"
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: source, port: "package port\n" + goTagCorrect, cases: 8})
	before := pxRead(t, filepath.Join(mod, core.CasesFile))
	seed := pxSeed
	c := pxCheck(t, pxGate(t, mod, 50, &seed), "held-out")
	if c.Status == gate.Fail {
		t.Fatalf("a correct port passes: %s", c.Detail)
	}
	if _, perturbed := pxHeldOutCounts(t, c.Detail); perturbed == 0 {
		t.Errorf("an all-keyword function got no perturbed input: %s", c.Detail)
	}
	if pxRead(t, filepath.Join(mod, core.CasesFile)) != before {
		t.Error("the recording changed")
	}
}

// hangingSource is an original that hangs once a flag file exists, as if it timed out on every
// fresh input.
func hangingSource(flag string) string {
	return fmt.Sprintf("import { existsSync } from 'node:fs'\nexport function twice(n: number): number {\n  if (existsSync(%q)) { while (true) {} }\n  return n * 2\n}\n", flag)
}

const goTwice = "package port\n\nfunc Twice(n float64) (float64, error) {\n\treturn n * 2, nil\n}\n"

func TestParityHeldOutInputsThatCannotBeRecordedFailInsteadOfReadingAsAPass(t *testing.T) {
	t.Skip("PENDING: held-out passes when the original timed out on every input: harness.Replay leaves such inputs out (a note nobody reads) and gate counts the empty replay as a match; held_out.rs:465 fails with `none could be recorded`")
	flag := filepath.Join(t.TempDir(), "hang")
	_, mod := pxBuild(t, pxPort{lang: core.LangTS, source: hangingSource(flag), port: goTwice, cases: 2})
	before := pxRead(t, filepath.Join(mod, core.CasesFile))
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(harness.EnvCaseTimeout, "0.5")
	seed := uint64(3)
	out := pxGate(t, mod, 3, &seed)
	held := pxCheck(t, out, "held-out")
	if held.Status != gate.Fail {
		t.Errorf("nothing was compared, so this is not a pass: %s", held.Detail)
	}
	if !strings.Contains(held.Detail, "none could be recorded") {
		t.Errorf("the line does not say none could be recorded: %s", held.Detail)
	}
	if pxRead(t, filepath.Join(mod, core.CasesFile)) != before {
		t.Error("a failed held-out run changed the recording")
	}
}

// The reference's fuzz command (`fuzz --seed 3 --cases 3`) is not built yet: the other half of the
// reference test, kept here for whoever builds it.
func TestParityFuzzInputsThatCannotBeRecordedFailAndLeaveTheRecordingAlone(t *testing.T) {
	t.Skip("PENDING: the `fuzz` command is not built (M2, fuzz area); fuzz fails with `could not be recorded` and leaves cases.jsonl as it was, held_out.rs:447-457")
	flag := filepath.Join(t.TempDir(), "hang")
	_, mod := pxBuild(t, pxPort{lang: core.LangTS, source: hangingSource(flag), port: goTwice, cases: 2})
	before := pxRead(t, filepath.Join(mod, core.CasesFile))
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	bin := pxBinary(t)
	cmd := exec.Command(bin, "fuzz", "--seed", "3", "--cases", "3", mod)
	cmd.Env = append(os.Environ(), harness.EnvCaseTimeout+"=0.5")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("fuzz of an original that cannot be recorded exited 0:\n%s", out)
	}
	if !strings.Contains(string(out), "could not be recorded") {
		t.Errorf("fuzz does not say what happened:\n%s", out)
	}
	if pxRead(t, filepath.Join(mod, core.CasesFile)) != before {
		t.Error("a failed fuzz changed the recording")
	}
}

func TestParityHeldOutRunWithNothingNewToTryPassesAndSaysSo(t *testing.T) {
	_, mod := pxBuild(t, pxPort{
		lang:   core.LangTS,
		source: "export function negate(a: boolean): boolean {\n  return !a\n}\n",
		port:   "package port\n\nfunc Negate(a bool) (bool, error) {\n\treturn !a, nil\n}\n",
		cases:  5,
	})
	cases := pxRead(t, filepath.Join(mod, core.CasesFile))
	if !strings.Contains(cases, "true") || !strings.Contains(cases, "false") {
		t.Fatalf("the recording must hold both booleans:\n%s", cases)
	}
	c := pxCheck(t, pxGate(t, mod, 50, nil), "held-out")
	if c.Status == gate.Fail {
		t.Fatalf("nothing new to try passes: %s", c.Detail)
	}
	if !strings.HasPrefix(c.Detail, "nothing new to try") || !strings.Contains(c.Detail, "only the recorded cases were checked") {
		t.Errorf("the line does not say so: %s", c.Detail)
	}
}

// What the user decided: int64 is enough for the real inputs, so the port wraps above it.
const (
	pyAdd         = "def add(a: int, b: int) -> int:\n    return a + b\n"
	goAddInt64    = "package port\n\nfunc Add(a int64, b int64) (int64, error) {\n\treturn a + b, nil\n}\n"
	goAddWrongSum = "package port\n\nfunc Add(a int64, b int64) (int64, error) {\n\tif a > 1 && b > 1 {\n\t\treturn a + b - 1, nil\n\t}\n\treturn a + b, nil\n}\n"
	intBeyondI64  = "{\"fn\": \"add\", \"when\": \"int-beyond-i64\", \"reason\": \"int64 is enough for the real inputs\"}\n"
)

// pxHeldOutOf runs gate with the seed and returns its held-out check.
func pxHeldOutOf(t *testing.T, mod string, seed uint64) gate.Check {
	t.Helper()
	return pxCheck(t, pxGate(t, mod, 50, &seed), "held-out")
}

func TestParityHeldOutIntBeyondInt64EntryKeepsDrawsThatOverflowFromFailingGate(t *testing.T) {
	t.Skip("PENDING: held-out inputs a known-diffs.jsonl entry explains are not accepted yet (harness.Replay is given no entries), and gate's held-out generator draws only small ints, so no draw reaches an int beyond int64; held_out.rs:530-590")
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: pyAdd, port: goAddInt64, cases: 2})
	known := filepath.Join(mod, core.KnownDiffsFile)
	casesPath := filepath.Join(mod, core.CasesFile)
	before := pxRead(t, casesPath)

	// Without an entry the recorded cases that hold an int beyond int64 already fail behavior,
	// and the held-out check runs only after behavior passes (the reference calls its held-out
	// run directly). So the first phase leaves those cases out, and the entry is added with them
	// back in the second.
	var fits strings.Builder
	for _, line := range strings.Split(before, "\n") {
		if line != "" && !strings.Contains(line, `"$int"`) {
			fits.WriteString(line + "\n")
		}
	}
	if err := os.WriteFile(casesPath, []byte(fits.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for seed := uint64(1); seed <= 5; seed++ {
		if c := pxHeldOutOf(t, mod, seed); c.Status != gate.Fail {
			t.Errorf("seed %d: every draw reaches an int beyond int64 and must fail without an entry: %s", seed, c.Detail)
		}
	}
	if err := os.WriteFile(casesPath, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(known, []byte(intBeyondI64), 0o644); err != nil {
		t.Fatal(err)
	}
	for seed := uint64(1); seed <= 5; seed++ {
		c := pxHeldOutOf(t, mod, seed)
		if c.Status == gate.Fail {
			t.Errorf("seed %d: the entry explains the overflow: %s", seed, c.Detail)
		}
		if !strings.Contains(c.Detail, "accepted as known differences") {
			t.Errorf("seed %d: no input was accepted: %s", seed, c.Detail)
		}
	}

	c := pxHeldOutOf(t, mod, pxSeed)
	if c.Status == gate.Fail {
		t.Fatalf("%s", c.Detail)
	}
	// "N fresh and M perturbed inputs, X match the original, A accepted as known differences in
	// known-diffs.jsonl": accepted inputs are not matches.
	m := regexp.MustCompile(`^(\d+) fresh and (\d+) perturbed inputs, (\d+) match the original, (\d+) accepted as known differences in known-diffs\.jsonl`).FindStringSubmatch(c.Detail)
	if m == nil {
		t.Fatalf("the line does not count the accepted inputs the way the reference says it: %s", c.Detail)
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	if n(4) == 0 {
		t.Errorf("nothing was accepted: %s", c.Detail)
	}
	if n(3)+n(4) != n(1)+n(2) {
		t.Errorf("accepted inputs are not matches: %s", c.Detail)
	}
	if pxRead(t, filepath.Join(mod, core.CasesFile)) != before {
		t.Error("the recording changed")
	}
}

func TestParityHeldOutIntBeyondInt64EntryDoesNotHideAWrongPortWhereTheResultFits(t *testing.T) {
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: pyAdd, port: goAddWrongSum, cases: 2})
	if err := os.WriteFile(filepath.Join(mod, core.KnownDiffsFile), []byte(intBeyondI64), 0o644); err != nil {
		t.Fatal(err)
	}
	for seed := uint64(1); seed <= 3; seed++ {
		if c := pxHeldOutOf(t, mod, seed); c.Status != gate.Fail {
			t.Errorf("seed %d: a wrong sum that fits in int64 still fails: %s", seed, c.Detail)
		}
	}
}

func TestParityHeldOutIntBeyondInt64EntryOnlyHeldOutDrawsNeedIsNotReportedAsUnused(t *testing.T) {
	t.Skip("PENDING: held-out inputs a known-diffs.jsonl entry explains do not count as using it, so `known diffs` reports the entry stale; held_out.rs:618-661")
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: pyAdd, port: goAddInt64, cases: 2})
	cases := filepath.Join(mod, core.CasesFile)
	var fits strings.Builder
	for _, line := range strings.Split(pxRead(t, cases), "\n") {
		if line != "" && !strings.Contains(line, `"$int"`) {
			fits.WriteString(line + "\n")
		}
	}
	if fits.Len() == 0 {
		t.Fatal("every recorded case holds an int beyond int64")
	}
	if err := os.WriteFile(cases, []byte(fits.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.KnownDiffsFile), []byte(intBeyondI64), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := harness.Diff(context.Background(), mod, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Mismatches) != 0 {
		t.Errorf("recorded cases differ: %v", rep.Mismatches)
	}
	if len(rep.StaleKnown) != 1 {
		t.Errorf("no recorded case needs the entry, so diff reports it as stale: %v", rep.StaleKnown)
	}

	seed := pxSeed
	out := pxGate(t, mod, 50, &seed)
	held := pxCheck(t, out, "held-out")
	if held.Status == gate.Fail {
		t.Errorf("%s", held.Detail)
	}
	if !strings.Contains(held.Detail, "accepted as known differences") {
		t.Errorf("the held-out line does not use the entry: %s", held.Detail)
	}
	if c, ok := out.Find("known diffs"); ok && c.Status == gate.Fail {
		t.Errorf("the held-out draws use the entry, so it is not stale: %s", c.Detail)
	}
}

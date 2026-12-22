package gate_test

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/cli"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// Parity with the tests of rust-anything's tolerance.rs. The float comparison is
// internal/mismatch (Same, CheckTolerance, LargeTolerance); where the reference's `apply` turns a
// diff's mismatches into passes, Go's harness decides per case with mismatch.Same, so that part is
// tested through the real harness. `line_close` (a tolerance on printed lines) is used only by the
// reference's `app` replay: M4.

func parityJSON(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return v
}

// tolerance.rs `tolerance_is_checked`.
func TestParityToleranceIsChecked(t *testing.T) {
	if err := mismatch.CheckTolerance(1e-9); err != nil {
		t.Errorf("1e-9: %v", err)
	}
	if err := mismatch.CheckTolerance(0); err != nil {
		t.Errorf("0: %v", err)
	}
	for _, bad := range []float64{-1, math.NaN(), 1, math.Inf(1)} {
		if mismatch.CheckTolerance(bad) == nil {
			t.Errorf("a tolerance of %v was accepted", bad)
		}
	}
}

// tolerance.rs `json_numbers_within_tolerance`: numbers within the tolerance, everything else
// equal; 3 against 3.0 is formatting, not rounding.
func TestParityJSONNumbersWithinTolerance(t *testing.T) {
	o := mismatch.Options{FloatTolerance: 1e-9, IgnoreKeyOrder: true}
	for _, c := range []struct {
		expected, actual string
		same             bool
		why              string
	}{
		{`0.30000000000000004`, `0.3`, true, "rounding"},
		{`{"x":[1.0000000001,2],"n":"a"}`, `{"n":"a","x":[1.0,2]}`, true, "nested, in another key order"},
		{`0.31`, `0.3`, false, "a real difference"},
		{`1000000000001`, `1000000000000`, false, "integers are exact"},
		// Python keeps an int and a float of one value apart on the wire (`3` and {"$float":"3.0"}).
		{`3`, `{"$float":"3.0"}`, false, "formatting, not rounding"},
		{`"0.3"`, `"0.30000000000000004"`, false, "strings are exact"},
		{`[1.0]`, `[1.0, 2.0]`, false, "structure"},
		{`1e300`, `1.0000000000001e300`, true, "relative to the larger magnitude"},
	} {
		if got := mismatch.Same(parityJSON(t, c.expected), parityJSON(t, c.actual), o); got != c.same {
			t.Errorf("Same(%s, %s) = %v, want %v (%s)", c.expected, c.actual, got, c.same, c.why)
		}
	}
}

// tolerance.rs `values_close_with_order`: "every number differs by at most `tolerance` times the
// larger magnitude". The Python driver writes a float with an integral value, and every float
// from 2^53 up, as {"$float": "<repr>"} (docs/wire.md), so the numbers of a recording are not all
// JSON numbers. The reference's wire has no such marker. Found by the real-harness test below
// when it was first given float inputs: 2^53 (expected {"$float":"2702159776422298.0"}, the port
// 2702159776422297.5) and MaxFloat64 (a marker on both sides) failed under 1e-9.
func TestParityAToleranceAlsoForgivesFloatsWrittenAsMarkers(t *testing.T) {
	o := mismatch.Options{FloatTolerance: 1e-9}
	for _, c := range []struct{ expected, actual string }{
		{`{"$float":"3.0"}`, `3.0000000000000004`},
		{`{"$float":"2702159776422298.0"}`, `2702159776422297.5`},
		{`{"$float":"5.393079404586948e+307"}`, `{"$float":"5.393079404586947e+307"}`},
	} {
		if !mismatch.Same(parityJSON(t, c.expected), parityJSON(t, c.actual), o) {
			t.Errorf("--float-tolerance 1e-9 does not forgive %s against %s; the reference compares every f64 (tolerance.rs:53-64)", c.expected, c.actual)
		}
	}
}

// tolerance.rs `a_large_tolerance_needs_to_be_asked_for`: a tolerance above mismatch.LargeTolerance
// (1e-6) forgives differences that are not rounding, so it must be asked for by name; the range
// check still comes first, with its own message. Asked through `record`'s and `diff`'s own entry
// points, which is where the reference's `check_bounded` is called. A real case count is given:
// the reference refuses `--count 0` before it checks the tolerance (main.rs:1380-1387).
func TestParityALargeToleranceNeedsToBeAskedFor(t *testing.T) {
	if mismatch.LargeTolerance != 1e-6 {
		t.Errorf("the largest tolerance that needs no permission is %v, the reference's is 1e-6", mismatch.LargeTolerance)
	}
	for _, ok := range []float64{1e-9, 1e-6} {
		if err := mismatch.CheckTolerance(ok); err != nil || ok > mismatch.LargeTolerance {
			t.Errorf("%v must need no permission: %v", ok, err)
		}
	}
	err := mismatch.CheckTolerance(2.0)
	if err == nil || !strings.Contains(err.Error(), "at least 0 and below 1") {
		t.Errorf("out of range: %v", err)
	}

	mod := filepath.Join(parityFixtureCopy(t), "go", "textkit-go")
	half, two := 0.5, 2.0
	_, err = harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 1, FloatTolerance: &half})
	if err == nil || !strings.Contains(err.Error(), "--allow-large-tolerance") {
		t.Errorf("record --float-tolerance 0.5: %v", err)
	}
	_, err = harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 1, FloatTolerance: &two, AllowLargeTolerance: true})
	if err == nil || !strings.Contains(err.Error(), "at least 0 and below 1") {
		t.Errorf("record --float-tolerance 2 --allow-large-tolerance: %v", err)
	}

	root := cli.NewRoot()
	root.SetArgs([]string{"diff", mod, "--float-tolerance", "0.5"})
	root.SetOut(&strings.Builder{})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "--allow-large-tolerance") {
		t.Errorf("diff --float-tolerance 0.5: %v", err)
	}
}

func parityFixtureCopy(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	copyRepo(t, "../../testdata/fixtures/gate/repo", repo)
	return repo
}

// tolerance.rs `mismatches_within_tolerance_count_as_passed`, first as the decision it makes for
// each mismatch of the reference's example.
func TestParityMismatchesWithinToleranceAreForgivenOneByOne(t *testing.T) {
	o := mismatch.Options{FloatTolerance: 1e-9, IgnoreKeyOrder: true}
	forgiven := 0
	for _, m := range []struct {
		expected, actual string
		forgiven         bool
	}{
		{`0.1`, `0.10000000000000002`, true},
		{`{"x":1.5}`, `{"x":1.5000000000000002}`, true},
		{`0.1`, `0.2`, false},
	} {
		got := mismatch.Same(parityJSON(t, m.expected), parityJSON(t, m.actual), o)
		if got != m.forgiven {
			t.Errorf("Same(%s, %s) = %v", m.expected, m.actual, got)
		}
		if got {
			forgiven++
		}
	}
	if forgiven != 2 {
		t.Errorf("%d of 3 mismatches forgiven, want 2 (the reference ends with 3 of 4 cases passed and 1 failed)", forgiven)
	}
}

// The input is an int so that no generated input makes the result an integral or huge float,
// which the Python driver writes as a {"$float"} marker (see
// TestParityAToleranceAlsoForgivesFloatsWrittenAsMarkers).
const parityScaleOriginal = `def scale(n: int) -> float:
    return (n % 7) * 0.1 * 3
`

// A port of the right formula spelled in another order: its floats differ from the original's in
// the last place. A wrong one differs by far more.
const (
	parityScaleRounding = "package port\n\n// Scale is (n mod 7) * 0.3: the original multiplies by 0.1 and then by 3.\nfunc Scale(n int64) (float64, error) {\n\treturn float64(((n%7)+7)%7) * 0.3, nil\n}\n"
	parityScaleWrong    = "package port\n\n// Scale is wrong by a tenth.\nfunc Scale(n int64) (float64, error) {\n\treturn float64(((n%7)+7)%7) * 0.33, nil\n}\n"
)

// tolerance.rs `mismatches_within_tolerance_count_as_passed`, end to end with the real bridge and
// harness: rounding differences fail an exact diff, pass under --float-tolerance 1e-9, and a real
// difference still fails under it.
func TestParityMismatchesWithinToleranceCountAsPassedWithTheRealHarness(t *testing.T) {
	for _, tool := range []string{"go", "python3", "gcc"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	repo := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scale.py", parityScaleOriginal)
	write("pyproject.toml", "[project]\nname = \"scale\"\nversion = \"0.1.0\"\n")
	plugin, err := core.PluginFor(core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(repo, "scale.py")
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "scale.py", Lang: core.LangPython}, ux)
	if err != nil {
		t.Fatal(err)
	}
	mod := out.ModuleDir
	stubs, _ := os.ReadFile(filepath.Join(mod, core.PortFile))
	if !strings.Contains(string(stubs), "func Scale(n int64) (float64, error)") {
		t.Fatalf("bridge wrote other stubs than the test's port is for:\n%s", stubs)
	}
	ctx := context.Background()
	if _, err := harness.Record(ctx, mod, harness.RecordOptions{Cases: 20}); err != nil {
		t.Fatalf("record: %v", err)
	}
	acceptWideInts(t, mod, "scale")
	diff := func(port string, tol *float64) *harness.Outcome {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(port), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := (harness.Harness{}).Build(ctx, mod); err != nil {
			t.Fatalf("build: %v", err)
		}
		d, err := harness.Diff(ctx, mod, core.DiffOptions{FloatTolerance: tol})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	tol := 1e-9
	if d := diff(parityScaleRounding, nil); d.Failed == 0 {
		t.Fatalf("the rounding port matched exactly: %d of %d (the test needs inputs where the last place differs)", d.Passed, d.Total)
	}
	if d := diff(parityScaleRounding, &tol); d.Failed != 0 || d.Passed != d.Total || len(d.Mismatches) != 0 {
		t.Errorf("under 1e-9 the rounding differences must pass: %d of %d, %d mismatches: %+v", d.Passed, d.Total, len(d.Mismatches), d.Mismatches)
	}
	if d := diff(parityScaleWrong, &tol); d.Failed == 0 {
		t.Errorf("a port wrong by a tenth passed under 1e-9: %d of %d", d.Passed, d.Total)
	}
}

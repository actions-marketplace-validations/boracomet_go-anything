package harness

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// The demos are real ports with real recordings: the coverage the harness measures on their
// originals is checked against what the recording must have run.
func TestCoverageOfThePythonDemo(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	mod := "../../demo/py-textkit/go/textkit-go"
	orig, _ := filepath.Abs("../../demo/py-textkit/textkit.py")
	cov, err := Coverage(context.Background(), mod, []string{orig}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cov == nil {
		t.Fatal("no coverage measured")
	}
	wantCoverage(t, cov, "textkit.py", 59)
}

func TestCoverageOfTheTypeScriptDemo(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	mod := "../../demo/ts-textkit/go/textkit-go"
	orig, _ := filepath.Abs("../../demo/ts-textkit/textkit.ts")
	cov, err := Coverage(context.Background(), mod, []string{orig}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cov == nil {
		t.Fatal("no coverage measured")
	}
	wantCoverage(t, cov, "textkit.ts", 53)
}

// wantCoverage: the demo's recording (2,000 and more cases) runs every line that holds code.
func wantCoverage(t *testing.T, cov *core.Coverage, file string, lines int) {
	t.Helper()
	if len(cov.Files) != 1 || cov.Files[0].File != file || cov.Lines != lines || cov.Reached != lines || cov.Files[0].Missed != "" {
		t.Errorf("coverage: %+v, want all %d lines of %s", cov, lines, file)
	}
}

func TestSpansWritesRanges(t *testing.T) {
	if got := core.Spans([]int{9, 3, 7, 8, 12, 13, 14}); got != "3, 7-9, 12-14" {
		t.Errorf("Spans = %q", got)
	}
	if core.Spans(nil) != "" {
		t.Error("no lines, no spans")
	}
}

// A run that only stripped types and met an enum is run again transformed.
func TestNeedsTransformReadsNodesStripOnlyError(t *testing.T) {
	enum, _ := jsonv.Parse([]byte(`{"error":"TypeScript enum is not supported in strip-only mode","error_type":"SyntaxError"}`))
	other, _ := jsonv.Parse([]byte(`{"error":"boom","error_type":"Error"}`))
	if !needsTransform([]outcome{{Result: other}, {Result: enum}}) {
		t.Error("an enum the run could not strip needs the transform")
	}
	if needsTransform([]outcome{{Result: other}, {Left: "timed out"}}) {
		t.Error("an ordinary error does not")
	}
}

// Under the line tracer the driver answers every case in one process, as it does without it. The
// tracer's wrapper once refused the driver's size limit: each case then ended the driver, and
// coverage of a long recording took one process per case.
func TestPythonCoverageAnswersEveryCaseInOneRun(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	mod, err := filepath.Abs("../../demo/py-textkit/go/textkit-go")
	if err != nil {
		t.Fatal(err)
	}
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	cases, err := core.ReadCases(mod)
	if err != nil {
		t.Fatal(err)
	}
	var inputs []recording.Input
	for _, c := range cases[:40] {
		inputs = append(inputs, recording.Input{Fn: c.Fn, Args: c.Args, Kwargs: c.Kwargs})
	}
	dir := t.TempDir()
	orig, _ := filepath.Abs("../../demo/py-textkit/textkit.py")
	x, err := pythonDriver{}.CoverageRun(t.TempDir(), dir, []string{orig})
	if err != nil {
		t.Fatal(err)
	}
	outs, err := runSide(withExtras(context.Background(), x), mod, m, original, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range outs {
		if o.Left != "" {
			t.Fatalf("case %d has no answer: %s", i, o.Left)
		}
	}
	if reports, _ := filepath.Glob(filepath.Join(dir, "python-*.json")); len(reports) != 1 {
		t.Errorf("%d processes measured 40 cases, want 1", len(reports))
	}
}

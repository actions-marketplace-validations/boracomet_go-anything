package harness_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

func sweepUnit(t *testing.T) string {
	t.Helper()
	root := pnatTSProject(t, "sweep-unit", "scale.ts",
		"export function weigh(text: string, k: number): number {\n  return text.length * k;\n}\n")
	dir := pnatBridge(t, root, "src/scale.ts", bridge.Options{Batch: []string{"weigh:text"}})
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, fmt.Sprintf(`{"fn":"weigh","args":["%s",3]}`, strings.Repeat("ab", i+1)))
	}
	pnatRecord(t, dir, 0, pnatInputs(t, dir, strings.Join(lines, "\n")+"\n"))
	return dir
}

// `bench --baseline` times the original alone: no port is built, one row per function.
func TestBaselineTimesTheOriginalWithoutAPort(t *testing.T) {
	need(t, "node", "go")
	dir := sweepUnit(t)
	rows, err := harness.Baseline(context.Background(), dir, core.BenchOptions{MinMs: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Fn != "weigh" || rows[0].Cases != 12 || rows[0].OriginalNs <= 0 {
		t.Fatalf("%+v", rows)
	}
	text := strings.Join(harness.BaselineLines(rows, dir), "\n")
	if !strings.Contains(text, "orig ns/call") || !strings.Contains(text, "Baseline: the original alone") {
		t.Error(text)
	}
}

// `bench --batch-sweep` times the original's loop against the batch class over sizes.
func TestBatchSweepFindsTheSizesTheBatchWinsAt(t *testing.T) {
	need(t, "node", "go")
	dir := sweepUnit(t)
	pnatFill(t, dir, map[string]string{"weigh": "return float64(len(text)) * k, nil"})
	mustBuild(t, dir)
	res, err := harness.BatchSweep(context.Background(), dir, "weigh", "1,4,500", core.BenchOptions{MinMs: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 3 || res.Rows[0].Size != 1 || res.Rows[2].Size != 500 || res.Items != 12 {
		t.Fatalf("%+v", res)
	}
	for _, r := range res.Rows {
		if len(r.OriginalNs) != harness.SweepTrials || len(r.BatchNs) != harness.SweepTrials || r.OriginalNs[0] <= 0 || r.BatchNs[0] <= 0 {
			t.Errorf("%+v", r)
		}
	}
	if text := strings.Join(harness.SweepLines(res), "\n"); !strings.Contains(text, "size") || !strings.Contains(text, "weigh over WeighBatch") {
		t.Error(text)
	}
	if _, err := harness.BatchSweep(context.Background(), dir, "nope", "", core.BenchOptions{MinMs: 20}); err == nil || !strings.Contains(err.Error(), "has no batch") {
		t.Errorf("unknown function: %v", err)
	}
	if _, err := harness.BatchSweep(context.Background(), dir, "weigh", "1,x", core.BenchOptions{MinMs: 20}); err == nil || !strings.Contains(err.Error(), "--batch-sizes") {
		t.Errorf("bad sizes: %v", err)
	}
}

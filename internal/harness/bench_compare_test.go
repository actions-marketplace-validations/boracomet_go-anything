package harness

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func f64(v float64) *float64 { return &v }

func TestSavedBenchRowRoundTripsLiveBenchRow(t *testing.T) {
	live := []core.BenchRow{
		{Fn: "parse", Cases: 4, OriginalNs: 20.0, GoNs: 5.0, Speedup: 4.0},
	}
	raw, err := json.Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseBenchReport(raw)
	if err != nil {
		t.Fatalf("ParseBenchReport failed: %v", err)
	}
	row := parsed["parse"]
	if row.Cases != 4 || *row.OriginalNs != 20.0 || *row.GoNs != 5.0 || *row.Speedup != 4.0 || row.Failing {
		t.Fatalf("unexpected row: %+v", row)
	}
}

func TestCompareBenchCatchesRegressionEvenWhenSpeedupIsFlat(t *testing.T) {
	// Both sides doubled, so speedup stays 2.0x — comparing Go time directly catches the +100% slowdown.
	before := map[string]SavedBenchRow{
		"parse": {Fn: "parse", Cases: 5, OriginalNs: f64(20.0), GoNs: f64(10.0), Speedup: f64(2.0)},
	}
	after := map[string]SavedBenchRow{
		"parse": {Fn: "parse", Cases: 5, OriginalNs: f64(40.0), GoNs: f64(20.0), Speedup: f64(2.0)},
	}
	got := CompareBench(before, after)
	if len(got) != 1 || got[0].Status != "compared" || got[0].ChangePct == nil {
		t.Fatalf("unexpected result: %+v", got)
	}
	if math.Abs(*got[0].ChangePct-100.0) > 1e-9 {
		t.Fatalf("want +100%%, got %v", *got[0].ChangePct)
	}
	line := got[0].Line()
	if !strings.Contains(line, "+100.0% Go time") {
		t.Fatalf("unexpected line: %s", line)
	}
}

func TestCompareBenchStatusesAndInvalidTimings(t *testing.T) {
	row := func(cases int, orig, goNs float64, failing bool) SavedBenchRow {
		return SavedBenchRow{
			Fn:         "f",
			Cases:      cases,
			OriginalNs: f64(orig),
			GoNs:       f64(goNs),
			Speedup:    f64(1.0),
			Failing:    failing,
		}
	}
	tests := []struct {
		name   string
		before *SavedBenchRow
		after  *SavedBenchRow
		want   string
	}{
		{"added", nil, &SavedBenchRow{Fn: "f", Cases: 2, OriginalNs: f64(10), GoNs: f64(5), Speedup: f64(2)}, "added"},
		{"removed", &SavedBenchRow{Fn: "f", Cases: 2, OriginalNs: f64(10), GoNs: f64(5), Speedup: f64(2)}, nil, "removed"},
		{"failing before", ptrRow(row(2, 10, 5, true)), ptrRow(row(2, 10, 4, false)), "failing"},
		{"failing after", ptrRow(row(2, 10, 5, false)), ptrRow(row(2, 10, 4, true)), "failing"},
		{"cases changed", ptrRow(row(1, 10, 5, false)), ptrRow(row(2, 10, 4, false)), "cases_changed"},
		{"no cases", ptrRow(row(0, 10, 5, false)), ptrRow(row(0, 10, 4, false)), "no_cases"},
		{"zero orig", ptrRow(row(2, 0, 5, false)), ptrRow(row(2, 10, 4, false)), "invalid_time"},
		{"negative orig", ptrRow(row(2, -1, 5, false)), ptrRow(row(2, 10, 4, false)), "invalid_time"},
		{"zero go", ptrRow(row(2, 10, 0, false)), ptrRow(row(2, 10, 4, false)), "invalid_time"},
		{"negative go", ptrRow(row(2, 10, 5, false)), ptrRow(row(2, 10, -1, false)), "invalid_time"},
		{"overflow pct", ptrRow(row(2, 10, math.SmallestNonzeroFloat64, false)), ptrRow(row(2, 10, 100, false)), "invalid_time"},
		{"null speedup", &SavedBenchRow{Fn: "f", Cases: 2, OriginalNs: f64(10), GoNs: f64(5), Speedup: nil}, ptrRow(row(2, 10, 4, false)), "invalid_time"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := map[string]SavedBenchRow{}
			a := map[string]SavedBenchRow{}
			if tc.before != nil {
				b["f"] = *tc.before
			}
			if tc.after != nil {
				a["f"] = *tc.after
			}
			got := CompareBench(b, a)
			if len(got) != 1 || got[0].Status != tc.want || got[0].ChangePct != nil {
				t.Fatalf("got %+v, want status=%q change_pct=nil", got, tc.want)
			}
		})
	}
}

func TestParseBenchReportRejectsMalformedAndDuplicateInputs(t *testing.T) {
	bad := []string{
		`{}`,
		`[{"fn": "", "cases": 1, "original_ns": 1, "go_ns": 1, "speedup": 1}]`,
		`[{"fn": "a", "cases": 1, "original_ns": 1, "go_ns": 1}]`, // missing speedup
		`[{"fn": "a", "cases": 1, "original_ns": 1, "go_ns": 1, "speedup": 1}, {"fn": "a", "cases": 1, "original_ns": 1, "go_ns": 1, "speedup": 1}]`,
	}
	for _, input := range bad {
		if _, err := ParseBenchReport([]byte(input)); err == nil {
			t.Errorf("expected error for %s", input)
		}
	}
}

func ptrRow(r SavedBenchRow) *SavedBenchRow { return &r }

// Offline comparison of two saved `bench --json` reports, ported from rust-anything's
// src/bench_compare.rs (MIT) and adapted to go-anything's BenchRow (`go_ns`).
// Compares the Go port and original independently: speedup can stay flat when both slow down.
package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// SavedBenchRow is one row read from a saved `bench --json` file. Nullable float fields preserve
// JSON nulls from non-finite timings while key-presence checks distinguish real bench rows from
// truncated or unrelated JSON.
type SavedBenchRow struct {
	Fn         string   `json:"fn"`
	Cases      int      `json:"cases"`
	OriginalNs *float64 `json:"original_ns"`
	GoNs       *float64 `json:"go_ns"`
	Speedup    *float64 `json:"speedup"`
	Failing    bool     `json:"failing,omitempty"`
}

func (r *SavedBenchRow) measured() (float64, bool) {
	if r == nil || r.OriginalNs == nil || r.GoNs == nil || r.Speedup == nil {
		return 0, false
	}
	orig, goNs, sp := *r.OriginalNs, *r.GoNs, *r.Speedup
	if math.IsNaN(orig) || math.IsInf(orig, 0) || orig <= 0 {
		return 0, false
	}
	if math.IsNaN(sp) || math.IsInf(sp, 0) {
		return 0, false
	}
	if math.IsNaN(goNs) || math.IsInf(goNs, 0) || goNs <= 0 {
		return 0, false
	}
	return goNs, true
}

// BenchComparison is the per-function comparison between two saved bench reports.
type BenchComparison struct {
	Fn        string         `json:"fn"`
	Status    string         `json:"status"`
	Before    *SavedBenchRow `json:"before"`
	After     *SavedBenchRow `json:"after"`
	ChangePct *float64       `json:"change_pct,omitempty"`
}

// LoadBenchReport reads a saved `bench --json` array from path, indexed by function name.
func LoadBenchReport(path string) (map[string]SavedBenchRow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	rows, err := ParseBenchReport(data)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return rows, nil
}

// ParseBenchReport parses and validates the JSON array emitted by `bench --json`.
func ParseBenchReport(data []byte) (map[string]SavedBenchRow, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, errors.New("expected the array from bench --json")
	}
	var rawRows []json.RawMessage
	if err := json.Unmarshal(trimmed, &rawRows); err != nil {
		return nil, fmt.Errorf("expected the array from bench --json: %w", err)
	}
	byName := make(map[string]SavedBenchRow, len(rawRows))
	for _, raw := range rawRows {
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(raw, &keys); err != nil {
			return nil, fmt.Errorf("expected the array from bench --json: %w", err)
		}
		for _, req := range []string{"fn", "cases", "original_ns", "go_ns", "speedup"} {
			if _, ok := keys[req]; !ok {
				return nil, fmt.Errorf("expected the array from bench --json: missing %q", req)
			}
		}
		var row SavedBenchRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, fmt.Errorf("expected the array from bench --json: %w", err)
		}
		if strings.TrimSpace(row.Fn) == "" {
			return nil, errors.New("missing function name")
		}
		if row.Cases < 0 {
			return nil, fmt.Errorf("negative case count for %q", row.Fn)
		}
		if _, dup := byName[row.Fn]; dup {
			return nil, fmt.Errorf("duplicate function %q", row.Fn)
		}
		byName[row.Fn] = row
	}
	return byName, nil
}

// CompareBench compares two loaded bench reports by function name in sorted order.
func CompareBench(before, after map[string]SavedBenchRow) []BenchComparison {
	nameSet := make(map[string]struct{}, len(before)+len(after))
	for k := range before {
		nameSet[k] = struct{}{}
	}
	for k := range after {
		nameSet[k] = struct{}{}
	}
	names := make([]string, 0, len(nameSet))
	for k := range nameSet {
		names = append(names, k)
	}
	sort.Strings(names)

	out := make([]BenchComparison, 0, len(names))
	for _, name := range names {
		var bPtr, aPtr *SavedBenchRow
		if r, ok := before[name]; ok {
			rc := r
			bPtr = &rc
		}
		if r, ok := after[name]; ok {
			rc := r
			aPtr = &rc
		}
		status, changePct := classifyBenchPair(bPtr, aPtr)
		out = append(out, BenchComparison{
			Fn:        name,
			Status:    status,
			Before:    bPtr,
			After:     aPtr,
			ChangePct: changePct,
		})
	}
	return out
}

func classifyBenchPair(before, after *SavedBenchRow) (string, *float64) {
	switch {
	case before == nil:
		return "added", nil
	case after == nil:
		return "removed", nil
	case before.Failing || after.Failing:
		return "failing", nil
	case before.Cases != after.Cases:
		return "cases_changed", nil
	case before.Cases == 0:
		return "no_cases", nil
	default:
		a, okA := before.measured()
		b, okB := after.measured()
		if !okA || !okB {
			return "invalid_time", nil
		}
		pct := (b - a) / a * 100.0
		if math.IsNaN(pct) || math.IsInf(pct, 0) {
			return "invalid_time", nil
		}
		return "compared", &pct
	}
}

// CompareBenchFiles loads two saved `bench --json` files and compares them.
func CompareBenchFiles(beforePath, afterPath string) ([]BenchComparison, error) {
	before, err := LoadBenchReport(beforePath)
	if err != nil {
		return nil, err
	}
	after, err := LoadBenchReport(afterPath)
	if err != nil {
		return nil, err
	}
	return CompareBench(before, after), nil
}

// Line formats one comparison row for human-readable terminal output.
func (c BenchComparison) Line() string {
	fmtNs := func(t *float64) string {
		if t == nil {
			return "n/a"
		}
		return fmt.Sprintf("%.2f ns", *t)
	}
	side := func(row *SavedBenchRow) string {
		if row == nil {
			return "-"
		}
		return fmt.Sprintf("%d cases, Go %s, original %s", row.Cases, fmtNs(row.GoNs), fmtNs(row.OriginalNs))
	}
	change := c.Status
	if c.ChangePct != nil {
		change = fmt.Sprintf("%+.1f%% Go time", *c.ChangePct)
	}
	return fmt.Sprintf("%s  %s  %s -> %s", escapeLabel(c.Fn), change, side(c.Before), side(c.After))
}

// escapeLabel escapes control characters so function names from untrusted files cannot inject
// terminal escapes or newlines.
func escapeLabel(s string) string {
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}

// SavedRowFromBenchRow converts a live BenchRow to SavedBenchRow (used by tests).
func SavedRowFromBenchRow(r core.BenchRow) SavedBenchRow {
	orig, goNs, sp := r.OriginalNs, r.GoNs, r.Speedup
	return SavedBenchRow{
		Fn:         r.Fn,
		Cases:      r.Cases,
		OriginalNs: &orig,
		GoNs:       &goNs,
		Speedup:    &sp,
		Failing:    r.Failing,
	}
}

package harness

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
)

// BaselineRow is one function's time on the original alone (`bench --baseline`).
type BaselineRow struct {
	Fn         string  `json:"fn"`
	Cases      int     `json:"cases"`
	OriginalNs float64 `json:"original_ns"` // nanoseconds per call
}

// Baseline times the recorded cases on the original alone, before there is a port to time them
// against (rust-anything's `bench --baseline`): nothing is built, bench.json is not written, and
// the numbers are what `bench` later compares the port with. TS/JS originals only, as upstream.
func Baseline(ctx context.Context, moduleDir string, opts core.BenchOptions) ([]BaselineRow, error) {
	if opts.MinMs < 1 {
		return nil, errors.New("`--min-ms` must be at least 1")
	}
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if m.Language != core.LangTS {
		return nil, fmt.Errorf("`bench --baseline` times TS/JS originals only so far; %s originals are timed against their port by `bench`", m.Language.DisplayName())
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s in %s holds no case: run `%s record` first", core.CasesFile, moduleDir, core.Name)
	}
	rows, err := timeCases(ctx, moduleDir, m, cases, opts, "baseline")
	if err != nil {
		return nil, err
	}
	out := make([]BaselineRow, len(rows))
	for i, r := range rows {
		out[i] = BaselineRow{Fn: r.Fn, Cases: r.Cases, OriginalNs: r.OriginalNs}
	}
	return out, nil
}

// BaselineLines is the table `bench --baseline` prints.
func BaselineLines(rows []BaselineRow, moduleDir string) []string {
	lines := []string{fmt.Sprintf("%-24s %6s %12s", "function", "cases", "orig ns/call")}
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("%-24s %6d %12.0f", r.Fn, r.Cases, r.OriginalNs))
	}
	return append(lines, "", fmt.Sprintf("Baseline: the original alone, before there is a port. Once the port matches, `%s bench %s` times it against these numbers.", core.Name, moduleDir))
}

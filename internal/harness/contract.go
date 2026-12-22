package harness

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// DiffExact replays every recorded case against the built port as Diff does, but accepts no
// known difference and writes no trend or last-diff state: the check `contract --check` makes
// must not depend on what a person accepted, and must not change the folder it checks.
// The caller holds the recording lock.
func DiffExact(ctx context.Context, moduleDir string, o core.DiffOptions) (*Outcome, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("no recorded cases to compare; run `%s record %s` first", core.Name, moduleDir)
	}
	if err := checkFresh(moduleDir, m); err != nil {
		return nil, err
	}
	if err := checkBuilt(moduleDir, m); err != nil {
		return nil, err
	}
	opts, err := options(m, o)
	if err != nil {
		return nil, err
	}
	inputs := make([]recording.Input, len(cases))
	for i, c := range cases {
		inputs[i] = inputOf(c)
	}
	results, err := runSide(ctx, moduleDir, m, port, inputs, o.NodeArgs)
	if err != nil {
		return nil, err
	}
	out := compare(m, cases, results, opts, nil)
	if why := recording.CasesTampered(moduleDir); why != "" {
		out.Problems = append(out.Problems, why)
	}
	if why := recording.Stale(moduleDir, m); why != "" {
		out.Problems = append(out.Problems, why)
	}
	return out, nil
}

package harness

import (
	"context"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// ReplayAgainst runs the port on the inputs of the cases given and compares what it returns with
// the answers those cases hold. Unlike Replay it does not ask the original, and unlike Diff it
// reads no recording and no known differences and saves nothing: `gate` gives it answers it has
// changed itself (rust-anything's `harness::diff_text`).
func (Harness) ReplayAgainst(ctx context.Context, moduleDir string, cases []core.Case, o core.DiffOptions) (*core.DiffReport, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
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
	return compare(m, cases, results, opts, nil).Report(), nil
}

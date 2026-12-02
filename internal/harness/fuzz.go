package harness

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// Replayed is what ReplayRecorded found: the comparison, and the cases the original answered.
type Replayed struct {
	*Outcome
	// Recorded are the lines of cases.jsonl the inputs would make, one per input the original
	// answered, in order; Positions holds the position of each in the inputs given.
	Recorded  []core.Case
	Positions []int
	// Left counts the inputs not compared: the original timed out, ended the run or lacks the
	// function.
	Left int
}

// ReplayRecorded is Replay that also returns the original's answers as recorded cases, which
// `fuzz --keep` appends to the recording. Replay itself is unchanged.
func ReplayRecorded(ctx context.Context, moduleDir string, cases []core.Case, o core.DiffOptions) (*Replayed, error) {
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
		inputs[i] = recording.Input{Fn: c.Fn, Args: c.Args, Kwargs: c.Kwargs}
	}
	expected, err := runSide(ctx, moduleDir, m, original, inputs, o.NodeArgs)
	if err != nil {
		return nil, err
	}
	var recorded []core.Case
	var kept []recording.Input
	var positions []int
	for i, in := range inputs {
		if expected[i].Left != "" {
			continue
		}
		if _, missing := expected[i].Result.Get("missing"); missing {
			continue
		}
		recorded = append(recorded, recordedCase(m, in, expected[i].Result))
		kept = append(kept, in)
		positions = append(positions, i)
	}
	out := &Replayed{Recorded: recorded, Positions: positions, Left: len(inputs) - len(kept)}
	if len(kept) == 0 {
		out.Outcome = &Outcome{Options: opts}
		return out, nil
	}
	actual, err := runSide(ctx, moduleDir, m, port, kept, o.NodeArgs)
	if err != nil {
		return nil, err
	}
	out.Outcome = compare(m, recorded, actual, opts, nil)
	for k := range out.Mismatches {
		out.Mismatches[k].Index = positions[out.Mismatches[k].Index]
	}
	if out.Left > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d of %d inputs left out: the original timed out, ended or lacks the function on them", out.Left, len(inputs)))
	}
	return out, nil
}

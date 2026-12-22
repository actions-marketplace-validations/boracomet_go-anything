package fuzz

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/shrink"
)

// Smaller is a failing input made smaller.
type Smaller struct {
	// Mismatch has the shape of Outcome.Mismatches.
	Mismatch  jsonv.Value `json:"mismatch"`
	FromChars int         `json:"from_chars"`
	ToChars   int         `json:"to_chars"`
	Rounds    int         `json:"rounds"`
	Tried     int         `json:"tried"`
	// Complete: every smaller input the search proposes was tried.
	Complete bool        `json:"complete"`
	Stopped  shrink.Stop `json:"stopped"`

	text string
}

// smaller looks for a smaller input with the same difference, or gives nil.
func smaller(ctx context.Context, moduleDir string, m *core.Manifest, root string, failing core.Case, differs core.Mismatch, nodeArgs []string) *Smaller {
	o := core.DiffOptions{NodeArgs: nodeArgs}
	s := shrink.Failing(ctx, m, root, failing, differs, func(ctx context.Context, cases []core.Case) (*core.DiffReport, error) {
		rep, err := harness.ReplayRecorded(ctx, moduleDir, cases, o)
		if err != nil {
			return nil, err
		}
		return rep.Report(), nil
	})
	if s == nil {
		return nil
	}
	rep, err := harness.ReplayRecorded(ctx, moduleDir, []core.Case{s.Case}, o)
	if err != nil || len(rep.Mismatches) != 1 {
		return nil
	}
	return &Smaller{Mismatch: rep.Mismatches[0].Value(), FromChars: s.FromChars, ToChars: s.ToChars, Rounds: s.Rounds,
		Tried: s.Tried, Complete: s.Complete, Stopped: s.Stopped, text: s.Text()}
}

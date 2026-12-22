package fuzz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/personaldata"
	"github.com/boracomet/go-anything/internal/recording"
)

// Journal says what `fuzz --journal` read: the lines of the shadow's journal, the calls among
// them the recording does not hold yet, and those left out because the original did not answer
// the same way twice.
type Journal struct {
	File     string `json:"file"`
	Lines    int    `json:"lines"`
	New      int    `json:"new"`
	Unstable int    `json:"unstable"`
}

// runJournal is `fuzz --journal` (rust-anything's journal replay): the calls a shadow module
// journaled stand in for generated inputs. Each runs twice through the original and counts only
// when both answers are the same, since a call whose answer changes (a clock, a counter, a
// random value) says nothing about the port; of those, the port's differences are the result and,
// with --keep, are appended to cases.jsonl. The calls are real inputs: the file is read, never
// copied anywhere but into the recording by --keep, which checks it for secrets as it always does.
func runJournal(ctx context.Context, opts Options, moduleDir string, m *core.Manifest, seen map[string]bool) (*Outcome, error) {
	if opts.Generator != "" || opts.Seed != nil || opts.Time != nil {
		return nil, errors.New("`--journal` takes its inputs from the journal: not with `--generator`, `--seed` or `--time`")
	}
	if opts.Keep == KeepAll {
		return nil, errors.New("`--journal` keeps only the calls the port gets wrong (`--keep`), not `--keep=all`")
	}
	data, err := os.ReadFile(opts.Journal)
	if err != nil {
		return nil, fmt.Errorf("reading the journal: %w", err)
	}
	inputs, err := recording.ParseInputs(m, data, func(n int) string { return fmt.Sprintf("%s:%d", opts.Journal, n) })
	if err != nil {
		return nil, err
	}
	out := &Outcome{Missing: []string{}, Mismatches: []jsonv.Value{}, Recording: filepath.Join(moduleDir, core.CasesFile), Rounds: 1}
	j := &Journal{File: opts.Journal, Lines: len(inputs)}
	out.Journal = j
	var fresh []core.Case
	for _, in := range inputs {
		if in.Class != "" {
			return nil, fmt.Errorf("%s holds a class scenario: a shadow journals function calls only", opts.Journal)
		}
		c := core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs}
		if id := caseID(c); !seen[id] {
			seen[id] = true
			fresh = append(fresh, c)
		}
	}
	j.New = len(fresh)
	if len(fresh) == 0 {
		return out, nil
	}
	first, err := harness.ReplayRecorded(ctx, moduleDir, fresh, core.DiffOptions{NodeArgs: opts.NodeArgs})
	if err != nil {
		return nil, err
	}
	second, err := harness.ReplayRecorded(ctx, moduleDir, fresh, core.DiffOptions{NodeArgs: opts.NodeArgs})
	if err != nil {
		return nil, err
	}
	again := map[int]string{}
	for k, c := range second.Recorded {
		again[second.Positions[k]] = string(c.Line())
	}
	stable := map[int]core.Case{}
	for k, c := range first.Recorded {
		pos := first.Positions[k]
		if line, ok := again[pos]; ok && line == string(c.Line()) {
			stable[pos] = c
		} else {
			j.Unstable++
		}
	}
	out.Dropped = first.Left
	out.Missing = append(out.Missing, first.Missing...)
	failing := map[int]bool{}
	for _, mm := range first.Mismatches {
		if _, ok := stable[mm.Index]; !ok {
			continue
		}
		failing[mm.Index] = true
		if len(out.Mismatches) < Shown {
			out.Mismatches = append(out.Mismatches, mm.Value())
		}
	}
	out.Cases, out.Failed = len(stable), len(failing)
	out.Passed = out.Cases - out.Failed
	var keep strings.Builder
	var kept []core.Case
	if opts.Keep == KeepMismatches {
		for k, c := range first.Recorded {
			if pos := first.Positions[k]; failing[pos] {
				if _, ok := stable[pos]; ok {
					keep.Write(c.Line())
					keep.WriteByte('\n')
					out.Kept++
					kept = append(kept, c)
				}
			}
		}
	}
	if err := appendKept(moduleDir, keep.String(), opts.Environ); err != nil {
		return nil, err
	}
	if len(kept) > 0 {
		if out.PersonalData, err = keptPersonalData(moduleDir, kept); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// keptPersonalData looks for personal data in the calls just appended to cases.jsonl: they are the
// app's real ones.
func keptPersonalData(moduleDir string, kept []core.Case) (*personaldata.Found, error) {
	data, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if err != nil {
		return nil, err
	}
	first := bytes.Count(data, []byte("\n")) - len(kept) + 1
	lines := map[int]core.Case{}
	for i, c := range kept {
		lines[first+i] = c
	}
	return personaldata.Check(lines, personaldata.Journal), nil
}

// journalText is what Text says about a journal run, in place of the seed line.
func (o *Outcome) journalText(b *strings.Builder) {
	j := o.Journal
	fmt.Fprintf(b, "Journal %s: %s, %d not in the recording yet\n", j.File, countOf(j.Lines, "call"), j.New)
	switch {
	case j.New == 0:
		b.WriteString("Nothing to compare: every journaled call is already in the recording.\n")
	case o.Cases == 0:
		b.WriteString("No call was compared: the original answered differently twice, timed out or lacks the function on each.\n")
	default:
		fmt.Fprintf(b, "%d/%d journaled calls match\n", o.Passed, o.Cases)
	}
	if j.Unstable > 0 {
		fmt.Fprintf(b, "%s not compared: the original answered differently when asked twice (a clock, a counter, randomness)\n", countOf(j.Unstable, "call"))
	}
}

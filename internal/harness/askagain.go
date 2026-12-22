package harness

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/boracomet/go-anything/internal/askagain"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

// passGap is the wait between the two runs that tell a changed original from one that varies: a
// clock read to the second must not answer the same twice by luck.
const passGap = 1100 * time.Millisecond

// errTooSlow is an original that did not answer every recorded input within Options.Limit.
var errTooSlow = errors.New("the original was too slow")

// AskAgain asks the original every recorded input again, in recorded order, and compares its
// answers with the recording as `diff` compares the port's (rust-anything's `fuzz::ask_again`).
// An answer that differs is asked a second time: the same new answer twice is a change, two
// answers are an unstable original. No file of the recording is written, so a stale recording
// stays stale.
func AskAgain(ctx context.Context, moduleDir string, o askagain.Options) (*askagain.Outcome, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	ctx, unlock, err := recording.LockRecording(ctx, moduleDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	cases, err := core.ReadCases(moduleDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("no recorded cases to ask the original again; run `%s record %s` first", core.Name, moduleDir)
	}
	opts, err := options(m, core.DiffOptions{})
	if err != nil {
		return nil, err
	}
	a := &asking{moduleDir: moduleDir, m: m, opts: opts, nodeArgs: o.NodeArgs}
	ported := map[string]bool{}
	for _, e := range m.Exports {
		ported[e.Name] = true
	}
	for _, c := range m.Classes {
		ported[c.Name] = true
	}
	var at []int // the position in cases of each one asked
	for i, c := range cases {
		if ported[c.Name()] {
			at = append(at, i)
			a.cases = append(a.cases, c)
		}
	}
	if len(at) == 0 {
		return nil, fmt.Errorf("none of the %d recorded cases in %s is of a function this module ports, so nothing was asked: run `%s record %s`", len(cases), moduleDir, core.Name, moduleDir)
	}
	from, fromErr := recording.ReadRecordedFrom(moduleDir)
	if moduleOf(ctx) == "" && fromErr == nil && from.Module != "" {
		// The recording was made from a built JS module (`record --module`): that one is asked.
		if ctx, err = recordedModule(ctx, moduleDir, from.Module); err != nil {
			return nil, fmt.Errorf("the module the recording was made from (`record --module`): %w", err)
		}
	}

	all := make([]int, len(a.cases))
	for i := range all {
		all[i] = i
	}
	out := &askagain.Outcome{Schema: state.Schema("drift"), Recorded: len(cases), Cases: []askagain.Case{}, RecordingProblems: []string{}, Notes: []string{}}
	out.Original.Recorded = len(a.cases)
	asked := all
	found, err := a.recheck(ctx, all, o.Limit)
	if errors.Is(err, errTooSlow) {
		// A few of them then, and all of them after all when one of the few moved.
		asked = pickSample(len(all), askagain.Sample, o.Seed)
		if found, err = a.recheck(ctx, asked, 0); err == nil && len(found.moved) > 0 && len(asked) < len(all) {
			asked = all
			found, err = a.recheck(ctx, all, 0)
			out.Original.DependsOnOrder = err == nil && len(found.moved) == 0
		}
	}
	if err != nil {
		return nil, err
	}
	out.Asked, out.Original.Asked = len(asked), len(asked)

	var gives func(k int) string
	if o.Port && found.changed() > 0 {
		if gives, err = a.portAnswers(ctx, asked, found); err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			out.PortNotChecked = err.Error()
		}
	}
	for _, steady := range []bool{true, false} {
		for _, mv := range found.moved {
			if mv.steady != steady {
				continue
			}
			c := a.cases[asked[mv.k]]
			row := askagain.Case{CaseNumber: at[asked[mv.k]] + 1, Fn: c.Name(), Args: shownArgs(c), Verdict: askagain.Changed,
				Was: answerShape(expectedOf(c)), Now: a.answer(c, found.now[mv.k])}
			if steady {
				out.Changed++
				if gives != nil {
					row.Port = gives(mv.k)
				}
			} else {
				out.Unstable++
				row.Verdict = askagain.Unstable
				then := a.answer(c, mv.then)
				row.Then = &then
			}
			out.Cases = append(out.Cases, row)
		}
	}
	out.Drifted = out.Changed > 0
	out.Original.Changed, out.Original.Unstable = out.Changed, out.Unstable
	a.trust(out, from, fromErr)
	return out, nil
}

// AskAgain implements gate's question to the original (an optional extension of core.Harness).
func (Harness) AskAgain(ctx context.Context, moduleDir string, o askagain.Options) (*askagain.Outcome, error) {
	return AskAgain(ctx, moduleDir, o)
}

// asking is one AskAgain: the recorded cases of the functions the module ports, in order.
type asking struct {
	moduleDir string
	m         *core.Manifest
	opts      mismatch.Options
	nodeArgs  []string
	cases     []core.Case
}

// moved is an answer that is not the recorded one, by its position among those asked.
type moved struct {
	k      int
	then   outcome // the second run's answer
	steady bool    // the two runs gave the same answer
}

type rechecked struct {
	now   []outcome
	moved []moved
}

func (r *rechecked) changed() int {
	n := 0
	for _, mv := range r.moved {
		if mv.steady {
			n++
		}
	}
	return n
}

// ask runs the cases at the positions in which through the original, within limit when it is not 0.
func (a *asking) ask(ctx context.Context, which []int, limit time.Duration) ([]outcome, error) {
	run := ctx
	if limit > 0 {
		var cancel context.CancelFunc
		run, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	inputs := make([]recording.Input, len(which))
	for i, k := range which {
		inputs[i] = inputOf(a.cases[k])
	}
	results, err := runSide(run, a.moduleDir, a.m, original, inputs, a.nodeArgs)
	if run.Err() != nil && ctx.Err() == nil {
		return nil, errTooSlow
	}
	return results, err
}

func (a *asking) recheck(ctx context.Context, which []int, limit time.Duration) (*rechecked, error) {
	started := time.Now()
	first, err := a.ask(ctx, which, limit)
	if err != nil {
		return nil, err
	}
	took := time.Since(started)
	recorded := make([]core.Case, len(which))
	for i, k := range which {
		recorded[i] = a.cases[k]
	}
	out := &rechecked{now: first}
	differ := a.differ(recorded, first)
	if len(differ) == 0 {
		return out, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(passGap):
	}
	if limit > 0 {
		limit = max(limit, 2*took)
	}
	second, err := a.ask(ctx, which, limit)
	if errors.Is(err, errTooSlow) {
		second = make([]outcome, len(which))
		for i := range second {
			second[i].Left = "too slow the second time"
		}
	} else if err != nil {
		return nil, err
	}
	for _, k := range differ {
		mv := moved{k: k, then: second[k]}
		gaveNow, gaveThen := answered(first[k]), answered(second[k])
		if gaveNow && gaveThen {
			mv.steady = len(a.differ([]core.Case{a.asRecorded(recorded[k], first[k])}, second[k:k+1])) == 0
		} else {
			mv.steady = gaveNow == gaveThen
		}
		out.moved = append(out.moved, mv)
	}
	return out, nil
}

// differ lists the cases whose result is not the recorded one, under the settings `diff` uses.
func (a *asking) differ(cases []core.Case, results []outcome) []int {
	var out []int
	for _, s := range compare(a.m, cases, results, a.opts, nil).Mismatches {
		out = append(out, s.Index)
	}
	return out
}

func answered(r outcome) bool {
	_, missing := r.Result.Get("missing")
	return r.Left == "" && !missing
}

// asRecorded is c as `record` would write it with this result, holding no more than c does: an
// older recording is compared on what it holds.
func (a *asking) asRecorded(c core.Case, r outcome) core.Case {
	now := recordedCase(a.m, inputOf(c), r.Result)
	if !c.IsScenario() {
		now.Post = c.Post
	}
	return now
}

func (a *asking) answer(c core.Case, r outcome) jsonv.Value {
	if !answered(r) {
		return jsonv.NullValue()
	}
	return answerShape(expectedOf(a.asRecorded(c, r)))
}

// answerShape is an answer as an object: a scenario's is the list of its steps' results.
func answerShape(v jsonv.Value) jsonv.Value {
	if v.Kind() == jsonv.Array {
		return jsonv.ObjectValue(jsonv.Member{Key: "results", Value: v})
	}
	return v
}

// portAnswers asks the built port what the original was asked, and says for a case which of the
// original's two answers the port gives.
func (a *asking) portAnswers(ctx context.Context, which []int, found *rechecked) (func(k int) string, error) {
	if err := checkBuilt(a.moduleDir, a.m); err != nil {
		return nil, err
	}
	limit := 12 * caseTimeout()
	run, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	old := make([]core.Case, len(which))
	inputs := make([]recording.Input, len(which))
	for i, k := range which {
		old[i] = a.cases[k]
		inputs[i] = inputOf(old[i])
	}
	results, err := runSide(run, a.moduleDir, a.m, port, inputs, a.nodeArgs)
	if run.Err() != nil && ctx.Err() == nil {
		return nil, fmt.Errorf("it did not answer the recorded inputs within %s", limit)
	}
	if err != nil {
		return nil, err
	}
	notOld, notNew := map[int]bool{}, map[int]bool{}
	for _, k := range a.differ(old, results) {
		notOld[k] = true
	}
	for k, now := range found.now {
		if !answered(now) || len(a.differ([]core.Case{a.asRecorded(old[k], now)}, results[k:k+1])) > 0 {
			notNew[k] = true
		}
	}
	return func(k int) string {
		switch {
		case notOld[k] && notNew[k]:
			return askagain.PortNeither
		case notOld[k]:
			return askagain.PortNew
		case notNew[k]:
			return askagain.PortOld
		}
		return askagain.PortBoth
	}, nil
}

// trust adds what `diff` says about the recording itself.
func (a *asking) trust(out *askagain.Outcome, from *recording.RecordedFrom, fromErr error) {
	if fromErr != nil {
		out.RecordingProblems = append(out.RecordingProblems, fmt.Sprintf("%s is missing or unreadable, so the recording cannot be verified: record again", core.RecordedFromFile))
	}
	if why := recording.CasesTampered(a.moduleDir); why != "" {
		out.RecordingProblems = append(out.RecordingProblems, why)
	}
	if why := recording.Stale(a.moduleDir, a.m); why != "" {
		out.RecordingProblems = append(out.RecordingProblems, why)
	}
	if out.Changed > 0 && (fromErr != nil || from.Runtime == nil) {
		out.Notes = append(out.Notes, fmt.Sprintf("an older %s made this recording and may have written an answer another way, so a difference here can come from the tool and not from the original", core.Name))
	}
	if note := recording.RuntimeNote(a.moduleDir, a.m); note != "" {
		out.Notes = append(out.Notes, note)
	}
}

// pickSample chooses n of the positions below total, in order, from seed.
func pickSample(total, n int, seed uint64) []int {
	picked := rand.New(rand.NewPCG(seed, 0xA5CA6A1)).Perm(total)
	picked = picked[:min(n, total)]
	sort.Ints(picked)
	return picked
}

// moduleFrom is the path of a `record --module` module from the port module, which is what
// recorded-from.json keeps: absolute when there is none (another drive on Windows).
func moduleFrom(moduleDir, module string) (string, error) {
	dir, err := filepath.EvalSymlinks(moduleDir) // WithModule resolved module the same way
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(dir, module)
	if err != nil {
		rel = module
	}
	return filepath.ToSlash(rel), nil
}

// recordedModule is ctx with the original imported from the module moduleFrom saved.
func recordedModule(ctx context.Context, moduleDir, saved string) (context.Context, error) {
	dir, err := filepath.EvalSymlinks(moduleDir)
	if err != nil {
		return ctx, err
	}
	if saved = filepath.FromSlash(saved); !filepath.IsAbs(saved) {
		saved = filepath.Join(dir, saved)
	}
	return WithModule(ctx, saved)
}

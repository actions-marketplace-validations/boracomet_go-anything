package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// SweepTrials is how many paired timings each batch size gets; a size wins when the batch beat
// the original by SweepMargin in at least SweepNeeded of them.
const (
	SweepTrials = 5
	SweepNeeded = 4
	// SweepMargin is the speedup below which a trial is a tie, not a win (the verdict's 1.1x).
	SweepMargin   = 1.1
	maxSweepSizes = 16
)

// SweepRow is one batch size: the paired timings, nanoseconds per item.
type SweepRow struct {
	Size       int       `json:"size"`
	OriginalNs []float64 `json:"original_ns"`
	BatchNs    []float64 `json:"batch_ns"`
	// Speedup is the median over the trials of original / batch: above 1 the batch is faster.
	Speedup float64 `json:"speedup"`
	Wins    int     `json:"wins"`
	Trials  int     `json:"trials"`
	Win     bool    `json:"win"`
}

// SweepResult is `bench --batch-sweep`.
type SweepResult struct {
	Function string `json:"function"`
	Class    string `json:"class"`
	// Items is how many recorded calls of the function share the other arguments the sweep
	// used: the pool the batches are filled from, repeating items when a size is larger.
	Items int        `json:"items"`
	Rows  []SweepRow `json:"rows"`
	// SmallestWin is the smallest batch size that wins, as does every larger size tested; nil
	// when none does.
	SmallestWin *int `json:"smallest_win"`
}

// BatchSweep times the recorded calls of one batched function over batch sizes (rust-anything's
// `bench --batch-sweep`): per size, the original called once per item against the port's batch
// class built over the same items and run once, in SweepTrials paired timings, called as the
// original's callers call it, crossing included. It finds the smallest size from which the batch
// keeps winning, so a loop worth batching is told how many items per call it takes. TS/JS units
// only, the language whose wrapper has a batch class this driver can run.
func BatchSweep(ctx context.Context, moduleDir, function, sizes string, opts core.BenchOptions) (*SweepResult, error) {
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
		return nil, fmt.Errorf("`bench --batch-sweep` times TS/JS units only so far, and this one is %s", m.Language.DisplayName())
	}
	var names []string
	for _, b := range m.Batches {
		names = append(names, b.Function)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("this unit has no batch: `%s bridge <repo> <unit> --batch %s:<param>` makes one (or `%s refresh --batch`)", core.Name, function, core.Name)
	}
	plans, err := codegen.PlanBatches(m)
	if err != nil {
		return nil, err
	}
	var plan *codegen.BatchPlan
	for i := range plans {
		if plans[i].Batch.Function == function {
			plan = &plans[i]
		}
	}
	if plan == nil {
		return nil, fmt.Errorf("`%s` has no batch (batches: %s)", function, strings.Join(names, ", "))
	}
	if err := checkBuilt(moduleDir, m); err != nil {
		return nil, err
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	group := sweepGroup(cases, *plan)
	if len(group) == 0 {
		return nil, fmt.Errorf("no recorded call of `%s` returned a value with every argument given: record it first (`%s record`)", function, core.Name)
	}
	want, err := parseSweepSizes(sizes, len(group))
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	module := ""
	for _, e := range m.Exports {
		if e.Name == function {
			module = filepath.Join(root, e.File)
			if e.IsAsync {
				return nil, fmt.Errorf("`%s` is async: a batch returns results, not promises", function)
			}
		}
	}
	var list []map[string]any
	for _, c := range group {
		list = append(list, driverCase(inputOf(c), map[string]string{function: module}, nil))
	}
	payload, err := json.Marshal(map[string]any{"sources": []string{module}, "cases": list, "async": []string{},
		"sweep": map[string]any{"fn": function, "class": plan.Class, "item": plan.Item, "sizes": want,
			"trials": SweepTrials, "trial_ms": math.Max(5, float64(opts.MinMs)/10)}})
	if err != nil {
		return nil, err
	}
	line, err := runTimingDriver(ctx, moduleDir, m, root, "sweep", payload, opts)
	if err != nil {
		return nil, err
	}
	var out struct {
		Rows []SweepRow `json:"rows"`
	}
	if err := json.Unmarshal(line, &out); err != nil {
		return nil, fmt.Errorf("the sweep driver wrote no timings: %v", err)
	}
	res := &SweepResult{Function: function, Class: plan.Class, Items: len(group), Rows: out.Rows}
	judgeSweep(res)
	return res, nil
}

// sweepGroup is the recorded calls of the plan's function that returned a value, with every
// argument given, and share the other arguments with the most calls: the group a batch of the
// function can stand for.
func sweepGroup(cases []core.Case, plan codegen.BatchPlan) []core.Case {
	byOthers := map[string][]core.Case{}
	var order []string
	for _, c := range cases {
		if c.Fn != plan.Batch.Function || c.Class != "" || c.OK == nil || c.Error != nil {
			continue
		}
		args := make([]jsonv.Value, len(plan.Func.Params))
		complete := len(c.Args) >= len(args)
		if !complete {
			continue
		}
		copy(args, c.Args)
		var others []string
		for i, a := range args {
			if i != plan.Item {
				others = append(others, a.String())
			}
		}
		key := strings.Join(others, "\x00")
		if _, seen := byOthers[key]; !seen {
			order = append(order, key)
		}
		byOthers[key] = append(byOthers[key], c)
	}
	var best []core.Case
	for _, key := range order {
		if len(byOthers[key]) > len(best) {
			best = byOthers[key]
		}
	}
	return best
}

// parseSweepSizes reads --batch-sizes (up to 16 comma-separated sizes), or steps through 1, 2, 5
// and their tens to the number of recorded items, which is always the last.
func parseSweepSizes(text string, items int) ([]int, error) {
	var sizes []int
	if strings.TrimSpace(text) == "" {
		for scale := 1; scale <= items; scale *= 10 {
			for _, k := range []int{1, 2, 5} {
				if n := k * scale; n < items {
					sizes = append(sizes, n)
				}
			}
		}
		sizes = append(sizes, items)
	} else {
		seen := map[int]bool{}
		for _, field := range strings.Split(text, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(field))
			if err != nil || n < 1 {
				return nil, fmt.Errorf("`--batch-sizes` is comma-separated whole numbers of at least 1, not `%s`", strings.TrimSpace(field))
			}
			if !seen[n] {
				seen[n] = true
				sizes = append(sizes, n)
			}
		}
	}
	sort.Ints(sizes)
	if len(sizes) > maxSweepSizes {
		if strings.TrimSpace(text) != "" {
			return nil, fmt.Errorf("`--batch-sizes` takes up to %d sizes, got %d", maxSweepSizes, len(sizes))
		}
		sizes = sizes[len(sizes)-maxSweepSizes:]
	}
	return sizes, nil
}

// judgeSweep fills each row's median speedup and win, and the smallest sustained win.
func judgeSweep(r *SweepResult) {
	for i := range r.Rows {
		row := &r.Rows[i]
		row.Trials = len(row.OriginalNs)
		var ratios []float64
		for k := range row.OriginalNs {
			if k >= len(row.BatchNs) || row.BatchNs[k] <= 0 {
				continue
			}
			ratio := row.OriginalNs[k] / row.BatchNs[k]
			ratios = append(ratios, ratio)
			if ratio >= SweepMargin {
				row.Wins++
			}
		}
		sort.Float64s(ratios)
		if len(ratios) > 0 {
			row.Speedup = ratios[len(ratios)/2]
		}
		needed := SweepNeeded
		if row.Trials < SweepTrials {
			needed = row.Trials
		}
		row.Win = row.Trials > 0 && row.Wins >= needed
	}
	for i := len(r.Rows) - 1; i >= 0 && r.Rows[i].Win; i-- {
		size := r.Rows[i].Size
		r.SmallestWin = &size
	}
}

// SweepLines is the table `bench --batch-sweep` prints.
func SweepLines(r *SweepResult) []string {
	lines := []string{fmt.Sprintf("%s over %s, %d recorded calls to fill batches from (per item, the batch built and run once per pass)", r.Function, r.Class, r.Items),
		fmt.Sprintf("%8s %14s %14s %10s %8s", "size", "orig ns/item", "batch ns/item", "speedup", "wins")}
	med := func(v []float64) float64 {
		s := append([]float64(nil), v...)
		sort.Float64s(s)
		if len(s) == 0 {
			return 0
		}
		return s[len(s)/2]
	}
	for _, row := range r.Rows {
		lines = append(lines, fmt.Sprintf("%8d %14.0f %14.0f %10s %5d/%d", row.Size, med(row.OriginalNs), med(row.BatchNs), SpeedPhrase(row.Speedup), row.Wins, row.Trials))
	}
	lines = append(lines, "")
	if r.SmallestWin != nil {
		lines = append(lines, fmt.Sprintf("Smallest sustained win: batches of %d or more items beat the original's loop in at least %d of %d paired trials at every size tested from there.", *r.SmallestWin, SweepNeeded, SweepTrials))
	} else {
		lines = append(lines, "No sustained win: no batch size beat the original's loop (by at least 1.1x in 4 of 5 paired trials) at every larger size tested. Keep the per-item calls, or port the caller too so one call does more work.")
	}
	return lines
}

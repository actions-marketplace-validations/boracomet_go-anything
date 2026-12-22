package mutate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/equiv"
	"github.com/boracomet/go-anything/internal/stage"
	"github.com/boracomet/go-anything/internal/state"
)

const (
	// DefaultLimit is the default maximum number of mutations tried in one run.
	DefaultLimit = 20
	// MaxLimit caps one run so mutation testing stays bounded.
	MaxLimit = 64
	// DefaultTimeout is the default wall-clock budget for one mutation run.
	DefaultTimeout = 60 * time.Second
	// DefaultSeed makes runs deterministic unless the caller picks another seed.
	DefaultSeed uint64 = 1
)

// Status is the outcome of testing one synthetic mutation against the recording.
type Status string

const (
	StatusKilled       Status = "killed"
	StatusSurvived     Status = "survived"
	StatusInvalid      Status = "invalid"
	StatusInconclusive Status = "inconclusive"
)

// Options configures a mutation testing run.
type Options struct {
	ModuleDir string
	// Limit caps how many mutations are tried (default DefaultLimit, max MaxLimit).
	Limit int
	// Seed controls deterministic selection of mutation sites (default DefaultSeed).
	Seed *uint64
	// Timeout bounds wall-clock time across all trials (default DefaultTimeout).
	Timeout time.Duration
	// NodeArgs are passed through to diff when needed.
	NodeArgs []string
	// Harness overrides core.TheHarness() for tests.
	Harness core.Harness
	// NoSave skips persisting .go-anything/last-mutate.json.
	NoSave bool
	// Hunt looks for an input that tells each surviving change from the port, with a time limit
	// of its own as long as Timeout.
	Hunt bool
	// side is the port built in a folder, for tests.
	side func(dir string) equiv.Side
}

// Mutant is the outcome of one single-site mutation.
type Mutant struct {
	File        string `json:"file"`
	Line        int    `json:"line"`
	Column      int    `json:"column"`
	Kind        Kind   `json:"kind"`
	Description string `json:"description"`
	Status      Status `json:"status"`
	Mismatches  int    `json:"mismatches"`
	Detail      string `json:"detail"`
	// Hunt is what `--hunt` found for a surviving change.
	Hunt *Hunt `json:"hunt,omitempty"`
}

// Report is the machine-readable result of `mutate <module>`.
type Report struct {
	Schema         string   `json:"schema"`
	At             string   `json:"at"`
	Port           string   `json:"port"`
	Module         string   `json:"module"`
	Seed           uint64   `json:"seed"`
	Limit          int      `json:"limit"`
	TimeoutSeconds float64  `json:"timeout_seconds"`
	Cases          int      `json:"cases"`
	Candidates     int      `json:"candidates"`
	Tested         int      `json:"tested"`
	Killed         int      `json:"killed"`
	Survived       int      `json:"survived"`
	Invalid        int      `json:"invalid"`
	Inconclusive   int      `json:"inconclusive"`
	TimedOut       bool     `json:"timed_out,omitempty"`
	Passed         bool     `json:"passed"`
	Saved          bool     `json:"saved"`
	Mutants        []Mutant `json:"mutants"`
	// HuntInputs is the file with the inputs `--hunt` found, and Keep the command that records
	// them with the original and adds them to the recording.
	HuntInputs string `json:"hunt_inputs,omitempty"`
	Keep       string `json:"keep,omitempty"`
}

// Run copies the port module to a temporary directory, verifies the unchanged port passes diff,
// then builds and replays up to opts.Limit deterministic single-site AST mutations within
// opts.Timeout. The user's port files are never modified.
func Run(ctx context.Context, opts Options) (*Report, error) {
	limit := opts.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 1 || limit > MaxLimit {
		return nil, fmt.Errorf("mutation limit must be between 1 and %d, got %d", MaxLimit, limit)
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	if timeout < 0 {
		return nil, fmt.Errorf("mutation timeout must be positive, got %s", timeout)
	}
	seed := DefaultSeed
	if opts.Seed != nil {
		seed = *opts.Seed
	}

	absModule, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return nil, err
	}
	manifest, err := core.ReadManifest(absModule)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(absModule, ".go-anything", "fuzz-restore")); err == nil {
		return nil, errors.New("an interrupted fuzz run left a backup; run diff or gate to recover the recording first")
	}

	h := opts.Harness
	if h == nil {
		h, err = core.TheHarness()
		if err != nil {
			return nil, err
		}
	}

	portBefore := state.PortVersion(absModule)
	origRoot, err := manifest.OriginalRoot(absModule)
	if err != nil {
		return nil, err
	}
	var hunt *hunter
	if opts.Hunt {
		if hunt, err = newHunter(absModule, origRoot, manifest, h, opts, timeout); err != nil {
			return nil, err
		}
		defer hunt.close()
	}

	tmpDir, err := os.MkdirTemp("", "go-anything-mutate-*")
	if err != nil {
		return nil, fmt.Errorf("creating temporary copy: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	if err := stage.Copy(absModule, tmpDir, origRoot); err != nil {
		return nil, fmt.Errorf("staging temporary copy: %w", err)
	}

	// Refuse to start unless the unchanged port builds and passes diff in the temporary copy.
	if err := h.Build(ctx, tmpDir); err != nil {
		return nil, fmt.Errorf("unchanged port did not build (fix it before mutation testing): %w", err)
	}
	replaying := time.Now()
	baseRep, err := h.Diff(ctx, tmpDir, core.DiffOptions{NodeArgs: opts.NodeArgs})
	unchanged := time.Since(replaying)
	if err != nil {
		return nil, fmt.Errorf("unchanged port failed diff (fix it before mutation testing): %w", err)
	}
	if baseRep == nil || baseRep.Total == 0 {
		return nil, fmt.Errorf("no recorded cases: run `%s record` before mutation testing", core.Name)
	}
	if !baseRep.OK() {
		return nil, fmt.Errorf("unchanged port does not pass diff (%d mismatches of %d cases): fix the port before mutation testing",
			len(baseRep.Mismatches), baseRep.Total)
	}

	candidates, err := DiscoverEdits(tmpDir)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, errors.New("no supported mutation sites found in port/")
	}

	selected := selectDeterministic(candidates, limit, seed)
	left := timeout

	mutants := make([]Mutant, 0, len(selected))
	timedOut := false

	for _, edit := range selected {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if left <= 0 {
			timedOut = true
			break
		}
		started := time.Now()
		var hunting time.Duration // not on the clock of the trials
		survived := func() *Hunt {
			if hunt == nil {
				return nil
			}
			defer func(since time.Time) { hunting = time.Since(since) }(time.Now())
			return hunt.hunt(ctx, tmpDir)
		}
		runCtx, cancel := context.WithTimeout(ctx, left)
		m, hitDeadline, err := runTrial(ctx, runCtx, h, tmpDir, edit, baseRep.Total, unchanged, opts.NodeArgs, survived)
		cancel()
		if err != nil {
			return nil, err
		}
		if hitDeadline {
			timedOut = true
			break
		}
		left -= time.Since(started) - hunting
		mutants = append(mutants, m)
	}

	rep := &Report{
		Schema:         state.Schema("mutate"),
		At:             time.Now().UTC().Format(time.RFC3339),
		Port:           portBefore,
		Module:         manifest.ModuleName,
		Seed:           seed,
		Limit:          limit,
		TimeoutSeconds: timeout.Seconds(),
		Cases:          baseRep.Total,
		Candidates:     len(candidates),
		Tested:         len(mutants),
		TimedOut:       timedOut,
		Mutants:        mutants,
	}
	for _, m := range mutants {
		switch m.Status {
		case StatusKilled:
			rep.Killed++
		case StatusSurvived:
			rep.Survived++
		case StatusInvalid:
			rep.Invalid++
		case StatusInconclusive:
			rep.Inconclusive++
		}
	}
	rep.Passed = rep.Survived == 0 && rep.Inconclusive == 0 && !rep.TimedOut && rep.Killed > 0

	if hunt != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err := hunt.save(rep); err != nil {
			return nil, fmt.Errorf("writing the inputs the hunt found: %w", err)
		}
	}

	// Persist under .go-anything/last-mutate.json only when the port did not change mid-run.
	if !opts.NoSave && state.PortVersion(absModule) == portBefore {
		rep.Saved = true
		if err := saveReport(absModule, rep); err != nil {
			rep.Saved = false
		}
	}
	return rep, nil
}

func selectDeterministic(candidates []Edit, limit int, seed uint64) []Edit {
	shuffled := append([]Edit(nil), candidates...)
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	rng.Shuffle(len(shuffled), func(i, j int) {
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	})
	if len(shuffled) > limit {
		shuffled = shuffled[:limit]
	}
	return shuffled
}

// A changed port that never returns must not use up the time of the others: its replay gets
// replayTimes the time the unchanged port took, and at least minReplay.
const replayTimes = 5

var minReplay = 5 * time.Second

func runTrial(parentCtx, runCtx context.Context, h core.Harness, tmpDir string, edit Edit, totalCases int, unchanged time.Duration, nodeArgs []string, survived func() *Hunt) (Mutant, bool, error) {
	targetPath := filepath.Join(tmpDir, filepath.FromSlash(edit.File))
	origBytes, err := os.ReadFile(targetPath)
	if err != nil {
		return Mutant{}, false, fmt.Errorf("reading %s in temporary copy: %w", edit.File, err)
	}
	if err := os.WriteFile(targetPath, edit.Apply(origBytes), 0o644); err != nil {
		return Mutant{}, false, fmt.Errorf("writing mutant to %s: %w", edit.File, err)
	}
	defer func() {
		_ = os.WriteFile(targetPath, origBytes, 0o644)
	}()

	m := Mutant{
		File:        edit.File,
		Line:        edit.Line,
		Column:      edit.Column,
		Kind:        edit.Kind,
		Description: edit.Description,
	}

	if err := h.Build(runCtx, tmpDir); err != nil {
		if parentCtx.Err() != nil {
			return Mutant{}, false, parentCtx.Err()
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return Mutant{}, true, nil
		}
		m.Status = StatusInvalid
		m.Detail = "changed code did not compile"
		return m, false, nil
	}

	limit := max(replayTimes*unchanged, minReplay)
	replayCtx, stop := context.WithTimeout(runCtx, limit)
	defer stop()
	diffRep, err := h.Diff(replayCtx, tmpDir, core.DiffOptions{NodeArgs: nodeArgs})
	if err != nil {
		if parentCtx.Err() != nil {
			return Mutant{}, false, parentCtx.Err()
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return Mutant{}, true, nil
		}
		m.Status = StatusInconclusive
		m.Detail = "replay could not be completed"
		if errors.Is(replayCtx.Err(), context.DeadlineExceeded) {
			m.Detail = fmt.Sprintf("timed out: its replay was stopped after %.1fs, and the unchanged port's took %.1fs", limit.Seconds(), unchanged.Seconds())
		}
		return m, false, nil
	}
	if diffRep != nil && diffRep.TimedOut > 0 {
		m.Status = StatusInconclusive
		m.Detail = fmt.Sprintf("timed out on %d of %d recorded cases", diffRep.TimedOut, totalCases)
		return m, false, nil
	}
	if diffRep != nil && diffRep.OK() {
		m.Status = StatusSurvived
		m.Detail = fmt.Sprintf("survived all %d recorded cases", totalCases)
		m.Hunt = survived() // now: the changed port is built only until the next trial
		return m, false, nil
	}
	mm := 0
	if diffRep != nil {
		mm = len(diffRep.Mismatches)
		if mm == 0 && diffRep.Total > diffRep.Matched+diffRep.Known {
			mm = diffRep.Total - (diffRep.Matched + diffRep.Known)
		}
	}
	m.Status = StatusKilled
	m.Mismatches = mm
	m.Detail = fmt.Sprintf("killed by %d of %d recorded cases", mm, totalCases)
	return m, false, nil
}

func saveReport(moduleDir string, rep *Report) error {
	path := filepath.Join(moduleDir, state.LastMutate)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// ReadSaved reads .go-anything/last-mutate.json if present.
func ReadSaved(moduleDir string) (*Report, error) {
	data, err := os.ReadFile(filepath.Join(moduleDir, state.LastMutate))
	if err != nil {
		return nil, err
	}
	var rep Report
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}

// Text formats the mutation report for terminal output with file:line on every mutant.
func Text(r *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Baseline matched %d recorded cases (seed %d, %d of %d candidates tested).\n",
		r.Cases, r.Seed, r.Tested, r.Candidates)
	fmt.Fprintf(&b, "%d killed, %d survived, %d invalid, %d inconclusive.\n",
		r.Killed, r.Survived, r.Invalid, r.Inconclusive)
	if r.TimedOut {
		fmt.Fprintln(&b, "Stopped early: timeout reached.")
	}
	for _, m := range r.Mutants {
		fmt.Fprintf(&b, "  %-12s %s:%d  %s (%s)\n", m.Status, m.File, m.Line, m.Description, m.Detail)
		if m.Hunt != nil {
			fmt.Fprintf(&b, "%15s%s\n", "", m.Hunt.text())
		}
	}
	if r.Keep != "" {
		fmt.Fprintf(&b, "The inputs are in %s. The recording is unchanged. To record them with the original and add them:\n  %s\n", r.HuntInputs, r.Keep)
	} else if r.Survived > 0 {
		fmt.Fprintln(&b, "Review surviving mutations: add recorded inputs that distinguish them, or check whether they are equivalent.")
	}
	return b.String()
}

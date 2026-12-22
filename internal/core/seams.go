package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// ErrNotImplemented is what a seam answers before its area has been merged. Code that can do
// part of its job without the other area checks for it with errors.Is and says what it skipped;
// it never treats it as a pass.
var ErrNotImplemented = errors.New("not implemented yet")

// Plugin is a source language: it reads the original and says what a unit offers.
// The `analyze` area implements one per language and registers it with RegisterPlugin; `bridge`
// reads exports through it.
type Plugin interface {
	Lang() Lang
	// Detect reports whether the repository at root is written in this language, with a score
	// for picking one when several match (source files found, a manifest such as package.json).
	Detect(root string) (score int)
	// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
	// sorts what it offers into what can cross the bridge and what stays in the original.
	Exports(root, unit string) (*UnitExports, error)
}

// UnitExports is what a unit offers to its callers.
type UnitExports struct {
	Files   []string // the unit's source files, relative to the repository root
	Exports []Export
	Classes []Class
	Kept    []Kept
}

var (
	pluginsMu sync.RWMutex
	plugins   = map[Lang]Plugin{}
)

// RegisterPlugin adds a language. A plugin's package calls it from init.
func RegisterPlugin(p Plugin) {
	pluginsMu.Lock()
	defer pluginsMu.Unlock()
	if _, dup := plugins[p.Lang()]; dup {
		panic(fmt.Sprintf("core: language %q registered twice", p.Lang()))
	}
	plugins[p.Lang()] = p
}

// PluginFor returns the plugin of a language, or ErrNotImplemented wrapped with its name.
func PluginFor(l Lang) (Plugin, error) {
	pluginsMu.RLock()
	defer pluginsMu.RUnlock()
	if p, ok := plugins[l]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("source language %s: %w", l.DisplayName(), ErrNotImplemented)
}

// Plugins lists the registered languages, ordered by name.
func Plugins() []Plugin {
	pluginsMu.RLock()
	defer pluginsMu.RUnlock()
	out := make([]Plugin, 0, len(plugins))
	for _, p := range plugins {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Lang() < out[j].Lang() })
	return out
}

// Harness runs the two sides of a port module: the original, to record it, and the Go port, to
// compare it. The `bridge and harness` area implements it and registers it with SetHarness;
// `gate`, `selftest` and later `fuzz`, `bench` and `enable` call it through here.
type Harness interface {
	// Build builds the port module's shared library and wrapper for its source language.
	Build(ctx context.Context, moduleDir string) error
	// Diff replays every recorded case against the built port, called the way the original's
	// callers call it.
	Diff(ctx context.Context, moduleDir string, opts DiffOptions) (*DiffReport, error)
	// Replay runs the given cases (not the recording) through the original and the port and
	// compares the two: held-out inputs for `gate`, fresh ones for `fuzz`.
	Replay(ctx context.Context, moduleDir string, inputs []Case, opts DiffOptions) (*DiffReport, error)
	// Coverage runs the recorded cases on the original under a line coverage tool and reports how
	// much of files (the original's source files the port stands in for, absolute paths) they
	// ran. A nil Coverage with a nil error means the language has no coverage tool here or
	// nothing could be measured. Only opts.NodeArgs is read.
	Coverage(ctx context.Context, moduleDir string, files []string, opts DiffOptions) (*Coverage, error)
}

// DiffOptions override what `record` saved in the manifest for one run. A nil field keeps the
// saved setting.
type DiffOptions struct {
	FloatTolerance *float64
	IgnoreKeyOrder *bool
	Messages       *bool
	// KnownDiffs: a difference that an entry of known-diffs.jsonl explains counts as accepted
	// (Replay only; Diff always reads the file). The report's StaleKnown then lists the entries
	// that explained none of the inputs.
	KnownDiffs bool
	// NodeArgs are extra arguments for node when the original is TS/JS (`--node-arg`, e.g.
	// `--import=tsx`); Python ignores them.
	NodeArgs []string
}

// Mismatch is one recorded case the port answered differently.
type Mismatch struct {
	Index int // position of the case in the recording, from 0
	Fn    string
	// Where it first differs: `return`, `throw`, `call N` (a class scenario),
	// `arguments after the call` or `stdout`.
	Where string
	Path  string // JSON path of the first difference, e.g. `$.items[2].name`
	Kind  string // the kind of difference, e.g. `string`, `type`, `missing key`, `error class`
	// ID is a short stable id of the distinct difference, so forty failing cases from one bug
	// read as one line.
	ID     string
	Detail string // expected and actual, already cut to a readable length
	// Case is the hash `diff --redact` prints for the case's arguments: with Fn it keys the case
	// in known-failures.txt. Empty when the port lacks the function (never listable).
	Case string
}

// DiffReport is what `diff` found.
type DiffReport struct {
	Total      int
	Matched    int
	Mismatches []Mismatch
	// Legacy counts cases without post-call state, compared by return value only.
	Legacy int
	// Known counts mismatches listed in known-diffs.jsonl; they are not in Mismatches.
	Known int
	// TimedOut counts the Mismatches where the port did not answer within the case's time limit.
	TimedOut int
	// StaleKnown lists known-diffs entries that no longer differ: `gate` fails on these.
	StaleKnown []string
	// Hint says what to do about mismatches whose cause is known: an integer outside int64 that
	// the port refused. "" for none.
	Hint string
}

// OK reports whether every case matched.
func (r *DiffReport) OK() bool {
	return r != nil && len(r.Mismatches) == 0 && r.Matched+r.Known == r.Total
}

// Bencher is the part of the harness that times a port module (`bench`): the recorded cases on
// the original and on the Go port, bridge included. The installed Harness implements it; `report`
// reads the timings through TheBencher. It is an interface of its own so a stand-in Harness need
// not time anything.
type Bencher interface {
	Bench(ctx context.Context, moduleDir string, opts BenchOptions) ([]BenchRow, error)
}

// BenchOptions are `bench`'s settings.
type BenchOptions struct {
	// MinMs is the least time measured per function (or class) and side, in milliseconds.
	MinMs int
	// NodeArgs are extra arguments for node (`--node-arg`), for a TS/JS original.
	NodeArgs []string
}

// BenchRow is one function's timing: rust-anything's `BenchRow`, with `go_ns` where it has
// `rust_ns`. A class's row is named `class <Name>` and times whole scenarios.
type BenchRow struct {
	Fn         string  `json:"fn"`
	Cases      int     `json:"cases"`
	OriginalNs float64 `json:"original_ns"` // nanoseconds per call
	GoNs       float64 `json:"go_ns"`
	// Speedup is OriginalNs / GoNs: above 1 means the port is faster, bridge included.
	Speedup float64 `json:"speedup"`
	// Failing is set when some recorded cases of this function do not match (or the port lacks
	// it): its time is the cost of failing, and the verdict leaves it out.
	Failing bool `json:"failing,omitempty"`
}

// TheBencher returns the installed harness's Bencher, or ErrNotImplemented.
func TheBencher() (Bencher, error) {
	h, err := TheHarness()
	if err != nil {
		return nil, err
	}
	b, ok := h.(Bencher)
	if !ok {
		return nil, fmt.Errorf("timing a port module: %w", ErrNotImplemented)
	}
	return b, nil
}

var (
	harnessMu sync.RWMutex
	harness   Harness
)

// SetHarness installs the harness. Its package calls it from init.
func SetHarness(h Harness) {
	harnessMu.Lock()
	defer harnessMu.Unlock()
	harness = h
}

// TheHarness returns the installed harness, or ErrNotImplemented.
func TheHarness() (Harness, error) {
	harnessMu.RLock()
	defer harnessMu.RUnlock()
	if harness == nil {
		return nil, fmt.Errorf("the record and diff harness: %w", ErrNotImplemented)
	}
	return harness, nil
}

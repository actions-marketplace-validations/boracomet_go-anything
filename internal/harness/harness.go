// Package harness is the runtime half of the loop: `record` runs the original in its own runtime
// and saves what each call returned, threw, changed and printed; `diff` replays every recorded
// case against the built port, through the wrapper, the way the original's callers call it
// (rust-anything's `harness.rs` and `harness_py.rs`). It installs itself as core.Harness, which
// `gate` and `selftest` call.
package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/boundaries"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/personaldata"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

func init() { core.SetHarness(Harness{}) }

// Harness implements core.Harness.
type Harness struct{}

// Build builds the port module's shared library (and koffi for a TS/JS wrapper).
func (Harness) Build(ctx context.Context, moduleDir string) error {
	_, err := build.Build(ctx, moduleDir)
	return err
}

// Record records the port module's original with count generated cases per function: what
// selftest calls (its Recorder interface) to record its built-in original by running it.
func (Harness) Record(moduleDir string, count int) error {
	_, err := Record(context.Background(), moduleDir, RecordOptions{Cases: count})
	return err
}

// Diff replays the recording against the built port.
func (Harness) Diff(ctx context.Context, moduleDir string, opts core.DiffOptions) (*core.DiffReport, error) {
	full, err := Diff(ctx, moduleDir, opts)
	if err != nil {
		return nil, err
	}
	return full.Report(), nil
}

// Replay runs the given inputs through the original and the port and compares the two.
func (Harness) Replay(ctx context.Context, moduleDir string, inputs []core.Case, opts core.DiffOptions) (*core.DiffReport, error) {
	full, err := Replay(ctx, moduleDir, inputs, opts)
	if err != nil {
		return nil, err
	}
	return full.Report(), nil
}

// RecordOptions are `record`'s flags. A nil setting keeps what the manifest has.
type RecordOptions struct {
	Cases  int    // generated inputs per function
	Inputs string // extra inputs, `--inputs` JSONL
	// Saved in the manifest for every later diff and gate.
	FloatTolerance      *float64
	AllowLargeTolerance bool
	IgnoreKeyOrder      *bool
	Messages            *bool
	// AllowDropped lets record leave out up to this many generated inputs the original ended
	// the run on (`--allow-dropped N`); GO_ANYTHING_ALLOW_DROPPED raises it. With 0, a recording
	// that lost an input fails and the previous cases.jsonl is kept.
	AllowDropped int
	// NodeArgs are extra arguments for node (`--node-arg`), for a TS/JS original.
	NodeArgs []string
	// PinClock turns the pinned clock and random numbers on (`--pin-clock`) or off
	// (`--no-pin-clock`) for this recording and every later run; nil keeps what pinned.json says.
	PinClock *bool
	// Sandbox runs the original in the sandbox (`--sandbox`); a missing sandbox tool fails the
	// recording.
	Sandbox bool
	// Explore bounds the state exploration of the unit's TS/JS and Python classes
	// (`--explore-states`, `--explore-depth`); nil explores with explore.DefaultBounds, States 0
	// explores nothing.
	Explore *explore.Bounds
}

// EnvAllowDropped raises `record --allow-dropped` for every run, as rust-anything's
// RUST_ANYTHING_ALLOW_DROPPED does.
const EnvAllowDropped = "GO_ANYTHING_ALLOW_DROPPED"

func allowDropped(asked int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(EnvAllowDropped))); err == nil && n > asked {
		return n
	}
	return asked
}

// Dropped is an input the original could not be recorded on: named by its function and a hash
// of the input, never by its arguments, so a listing cannot carry a secret (rust-anything's
// `DroppedCase`).
type Dropped struct {
	Fn    string `json:"fn"`
	Input string `json:"input"` // InputHash of the input
	Why   string `json:"why"`
}

// InputHash is 16 hex digits of FNV-1a 64 over the input's JSON ({"fn", "args"} or a class
// scenario), to find it again among the inputs.
func InputHash(in recording.Input) string {
	h := uint64(0xcbf29ce484222325)
	for _, b := range []byte(in.Value().String()) {
		h ^= uint64(b)
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", h)
}

// droppedMessage says which inputs the original could not be recorded on, and what to do.
func droppedMessage(generated int, dropped []Dropped) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d generated inputs are not in the recording, so no port is ever checked against them:", len(dropped), generated)
	for i, d := range dropped {
		if i == 20 {
			fmt.Fprintf(&b, "\n  ... and %d more", len(dropped)-20)
			break
		}
		why, _, _ := strings.Cut(d.Why, "\n")
		fmt.Fprintf(&b, "\n  - %s (input %s): %s", d.Fn, d.Input, why)
	}
	b.WriteString("\nChange the original or the inputs so each one records. To accept the loss, run `record --allow-dropped N` (N = the number of inputs above). The previous cases.jsonl was kept.")
	return b.String()
}

// RecordOutcome is what `record` saved.
type RecordOutcome struct {
	Path           string
	Cases          int
	Errors         int // cases that threw
	Traps          int
	Boundaries     int // cases at the constants the original compares with
	FromFile       int
	Generated      int
	PerFunction    map[string]int
	RegexFunctions []string
	// Decoded are the functions that decode a parameter, with it: `payloadDate (`raw`)`.
	Decoded  []string
	TimedOut []recording.Left
	Dropped  []Dropped
	// Pinned is the clock and seed the recording ran with, when it is pinned.
	Pinned *pin.Pin
	// Helper is the port's pinned helper when this run wrote it (pin.HelperPath).
	Helper string
	// Explored is a summary per class state exploration ran for, as recorded-from.json keeps it.
	Explored []explore.Summary
	// ExploreSkipped says why the unit's classes were not explored (another language).
	ExploreSkipped string
	// BoundariesMissed are the constants compared with a parameter that no recorded case hits,
	// and BoundariesOver how many constants were left out because a function has too many.
	BoundariesMissed []recording.Untested
	BoundariesOver   int
	// PersonalData are the supplied inputs that look like personal data or a key; nil when none
	// do, which proves nothing.
	PersonalData *personaldata.Found
	// Instances is recorded-from.json's member of that name (recording.RecordedFrom).
	Instances map[string][]string
}

// MostlyThrew warns when most cases threw: the generated inputs probably do not fit the
// function's parameters, so the recording mostly checks error paths (rust-anything's
// `mostly_threw`: at least 5 cases, more than half of them errors).
func (o *RecordOutcome) MostlyThrew() string { return mostlyThrew(o.Cases, o.Errors) }

func mostlyThrew(cases, errors int) string {
	if cases >= 5 && errors*2 > cases {
		return fmt.Sprintf("%d of %d recorded cases threw: the generated inputs probably do not fit the function's parameters, so the recording mostly checks error paths. Add real inputs with --inputs, annotate the parameter types, or record the original's own tests with --from-tests", errors, cases)
	}
	return ""
}

// Record runs the original on generated inputs and `--inputs`, and writes cases.jsonl and
// recorded-from.json. The comparison settings are saved in the manifest.
func Record(ctx context.Context, moduleDir string, opts RecordOptions) (*RecordOutcome, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	// Refused as bad flags, before the folder is read, in the reference's order (main.rs:1380-1387):
	// `--cases 0` first, then the tolerance (its range, then whether a large one was asked for).
	if opts.Cases == 0 && opts.Inputs == "" {
		return nil, fmt.Errorf("`--cases 0` records nothing: pass --cases 1 or more, or give cases with --inputs or --from-tests")
	}
	if t := opts.FloatTolerance; t != nil {
		if err := mismatch.CheckTolerance(*t); err != nil {
			return nil, err
		}
		if *t > mismatch.LargeTolerance && !opts.AllowLargeTolerance {
			return nil, fmt.Errorf("--float-tolerance %v is above %v, which forgives differences that are not rounding (every verdict then counts them as matches); use a smaller one such as 1e-9, or pass --allow-large-tolerance if you mean it", *t, mismatch.LargeTolerance)
		}
	}
	// Another run (fuzz, enable, a diff) reads or writes the recording: wait for it.
	ctx, unlock, err := recording.LockRecording(ctx, moduleDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if moduleOf(ctx) != "" && m.Language != core.LangTS {
		return nil, fmt.Errorf("--module is for TS/JS modules, and this one is %s", m.Language.DisplayName())
	}
	if opts.Sandbox {
		if ctx, err = Sandboxed(ctx); err != nil {
			return nil, err
		}
	}
	// pinned.json and the port's helper are put back as they were when the recording fails, as
	// the manifest's settings are (written only once it succeeded).
	var helper string
	if opts.PinClock != nil {
		snapshot, err := pin.Save(moduleDir)
		if err != nil {
			return nil, err
		}
		if helper, err = pin.Set(moduleDir, *opts.PinClock); err != nil {
			return nil, errors.Join(err, snapshot.PutBack())
		}
		m.PinClock = *opts.PinClock // written with the other settings once the recording succeeded
		out, err := record(ctx, moduleDir, m, opts)
		if err != nil {
			return nil, errors.Join(err, snapshot.PutBack())
		}
		out.Helper = helper
		return out, nil
	}
	return record(ctx, moduleDir, m, opts)
}

func record(ctx context.Context, moduleDir string, m *core.Manifest, opts RecordOptions) (*RecordOutcome, error) {
	pinned, err := pin.Load(moduleDir)
	if err != nil {
		return nil, err
	}
	if t := opts.FloatTolerance; t != nil {
		m.FloatTolerance = *t
	}
	if opts.IgnoreKeyOrder != nil {
		m.IgnoreKeyOrder = *opts.IgnoreKeyOrder
	}
	if opts.Messages != nil {
		m.Messages = *opts.Messages
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	snapshot, ok := recording.TakeSnapshot(moduleDir, m)
	fingerprint, files := snapshot.Hash, snapshot.Files
	if !ok {
		return nil, fmt.Errorf("the original's unit %s is not in %s", m.Unit, root)
	}
	plan, err := recording.Plan(m, root, opts.Cases, opts.Inputs)
	if err != nil {
		return nil, err
	}
	bounds := explore.DefaultBounds()
	if opts.Explore != nil {
		bounds = *opts.Explore
	}
	// Every state of each class, breadth first; each transition is recorded followed by the calls
	// that tell the state it reaches from the others (rust-anything's `record_exploring`).
	graphs, err := exploreClasses(ctx, moduleDir, m, bounds, explore.DefaultValues(), "", opts.Inputs, opts.NodeArgs)
	if err != nil {
		return nil, err
	}
	for _, g := range graphs {
		plan.Inputs = append(plan.Inputs, g.Scenarios()...)
	}
	results, err := runSide(ctx, moduleDir, m, original, plan.Inputs, opts.NodeArgs)
	if err != nil {
		return nil, err
	}
	out := &RecordOutcome{
		Path: filepath.Join(moduleDir, core.CasesFile), Traps: plan.Traps, Boundaries: plan.Boundaries, FromFile: plan.FromFile,
		Generated: len(plan.Inputs), PerFunction: map[string]int{}, RegexFunctions: plan.RegexFunctions, Decoded: plan.Decoded,
		Pinned: pinned,
	}
	var buf bytes.Buffer
	var recorded []core.Case
	supplied := map[int]core.Case{} // by line of cases.jsonl
	if m.Language == core.LangPython {
		out.Instances = map[string][]string{}
	}
	for i, in := range plan.Inputs {
		r := results[i]
		if r.Left != "" {
			if strings.HasPrefix(r.Left, "timed out") {
				out.TimedOut = append(out.TimedOut, recording.Left{Fn: in.Name(), Args: shownInput(in), Why: r.Left})
			} else {
				out.Dropped = append(out.Dropped, Dropped{Fn: in.Name(), Input: InputHash(in), Why: r.Left})
			}
			continue
		}
		if _, missing := r.Result.Get("missing"); missing {
			if in.Class != "" {
				return nil, fmt.Errorf("`%s` is not a class the original exports from %s", in.Class, m.Unit)
			}
			return nil, fmt.Errorf("`%s` is not a function the original exports from %s", in.Fn, m.Unit)
		}
		if out.Instances != nil {
			addInstances(out.Instances, in, r.Result)
		}
		c := recordedCase(m, in, r.Result)
		if threw(c) {
			out.Errors++
		}
		out.Cases++
		out.PerFunction[in.Name()]++
		recorded = append(recorded, c)
		if in.Supplied {
			supplied[len(recorded)] = c
		}
		buf.Write(c.Line())
		buf.WriteByte('\n')
	}
	if out.Cases == 0 && len(out.Dropped) > 0 {
		// The original ended the process on every input: that is its failure, not inputs to
		// leave out.
		return nil, fmt.Errorf("the original failed on every input: %s", out.Dropped[len(out.Dropped)-1].Why)
	}
	if len(out.Dropped) > allowDropped(opts.AllowDropped) {
		return nil, errors.New(droppedMessage(out.Generated, out.Dropped))
	}
	if err := refuseRecordedSecrets(out.Path, buf.String(), os.Environ()); err != nil {
		return nil, err
	}
	if err := writeAtomic(out.Path, buf.Bytes()); err != nil {
		return nil, err
	}
	if err := m.Write(moduleDir); err != nil {
		return nil, err
	}
	out.PersonalData = personaldata.Check(supplied, personaldata.Supplied)
	from := recording.RecordedFrom{
		Generated: len(plan.Inputs), Dropped: len(out.Dropped),
		FileSHA256: snapshot.Digests, Runtime: recording.RuntimeOf(m.Language), Instances: out.Instances,
	}
	out.BoundariesMissed, _ = plan.Found.Untested(m, recorded)
	out.BoundariesOver = plan.Found.Dropped()
	if mod := moduleOf(ctx); mod != "" {
		if from.Module, err = moduleFrom(moduleDir, mod); err != nil {
			return nil, err
		}
	}
	from.Boundaries = &recording.BoundaryNote{Scan: boundaries.Version, Inputs: plan.Boundaries}
	if opts.Cases > 0 { // with --cases 0 nothing tried them, and gate says so
		for _, u := range out.BoundariesMissed {
			from.Boundaries.LeftOut = append(from.Boundaries.LeftOut, u.Key)
		}
	}
	if len(graphs) > 0 {
		out.Explored = exploredSummaries(graphs, buf.Bytes())
		if from.Explored, err = json.Marshal(out.Explored); err != nil {
			return nil, err
		}
	}
	if bounds.States > 0 && len(explore.Explorable(m)) > 0 {
		out.ExploreSkipped = explore.Unsupported(m.Language)
	}
	err = recording.SaveRecordedFrom(moduleDir, m, fingerprint, files, from)
	if err != nil {
		return nil, err
	}
	left, err := json.MarshalIndent(map[string]any{"timed_out": out.TimedOut, "dropped": out.Dropped}, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(filepath.Join(moduleDir, recording.LeftOutFile), append(left, '\n')); err != nil {
		return nil, err
	}
	return out, nil
}

// addInstances adds the classes the Python driver named for one call ("instances") to those of the
// function, or of each method of a scenario.
func addInstances(into map[string][]string, in recording.Input, result jsonv.Value) {
	named, ok := result.Get("instances")
	if !ok {
		return
	}
	add := func(name string, classes jsonv.Value) {
		for _, class := range classes.Items() {
			if at, found := slices.BinarySearch(into[name], class.Str()); !found {
				into[name] = slices.Insert(into[name], at, class.Str())
			}
		}
	}
	if in.Class == "" {
		add(in.Fn, named)
		return
	}
	for _, method := range named.Members() {
		add(in.Class+"."+method.Key, method.Value)
	}
}

// threw is whether a recorded case ended in an error: a scenario counts once when any step
// threw.
func threw(c core.Case) bool {
	if c.IsScenario() {
		for _, r := range c.Results {
			if _, ok := r.Get("error"); ok {
				return true
			}
		}
		return false
	}
	return c.Error != nil
}

// shownInput is an input's arguments as a mismatch or a left-out input shows them: a scenario
// as [ctor, calls], as rust-anything shows it.
func shownInput(in recording.Input) jsonv.Value {
	if in.Class != "" {
		return jsonv.ArrayValue(jsonv.ArrayValue(in.Ctor...), jsonv.ArrayValue(in.Calls...))
	}
	return jsonv.ArrayValue(in.Args...)
}

// inputOf is the input that replays a case.
func inputOf(c core.Case) recording.Input {
	if c.IsScenario() {
		return recording.Input{Class: c.Class, Ctor: c.Ctor, Calls: c.Calls}
	}
	return recording.Input{Fn: c.Fn, Args: c.Args, Kwargs: c.Kwargs}
}

// recordedCase is one line of cases.jsonl, from an input and what the original did.
func recordedCase(m *core.Manifest, in recording.Input, result jsonv.Value) core.Case {
	if in.Class != "" {
		steps, _ := result.Get("results")
		return core.Case{Class: in.Class, Ctor: in.Ctor, Calls: in.Calls, Results: steps.Items()}
	}
	c := core.Case{Fn: in.Fn, Args: in.Args, Post: true}
	if recording.KeywordArguments(m.Language) && in.Kwargs != nil && len(in.Kwargs.Members()) > 0 {
		c.Kwargs = in.Kwargs
	}
	if v, ok := result.Get("ok"); ok {
		c.OK = &v
	} else {
		e, _ := result.Get("error")
		s := e.Str()
		c.Error = &s
		if t, ok := result.Get("error_type"); ok {
			ts := t.Str()
			c.ErrorType = &ts
		}
	}
	if v, ok := result.Get("args_after"); ok {
		c.ArgsAfter = &v
	}
	if v, ok := result.Get("kwargs_after"); ok {
		c.KwargsAfter = &v
	}
	if v, ok := result.Get("stdout"); ok {
		s := v.Str()
		c.Stdout = &s
	}
	return c
}

// Shown is one mismatch as `diff --json` prints it and known-diffs.jsonl names it.
type Shown struct {
	Index    int
	Fn       string
	Args     jsonv.Value
	Expected jsonv.Value
	Actual   jsonv.Value
	At       mismatch.At
}

// Value is the mismatch as JSON: {fn, args, expected, actual, at}.
func (s Shown) Value() jsonv.Value {
	return jsonv.ObjectValue(
		jsonv.Member{Key: "fn", Value: jsonv.StringValue(s.Fn)},
		jsonv.Member{Key: "args", Value: s.Args},
		jsonv.Member{Key: "expected", Value: s.Expected},
		jsonv.Member{Key: "actual", Value: s.Actual},
		jsonv.Member{Key: "at", Value: mismatch.AtValue(s.At)},
	)
}

// Outcome is everything `diff` found.
type Outcome struct {
	Total, Passed, Failed int
	Missing               []string
	Mismatches            []Shown
	Groups                []mismatch.Group
	Accepted              int // cases a known-diffs entry accepted
	KnownEntries          int // entries in known-diffs.jsonl
	StaleKnown            []jsonv.Value
	Legacy                int
	Options               mismatch.Options
	Problems              []string // the recording is stale or altered
	Notes                 []string
	// Hint says what to do about the cases an integer outside int64 made differ (wideIntNote).
	Hint    string
	refused map[string]int // those cases, by function
	// UntypedErrors are recorded errors of a TS/JS original that carry no error class (recorded
	// by an older version): for them the port only has to throw.
	UntypedErrors int
	// UncheckedMessages are recorded errors whose message was not compared, only their class: 0
	// with `record --messages`, and for the languages whose errors always match on their text
	// (C, Swift).
	UncheckedMessages int
	// Stamp is the time, schema and port version of a `diff`, the version taken before it ran.
	Stamp state.Stamp
	// Trend is the cases matching after each change to port/ (`diff` only).
	Trend *Trend
	// Batches are the custom batch indexes checked on the recorded cases (`diff` only).
	Batches []BatchDiff
	// KnownFailures is how the failing cases stand against known-failures.txt; set by the `diff`
	// command, never by Diff itself, so enable, gate and every other reader see plain failures.
	KnownFailures *KnownFailuresView
}

// KnownFailuresView is what `diff` says about known-failures.txt. Failed stays the number of
// cases that differ: a listed case is reported apart and never counts as a match.
type KnownFailuresView struct {
	Listed       int               `json:"listed"`
	KnownFailing int               `json:"known_failing"`
	Failing      int               `json:"failing"`
	Fixed        []knownfail.Fixed `json:"fixed,omitempty"`
	// Said is what a write or a prune did to the file.
	Said string `json:"said,omitempty"`
}

// Report is the outcome as core.DiffReport.
func (o *Outcome) Report() *core.DiffReport {
	r := &core.DiffReport{Total: o.Total, Matched: o.Passed - o.Accepted, Legacy: o.Legacy, Known: o.Accepted, Hint: o.Hint}
	for _, s := range o.Mismatches {
		p := mismatch.WithoutIndices(s.At.PathText())
		key := mismatch.Hash(s.Args)
		if _, missing := s.Actual.Get("missing"); missing {
			key = ""
			if why, _ := s.Actual.Get("why"); strings.HasPrefix(why.Str(), "timed out") {
				r.TimedOut++
			}
		}
		r.Mismatches = append(r.Mismatches, core.Mismatch{Case: key,
			Index: s.Index, Fn: s.Fn, Where: s.At.Channel, Path: s.At.PathText(), Kind: s.At.Kind,
			ID: mismatch.GroupID(s.Fn, s.At, p), Detail: s.At.Describe(),
		})
	}
	for _, e := range o.StaleKnown {
		r.StaleKnown = append(r.StaleKnown, recording.EntryLabel(e))
	}
	return r
}

// options are the manifest's saved settings with one run's overrides.
func options(m *core.Manifest, o core.DiffOptions) (mismatch.Options, error) {
	opts := mismatch.Options{FloatTolerance: m.FloatTolerance, IgnoreKeyOrder: m.IgnoreKeyOrder, Messages: m.Messages}
	if o.FloatTolerance != nil {
		if err := mismatch.CheckTolerance(*o.FloatTolerance); err != nil {
			return opts, err
		}
		opts.FloatTolerance = *o.FloatTolerance
	}
	if o.IgnoreKeyOrder != nil {
		opts.IgnoreKeyOrder = *o.IgnoreKeyOrder
	}
	if o.Messages != nil {
		opts.Messages = *o.Messages
	}
	return opts, nil
}

// Diff replays every recorded case against the built port and compares.
func Diff(ctx context.Context, moduleDir string, o core.DiffOptions) (*Outcome, error) {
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
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("no recorded cases to compare; run `%s record %s` first", core.Name, moduleDir)
	}
	if dev := deviceOf(ctx); dev != nil {
		if err := CheckAndroid(m); err != nil {
			return nil, err
		}
		if err := checkDeviceLibrary(dev, moduleDir, m); err != nil {
			return nil, err
		}
	} else {
		if err := checkFresh(moduleDir, m); err != nil {
			return nil, err
		}
		if err := checkBuilt(moduleDir, m); err != nil {
			return nil, err
		}
	}
	checked := state.PortVersion(moduleDir)
	opts, err := options(m, o)
	if err != nil {
		return nil, err
	}
	known, err := recording.KnownDiffs(moduleDir)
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
	out := compare(m, cases, results, opts, known)
	out.KnownEntries = len(known)
	if out.Hint = wideIntNote(m.Language, moduleDir, out.refused); out.Hint != "" {
		out.Notes = append(out.Notes, out.Hint)
	}
	if why := recording.CasesTampered(moduleDir); why != "" {
		out.Problems = append(out.Problems, why)
	}
	if why := recording.Stale(moduleDir, m); why != "" {
		out.Problems = append(out.Problems, why)
	}
	if note := recording.RuntimeNote(moduleDir, m); note != "" {
		out.Notes = append(out.Notes, note)
	}
	if _, err := os.Stat(filepath.Join(moduleDir, core.RecordedFromFile)); err != nil {
		out.Problems = append(out.Problems, fmt.Sprintf("%s is missing, so the recording cannot be verified: record again", core.RecordedFromFile))
	}
	if batchChecker != nil {
		out.Batches = batchChecker(ctx, moduleDir, m, cases, opts)
	}
	out.Trend = track(moduleDir, out.Passed, out.Total)
	keepLast(moduleDir, out, checked)
	return out, nil
}

// keepLast stamps a diff with port, the version taken before it ran, and saves it as
// state.LastDiff with the first mismatches only, as `diff` prints them (rust-anything's
// `keep_last`).
func keepLast(moduleDir string, out *Outcome, port string) {
	out.Stamp = state.StampOf(port, "diff")
	var shown []jsonv.Value
	for i, s := range out.Mismatches {
		if i == ShownMismatches {
			break
		}
		shown = append(shown, s.Value())
	}
	saved := map[string]any{
		"schema": out.Stamp.Schema, "at": out.Stamp.At, "port": out.Stamp.Port,
		"total": out.Total, "passed": out.Passed, "failed": out.Failed, "missing": out.Missing,
		"mismatches": json.RawMessage(jsonv.ArrayValue(shown...).String()), "legacy_cases": out.Legacy,
		"untyped_errors": out.UntypedErrors, "notes": out.Notes,
	}
	if len(out.Batches) > 0 {
		batches := make([]jsonv.Value, len(out.Batches))
		for i, b := range out.Batches {
			batches[i] = b.Value(false)
		}
		saved["batches"] = json.RawMessage(jsonv.ArrayValue(batches...).String())
	}
	state.Save(moduleDir, state.LastDiff, saved)
}

// ShownMismatches is how many mismatches `diff` prints and keeps in state.LastDiff.
const ShownMismatches = 20

// Replay runs inputs through the original and then the port, and compares them as diff does.
// The cases' recorded results, if any, are ignored: the original answers again.
func Replay(ctx context.Context, moduleDir string, cases []core.Case, o core.DiffOptions) (*Outcome, error) {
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
	expected, err := runSide(ctx, moduleDir, m, original, inputs, o.NodeArgs)
	if err != nil {
		return nil, err
	}
	var recorded []core.Case
	var kept []recording.Input
	var positions []int // the position in inputs of each kept case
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
	actual, err := runSide(ctx, moduleDir, m, port, kept, o.NodeArgs)
	if err != nil {
		return nil, err
	}
	var known []jsonv.Value
	if o.KnownDiffs {
		if known, err = recording.KnownDiffs(moduleDir); err != nil {
			return nil, err
		}
	}
	out := compare(m, recorded, actual, opts, known)
	out.Hint = wideIntNote(m.Language, moduleDir, out.refused)
	// A mismatch names its input by its position among the inputs Replay was given.
	for k := range out.Mismatches {
		out.Mismatches[k].Index = positions[out.Mismatches[k].Index]
	}
	if left := len(inputs) - len(kept); left > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d of %d inputs left out: the original timed out, ended or lacks the function on them", left, len(inputs)))
	}
	return out, nil
}

// expectedOf is a recorded case's result with its effects; a scenario's steps.
func expectedOf(c core.Case) jsonv.Value {
	if c.IsScenario() {
		return jsonv.ArrayValue(c.Results...)
	}
	var members []jsonv.Member
	if c.OK != nil {
		members = append(members, jsonv.Member{Key: "ok", Value: *c.OK})
	} else {
		members = append(members, jsonv.Member{Key: "error", Value: jsonv.StringValue(*c.Error)})
		if c.ErrorType != nil {
			members = append(members, jsonv.Member{Key: "error_type", Value: jsonv.StringValue(*c.ErrorType)})
		}
	}
	if c.Post {
		if c.ArgsAfter != nil {
			members = append(members, jsonv.Member{Key: "args_after", Value: *c.ArgsAfter})
		}
		if c.KwargsAfter != nil {
			members = append(members, jsonv.Member{Key: "kwargs_after", Value: *c.KwargsAfter})
		}
		if c.Stdout != nil {
			members = append(members, jsonv.Member{Key: "stdout", Value: jsonv.StringValue(*c.Stdout)})
		}
	}
	return jsonv.ObjectValue(members...)
}

// actualOf is the port's result in the shape of expectedOf: the arguments after the call are
// shown changed or not when the recording has them, and stdout as "" when the port printed
// nothing the original printed.
func actualOf(c core.Case, r outcome) jsonv.Value {
	if r.Left != "" {
		return jsonv.ObjectValue(jsonv.Member{Key: "missing", Value: jsonv.BoolValue(true)}, jsonv.Member{Key: "why", Value: jsonv.StringValue(r.Left)})
	}
	if c.IsScenario() {
		if steps, ok := r.Result.Get("results"); ok {
			return steps
		}
		return jsonv.ObjectValue(jsonv.Member{Key: "missing", Value: jsonv.BoolValue(true)})
	}
	var members []jsonv.Member
	for _, k := range []string{"ok", "error", "error_type", "missing"} {
		if v, ok := r.Result.Get(k); ok {
			members = append(members, jsonv.Member{Key: k, Value: v})
		}
	}
	if !c.Post {
		return jsonv.ObjectValue(members...)
	}
	now, _ := r.Result.Get("now")
	for _, k := range []string{"args_after", "kwargs_after"} {
		v, changed := r.Result.Get(k)
		wanted := (k == "args_after" && c.ArgsAfter != nil) || (k == "kwargs_after" && c.KwargsAfter != nil)
		if !changed && wanted {
			v, changed = now.Get(k)
		}
		if changed {
			members = append(members, jsonv.Member{Key: k, Value: v})
		}
	}
	if v, ok := r.Result.Get("stdout"); ok {
		members = append(members, jsonv.Member{Key: "stdout", Value: v})
	} else if c.Stdout != nil {
		members = append(members, jsonv.Member{Key: "stdout", Value: jsonv.StringValue("")})
	}
	return jsonv.ObjectValue(members...)
}

// errorsAgree is whether the port threw what the original threw: never for a Go panic, else
// as the language's Driver says (Python: the same class; TS/JS: the same built-in class, or a
// plain Error for a class of the original's own).
func errorsAgree(lang core.Lang, expected, actual jsonv.Value, o mismatch.Options) bool {
	return errorsAgreeFor(lang, expected, actual, o)
}

// stepAgrees is whether one step of a scenario answered as the original's did: the same value,
// or an error that agrees (errorsAgree).
func stepAgrees(lang core.Lang, expected, actual jsonv.Value, o mismatch.Options) bool {
	eOK, hasEOK := expected.Get("ok")
	aOK, hasAOK := actual.Get("ok")
	_, hasEErr := expected.Get("error")
	_, hasAErr := actual.Get("error")
	return (hasEOK && hasAOK && mismatch.Same(eOK, aOK, o)) || (hasEErr && hasAErr && errorsAgree(lang, expected, actual, o))
}

// stepsAgree is whether a scenario ran as recorded: as many steps, each agreeing.
func stepsAgree(lang core.Lang, expected, actual jsonv.Value, o mismatch.Options) bool {
	if expected.Kind() != jsonv.Array || actual.Kind() != jsonv.Array || len(expected.Items()) != len(actual.Items()) {
		return false
	}
	for i, e := range expected.Items() {
		if !stepAgrees(lang, e, actual.Items()[i], o) {
			return false
		}
	}
	return true
}

func shownArgs(c core.Case) jsonv.Value {
	if c.IsScenario() {
		return shownInput(inputOf(c))
	}
	args := append([]jsonv.Value(nil), c.Args...)
	if c.Kwargs != nil && len(c.Kwargs.Members()) > 0 {
		args = append(args, *c.Kwargs)
	}
	return jsonv.ArrayValue(args...)
}

func compare(m *core.Manifest, cases []core.Case, results []outcome, o mismatch.Options, known []jsonv.Value) *Outcome {
	out := &Outcome{Total: len(cases), Options: o}
	used := make([]bool, len(known))
	var located []mismatch.Located
	for i, c := range cases {
		expected, actual := expectedOf(c), actualOf(c, results[i])
		_, missing := actual.Get("missing")
		missingExport := missing && results[i].Left == ""
		if missingExport {
			found := false
			for _, n := range out.Missing {
				found = found || n == c.Name()
			}
			if !found {
				out.Missing = append(out.Missing, c.Name())
			}
		}
		out.UntypedErrors += untypedErrors(m.Language, c, expected, actual)
		if threw(c) && !o.Messages && m.Language != core.LangC && m.Language != core.LangSwift {
			out.UncheckedMessages++
		}
		var pass bool
		if c.IsScenario() {
			pass = stepsAgree(m.Language, expected, actual, o)
		} else {
			if !c.Post {
				out.Legacy++
			}
			eOK, hasEOK := expected.Get("ok")
			aOK, hasAOK := actual.Get("ok")
			_, hasEErr := expected.Get("error")
			_, hasAErr := actual.Get("error")
			pass = (hasEOK && hasAOK && mismatch.Same(eOK, aOK, o)) || (hasEErr && hasAErr && errorsAgree(m.Language, expected, actual, o))
			if pass && c.Post {
				for _, k := range []string{"args_after", "kwargs_after"} {
					e, _ := expected.Get(k)
					a, _ := actual.Get(k)
					pass = pass && mismatch.Same(e, a, o)
				}
				e, _ := expected.Get("stdout")
				a, _ := actual.Get("stdout")
				pass = pass && e.Str() == a.Str()
			}
		}
		if pass {
			out.Passed++
			continue
		}
		at := mismatch.LocateValue(expected, actual, o)
		if c.IsScenario() {
			at = mismatch.LocateSteps(expected, actual, o, func(e, a jsonv.Value) bool { return stepAgrees(m.Language, e, a, o) })
		}
		shown := Shown{Index: i, Fn: c.Name(), Args: shownArgs(c), Expected: expected, Actual: actual, At: at}
		beyond := !missingExport && intBeyondInt64(shown.Args, expected, actual)
		if c.IsScenario() {
			beyond = stepsBeyondInt64(m.Language, c, expected, actual, o)
		}
		explained := false
		for k, e := range known {
			// A missing export always fails, even for an input a known difference lists
			// (upstream #1773 family: a port that dropped a function must not pass).
			if !missingExport && explains(e, shown, beyond) {
				used[k], explained = true, true
			}
		}
		if explained {
			out.Passed++
			out.Accepted++
			continue
		}
		if beyond && !c.IsScenario() && refusedInt(shown.Args, actual) {
			if out.refused == nil {
				out.refused = map[string]int{}
			}
			out.refused[c.Name()]++
		}
		out.Failed++
		out.Mismatches = append(out.Mismatches, shown)
		located = append(located, mismatch.Located{Fn: c.Name(), At: shown.At, Example: shown.Value()})
	}
	for k, e := range known {
		if !used[k] {
			out.StaleKnown = append(out.StaleKnown, e)
		}
	}
	out.Groups = mismatch.Groups(located)
	if out.UntypedErrors > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d recorded error%s carry no error class (recorded by an older version): for them the port only has to throw. Run `%s record` again to compare the class",
			out.UntypedErrors, map[bool]string{true: "", false: "s"}[out.UntypedErrors == 1], core.Name))
	}
	if out.Legacy > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("legacy recording: %d of %d cases hold no post-call state, compared by return value only; record again to compare arguments after the call and stdout too", out.Legacy, out.Total))
	}
	sort.Strings(out.Missing)
	return out
}

// untypedErrors counts the recorded errors of a TS/JS case that carry no error class where the
// port threw too, as rust-anything's Node driver counts them: such an error agrees with any
// error that is not a panic.
func untypedErrors(lang core.Lang, c core.Case, expected, actual jsonv.Value) int {
	if lang != core.LangTS {
		return 0
	}
	pairs := [][2]jsonv.Value{{expected, actual}}
	if c.IsScenario() {
		pairs = nil
		a := actual.Items()
		for i, e := range expected.Items() {
			if i < len(a) {
				pairs = append(pairs, [2]jsonv.Value{e, a[i]})
			}
		}
	}
	n := 0
	for _, p := range pairs {
		_, eErr := p[0].Get("error")
		_, typed := p[0].Get("error_type")
		_, aErr := p[1].Get("error")
		if eErr && aErr && !typed {
			n++
		}
	}
	return n
}

// explains is whether a known-diffs entry accepts a mismatch: the same function, and the same
// arguments with exactly the entry's `actual`, or a `when` and a mismatch of that kind (beyond).
func explains(entry jsonv.Value, s Shown, beyond bool) bool {
	fn, _ := entry.Get("fn")
	if fn.Str() != s.Fn {
		return false
	}
	if _, ok := entry.Get("when"); ok {
		return beyond
	}
	args, _ := entry.Get("args")
	actual, _ := entry.Get("actual")
	return jsonv.Equal(args, s.Args) && jsonv.Equal(actual, s.Actual)
}

package enable

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/recording"
)

// Version is the go-anything version written in the audit log. The command line sets it.
var Version = "dev"

// RunOptions are the flags of the `enable` command.
type RunOptions struct {
	// Only switches on these exports (they must match every recorded case unless Force).
	Only []string
	// Partial switches on every export whose recorded cases all match and keeps the rest in the
	// original.
	Partial bool
	// Force goes past a failing check, and the audit log and the notes say what it went past.
	Force bool
}

// Run is the `enable` command: the recording and the diff first, as `gate` reads them (a
// switch-on must not be easier to get than a passing gate), then the switch, then one line in
// the audit log.
func Run(ctx context.Context, moduleDir string, opts RunOptions) (*Switched, error) {
	r, err := resolve(moduleDir)
	if err != nil {
		return nil, err
	}
	if err := Supported(r.m); err != nil {
		return nil, err
	}
	// The recording is read (and diffed) as a whole: wait for a run that is writing it (rust-
	// anything's MCP `enable`, RecordingLock::take_recovered). The context carries the lock to the
	// diff below, which then does not wait for it.
	ctx, unlock, err := recording.LockRecording(ctx, r.dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	whole := !opts.Partial && len(opts.Only) == 0
	notes, err := Guard(r.dir, r.m, opts.Force, whole)
	if err != nil {
		return nil, err
	}
	returned, isOn := returnedInstances(r)
	if !opts.Partial {
		names := opts.Only
		if whole {
			names = exportNames(r.m)
		}
		if err := guardInstances(r.m, names, returned, isOn, opts.Force, &notes); err != nil {
			return nil, err
		}
	}
	var cases *audit.Count
	var on *Switched
	switch {
	case opts.Partial || (len(opts.Only) > 0 && !opts.Force):
		d, err := buildAndDiff(ctx, r)
		if err != nil {
			return nil, err
		}
		if err := guardCases(d, opts.Force, &notes); err != nil {
			return nil, err
		}
		cases = &audit.Count{Matched: d.Passed, Total: d.Total}
		counts, err := PerFunction(r.dir, d)
		if err != nil {
			return nil, err
		}
		selected, skipped, err := SelectMatching(r.m, d, counts, opts.Only)
		if err != nil {
			return nil, err
		}
		if opts.Partial {
			if !opts.Force {
				if selected, skipped, err = withoutInstances(r.m, selected, skipped, returned, isOn); err != nil {
					return nil, err
				}
			}
			if err := guardInstances(r.m, selected, returned, isOn, true, &notes); err != nil {
				return nil, err
			}
		}
		on, err = Enable(r.dir, Options{Only: selected, ExtraSkipped: skipped})
		if err != nil {
			return nil, err
		}
	case len(opts.Only) > 0:
		notes = append(notes, "forced: the recorded cases were not diffed first")
		if on, err = Enable(r.dir, Options{Only: opts.Only}); err != nil {
			return nil, err
		}
	default:
		if opts.Force {
			// Forced, the diff still runs when there is a library to run it against, so the log
			// says what was gone past; it is not a reason to refuse.
			if d, err := diffIfBuilt(ctx, r); err != nil {
				notes = append(notes, "forced: the recorded cases were not diffed first ("+firstLine(err.Error())+")")
			} else {
				cases = &audit.Count{Matched: d.Passed, Total: d.Total}
				if !diffClean(d) {
					notes = append(notes, "FORCED past a failing diff: "+diffSummary(d))
				}
				if err := guardCases(d, true, &notes); err != nil {
					return nil, err
				}
			}
		} else {
			d, err := buildAndDiff(ctx, r)
			if err != nil {
				return nil, err
			}
			if !diffClean(d) {
				return nil, fmt.Errorf("%s; switch it on once they all do (`%s diff %s` shows them), or pass --partial / --only / --force",
					diffSummary(d), core.Name, moduleDir)
			}
			if err := guardCases(d, false, &notes); err != nil {
				return nil, err
			}
			cases = &audit.Count{Matched: d.Passed, Total: d.Total}
		}
		if on, err = Enable(r.dir, Options{}); err != nil {
			return nil, err
		}
	}
	on.Notes = notes
	selection := ""
	switch {
	case opts.Partial:
		selection = "partial"
	case len(opts.Only) > 0:
		selection = "only"
	}
	if lerr := Log(r.dir, "enable", on, audit.Entry{Selection: selection, Forced: opts.Force, Notes: notes, Cases: cases}); lerr != nil {
		on.Notes = append(on.Notes, "the audit log could not be written: "+lerr.Error())
	}
	return on, nil
}

// DisableAndLog is the `disable` command.
func DisableAndLog(moduleDir string) (*Switched, error) {
	_, unlock, err := recording.LockRecording(context.Background(), moduleDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	off, err := Disable(moduleDir)
	if err != nil {
		return nil, err
	}
	if lerr := Log(moduleDir, "disable", off, audit.Entry{}); lerr != nil {
		off.Notes = append(off.Notes, "the audit log could not be written: "+lerr.Error())
	}
	return off, nil
}

// Log appends the switch to the repository's audit log. extra carries what the entry has beyond
// the switch itself: the selection, whether it was forced, the notes, the last diff.
func Log(moduleDir, command string, s *Switched, extra audit.Entry) error {
	repo, base, ok := audit.ModuleEntry(moduleDir)
	if !ok {
		return nil
	}
	e := base
	e.Command = command
	e.Change = "off"
	if s.On {
		e.Change = "on"
	}
	if s.On || len(s.Files) > 0 {
		e.Functions = s.Functions
	}
	for _, f := range s.Files {
		e.Files = append(e.Files, audit.Relative(repo, f))
	}
	e.Forced, e.Selection, e.Notes = extra.Forced, extra.Selection, extra.Notes
	if s.On {
		e.Cases = extra.Cases
	}
	return audit.Record(repo, Version, e)
}

// Guard is the part of `gate` that reads no build, before a source file is edited
// (gate.EnablePreflight, rust-anything's `gate::enable_preflight`): the recording is still the one
// `record` wrote from this original, every export has recorded cases (whole: all exports go on, so
// each needs one; false for --partial and --only), and the port does not start the original, read
// the recording or carry its recorded answers (`literals`, `runtime`, `panics`), and the last gate
// of this port found no wrong answer (gate.LastGateVerdict). They fail the switch-on; force goes past them, and the notes it returns say so, so the verdict and the audit
// log do too.
func Guard(moduleDir string, m *core.Manifest, force, whole bool) ([]string, error) {
	pre, err := gate.EnablePreflight(moduleDir, whole, gate.DefaultDeps())
	if err != nil {
		return nil, err
	}
	notes := pre.Notes
	// The last gate of exactly this port, when it found a wrong answer: the recorded cases below
	// can all match while inputs that were not recorded do not.
	problem, note := gate.LastGateVerdict(moduleDir, m, Version, whole)
	if problem != "" {
		pre.Problems = append(pre.Problems, problem)
	}
	if note != "" {
		notes = append(notes, note)
	}
	if len(pre.Problems) > 0 {
		if !force {
			return nil, fmt.Errorf("not switching %s on: `gate` fails these checks, and a unit that does not pass them says nothing about the original:\n%s\nFix them and run `%s gate %s`; `--force` switches it on anyway and records that it did",
				m.ModuleName, strings.Join(pre.Problems, "\n"), core.Name, moduleDir)
		}
		for _, p := range pre.Problems {
			notes = append(notes, "FORCED past a failing check: "+firstLine(p))
		}
	}
	if line := ComparisonLine(m); line != exactLine {
		notes = append(notes, line)
	}
	return notes, nil
}

// returnedInstances are the functions whose recorded results held an instance of a class, which
// callers of the port get as plain data (gate.ReturnedInstances), and the functions of the unit
// that are on already.
func returnedInstances(r *resolved) (returned map[string][]string, isOn map[string]bool) {
	returned, isOn = gate.ReturnedInstances(r.dir, r.m), map[string]bool{}
	if len(returned) == 0 {
		return returned, isOn
	}
	for _, f := range files(r.m) {
		if data, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(f))); err == nil {
			for _, name := range switchedIn(decodeText(data).text, r.m, f) {
				isOn[name] = true
			}
		}
	}
	return returned, isOn
}

// guardInstances refuses to switch on a function of names that returned an instance; force goes
// past it and notes it. A function that is on already stays on, with a note.
func guardInstances(m *core.Manifest, names []string, returned map[string][]string, isOn map[string]bool, force bool, notes *[]string) error {
	fresh, already := map[string][]string{}, map[string][]string{}
	for _, name := range names {
		switch classes := returned[name]; {
		case len(classes) == 0:
		case isOn[name]:
			already[name] = classes
		default:
			fresh[name] = classes
		}
	}
	if len(already) > 0 {
		*notes = append(*notes, oneLine("on already, and stays on: "+gate.InstancesDetail(already)+"\nto give callers the class back, "+gate.InstancesFix(already)))
	}
	if len(fresh) == 0 {
		return nil
	}
	if !force {
		return fmt.Errorf("not switching %s on:\n%s\n%s; `--partial` switches on the others, and `--force` switches it on anyway and records that it did",
			m.ModuleName, gate.InstancesDetail(fresh), gate.InstancesFix(fresh))
	}
	*notes = append(*notes, oneLine("FORCED past a failing check: instance results: "+gate.InstancesDetail(fresh)))
	return nil
}

// oneLine is text as a note and the audit log hold it.
func oneLine(text string) string { return strings.ReplaceAll(text, "\n", "; ") }

// withoutInstances leaves the functions that returned an instance and are not on yet out of what
// `--partial` selected.
func withoutInstances(m *core.Manifest, selected, skipped []string, returned map[string][]string, isOn map[string]bool) (keep, left []string, err error) {
	left = skipped
	for _, name := range selected {
		if classes := returned[name]; len(classes) > 0 && !isOn[name] {
			left = append(left, fmt.Sprintf("%s: returned an instance of `%s`, which callers would get as plain data, kept in the original", name, strings.Join(classes, "`, `")))
		} else {
			keep = append(keep, name)
		}
	}
	if len(keep) == 0 {
		return nil, nil, fmt.Errorf("no functions in %s can be switched on (%s)", m.ModuleName, strings.Join(left, "; "))
	}
	return keep, left, nil
}

const exactLine = "comparison: exact"

// ComparisonLine says what the recorded cases are compared under: exact, or what was loosened.
func ComparisonLine(m *core.Manifest) string {
	var parts []string
	if m.FloatTolerance != 0 {
		parts = append(parts, fmt.Sprintf("float tolerance %v", m.FloatTolerance))
	}
	if m.IgnoreKeyOrder {
		parts = append(parts, "key order ignored")
	}
	if len(parts) == 0 {
		return exactLine
	}
	return "comparison loosened: " + strings.Join(parts, ", ")
}

func buildAndDiff(ctx context.Context, r *resolved) (*harness.Outcome, error) {
	if _, err := build.Build(ctx, r.dir); err != nil {
		return nil, err
	}
	return harness.Diff(ctx, r.dir, core.DiffOptions{})
}

func diffIfBuilt(ctx context.Context, r *resolved) (*harness.Outcome, error) {
	if _, err := os.Stat(build.Library(r.dir, r.m)); err != nil {
		return nil, fmt.Errorf("no built library in %s", filepath.Join(r.dir, build.Dir))
	}
	return harness.Diff(ctx, r.dir, core.DiffOptions{})
}

// diffClean is whether every recorded case matched, every custom batch index too, and nothing
// is missing.
func diffClean(d *harness.Outcome) bool {
	return d.Failed == 0 && !d.BatchesFailed() && len(d.Missing) == 0
}

func diffSummary(d *harness.Outcome) string {
	s := fmt.Sprintf("%d/%d recorded cases match%s", d.Passed, d.Total, harness.BatchFailureSuffix(d.Batches))
	if len(d.Missing) > 0 {
		s += fmt.Sprintf(" (missing from the Go module: %s)", strings.Join(d.Missing, ", "))
	}
	return s
}

// guardCases stops the switch-on when cases accepted through known-diffs.jsonl are more than a
// tenth of the recording (force notes them instead), and notes any that were accepted.
func guardCases(d *harness.Outcome, force bool, notes *[]string) error {
	if d.Accepted*10 > d.Total {
		problem := fmt.Sprintf("%d of %d recorded cases are accepted as known differences (%s), more than a tenth of the recording: a port that differs this much has not been shown to do what the original does",
			d.Accepted, d.Total, core.KnownDiffsFile)
		if !force {
			return fmt.Errorf("not switching on: %s", problem)
		}
		*notes = append(*notes, "FORCED past a failing check: "+problem)
	} else if d.Accepted > 0 {
		*notes = append(*notes, fmt.Sprintf("%d of %d cases accepted as known differences (%s)", d.Accepted, d.Total, core.KnownDiffsFile))
	}
	return nil
}

// Counts is how many recorded cases of each function matched, and how many there are.
type Counts map[string][2]int

// PerFunction counts a diff's recorded cases by function; a class scenario counts for its class.
func PerFunction(moduleDir string, d *harness.Outcome) (Counts, error) {
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	counts := Counts{}
	for _, c := range cases {
		n := counts[c.Name()]
		n[1]++
		n[0]++
		counts[c.Name()] = n
	}
	for _, s := range d.Mismatches {
		n := counts[s.Fn]
		n[0]--
		counts[s.Fn] = n
	}
	return counts, nil
}

// SelectMatching picks which exports to switch on from per function diff counts. With only, it
// checks each requested export exists and matches every recorded case; without, it takes every
// export whose recorded cases all match and lists the rest as "name: 3/10 match, kept in the
// original".
func SelectMatching(m *core.Manifest, d *harness.Outcome, counts Counts, only []string) (selected, skipped []string, err error) {
	status := func(name string) (bool, string) {
		if contains(d.Missing, name) {
			return false, name + ": missing from the Go module, kept in the original"
		}
		n := counts[name]
		switch {
		case n[1] > 0 && n[0] == n[1]:
			return true, ""
		case n[1] > 0:
			return false, fmt.Sprintf("%s: %d/%d match, kept in the original", name, n[0], n[1])
		}
		return false, name + ": no recorded cases, kept in the original"
	}
	if len(only) > 0 {
		var unknown, failures []string
		for _, name := range only {
			switch {
			case !hasExport(m, name):
				unknown = append(unknown, name)
			case contains(selected, name):
			default:
				if ok, why := status(name); ok {
					selected = append(selected, name)
				} else {
					failures = append(failures, why)
				}
			}
		}
		if len(unknown) > 0 {
			noun := "export"
			if len(unknown) > 1 {
				noun = "exports"
			}
			return nil, nil, fmt.Errorf("unknown %s in %s: %s (exports: %s)", noun, m.ModuleName, strings.Join(unknown, ", "), strings.Join(exportNames(m), ", "))
		}
		if len(failures) > 0 {
			noun, verb := "function", "does"
			if len(failures) > 1 {
				noun, verb = "functions", "do"
			}
			return nil, nil, fmt.Errorf("requested %s %s not match all recorded cases (%s); pass --force to switch them on anyway", noun, verb, strings.Join(failures, "; "))
		}
		for _, e := range m.Exports {
			if !contains(selected, e.Name) {
				skipped = append(skipped, e.Name+": not selected (--only), kept in the original")
			}
		}
		return selected, skipped, nil
	}
	for _, e := range m.Exports {
		if ok, why := status(e.Name); ok {
			selected = append(selected, e.Name)
		} else {
			skipped = append(skipped, why)
		}
	}
	if len(selected) == 0 {
		return nil, nil, fmt.Errorf("no functions in %s have all recorded cases matching (%s)", m.ModuleName, strings.Join(append(skipped, classesKept(m)...), "; "))
	}
	return selected, skipped, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

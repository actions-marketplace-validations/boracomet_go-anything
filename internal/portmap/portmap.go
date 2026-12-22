// Package portmap maps the port: every unit of the original, the port module that ports it, its
// cases and last diff, its last switch from the audit log, and which recordings the original has
// changed past since they were made. It is rust-anything's `port_map.rs`.
package portmap

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	// The languages `analyze` reads, to list the units no port covers.
	_ "github.com/boracomet/go-anything/internal/languages"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

// MapFile is what `map --write` writes, relative to the repository.
const MapFile = "go/PORT_MAP.md"

// Schema is the `schema` field of `map --json`.
const Schema = "go-anything/map@1"

// StateDir is the port module's scratch folder, where `gate` keeps `last-gate.json`.
const StateDir = ".go-anything"

// PortMap is the whole map.
type PortMap struct {
	Schema    string     `json:"schema"`
	Root      string     `json:"root"`
	Ports     []Port     `json:"ports"`
	NotPorted []Unported `json:"not_ported"`
	// ModuleErrors are port module folders whose manifest could not be read. `map` has to skip
	// them, and a skipped port is not a missing port: the file says so instead of listing the
	// unit as unported.
	ModuleErrors []string `json:"module_errors,omitempty"`
	// CoveredByBroken counts units a broken manifest still names: they are covered, so they
	// belong in the total even though no Port could be built for them.
	CoveredByBroken int    `json:"covered_by_broken,omitempty"`
	AnalyzeError    string `json:"analyze_error,omitempty"`
}

// Port is one port module.
type Port struct {
	Unit string `json:"unit"`
	// Module is the port module's folder, relative to the repository (`go/textkit-go`).
	Module       string `json:"module"`
	Language     string `json:"language"`
	LanguageName string `json:"language_name"`
	Kind         string `json:"kind"`
	// Enabled: `enable` left its block in the original's files, so its callers reach the port.
	Enabled bool `json:"enabled"`
	// PortVersion is state.PortVersion of the module: a new value for every change to port/ or to
	// what it was recorded and built from (rust-anything's `port`).
	PortVersion string `json:"port"`
	// InGo are the functions and classes the port provides; KeptInOriginal those that stay.
	InGo            []string  `json:"in_go"`
	KeptInOriginal  []string  `json:"kept_in_original"`
	Cases           int       `json:"cases"`
	Recorded        bool      `json:"recorded"`
	LastDiff        *Count    `json:"last_diff,omitempty"`
	LastGate        *LastGate `json:"last_gate,omitempty"`
	ChangedUpstream string    `json:"changed_upstream,omitempty"`
	// RecordingProblems are why the recording cannot be trusted besides a changed original: its
	// fingerprint file is missing, recorded cases were edited or removed. `map --check` fails on
	// any, as it does on a changed original.
	RecordingProblems []string `json:"recording_problems,omitempty"`
	// LastChange is the last `enable` or `disable` of this module in the audit log.
	LastChange *audit.Entry `json:"last_change,omitempty"`
}

// Count is matched cases out of the total, and where the number comes from.
type Count struct {
	Matched int `json:"matched"`
	Total   int `json:"total"`
	// Source is `.go-anything/last-diff.json` when `diff` saved its result, else
	// `.go-anything/last-gate.json` (gate's behavior check, which replays the whole recording).
	Source string `json:"source"`
}

// LastGate is the last `gate`, from `.go-anything/last-gate.json`.
type LastGate struct {
	Passed bool     `json:"passed"`
	Failed []string `json:"failed,omitempty"`
	// At is the time the file was written, UTC.
	At string `json:"at"`
}

// Unported is a unit of the original no port covers.
type Unported struct {
	Unit      string `json:"unit"`
	LOC       int    `json:"loc"`
	Readiness uint   `json:"readiness"`
	Exports   int    `json:"exports"`
	// Status is analyze's verdict: ready, caution, blocked or keep.
	Status  analyze.Status `json:"status"`
	Reasons []string       `json:"reasons"`
}

// PortedUnits counts units with at least one port: one unit can have several modules.
func (m *PortMap) PortedUnits() int {
	seen := map[string]bool{}
	for _, p := range m.Ports {
		seen[p.Unit] = true
	}
	return len(seen)
}

// Changed counts ports whose original changed since it was recorded.
func (m *PortMap) Changed() int {
	n := 0
	for _, p := range m.Ports {
		if p.ChangedUpstream != "" {
			n++
		}
	}
	return n
}

// Untrusted counts ports whose recording cannot be trusted for another reason than a changed
// original: `map --check` fails on these too.
func (m *PortMap) Untrusted() int {
	n := 0
	for _, p := range m.Ports {
		if len(p.RecordingProblems) > 0 {
			n++
		}
	}
	return n
}

func canonical(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// Map maps the repository at root, and the port modules in extra (kept outside the repository).
func Map(root string, extra []string) (*PortMap, error) {
	given := root
	root, err := canonical(root)
	if err != nil {
		return nil, fmt.Errorf("mapping %s: %w", given, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("mapping %s: %w", root, err)
	}
	// A file is not a repository: a map over a file would come out empty and exit 0.
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is a file; `map` takes the folder of a project's source code", root)
	}
	dirs := manifests(root)
	for _, e := range extra {
		dir, err := canonical(e)
		if err != nil {
			return nil, fmt.Errorf("mapping %s: %w", e, err)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%s is a file; `--modules` takes folders", dir)
		}
		dirs = append(dirs, manifests(dir)...)
	}
	sort.Strings(dirs)
	dirs = dedupe(dirs)

	var entries []audit.Entry
	if log, err := audit.Read(root); err == nil {
		entries = log.Entries
	}
	out := &PortMap{Schema: Schema, Root: root, Ports: []Port{}, NotPorted: []Unported{}}
	var coveredByBroken []string
	for _, dir := range dirs {
		m, err := core.ReadManifest(dir)
		if err != nil {
			// The manifest did not load, but its JSON can still say what it covers and where: a
			// folder that belongs to another repository stays skipped without a word, and a local
			// one still covers its unit, so the unit is not reported as unported.
			var raw struct{ Schema, Root, Unit string }
			data, _ := os.ReadFile(filepath.Join(dir, core.ManifestFile))
			_ = json.Unmarshal(data, &raw)
			foreign := false
			if raw.Root != "" {
				at := filepath.FromSlash(raw.Root)
				if !filepath.IsAbs(at) {
					at = filepath.Join(dir, at)
				}
				if resolved, err := canonical(at); err == nil {
					foreign = resolved != root
				}
			}
			if foreign || (raw.Schema != "" && raw.Schema != core.ManifestSchema) {
				continue
			}
			if raw.Unit != "" {
				coveredByBroken = append(coveredByBroken, raw.Unit)
			}
			shown, rerr := filepath.Rel(root, dir)
			if rerr != nil {
				shown = dir
			}
			out.ModuleErrors = append(out.ModuleErrors, fmt.Sprintf("`%s`: %v", filepath.ToSlash(shown), err))
			continue
		}
		mroot, err := m.OriginalRoot(dir)
		if err != nil {
			continue
		}
		if resolved, err := canonical(mroot); err != nil || resolved != root {
			continue
		}
		out.Ports = append(out.Ports, port(root, dir, m, entries))
	}
	sort.SliceStable(out.Ports, func(i, j int) bool {
		a, b := out.Ports[i], out.Ports[j]
		if a.Unit != b.Unit {
			return a.Unit < b.Unit
		}
		return a.Module < b.Module
	})

	rep, err := analyze.Run(root, analyze.Options{})
	if err != nil {
		out.AnalyzeError = err.Error()
		return out, nil
	}
	order := func(id string) int {
		for i, s := range rep.StartHere {
			if s == id {
				return i
			}
		}
		return 1 << 30
	}
	var units []analyze.UnitReport
	for _, u := range rep.Units {
		covered := false
		for _, p := range out.Ports {
			covered = covered || covers(p.Unit, u)
		}
		if covered {
			continue
		}
		broken := false
		for _, unit := range coveredByBroken {
			broken = broken || covers(unit, u)
		}
		if broken {
			out.CoveredByBroken++
			continue
		}
		units = append(units, u)
	}
	sort.SliceStable(units, func(i, j int) bool {
		a, b := units[i], units[j]
		switch {
		case order(a.ID) != order(b.ID):
			return order(a.ID) < order(b.ID)
		case a.Priority != b.Priority:
			return a.Priority > b.Priority
		}
		return a.ID < b.ID
	})
	for _, u := range units {
		reasons := u.Reasons
		if reasons == nil {
			reasons = []string{}
		}
		out.NotPorted = append(out.NotPorted, Unported{Unit: u.ID, LOC: u.LOC, Readiness: u.Readiness, Exports: u.Exports, Status: u.Status, Reasons: reasons})
	}
	return out, nil
}

// Ported counts the units that have a port module in the repository at root, and says which of
// units (of its plan) those cover, without analyzing the repository again as Map does.
func Ported(root string, units []analyze.UnitReport) (n int, covered map[string]bool) {
	covered = map[string]bool{}
	root, err := canonical(root)
	if err != nil {
		return 0, covered
	}
	ported := map[string]bool{}
	for _, dir := range manifests(root) {
		m, err := core.ReadManifest(dir)
		if err != nil {
			continue
		}
		of, err := m.OriginalRoot(dir)
		if err != nil {
			continue
		}
		if real, err := canonical(of); err != nil || real != root {
			continue
		}
		ported[m.Unit] = true
		for _, u := range units {
			covered[u.ID] = covered[u.ID] || covers(m.Unit, u)
		}
	}
	return len(ported), covered
}

func dedupe(sorted []string) []string {
	var out []string
	for i, s := range sorted {
		if i == 0 || s != sorted[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func covers(unit string, u analyze.UnitReport) bool {
	if unit == u.ID {
		return true
	}
	for _, f := range u.Files {
		if f == unit {
			return true
		}
	}
	return false
}

func port(root, dir string, m *core.Manifest, entries []audit.Entry) Port {
	p := Port{
		Unit: m.Unit, Language: string(m.Language), LanguageName: m.Language.DisplayName(), Kind: string(m.Kind),
		InGo: []string{}, KeptInOriginal: []string{}, PortVersion: state.PortVersion(dir),
	}
	p.Enabled, _ = enable.IsEnabled(dir)
	for _, e := range m.Exports {
		p.InGo = append(p.InGo, e.Name)
	}
	for _, c := range m.Classes {
		p.InGo = append(p.InGo, c.Name)
	}
	for _, k := range m.Kept {
		p.KeptInOriginal = append(p.KeptInOriginal, k.Name)
	}
	if data, err := os.ReadFile(filepath.Join(dir, core.CasesFile)); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) != "" {
				p.Cases++
			}
		}
	}
	p.Module = audit.Relative(root, dir)
	if _, err := os.Stat(filepath.Join(dir, core.RecordedFromFile)); err == nil {
		p.Recorded = true
	}
	p.LastDiff, p.LastGate = lastResults(dir)
	p.ChangedUpstream = recording.Stale(dir, m)
	if why := recording.CasesTampered(dir); why != "" {
		p.RecordingProblems = append(p.RecordingProblems, why)
	}
	switch {
	case !p.Recorded && p.Cases > 0:
		// Cases with no fingerprint file read as "recorded before fingerprints" once: the stale and
		// edited-recording checks were off, and nothing said so.
		p.RecordingProblems = append(p.RecordingProblems, fmt.Sprintf("%s is missing, so the recording cannot be verified", core.RecordedFromFile))
	case !p.Recorded:
		// Nothing recorded yet is its own state in the table, not a recording that cannot be trusted.
	default:
		if rf, err := recording.ReadRecordedFrom(dir); err == nil && rf.Dropped > droppedAccepted(dir) {
			p.RecordingProblems = append(p.RecordingProblems, fmt.Sprintf("%d recorded inputs were dropped: the original ended the run on them", rf.Dropped))
		}
	}
	p.LastChange = audit.LastSwitch(entries, p.Module, m.ModuleName)
	return p
}

// droppedAccepted is how many dropped inputs the last passing gate accepted (`gate
// --accept-dropped`, kept in `.go-anything/tests.json`): a recording that gate passed on with them
// is not a problem of the map (rust-anything's `port_map::port`, `accept_dropped`).
func droppedAccepted(dir string) int {
	data, err := os.ReadFile(filepath.Join(dir, StateDir, "tests.json"))
	if err != nil {
		return 0
	}
	var b struct {
		DroppedAccepted int `json:"dropped_accepted"`
	}
	if json.Unmarshal(data, &b) != nil {
		return 0
	}
	return b.DroppedAccepted
}

// lastResults reads the last diff and the last gate of a port module.
func lastResults(dir string) (*Count, *LastGate) {
	var diff *Count
	var gate *LastGate
	if data, err := os.ReadFile(filepath.Join(dir, StateDir, "last-diff.json")); err == nil {
		var d struct {
			Passed, Total int
		}
		if json.Unmarshal(data, &d) == nil && d.Total > 0 {
			diff = &Count{Matched: d.Passed, Total: d.Total, Source: StateDir + "/last-diff.json"}
		}
	}
	path := filepath.Join(dir, StateDir, "last-gate.json")
	if data, err := os.ReadFile(path); err == nil {
		var g struct {
			Passed   bool         `json:"passed"`
			Failed   []string     `json:"failed"`
			Behavior *audit.Count `json:"behavior"`
		}
		if json.Unmarshal(data, &g) == nil {
			gate = &LastGate{Passed: g.Passed, Failed: g.Failed}
			if info, err := os.Stat(path); err == nil {
				gate.At = audit.UTC(info.ModTime())
			}
			if diff == nil && g.Behavior != nil && g.Behavior.Total > 0 {
				diff = &Count{Matched: g.Behavior.Matched, Total: g.Behavior.Total, Source: StateDir + "/last-gate.json"}
			}
		}
	}
	return diff, gate
}

// manifests finds the port module folders under dir.
func manifests(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "target", ".git", "vendor", ".venv", "venv", "__pycache__":
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == core.ManifestFile {
			out = append(out, filepath.Dir(path))
		}
		return nil
	})
	return out
}

// Modules lists the port module folders (the ones holding a go-anything.json) under dir, or dir
// itself when it is one. It skips node_modules, .git, vendor and virtual environments.
func Modules(dir string) []string {
	if _, err := os.Stat(filepath.Join(dir, core.ManifestFile)); err == nil {
		return []string{dir}
	}
	return manifests(dir)
}

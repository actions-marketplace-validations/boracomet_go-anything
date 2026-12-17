// Package confidence summarizes saved evidence for a port module without running the port,
// and determines one concrete next step for a module or repository.
// Ported from rust-anything's src/confidence.rs (MIT) and adapted to go-anything.
// Never invents a numeric confidence score and never forwards raw recorded inputs or diagnostics.
package confidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/mutate"
	"github.com/boracomet/go-anything/internal/portmap"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

// Status describes the freshness of a saved evidence artifact relative to the current port version.
type Status string

const (
	StatusAbsent  Status = "absent"
	StatusStale   Status = "stale"
	StatusInvalid Status = "invalid"
	StatusCurrent Status = "current"
)

// Saved wraps an optional saved artifact summary together with its freshness status.
type Saved[T any] struct {
	Status Status `json:"status"`
	Data   *T     `json:"data,omitempty"`
}

// RecordingSummary describes the freshness and integrity of cases.jsonl and recorded-from.json.
type RecordingSummary struct {
	Status          string   `json:"status"`
	Cases           int      `json:"cases"`
	Functions       int      `json:"functions"`
	Classes         int      `json:"classes"`
	KeptInOriginal  int      `json:"kept_in_original"`
	Dropped         int      `json:"dropped,omitempty"`
	KnownDiffs      int      `json:"known_diffs,omitempty"`
	ChangedUpstream string   `json:"changed_upstream,omitempty"`
	Problems        []string `json:"problems,omitempty"`
}

// DiffSummary summarizes .go-anything/last-diff.json without forwarding mismatch inputs.
type DiffSummary struct {
	At      string   `json:"at"`
	Total   int      `json:"total"`
	Passed  int      `json:"passed"`
	Failed  int      `json:"failed"`
	Missing []string `json:"missing,omitempty"`
}

// GateSummary summarizes .go-anything/last-gate.json without forwarding check details or fixes.
type GateSummary struct {
	At            string       `json:"at"`
	Passed        bool         `json:"passed"`
	Failed        []string     `json:"failed,omitempty"`
	Behavior      *audit.Count `json:"behavior,omitempty"`
	HeldOutPassed *bool        `json:"held_out_passed,omitempty"`
}

// MutateSummary summarizes .go-anything/last-mutate.json.
type MutateSummary struct {
	At           string `json:"at"`
	Seed         uint64 `json:"seed"`
	Cases        int    `json:"cases"`
	Tested       int    `json:"tested"`
	Killed       int    `json:"killed"`
	Survived     int    `json:"survived"`
	Invalid      int    `json:"invalid"`
	Inconclusive int    `json:"inconclusive"`
	TimedOut     bool   `json:"timed_out,omitempty"`
	Passed       bool   `json:"passed"`
}

// FallbackSummary reports how much of the unit still falls back to the original and whether it is enabled.
type FallbackSummary struct {
	KeptInOriginal int      `json:"kept_in_original"`
	MissingExports int      `json:"missing_exports"`
	FallbackCases  int      `json:"fallback_cases"`
	TotalCases     int      `json:"total_cases"`
	RatePct        *float64 `json:"rate_pct,omitempty"`
	Enabled        bool     `json:"enabled"`
}

// ShadowSummary reports whether a shadow module has been generated for this port.
type ShadowSummary struct {
	Status string   `json:"status"`
	Files  []string `json:"files,omitempty"`
}

// NextStep names one concrete next step. Argv is an argument vector (never a shell string); nil
// means stop and review or the unit is ready.
type NextStep struct {
	Schema         string   `json:"schema"`
	Target         string   `json:"target,omitempty"`
	Code           string   `json:"code"`
	Reason         string   `json:"reason"`
	Argv           []string `json:"argv,omitempty"`
	ReviewRequired bool     `json:"review_required"`
}

// Report is the read-only summary of saved evidence for one port module.
type Report struct {
	Schema    string               `json:"schema"`
	Module    string               `json:"module"`
	Unit      string               `json:"unit"`
	Language  string               `json:"language"`
	Port      string               `json:"port"`
	Recording RecordingSummary     `json:"recording"`
	Diff      Saved[DiffSummary]   `json:"diff"`
	Gate      Saved[GateSummary]   `json:"gate"`
	Mutate    Saved[MutateSummary] `json:"mutate"`
	Fallback  FallbackSummary      `json:"fallback"`
	Shadow    ShadowSummary        `json:"shadow"`
	Next      NextStep             `json:"next"`
}

// Inspect reads saved evidence for the port module at moduleDir without running the port.
func Inspect(moduleDir string) (*Report, error) {
	abs, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(abs)
	if err != nil {
		return nil, err
	}
	curPort := state.PortVersion(abs)
	rec := readRecording(abs, m)
	diffSaved := readLastDiff(abs, curPort)
	gateSaved := readLastGate(abs, curPort)
	mutSaved := readLastMutate(abs, curPort)
	fb := readFallback(abs, m, rec.Cases, diffSaved)
	sh := readShadow(abs)

	rep := &Report{
		Schema:    state.Schema("confidence"),
		Module:    m.ModuleName,
		Unit:      m.Unit,
		Language:  string(m.Language),
		Port:      curPort,
		Recording: rec,
		Diff:      diffSaved,
		Gate:      gateSaved,
		Mutate:    mutSaved,
		Fallback:  fb,
		Shadow:    sh,
	}
	rep.Next = decideModuleNext(moduleDir, rep)
	return rep, nil
}

// Next diagnoses the single next step for a port module or a whole repository without running
// anything.
func Next(targetDir string) (*NextStep, error) {
	abs, err := filepath.Abs(targetDir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, errors.New("expected a repository or a port module directory")
	}
	if _, err := os.Stat(filepath.Join(abs, core.ManifestFile)); err == nil {
		rep, err := Inspect(targetDir)
		if err != nil {
			return nil, err
		}
		return &rep.Next, nil
	}

	// Repository mode: inspect every discovered port module and unported unit.
	pm, err := portmap.Map(abs, nil)
	if err != nil {
		return nil, err
	}
	if len(pm.ModuleErrors) > 0 {
		return &NextStep{
			Schema:         state.Schema("next"),
			Target:         targetDir,
			Code:           "fix-manifest",
			Reason:         fmt.Sprintf("%d port module manifest(s) could not be read; fix them before continuing.", len(pm.ModuleErrors)),
			ReviewRequired: true,
		}, nil
	}
	if len(pm.Ports) == 0 {
		if unit := bestReadyUnit(pm.NotPorted); unit != "" {
			return &NextStep{
				Schema: state.Schema("next"),
				Target: targetDir,
				Code:   "bridge",
				Reason: fmt.Sprintf("No ports yet. Start by bridging the ready unit %s.", unit),
				Argv:   []string{core.Name, "bridge", targetDir, unit},
			}, nil
		}
		return &NextStep{
			Schema: state.Schema("next"),
			Target: targetDir,
			Code:   "analyze",
			Reason: "No port modules found. Analyze the repository to choose a small testable unit.",
			Argv:   []string{core.Name, "analyze", "--json", targetDir},
		}, nil
	}

	ports := append([]portmap.Port(nil), pm.Ports...)
	sort.Slice(ports, func(i, j int) bool { return ports[i].Module < ports[j].Module })
	for _, p := range ports {
		modPath := filepath.Join(abs, filepath.FromSlash(p.Module))
		rep, err := Inspect(modPath)
		if err != nil {
			return &NextStep{
				Schema:         state.Schema("next"),
				Target:         p.Module,
				Code:           "fix-manifest",
				Reason:         fmt.Sprintf("Port module %s could not be inspected: %v.", p.Module, err),
				ReviewRequired: true,
			}, nil
		}
		if rep.Next.Code != "ready" {
			step := rep.Next
			step.Target = p.Module
			if len(step.Argv) > 0 && step.Argv[len(step.Argv)-1] == modPath {
				step.Argv[len(step.Argv)-1] = filepath.Join(targetDir, filepath.FromSlash(p.Module))
			}
			return &step, nil
		}
	}

	if unit := bestReadyUnit(pm.NotPorted); unit != "" {
		return &NextStep{
			Schema: state.Schema("next"),
			Target: targetDir,
			Code:   "bridge",
			Reason: fmt.Sprintf("All existing ports have current passing evidence. Bridge the next ready unit %s.", unit),
			Argv:   []string{core.Name, "bridge", targetDir, unit},
		}, nil
	}
	return &NextStep{
		Schema: state.Schema("next"),
		Target: targetDir,
		Code:   "ready",
		Reason: fmt.Sprintf("All %d port module(s) have current passing evidence.", len(ports)),
	}, nil
}

func bestReadyUnit(units []portmap.Unported) string {
	var ready []portmap.Unported
	for _, u := range units {
		if u.Status == analyze.Ready {
			ready = append(ready, u)
		}
	}
	if len(ready) == 0 {
		return ""
	}
	sort.Slice(ready, func(i, j int) bool {
		if ready[i].Readiness != ready[j].Readiness {
			return ready[i].Readiness > ready[j].Readiness
		}
		return ready[i].Unit < ready[j].Unit
	})
	return ready[0].Unit
}

func decideModuleNext(target string, r *Report) NextStep {
	act := func(code, reason string, review bool, cmd ...string) NextStep {
		var argv []string
		if len(cmd) > 0 {
			argv = append([]string{core.Name}, cmd...)
			argv = append(argv, target)
		}
		return NextStep{
			Schema:         state.Schema("next"),
			Target:         r.Module,
			Code:           code,
			Reason:         reason,
			Argv:           argv,
			ReviewRequired: review,
		}
	}

	switch r.Recording.Status {
	case "absent":
		return act("record", "No recorded cases yet. Record the original's behavior before checking the port.", false, "record")
	case "stale":
		return act("re-record", "The original changed since the recording was made. Record fresh cases.", false, "record")
	case "tampered", "unverified":
		return act("re-record", "The recording cannot be verified against the original. Record fresh cases.", true, "record")
	case "dropped":
		return act("re-record", fmt.Sprintf("Recording dropped %d generated inputs. Review why or record again.", r.Recording.Dropped), true, "record")
	}

	if r.Diff.Status == StatusAbsent || r.Diff.Status == StatusStale || r.Diff.Status == StatusInvalid {
		if r.Gate.Status != StatusCurrent || r.Gate.Data == nil || !r.Gate.Data.Passed {
			return act("diff", "No current diff for this version of the port. Run diff to verify recorded cases.", false, "diff")
		}
	}
	if r.Diff.Status == StatusCurrent && r.Diff.Data != nil {
		if r.Diff.Data.Failed > 0 {
			return act("fix-port", fmt.Sprintf("Last diff failed %d of %d recorded cases. Fix the port and rerun diff.", r.Diff.Data.Failed, r.Diff.Data.Total), true)
		}
		if len(r.Diff.Data.Missing) > 0 {
			return act("fix-port", fmt.Sprintf("Port is missing %d export(s): %s. Implement them or mark them kept.", len(r.Diff.Data.Missing), strings.Join(r.Diff.Data.Missing, ", ")), true)
		}
	}

	switch r.Gate.Status {
	case StatusAbsent:
		return act("gate", "No saved gate result. Run gate to check the definition of done.", false, "gate")
	case StatusStale, StatusInvalid:
		return act("gate", "Saved gate result is stale for the current port. Rerun gate.", false, "gate")
	case StatusCurrent:
		if r.Gate.Data != nil && !r.Gate.Data.Passed {
			return act("fix-gate", fmt.Sprintf("Last gate failed (%s). Fix the failing checks and rerun gate.", strings.Join(r.Gate.Data.Failed, ", ")), true)
		}
	}

	switch r.Mutate.Status {
	case StatusAbsent:
		return act("mutate", "Gate passed, but no mutation test has been run yet. Run mutate to check whether the recording catches deliberate bugs.", false, "mutate")
	case StatusStale, StatusInvalid:
		return act("mutate", "Saved mutation result is stale for the current port. Rerun mutate.", false, "mutate")
	case StatusCurrent:
		if r.Mutate.Data != nil {
			if r.Mutate.Data.Survived > 0 {
				return act("review-mutants", fmt.Sprintf("%d mutation(s) survived the recording. Add recorded inputs that distinguish them or verify equivalence.", r.Mutate.Data.Survived), true)
			}
			if r.Mutate.Data.TimedOut || r.Mutate.Data.Inconclusive > 0 || !r.Mutate.Data.Passed {
				return act("mutate", "Last mutation run was incomplete or inconclusive. Rerun mutate.", false, "mutate")
			}
		}
	}

	if !r.Fallback.Enabled {
		if r.Shadow.Status == "absent" {
			return act("shadow", "Gate and mutation checks are current and passing. Generate a shadow module before enabling the port.", false, "shadow")
		}
		return act("enable", "Evidence is current and a shadow module is present. Review shadow results and enable the port when ready.", true, "enable")
	}

	return act("ready", "Recording, gate, and mutation evidence are current and passing, and the port is enabled.", false)
}

func readRecording(moduleDir string, m *core.Manifest) RecordingSummary {
	rec := RecordingSummary{
		Functions:      len(m.Exports),
		Classes:        len(m.Classes),
		KeptInOriginal: len(m.Kept),
	}
	if data, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile)); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) != "" {
				rec.Cases++
			}
		}
	}
	if known, err := recording.KnownDiffs(moduleDir); err == nil {
		rec.KnownDiffs = len(known)
	}

	_, rfErr := os.Stat(filepath.Join(moduleDir, core.RecordedFromFile))
	hasRF := rfErr == nil
	if !hasRF && rec.Cases == 0 {
		rec.Status = "absent"
		return rec
	}

	rec.ChangedUpstream = recording.Stale(moduleDir, m)
	if why := recording.CasesTampered(moduleDir); why != "" {
		rec.Problems = append(rec.Problems, why)
	}
	if !hasRF {
		rec.Problems = append(rec.Problems, fmt.Sprintf("%s is missing, so the recording cannot be verified", core.RecordedFromFile))
	} else if rf, err := recording.ReadRecordedFrom(moduleDir); err == nil {
		rec.Dropped = rf.Dropped
		if rf.Dropped > readDroppedAccepted(moduleDir) {
			rec.Problems = append(rec.Problems, fmt.Sprintf("%d recorded inputs were dropped", rf.Dropped))
		}
	}

	switch {
	case rec.ChangedUpstream != "":
		rec.Status = "stale"
	case recording.CasesTampered(moduleDir) != "":
		rec.Status = "tampered"
	case !hasRF:
		rec.Status = "unverified"
	case rec.Dropped > readDroppedAccepted(moduleDir):
		rec.Status = "dropped"
	default:
		rec.Status = "fresh"
	}
	return rec
}

func readDroppedAccepted(moduleDir string) int {
	data, err := os.ReadFile(filepath.Join(moduleDir, ".go-anything", "tests.json"))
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

func readLastDiff(moduleDir, curPort string) Saved[DiffSummary] {
	path := filepath.Join(moduleDir, filepath.FromSlash(state.LastDiff))
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Saved[DiffSummary]{Status: StatusAbsent}
		}
		return Saved[DiffSummary]{Status: StatusInvalid}
	}
	var raw struct {
		At      string   `json:"at"`
		Port    string   `json:"port"`
		Total   int      `json:"total"`
		Passed  int      `json:"passed"`
		Failed  int      `json:"failed"`
		Missing []string `json:"missing"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Saved[DiffSummary]{Status: StatusInvalid}
	}
	status := StatusCurrent
	if raw.Port != curPort {
		status = StatusStale
	}
	return Saved[DiffSummary]{
		Status: status,
		Data: &DiffSummary{
			At:      raw.At,
			Total:   raw.Total,
			Passed:  raw.Passed,
			Failed:  raw.Failed,
			Missing: raw.Missing,
		},
	}
}

func readLastGate(moduleDir, curPort string) Saved[GateSummary] {
	path := filepath.Join(moduleDir, filepath.FromSlash(state.LastGate))
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Saved[GateSummary]{Status: StatusAbsent}
		}
		return Saved[GateSummary]{Status: StatusInvalid}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Saved[GateSummary]{Status: StatusInvalid}
	}
	var raw struct {
		Schema   string       `json:"schema"`
		At       string       `json:"at"`
		Port     string       `json:"port"`
		Passed   bool         `json:"passed"`
		Failed   []string     `json:"failed"`
		Behavior *audit.Count `json:"behavior"`
		Checks   []struct {
			Name   string `json:"name"`
			Passed bool   `json:"passed"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &raw); err != nil || raw.Schema != state.Schema("gate") {
		return Saved[GateSummary]{Status: StatusInvalid}
	}
	at := raw.At
	if at == "" {
		at = audit.UTC(info.ModTime())
	}
	var heldOut *bool
	for _, c := range raw.Checks {
		if c.Name == "held-out" {
			v := c.Passed
			heldOut = &v
			break
		}
	}
	status := StatusCurrent
	if raw.Port != "" {
		if raw.Port != curPort {
			status = StatusStale
		}
	} else if newestInputModTime(moduleDir).After(info.ModTime()) {
		status = StatusStale
	}
	return Saved[GateSummary]{
		Status: status,
		Data: &GateSummary{
			At:            at,
			Passed:        raw.Passed,
			Failed:        raw.Failed,
			Behavior:      raw.Behavior,
			HeldOutPassed: heldOut,
		},
	}
}

func newestInputModTime(moduleDir string) time.Time {
	var newest time.Time
	check := func(p string) {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	for _, f := range []string{"go.mod", core.CasesFile, core.KnownDiffsFile, core.ManifestFile} {
		check(filepath.Join(moduleDir, f))
	}
	_ = filepath.WalkDir(filepath.Join(moduleDir, core.PortDir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest
}

func readLastMutate(moduleDir, curPort string) Saved[MutateSummary] {
	path := filepath.Join(moduleDir, filepath.FromSlash(state.LastMutate))
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return Saved[MutateSummary]{Status: StatusAbsent}
		}
		return Saved[MutateSummary]{Status: StatusInvalid}
	}
	rep, err := mutate.ReadSaved(moduleDir)
	if err != nil || rep.Schema != state.Schema("mutate") {
		return Saved[MutateSummary]{Status: StatusInvalid}
	}
	status := StatusCurrent
	if rep.Port != curPort {
		status = StatusStale
	}
	return Saved[MutateSummary]{
		Status: status,
		Data: &MutateSummary{
			At:           rep.At,
			Seed:         rep.Seed,
			Cases:        rep.Cases,
			Tested:       rep.Tested,
			Killed:       rep.Killed,
			Survived:     rep.Survived,
			Invalid:      rep.Invalid,
			Inconclusive: rep.Inconclusive,
			TimedOut:     rep.TimedOut,
			Passed:       rep.Passed,
		},
	}
}

func readFallback(moduleDir string, m *core.Manifest, totalCases int, diffSaved Saved[DiffSummary]) FallbackSummary {
	enabled, _ := enable.IsEnabled(moduleDir)
	fb := FallbackSummary{
		KeptInOriginal: len(m.Kept),
		TotalCases:     totalCases,
		Enabled:        enabled,
	}
	missingSet := map[string]bool{}
	for _, k := range m.Kept {
		missingSet[k.Name] = true
	}
	if diffSaved.Data != nil {
		fb.MissingExports = len(diffSaved.Data.Missing)
		for _, fn := range diffSaved.Data.Missing {
			missingSet[fn] = true
		}
	}
	if len(missingSet) > 0 && totalCases > 0 {
		if cases, err := core.ReadCases(moduleDir); err == nil {
			for _, c := range cases {
				name := c.Fn
				if name == "" {
					name = c.Class
				}
				if missingSet[name] {
					fb.FallbackCases++
				}
			}
		}
	}
	if totalCases > 0 {
		rate := float64(fb.FallbackCases) / float64(totalCases) * 100.0
		fb.RatePct = &rate
	}
	return fb
}

func readShadow(moduleDir string) ShadowSummary {
	shadowDir := filepath.Join(moduleDir, "shadow")
	entries, err := os.ReadDir(shadowDir)
	if err != nil {
		return ShadowSummary{Status: "absent"}
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			files = append(files, filepath.ToSlash(filepath.Join("shadow", e.Name())))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return ShadowSummary{Status: "absent"}
	}
	return ShadowSummary{Status: "present", Files: files}
}

// Text formats the confidence report for terminal display (no invented score).
func Text(r *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Module: %s (%s, %s, port %s)\n", r.Module, r.Unit, r.Language, r.Port)
	fmt.Fprintf(&b, "  recording: %s (%d cases across %d exports, %d classes, %d kept)\n",
		r.Recording.Status, r.Recording.Cases, r.Recording.Functions, r.Recording.Classes, r.Recording.KeptInOriginal)
	if r.Recording.ChangedUpstream != "" {
		fmt.Fprintf(&b, "             upstream changed: %s\n", r.Recording.ChangedUpstream)
	}
	for _, p := range r.Recording.Problems {
		fmt.Fprintf(&b, "             problem: %s\n", p)
	}

	if r.Diff.Data != nil {
		fmt.Fprintf(&b, "  last diff: %s (%d/%d passed, %d failed, %s)\n",
			r.Diff.Status, r.Diff.Data.Passed, r.Diff.Data.Total, r.Diff.Data.Failed, r.Diff.Data.At)
	} else {
		fmt.Fprintf(&b, "  last diff: %s\n", r.Diff.Status)
	}

	if r.Gate.Data != nil {
		verdict := "passed"
		if !r.Gate.Data.Passed {
			verdict = "failed (" + strings.Join(r.Gate.Data.Failed, ", ") + ")"
		}
		fmt.Fprintf(&b, "  last gate: %s (%s, %s)\n", r.Gate.Status, verdict, r.Gate.Data.At)
	} else {
		fmt.Fprintf(&b, "  last gate: %s\n", r.Gate.Status)
	}

	if r.Mutate.Data != nil {
		fmt.Fprintf(&b, "  last mutate: %s (%d killed, %d survived, %d invalid, %d inconclusive, %s)\n",
			r.Mutate.Status, r.Mutate.Data.Killed, r.Mutate.Data.Survived, r.Mutate.Data.Invalid, r.Mutate.Data.Inconclusive, r.Mutate.Data.At)
	} else {
		fmt.Fprintf(&b, "  last mutate: %s\n", r.Mutate.Status)
	}

	if r.Fallback.RatePct != nil {
		fmt.Fprintf(&b, "  fallback:  %d/%d cases (%.1f%%), %d kept, enabled=%v\n",
			r.Fallback.FallbackCases, r.Fallback.TotalCases, *r.Fallback.RatePct, r.Fallback.KeptInOriginal, r.Fallback.Enabled)
	} else {
		fmt.Fprintf(&b, "  fallback:  no cases, %d kept, enabled=%v\n", r.Fallback.KeptInOriginal, r.Fallback.Enabled)
	}

	if len(r.Shadow.Files) > 0 {
		fmt.Fprintf(&b, "  shadow:    %s (%s)\n", r.Shadow.Status, strings.Join(r.Shadow.Files, ", "))
	} else {
		fmt.Fprintf(&b, "  shadow:    %s\n", r.Shadow.Status)
	}

	fmt.Fprintf(&b, "Next: %s\n", r.Next.Text())
	return b.String()
}

// Text formats one next step cleanly for terminal display.
func (n NextStep) Text() string {
	var b strings.Builder
	b.WriteString(n.Reason)
	if len(n.Argv) > 0 {
		b.WriteByte('\n')
		b.WriteString(strings.Join(n.Argv, " "))
	}
	if n.ReviewRequired {
		b.WriteString("\nReview required before proceeding.")
	}
	return b.String()
}

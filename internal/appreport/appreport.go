// Package appreport builds a self-contained whole-app evidence report (JSON and printable HTML)
// summarizing every unit from internal/portmap, saved gate/diff/mutate evidence, recording
// freshness, accepted differences, dropped cases, fallback rate, unmet obligations, missing
// evidence, and rollback steps. Missing evidence is always listed as missing, never as a pass,
// and no raw recorded inputs are ever included.
package appreport

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/confidence"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations/standing"
	"github.com/boracomet/go-anything/internal/portmap"
	"github.com/boracomet/go-anything/internal/state"
)

// Schema is the schema field of `app report --json`.
const Schema = "go-anything/app-report@1"

// Report is the whole-app evidence report.
type Report struct {
	Schema       string            `json:"schema"`
	GeneratedAt  string            `json:"generated_at"`
	Repo         string            `json:"repo"`
	Summary      Summary           `json:"summary"`
	Units        []UnitReport      `json:"units"`
	Unported     []UnportedUnit    `json:"unported"`
	ModuleErrors []string          `json:"module_errors,omitempty"`
	Obligations  ObligationsReport `json:"obligations"`
	NoEvidence   []string          `json:"no_evidence"`
	Rollback     []RollbackStep    `json:"rollback"`
}

// Summary holds aggregate counts across the repository.
type Summary struct {
	PortedUnits      int `json:"ported_units"`
	UnportedUnits    int `json:"unported_units"`
	EnabledUnits     int `json:"enabled_units"`
	GatesPassed      int `json:"gates_passed"`
	GatesFailed      int `json:"gates_failed"`
	GatesStale       int `json:"gates_stale"`
	GatesMissing     int `json:"gates_missing"`
	StaleRecordings  int `json:"stale_recordings"`
	TotalCases       int `json:"total_cases"`
	TotalMatched     int `json:"total_matched"`
	AcceptedDiffs    int `json:"accepted_diffs"`
	DroppedCases     int `json:"dropped_cases"`
	UnmetObligations int `json:"unmet_obligations"`
	MissingEvidence  int `json:"missing_evidence"`
}

// UnitReport summarizes saved evidence for one ported unit without raw recorded inputs.
type UnitReport struct {
	Unit              string   `json:"unit"`
	Module            string   `json:"module"`
	Language          string   `json:"language"`
	Kind              string   `json:"kind"`
	PortVersion       string   `json:"port"`
	Enabled           bool     `json:"enabled"`
	Cases             int      `json:"cases"`
	Matched           *int     `json:"matched,omitempty"`
	AcceptedDiffs     int      `json:"accepted_diffs"`
	DroppedCases      int      `json:"dropped_cases"`
	RecordingStatus   string   `json:"recording_status"`
	StaleRecording    bool     `json:"stale_recording"`
	ChangedUpstream   string   `json:"changed_upstream,omitempty"`
	RecordingProblems []string `json:"recording_problems,omitempty"`
	GateStatus        string   `json:"gate_status"`
	GateDate          string   `json:"gate_date,omitempty"`
	GateFailed        []string `json:"gate_failed,omitempty"`
	MutateStatus      string   `json:"mutate_status"`
	MutateKilled      int      `json:"mutate_killed,omitempty"`
	MutateSurvived    int      `json:"mutate_survived,omitempty"`
	FallbackCases     int      `json:"fallback_cases"`
	FallbackRatePct   *float64 `json:"fallback_rate_pct,omitempty"`
	KeptInOriginal    int      `json:"kept_in_original"`
	MissingExports    int      `json:"missing_exports"`
	ShadowStatus      string   `json:"shadow_status"`
	MissingEvidence   []string `json:"missing_evidence"`
	NextCode          string   `json:"next_code"`
	NextReason        string   `json:"next_reason"`
}

// UnportedUnit is a unit found by analyze that has no port module yet.
type UnportedUnit struct {
	Unit    string   `json:"unit"`
	LOC     int      `json:"loc"`
	Exports int      `json:"exports"`
	Status  string   `json:"status"`
	Reasons []string `json:"reasons,omitempty"`
}

// ObligationsReport summarizes obligations standing without forwarding raw command lines or inputs.
type ObligationsReport struct {
	Status             string      `json:"status"` // "clear", "open", or "missing"
	Reason             string      `json:"reason,omitempty"`
	UncoveredCount     int         `json:"uncovered_count"`
	UncoveredIDs       []string    `json:"uncovered_ids,omitempty"`
	UnattestedFamilies []FamilyGap `json:"unattested_families,omitempty"`
	WildcardsCount     int         `json:"wildcards_count"`
	WildcardCases      []string    `json:"wildcard_cases,omitempty"`
	FallbacksCount     int         `json:"fallbacks_count"`
	WaivedCount        int         `json:"waived_count"`
	AttestedCount      int         `json:"attested_count"`
}

// FamilyGap is an obligation family that is neither complete nor attested.
type FamilyGap struct {
	Family      string `json:"family"`
	State       string `json:"state"`
	Obligations int    `json:"obligations"`
	Unlisted    int    `json:"unlisted"`
}

// RollbackStep is one concrete step to switch back to the original implementation.
type RollbackStep struct {
	Scope   string `json:"scope"`
	Action  string `json:"action"`
	Command string `json:"command,omitempty"`
}

// Build reads all saved evidence under repoDir (read-only) and produces a whole-app Report.
func Build(repoDir string) (*Report, error) {
	abs, err := filepath.Abs(repoDir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("expected a repository directory: %s", repoDir)
	}

	pm, err := portmap.Map(abs, nil)
	if err != nil {
		return nil, err
	}

	rep := &Report{
		Schema:       Schema,
		GeneratedAt:  state.Now(),
		Repo:         filepath.Base(abs),
		Units:        make([]UnitReport, 0, len(pm.Ports)),
		Unported:     make([]UnportedUnit, 0, len(pm.NotPorted)),
		ModuleErrors: append([]string(nil), pm.ModuleErrors...),
		NoEvidence:   []string{},
		Rollback:     []RollbackStep{},
	}

	ports := append([]portmap.Port(nil), pm.Ports...)
	sort.Slice(ports, func(i, j int) bool { return ports[i].Module < ports[j].Module })

	for _, p := range ports {
		modAbs := filepath.Join(abs, filepath.FromSlash(p.Module))
		u := buildUnitReport(p, modAbs)
		rep.Units = append(rep.Units, u)

		rep.Summary.PortedUnits++
		if u.Enabled {
			rep.Summary.EnabledUnits++
		}
		switch u.GateStatus {
		case "passed":
			rep.Summary.GatesPassed++
		case "failed":
			rep.Summary.GatesFailed++
		case "stale":
			rep.Summary.GatesStale++
		default:
			rep.Summary.GatesMissing++
		}
		if u.StaleRecording {
			rep.Summary.StaleRecordings++
		}
		rep.Summary.TotalCases += u.Cases
		if u.Matched != nil {
			rep.Summary.TotalMatched += *u.Matched
		}
		rep.Summary.AcceptedDiffs += u.AcceptedDiffs
		rep.Summary.DroppedCases += u.DroppedCases
		for _, gap := range u.MissingEvidence {
			rep.NoEvidence = append(rep.NoEvidence, fmt.Sprintf("%s: %s", u.Module, gap))
		}
	}

	unported := append([]portmap.Unported(nil), pm.NotPorted...)
	sort.Slice(unported, func(i, j int) bool { return unported[i].Unit < unported[j].Unit })
	for _, u := range unported {
		rep.Unported = append(rep.Unported, UnportedUnit{
			Unit:    u.Unit,
			LOC:     u.LOC,
			Exports: u.Exports,
			Status:  string(u.Status),
			Reasons: append([]string(nil), u.Reasons...),
		})
		rep.Summary.UnportedUnits++
		rep.NoEvidence = append(rep.NoEvidence, fmt.Sprintf("%s: unported (no port module or recording)", u.Unit))
	}

	for _, me := range rep.ModuleErrors {
		rep.NoEvidence = append(rep.NoEvidence, "broken port manifest: "+me)
	}
	if pm.AnalyzeError != "" {
		rep.NoEvidence = append(rep.NoEvidence, "repository analysis unavailable: "+pm.AnalyzeError)
	}

	rep.Obligations = readObligations(abs)
	if rep.Obligations.Status == "missing" {
		rep.NoEvidence = append(rep.NoEvidence, "obligations standing missing: "+rep.Obligations.Reason)
	}
	rep.Summary.UnmetObligations = rep.Obligations.UncoveredCount +
		len(rep.Obligations.UnattestedFamilies) +
		rep.Obligations.WildcardsCount +
		rep.Obligations.FallbacksCount

	rep.Summary.MissingEvidence = len(rep.NoEvidence)
	rep.Rollback = buildRollback(abs, rep.Units)
	return rep, nil
}

func buildUnitReport(p portmap.Port, modAbs string) UnitReport {
	u := UnitReport{
		Unit:              p.Unit,
		Module:            p.Module,
		Language:          p.Language,
		Kind:              p.Kind,
		PortVersion:       p.PortVersion,
		Enabled:           p.Enabled,
		Cases:             p.Cases,
		RecordingProblems: append([]string(nil), p.RecordingProblems...),
		ChangedUpstream:   p.ChangedUpstream,
		StaleRecording:    p.ChangedUpstream != "",
		GateStatus:        "missing",
		MutateStatus:      "missing",
		ShadowStatus:      "absent",
		KeptInOriginal:    len(p.KeptInOriginal),
		MissingEvidence:   []string{},
	}

	if conf, err := confidence.Inspect(modAbs); err == nil {
		u.Cases = conf.Recording.Cases
		u.AcceptedDiffs = conf.Recording.KnownDiffs
		u.DroppedCases = conf.Recording.Dropped
		u.RecordingStatus = conf.Recording.Status
		u.StaleRecording = conf.Recording.Status == "stale"
		u.ChangedUpstream = conf.Recording.ChangedUpstream
		u.RecordingProblems = append([]string(nil), conf.Recording.Problems...)
		u.FallbackCases = conf.Fallback.FallbackCases
		u.FallbackRatePct = conf.Fallback.RatePct
		u.KeptInOriginal = conf.Fallback.KeptInOriginal
		u.MissingExports = conf.Fallback.MissingExports
		u.Enabled = conf.Fallback.Enabled
		u.ShadowStatus = conf.Shadow.Status
		u.NextCode = conf.Next.Code
		u.NextReason = conf.Next.Reason

		// Matched cases: only from current diff or current gate behavior.
		if conf.Diff.Status == confidence.StatusCurrent && conf.Diff.Data != nil && conf.Diff.Data.Total > 0 {
			m := conf.Diff.Data.Passed
			u.Matched = &m
		} else if conf.Gate.Status == confidence.StatusCurrent && conf.Gate.Data != nil && conf.Gate.Data.Behavior != nil {
			m := conf.Gate.Data.Behavior.Matched
			u.Matched = &m
		} else if p.LastDiff != nil && p.LastDiff.Total > 0 {
			m := p.LastDiff.Matched
			u.Matched = &m
		}

		// Gate status: missing or stale is NEVER reported as passed.
		switch conf.Gate.Status {
		case confidence.StatusAbsent, confidence.StatusInvalid:
			u.GateStatus = "missing"
		case confidence.StatusStale:
			u.GateStatus = "stale"
			if conf.Gate.Data != nil {
				u.GateDate = conf.Gate.Data.At
				u.GateFailed = append([]string(nil), conf.Gate.Data.Failed...)
			}
		case confidence.StatusCurrent:
			if conf.Gate.Data != nil {
				u.GateDate = conf.Gate.Data.At
				u.GateFailed = append([]string(nil), conf.Gate.Data.Failed...)
				if conf.Gate.Data.Passed {
					u.GateStatus = "passed"
				} else {
					u.GateStatus = "failed"
				}
			}
		}

		// Mutate status.
		switch conf.Mutate.Status {
		case confidence.StatusAbsent, confidence.StatusInvalid:
			u.MutateStatus = "missing"
		case confidence.StatusStale:
			u.MutateStatus = "stale"
			if conf.Mutate.Data != nil {
				u.MutateKilled = conf.Mutate.Data.Killed
				u.MutateSurvived = conf.Mutate.Data.Survived
			}
		case confidence.StatusCurrent:
			if conf.Mutate.Data != nil {
				u.MutateKilled = conf.Mutate.Data.Killed
				u.MutateSurvived = conf.Mutate.Data.Survived
				if conf.Mutate.Data.Passed {
					u.MutateStatus = "passed"
				} else {
					u.MutateStatus = "survived"
				}
			}
		}

		// Enumerate every missing or stale piece of evidence explicitly.
		if u.RecordingStatus != "fresh" {
			u.MissingEvidence = append(u.MissingEvidence, "recording is "+u.RecordingStatus)
		}
		if conf.Diff.Status != confidence.StatusCurrent {
			u.MissingEvidence = append(u.MissingEvidence, "diff is "+string(conf.Diff.Status))
		}
		if u.GateStatus == "missing" || u.GateStatus == "stale" {
			u.MissingEvidence = append(u.MissingEvidence, "gate is "+u.GateStatus)
		}
		if u.MutateStatus == "missing" || u.MutateStatus == "stale" {
			u.MissingEvidence = append(u.MissingEvidence, "mutation run is "+u.MutateStatus)
		}
		if u.ShadowStatus == "absent" {
			u.MissingEvidence = append(u.MissingEvidence, "no shadow module generated")
		}
	} else {
		u.RecordingStatus = "missing"
		u.MissingEvidence = append(u.MissingEvidence, "module evidence could not be inspected")
	}

	return u
}

func readObligations(repoAbs string) ObligationsReport {
	st, err := standing.Check(repoAbs)
	if err != nil {
		return ObligationsReport{
			Status: "missing",
			Reason: err.Error(),
		}
	}
	out := ObligationsReport{
		Status:         "clear",
		UncoveredCount: len(st.Blocking.Uncovered),
		WildcardsCount: len(st.Blocking.Wildcards),
		FallbacksCount: len(st.Blocking.Fallbacks),
		WaivedCount:    len(st.Waived),
		AttestedCount:  len(st.Attested),
	}
	if st.Blocks() {
		out.Status = "open"
	}
	for _, u := range st.Blocking.Uncovered {
		out.UncoveredIDs = append(out.UncoveredIDs, string(u.Family)+":"+u.ID)
	}
	sort.Strings(out.UncoveredIDs)
	for _, f := range st.Blocking.Families {
		out.UnattestedFamilies = append(out.UnattestedFamilies, FamilyGap{
			Family:      string(f.Family),
			State:       string(f.State),
			Obligations: f.Obligations,
			Unlisted:    f.Unlisted,
		})
	}
	for _, w := range st.Blocking.Wildcards {
		out.WildcardCases = append(out.WildcardCases, w.Case)
	}
	sort.Strings(out.WildcardCases)
	return out
}

func buildRollback(repoAbs string, units []UnitReport) []RollbackStep {
	var steps []RollbackStep
	for _, u := range units {
		if u.Enabled {
			steps = append(steps, RollbackStep{
				Scope:   u.Module,
				Action:  "Restore original source files byte-for-byte by disabling the port.",
				Command: fmt.Sprintf("%s disable %s", core.Name, u.Module),
			})
		}
		steps = append(steps, RollbackStep{
			Scope:   u.Module,
			Action:  "Immediate runtime kill switch without code edits (routes calls back to original).",
			Command: "GO_ANYTHING_MODE=old",
		})
	}
	// Check if a generated front-door app exists under go/app.
	if info, err := os.Stat(filepath.Join(repoAbs, "go", "app")); err == nil && info.IsDir() {
		for _, u := range units {
			envName := "GO_ANYTHING_UNIT_" + envUpper(filepath.Base(u.Module)) + "=original"
			steps = append(steps, RollbackStep{
				Scope:   "go/app (" + u.Module + ")",
				Action:  "Route this wired unit back to the original through the front door.",
				Command: envName,
			})
		}
	}
	steps = append(steps, RollbackStep{
		Scope:   "repository",
		Action:  "Inspect the append-only audit log of every switch and gate decision.",
		Command: fmt.Sprintf("%s log .", core.Name),
	})
	return steps
}

func envUpper(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// Package worthit says from the profile of a real workload whether porting is worth it, before
// anything is ported (rust-anything's src/worth_it.rs). What it says about a run is arithmetic on
// measured shares; what it says about a port comes only from ports recorded in this project or in
// the repository it looks at.
package worthit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/loop"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/state"
)

// Report is what `worth-it` found.
type Report struct {
	Schema   string    `json:"schema"`
	Root     string    `json:"root"`
	Language core.Lang `json:"language"`
	Command  []string  `json:"command"`
	At       string    `json:"at"`
	// Commit is the repository's HEAD, empty outside git.
	Commit  string        `json:"commit,omitempty"`
	Target  profile.Float `json:"target"`
	Class   Class         `json:"class"`
	Verdict Verdict       `json:"verdict"`
	Why     string        `json:"why"`
	TotalMs profile.Float `json:"total_ms"`
	// OwnCodePct is the time in the project's own lines, not counting the library and built-in
	// calls they make, and OwnCodeCeiling the speed-up if they took no time.
	OwnCodePct     profile.Float  `json:"own_code_pct"`
	ChildPct       profile.Float  `json:"child_pct"`
	OwnCodeCeiling *profile.Float `json:"all_own_code_ceiling"`
	// Best is the candidate with the highest ceiling.
	Best       *Candidate  `json:"best"`
	Candidates []Candidate `json:"candidates"`
	// NotCounted says what the ceilings leave out.
	NotCounted string `json:"not_counted"`
	// Realistic and Tokens rest on ports that were finished and measured, or say that too few were.
	Realistic *Realistic      `json:"realistic"`
	Tokens    *Tokens         `json:"tokens"`
	Next      string          `json:"next"`
	Profile   *profile.Report `json:"profile"`
}

// notCounted: the figures are docs/STATUS.md's for `bench`, which measures with the crossing.
const notCounted = "A ceiling is arithmetic on the shares of this run. It leaves out what crossing the bridge costs on every call, " +
	"which can be more than a small function takes: called once per item, the demo ports py-textkit and ts-textkit " +
	"measured slower than their originals (docs/STATUS.md, `bench`). Only `bench` on the finished port says how fast it is."

// Run profiles the workload once, judges it and changes nothing.
func Run(ctx context.Context, root string, command []string, lang core.Lang, target float64) (*Report, error) {
	if err := CheckTarget(target); err != nil {
		return nil, err
	}
	p, err := profile.ProfileFor(ctx, "worth-it", root, command, lang)
	if err != nil {
		return nil, err
	}
	folder, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	r := assess(folder, root, p, p.Analysis(), target)
	r.At = state.Now()
	r.Commit = commit(ctx, folder)
	return r, nil
}

// commit is the short hash of the folder's HEAD, or "".
func commit(ctx context.Context, folder string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", folder, "rev-parse", "--short=7", "--verify", "--quiet", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// assess judges a finished profile. shown is the folder as the person typed it.
func assess(folder, shown string, p *profile.Report, analysis *analyze.Report, target float64) *Report {
	m := measured{totalMs: float64(p.TotalMs), ownPct: float64(p.RepoPct), childPct: float64(p.ChildPct)}
	for i := range p.Hot {
		h := &p.Hot[i]
		if !loop.Accepts(h) || inCommand(folder, p.Command, h.File) {
			continue
		}
		m.functions = append(m.functions, function{
			name: h.Name, file: h.File, line: h.Line, share: float64(h.TotalPct),
			childPct: (*float64)(h.ChildPct), nsPerCall: (*float64)(h.NsPerCall), status: statusOf(analysis, h.File),
		})
	}
	notPortable := ""
	if analysis != nil {
		if s := analysis.Summary; s.Units > 0 && s.Ready+s.Caution == 0 {
			units := fmt.Sprintf("%d units", s.Units)
			if s.Units == 1 {
				units = "1 unit"
			}
			notPortable = fmt.Sprintf("None of its %s can be ported: %d blocked and %d must stay in %s.", units, s.Blocked, s.Keep, p.Language.DisplayName())
		}
	}
	j := judge(m, target, notPortable)
	r := &Report{
		Schema: state.Schema("worth-it"), Root: folder, Language: p.Language, Command: p.Command,
		Target: profile.Float(target), Class: j.class, Verdict: j.verdict, Why: j.why,
		TotalMs: p.TotalMs, OwnCodePct: p.RepoPct, ChildPct: p.ChildPct,
		OwnCodeCeiling: (*profile.Float)(j.ownCeiling), Candidates: j.candidates, NotCounted: notCounted, Profile: p,
	}
	if len(j.candidates) > 0 && m.childPct < mostlyWaits {
		r.Best = &r.Candidates[0]
	}
	if j.classWhy != j.why {
		label := strings.ToUpper(string(j.class[:1])) + strings.ReplaceAll(string(j.class[1:]), "-", " ")
		why := j.classWhy
		if r.Best != nil && r.Best.Class == j.class && r.Best.reason != "" && notPortable == "" {
			why = r.Best.reason + "."
		}
		r.Why += " " + label + ": " + why
	}
	r.Realistic, r.Tokens = realistic(folder, p.Language, m, r.Best), tokens(folder)
	r.Next = next(r, shown, notPortable != "")
	return r
}

func next(r *Report, shown string, notPortable bool) string {
	switch {
	case r.Verdict == NotEnoughEvidence:
		return "Run a longer, realistic workload and ask again."
	case r.Verdict == KeepTheOriginal && float64(r.ChildPct) >= 20:
		return profile.ChildAdvice
	case r.Verdict == KeepTheOriginal:
		return "Look at the runtime, libraries and I/O instead: they hold the rest of the run."
	case notPortable:
		return fmt.Sprintf("`%s analyze %s` says what blocks each unit.", core.Name, shown)
	case r.Verdict == OnlyALargerPort && len(r.Candidates) == 0:
		return fmt.Sprintf("`%s profile %s -- %s` says for each hot function why it cannot be ported as it is.", core.Name, shown, strings.Join(r.Command, " "))
	case r.Verdict == OnlyALargerPort:
		return fmt.Sprintf("`%s analyze %s` lists the units in the order to port them. Measure each port with `bench` before the next one, and ask again on the app with the ports switched on.", core.Name, shown)
	}
	pick := r.Best
	for i := range r.Candidates {
		if r.Candidates[i].Class == r.Class && r.Candidates[i].Ceiling >= r.Target {
			pick = &r.Candidates[i]
			break
		}
	}
	if pick.small {
		return fmt.Sprintf("`%s profile %s -- %s` names the callers of %s and the parameter to batch: port those, not the function alone.", core.Name, shown, strings.Join(r.Command, " "), pick.Name)
	}
	return fmt.Sprintf("`%s go %s --function %s -- %s` sets that port up. Run `bench` on the finished port: it times both sides with the crossing.", core.Name, shown, pick.Name, strings.Join(r.Command, " "))
}

func statusOf(a *analyze.Report, file string) analyze.Status {
	if a == nil {
		return ""
	}
	for _, u := range a.Units {
		for _, f := range u.Files {
			if f == file {
				return u.Status
			}
		}
	}
	return ""
}

// inCommand: the file is one the workload command names, so it is the benchmark and not the
// project's code.
func inCommand(root string, command []string, file string) bool {
	plain := func(s string) string { return strings.TrimPrefix(strings.ReplaceAll(s, `\`, "/"), "./") }
	file = plain(file)
	for _, arg := range command {
		if filepath.IsAbs(arg) {
			real, err := filepath.EvalSymlinks(arg)
			if err != nil {
				continue
			}
			at, err := filepath.EvalSymlinks(root)
			if err != nil {
				continue
			}
			if rel, err := filepath.Rel(at, real); err == nil && filepath.IsLocal(rel) {
				arg = rel
			}
		}
		if arg = plain(arg); arg != "" && (file == arg || strings.HasSuffix(file, "/"+arg)) {
			return true
		}
	}
	return false
}

// JSON is the report as `--json` prints it.
func (r *Report) JSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Markdown is the report for a person.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Is Go worth it? %s\n\n%s\n\n", r.Verdict.Label(), r.Why)
	fmt.Fprintf(&b, "- Class: %s\n", strings.ReplaceAll(string(r.Class), "-", " "))
	fmt.Fprintf(&b, "- Run: %.0f ms\n", float64(r.TotalMs))
	fmt.Fprintf(&b, "- Time in this project's own lines: %.0f%% of the run, not counting the library and built-in calls they make\n", float64(r.OwnCodePct))
	if r.ChildPct > 0 {
		fmt.Fprintf(&b, "- Waiting on child processes: %.0f%%\n", float64(r.ChildPct))
	}
	if r.OwnCodeCeiling != nil {
		fmt.Fprintf(&b, "- Ceiling if those lines took no time: %.2fx\n", float64(*r.OwnCodeCeiling))
	}
	if c := r.Best; c != nil {
		fmt.Fprintf(&b, "- Best single function: %s (%s:%d), %.0f%% of the run including the calls it makes, ceiling %.2fx\n", c.Name, c.File, c.Line, float64(c.Share), float64(c.Ceiling))
	}
	if r.Verdict == WorthACloserLook || r.Verdict == OnlyALargerPort {
		fmt.Fprintf(&b, "\n%s\n", r.NotCounted)
		r.evidence(&b)
	}
	fmt.Fprintf(&b, "\nNext: %s\n", r.Next)
	return b.String()
}

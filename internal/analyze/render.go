package analyze

import (
	"fmt"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/risks"
)

const detailedCandidates = 5

// Markdown renders the plan for people.
func (r *Report) Markdown(title string) string {
	var out strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&out, format, args...) }
	s := r.Summary
	namesLanguage := true
	for _, warning := range r.Warnings {
		if strings.HasPrefix(warning, "no source files of a supported language") {
			namesLanguage = false
		}
	}
	if namesLanguage {
		w("# Go migration plan: %s (%s)\n\n", title, r.languageName())
	} else {
		w("# Go migration plan: %s\n\n", title)
	}
	w("%s, %s (%s), %s, %s, grouped into %s.\n\n",
		count(s.Packages, "package"), count(s.SourceFiles, "source file"), count(s.LOC, "line"),
		count(s.TestFiles, "test file"), count(s.UIFiles, "UI file"), count(s.Units, "unit"))
	for _, warning := range r.Warnings {
		w("> **Warning:** %s\n\n", warning)
	}
	if r.Scope != nil {
		r.Scope.markdown(w)
	}
	w("| Ready | Caution | Blocked | Keep in source language |\n")
	w("| ---: | ---: | ---: | ---: |\n")
	w("| %d | %d | %d | %d |\n\n", s.Ready, s.Caution, s.Blocked, s.Keep)
	if s.ParseErrors > 0 {
		w("> %s had parse errors; their units are marked caution.\n\n", count(s.ParseErrors, "file"))
	}

	w("## Start here\n\n")
	if len(r.StartHere) == 0 {
		switch {
		case s.Blocked > 0:
			w("No unit is a safe first port yet. See the blocked units and dependencies below.\n\n")
		case s.Units == 0:
			w("No unit to port was found.\n\n")
		case s.Ready+s.Caution == 0:
			w("No unit to port first: every unit stays in the source language.\n\n")
		default:
			w("No unit exports anything a bridge can carry yet: the units below expose constants, types or nothing a port could call.\n\n")
		}
	} else {
		w("Best first ports: safe to port (readiness) and worth porting (loops and string work, tests, size).\n\n")
		w("| # | Unit | Lines | Priority | Readiness | Tests | Bridge | Main risks |\n")
		w("| ---: | --- | ---: | ---: | ---: | ---: | --- | --- |\n")
		for i, id := range r.StartHere {
			u := r.unit(id)
			if u == nil {
				continue
			}
			w("| %d | `%s` | %d | %d | %d | %d | %s | %s |\n",
				i+1, u.ID, u.LOC, u.Priority, u.Readiness, u.DirectTests, u.Bridge.Label(), topRisks(u, 3))
		}
		w("\n")
		for i, id := range r.StartHere {
			if i >= detailedCandidates {
				break
			}
			if u := r.unit(id); u != nil {
				unitDetail(&out, u)
			}
		}
	}

	if len(r.Units) > 0 {
		w("## Order by package\n\n")
		w("Packages come after the workspace packages they use. Inside a package, port by wave: a unit's imports are in earlier waves.\n\n")
		for _, p := range r.Packages {
			deps := ""
			if len(p.WorkspaceDeps) > 0 {
				deps = ", uses " + strings.Join(p.WorkspaceDeps, ", ")
			}
			dir := p.Dir
			if dir == "" {
				dir = "."
			}
			w("### %d. %s (`%s`, %s, %s%s)\n\n", p.Order, p.Name, dir, p.Runtime, count(p.TestFiles, "test file"), deps)
			w("| Wave | Unit | Status | Lines | Readiness | Bridge | Main risks |\n")
			w("| ---: | --- | --- | ---: | ---: | --- | --- |\n")
			var units []*UnitReport
			for i := range r.Units {
				if r.Units[i].Package == p.Name {
					units = append(units, &r.Units[i])
				}
			}
			sort.SliceStable(units, func(i, j int) bool {
				if units[i].Wave != units[j].Wave {
					return units[i].Wave < units[j].Wave
				}
				return units[i].Readiness > units[j].Readiness
			})
			for _, u := range units {
				w("| %d | `%s` | %s | %d | %d | %s | %s |\n",
					u.Wave, u.ID, u.Status.Label(), u.LOC, u.Readiness, u.Bridge.Label(), topRisks(u, 2))
			}
			w("\n")
		}
	}

	if len(r.Dependencies) > 0 {
		w("## %s dependencies\n\n", r.registryName())
		w("| Package | Units | Go | Fit | Note |\n")
		w("| --- | ---: | --- | --- | --- |\n")
		for _, d := range r.Dependencies {
			g := "?"
			if d.Go != nil {
				g = *d.Go
			}
			w("| `%s` | %d | %s | %s | %s |\n", d.Name, d.UsedBy, g, d.Fit, d.Note)
		}
		w("\n")
	}

	var blocked []*UnitReport
	for i := range r.Units {
		if r.Units[i].Status == Blocked {
			blocked = append(blocked, &r.Units[i])
		}
	}
	if len(blocked) > 0 {
		w("## Blocked\n\n")
		for _, u := range blocked {
			first := ""
			if len(u.Notes) > 0 {
				first = u.Notes[0]
			}
			w("- `%s`: %s\n", u.ID, first)
		}
		w("\n")
	}

	seen := map[risks.Risk]bool{}
	for _, u := range r.Units {
		for _, rr := range u.Risks {
			seen[rr.Risk] = true
		}
	}
	if len(seen) == 0 {
		r.wholeAppMarkdown(&out)
		return out.String()
	}
	w("## Risk guide\n\n")
	for _, risk := range risks.All() {
		if seen[risk] {
			sev := risk.Severity().String()
			w("- **%s** (%s): %s\n", risk.Title(), strings.ToUpper(sev[:1])+sev[1:], risk.Guidance())
		}
	}
	r.wholeAppMarkdown(&out)
	return out.String()
}

func (r *Report) languageName() string {
	if r.langName != "" {
		return r.langName
	}
	return core.Lang(r.Language).DisplayName()
}

func (r *Report) registryName() string {
	if r.registry != "" {
		return r.registry
	}
	return "Third-party"
}

func (r *Report) unit(id string) *UnitReport {
	for i := range r.Units {
		if r.Units[i].ID == id {
			return &r.Units[i]
		}
	}
	return nil
}

func unitDetail(out *strings.Builder, u *UnitReport) {
	fmt.Fprintf(out, "### `%s`\n\n", u.ID)
	fmt.Fprintf(out, "%s in %s, wave %d, priority %d, readiness %d, bridge **%s**.\n\n",
		count(u.LOC, "line"), count(len(u.Files), "file"), u.Wave, u.Priority, u.Readiness, u.Bridge.Label())
	for _, note := range u.Notes {
		fmt.Fprintf(out, "- %s\n", note)
	}
	for _, risk := range u.Risks {
		samples := make([]string, len(risk.Samples))
		for i, s := range risk.Samples {
			samples[i] = "`" + s + "`"
		}
		fmt.Fprintf(out, "- %s x%d: %s\n", risk.Risk.Title(), risk.Count, strings.Join(samples, ", "))
	}
	out.WriteString("\n")
}

func topRisks(u *UnitReport, n int) string {
	if len(u.Risks) == 0 {
		return "-"
	}
	var parts []string
	for i, r := range u.Risks {
		if i >= n {
			break
		}
		parts = append(parts, fmt.Sprintf("%s (%d)", r.Risk.Title(), r.Count))
	}
	return strings.Join(parts, "; ")
}

// wholeAppMarkdown writes the "Whole app" section after the plan.
func (r *Report) wholeAppMarkdown(out *strings.Builder) {
	a := r.WholeApp
	if a == nil {
		return
	}
	w := func(format string, args ...any) { fmt.Fprintf(out, format, args...) }
	w("\n## Whole app\n\n")
	w("Shape: **%s**.\n\n", a.Shape)
	w("| Entry point | Kind | Found from |\n")
	w("| --- | --- | --- |\n")
	for _, e := range a.EntryPoints {
		name := ""
		if e.Name != nil {
			name = *e.Name + ": "
		}
		w("| %s`%s` | %s | %s |\n", name, e.Path, e.Kind, e.Evidence)
	}
	w("\n### Every dependency\n\n")
	if len(a.Dependencies) == 0 {
		w("None.\n")
	} else {
		w("| Dependency | Declared | Used by | Go | Fit | Note |\n")
		w("| --- | --- | --- | --- | --- | --- |\n")
		for _, d := range a.Dependencies {
			var others []string
			for _, n := range d.Names {
				if n != d.Name {
					others = append(others, "`"+n+"`")
				}
			}
			also := ""
			if len(others) > 0 {
				also = " (also " + strings.Join(others, ", ") + ")"
			}
			declared := "no"
			if d.Declared {
				declared = "yes"
			}
			g := "?"
			if d.Go != nil {
				g = *d.Go
			}
			w("| `%s`%s | %s | %d | %s | %s | %s |\n", d.Name, also, declared, d.UsedBy, g, d.Fit, d.Note)
		}
	}
	if f := a.Framework; f != nil {
		w("\n### Framework: %s %s → %s\n\n", f.Name, f.Version, f.Target)
		w("Found from: %s.\n\n", strings.Join(f.Evidence, "; "))
		column, missing := "Laravel Go", "none yet"
		if f.Name == "spring" {
			column, missing = "Go", "plain Go"
		}
		w("| Part | Found | %s | Fit | Note |\n", column)
		w("| --- | --- | --- | --- | --- |\n")
		for _, p := range f.Parts {
			g := p.Go
			if g == "" {
				g = missing
				if f.Name == "spring" && p.Fit == "none" {
					g = "none"
				}
			}
			w("| %s | %s | %s | %s | %s |\n", p.Part, p.Found, g, p.Fit, p.Note)
		}
	}
	w("\n### Pieces, in port order\n\n")
	for _, p := range a.Pieces {
		tangled := ""
		if p.Tangled {
			tangled = ", tangled: one piece"
		}
		units := make([]string, len(p.Units))
		for i, u := range p.Units {
			units[i] = "`" + u + "`"
		}
		w("- wave %d: %s%s (%s)\n", p.Wave, strings.Join(units, ", "), tangled, count(p.LOC, "line"))
	}
	w("\n### Decisions for the user\n\n")
	for _, d := range a.Decisions {
		w("**%s** (%s): %s\n\n> %s\n\n", d.ID, d.Topic, d.Question, d.Recommendation)
	}
}

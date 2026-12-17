package analyze

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/walk"
)

// Scope limits the plan to part of a repository (rust-anything's `--package`, `--include` and
// `--exclude`). The zero Scope plans every file, as `analyze` always did; unlike rust-anything,
// asking for nothing does not narrow the plan to published code, so a plan stays the same unless
// a flag is given.
type Scope struct {
	// Packages are package names or folders (relative to the root); only their files are planned.
	Packages []string
	// Include are gitignore-style patterns; when any is given, only matching files are planned.
	Include []string
	// Exclude are gitignore-style patterns for files to leave out.
	Exclude []string
}

func (s Scope) active() bool {
	return len(s.Packages) > 0 || len(s.Include) > 0 || len(s.Exclude) > 0
}

// Why a file is not in the plan.
const (
	LeftOutOtherPackage = "other-package"
	LeftOutNotIncluded  = "not-included"
	LeftOutExcluded     = "excluded"
)

// ScopeReport says what a scoped plan covers and what it left out, so a smaller plan is never
// read as the whole repository's.
type ScopeReport struct {
	PlannedFiles int `json:"planned_files"`
	// Packages are the packages the plan covers, when --package or the patterns narrowed them.
	Packages []string  `json:"packages,omitempty"`
	LeftOut  []LeftOut `json:"left_out"`
}

// LeftOut counts the files one reason kept out of the plan.
type LeftOut struct {
	Reason  string   `json:"reason"`
	Files   int      `json:"files"`
	Samples []string `json:"samples,omitempty"`
}

const scopeSamples = 3

// apply narrows ws to the scope and returns the report. Dropped files are removed from the
// workspace before they are read, and a package left with no file is dropped, so every count
// and unit in the plan is about the scoped part only.
func (s Scope) apply(ws *lang.Workspace) (*ScopeReport, error) {
	include, err := walk.ParsePatterns(s.Include)
	if err != nil {
		return nil, fmt.Errorf("--include: %w", err)
	}
	exclude, err := walk.ParsePatterns(s.Exclude)
	if err != nil {
		return nil, fmt.Errorf("--exclude: %w", err)
	}
	selected := map[int]bool{}
	for _, want := range s.Packages {
		clean := strings.Trim(path.Clean(strings.ReplaceAll(want, "\\", "/")), "/")
		if clean == "." {
			clean = ""
		}
		found := false
		for i, p := range ws.Packages {
			if p.Name == want || p.Dir == clean {
				selected[i] = true
				found = true
			}
		}
		if !found {
			var names []string
			for _, p := range ws.Packages {
				label := p.Name
				if p.Dir != "" {
					label += " (" + p.Dir + ")"
				}
				names = append(names, label)
			}
			return nil, fmt.Errorf("--package %s names no package of this repository (packages: %s)", want, strings.Join(names, ", "))
		}
	}
	left := map[string][]string{}
	var kept []lang.SourceFile
	for _, f := range ws.Files {
		reason := ""
		switch {
		case len(s.Packages) > 0 && !selected[f.Package]:
			reason = LeftOutOtherPackage
		case !include.Empty() && !include.Match(f.Path):
			reason = LeftOutNotIncluded
		case exclude.Match(f.Path):
			reason = LeftOutExcluded
		}
		if reason != "" {
			left[reason] = append(left[reason], f.Path)
			continue
		}
		kept = append(kept, f)
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("the scope leaves no source file to plan (%d files left out): check --package, --include and --exclude", len(ws.Files))
	}
	// Renumber the packages that still hold a file.
	renumber := map[int]int{}
	var packages []lang.Package
	for i := range kept {
		old := kept[i].Package
		n, ok := renumber[old]
		if !ok {
			n = len(packages)
			renumber[old] = n
			packages = append(packages, ws.Packages[old])
		}
		kept[i].Package = n
	}
	ws.Files, ws.Packages = kept, packages
	report := &ScopeReport{PlannedFiles: len(kept), LeftOut: []LeftOut{}}
	if len(s.Packages) > 0 || len(packages) < len(selected) {
		for _, p := range packages {
			report.Packages = append(report.Packages, p.Name)
		}
	}
	var reasons []string
	for r := range left {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	for _, r := range reasons {
		files := left[r]
		sample := files
		if len(sample) > scopeSamples {
			sample = sample[:scopeSamples]
		}
		report.LeftOut = append(report.LeftOut, LeftOut{Reason: r, Files: len(files), Samples: sample})
	}
	return report, nil
}

// markdown is the plan's scope section.
func (r *ScopeReport) markdown(w func(string, ...any)) {
	w("## Scope\n\n")
	w("This plan covers %s only, chosen with `--package`, `--include` or `--exclude`; the rest of the repository is not in it.\n\n", count(r.PlannedFiles, "source file"))
	if len(r.Packages) > 0 {
		w("Packages: %s.\n\n", strings.Join(r.Packages, ", "))
	}
	for _, l := range r.LeftOut {
		why := map[string]string{
			LeftOutOtherPackage: "in a package that was not asked for",
			LeftOutNotIncluded:  "matching no `--include` pattern",
			LeftOutExcluded:     "matching an `--exclude` pattern",
		}[l.Reason]
		w("- left out, %s: %s (for example %s)\n", why, count(l.Files, "file"), "`"+strings.Join(l.Samples, "`, `")+"`")
	}
	w("\n")
}

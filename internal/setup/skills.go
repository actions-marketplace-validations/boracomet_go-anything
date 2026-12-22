package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/skills"
)

// SkillsRoot is the directory where an agent reads skill folders, for agents that support skills.
func (a Agent) SkillsRoot(home string) (string, bool) {
	dir, ok := a.SkillDir(home)
	if !ok {
		return "", false
	}
	return filepath.Dir(dir), true
}

// InstallSkillsOptions configures one run of InstallSkills.
type InstallSkillsOptions struct {
	Home string
	// CopilotHome is COPILOT_HOME when it is set, as in Options.
	CopilotHome string
	Agents      []Agent
	// Dir installs skills directly into this directory (<Dir>/<skill>/SKILL.md).
	Dir string
	// Names selects which skills to install; empty installs every migration skill in skills.Catalog.
	Names  []string
	DryRun bool
	// Force overwrites an existing SKILL.md whose contents differ from the embedded skill.
	Force bool
}

// SkillInstallChange records what happened to one skill file in one destination.
type SkillInstallChange struct {
	Target string `json:"target"`
	Skill  string `json:"skill"`
	File   string `json:"file"`
	// Action is added, updated, unchanged or skipped.
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// SkillsInstallReport is what InstallSkills did (or would do with DryRun).
type SkillsInstallReport struct {
	Skills  []string             `json:"skills"`
	Targets []string             `json:"targets"`
	Changes []SkillInstallChange `json:"changes"`
	DryRun  bool                 `json:"dry_run"`
	Force   bool                 `json:"force"`
}

type skillTarget struct {
	label string
	root  string
}

// InstallSkills writes embedded migration skills into each selected agent's skills folder and/or
// opts.Dir. Existing files with local edits are never overwritten unless opts.Force is true.
func InstallSkills(opts InstallSkillsOptions) (*SkillsInstallReport, error) {
	docs, err := resolveSkillDocs(opts.Names)
	if err != nil {
		return nil, err
	}
	targets, err := resolveSkillTargets(opts)
	if err != nil {
		return nil, err
	}

	skillNames := make([]string, len(docs))
	for i, d := range docs {
		skillNames[i] = d.Name
	}
	targetLabels := make([]string, len(targets))
	for i, t := range targets {
		targetLabels[i] = t.label
	}

	var changes []SkillInstallChange
	for _, target := range targets {
		for _, doc := range docs {
			c, err := installOneSkill(target, doc, opts.DryRun, opts.Force)
			if err != nil {
				return nil, err
			}
			changes = append(changes, c)
		}
	}

	return &SkillsInstallReport{
		Skills:  skillNames,
		Targets: targetLabels,
		Changes: changes,
		DryRun:  opts.DryRun,
		Force:   opts.Force,
	}, nil
}

func resolveSkillDocs(names []string) ([]skills.Doc, error) {
	if len(names) == 0 {
		cat := skills.Catalog()
		docs := make([]skills.Doc, 0, len(cat))
		for _, e := range cat {
			doc, ok := skills.Get(e.Name)
			if !ok {
				return nil, fmt.Errorf("embedded skill %q could not be loaded", e.Name)
			}
			docs = append(docs, doc)
		}
		return docs, nil
	}
	seen := map[string]bool{}
	docs := make([]skills.Doc, 0, len(names))
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		doc, ok := skills.Get(n)
		if !ok {
			return nil, fmt.Errorf("unknown skill %q; available skills: %s", n, strings.Join(skills.Names(), ", "))
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

func resolveSkillTargets(opts InstallSkillsOptions) ([]skillTarget, error) {
	var targets []skillTarget
	seen := map[Agent]bool{}

	if len(opts.Agents) > 0 {
		for _, a := range opts.Agents {
			if seen[a] {
				continue
			}
			seen[a] = true
			root, ok := a.skillsRoot(opts.Home, opts.CopilotHome)
			if !ok {
				return nil, fmt.Errorf("agent %q (%s) does not have a skills directory; use --agent claude|codex|opencode|vscode or --dir <path>", a, a.DisplayName())
			}
			targets = append(targets, skillTarget{label: string(a), root: root})
		}
	} else if opts.Dir == "" {
		for _, a := range All {
			root, ok := a.skillsRoot(opts.Home, opts.CopilotHome)
			if !ok || !a.Present(opts.Home) && !(a == VSCode && opts.CopilotHome != "") {
				continue
			}
			targets = append(targets, skillTarget{label: string(a), root: root})
		}
	}

	if opts.Dir != "" {
		targets = append(targets, skillTarget{label: opts.Dir, root: opts.Dir})
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("no skill-capable coding agent found (looked for ~/.claude, ~/.codex, ~/.config/opencode, ~/.vscode, ~/.copilot and their commands); pass --agent claude|codex|opencode|vscode or --dir <path>")
	}
	return targets, nil
}

func installOneSkill(target skillTarget, doc skills.Doc, dryRun, force bool) (SkillInstallChange, error) {
	dest := filepath.Join(target.root, doc.Name, "SKILL.md")
	c := SkillInstallChange{Target: target.label, Skill: doc.Name, File: dest}

	existing, err := os.ReadFile(dest)
	switch {
	case os.IsNotExist(err):
		c.Action = "added"
	case err != nil:
		return SkillInstallChange{}, fmt.Errorf("reading %s: %w", dest, err)
	case string(existing) == doc.Content:
		c.Action = "unchanged"
	case !force:
		c.Action = "skipped"
		c.Reason = "file differs from embedded skill; pass --force to overwrite"
	default:
		c.Action = "updated"
	}

	if !dryRun && (c.Action == "added" || c.Action == "updated") {
		if err := writeFile(dest, []byte(doc.Content)); err != nil {
			return SkillInstallChange{}, err
		}
	}
	return c, nil
}

// SkillsInstallText renders a SkillsInstallReport for people.
func SkillsInstallText(r *SkillsInstallReport) string {
	var out strings.Builder
	verb := "Installed"
	if r.DryRun {
		verb = "Would install"
	}
	fmt.Fprintf(&out, "%s %d skill(s) to %s\n", verb, len(r.Skills), strings.Join(r.Targets, ", "))
	width := 0
	for _, c := range r.Changes {
		width = max(width, len(c.Target))
	}
	skipped := 0
	for _, c := range r.Changes {
		fmt.Fprintf(&out, "  %-*s %-9s %s\n", width, c.Target, c.Action, c.File)
		if c.Action == "skipped" {
			skipped++
		}
	}
	if skipped > 0 {
		fmt.Fprintf(&out, "\n%d edited skill file(s) skipped; re-run with --force to overwrite them.\n", skipped)
	}
	return out.String()
}

// Package setup registers go-anything with the coding agents on this machine, in one command.
//
// For each agent it finds (or is told about), it adds the MCP server (`go-anything mcp`) to the
// agent's own configuration and, where the agent reads skills, installs the workflow skill.
// Existing settings are kept: only the `go-anything` entries are added or replaced, a file that
// does not parse is left alone with an error, and `Remove` takes the entries out again.
package setup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/laravel"
	"github.com/boracomet/go-anything/skills"
)

// Name is the server and skill name in every agent.
const Name = core.Name

// Agent is a coding agent go-anything knows how to register with.
type Agent string

const (
	Claude   Agent = "claude"   // Claude Code: ~/.claude.json, skill in ~/.claude/skills
	Codex    Agent = "codex"    // Codex CLI: ~/.codex/config.toml, skill in ~/.codex/skills
	Cursor   Agent = "cursor"   // Cursor: ~/.cursor/mcp.json
	Gemini   Agent = "gemini"   // Gemini CLI: ~/.gemini/settings.json
	OpenCode Agent = "opencode" // OpenCode: ~/.config/opencode/opencode.json, skill in ~/.config/opencode/skills
	VSCode   Agent = "vscode"   // VS Code with GitHub Copilot: ~/.copilot/mcp-config.json, skill in ~/.copilot/skills
)

// All lists every agent, in the order they are set up.
var All = []Agent{Claude, Codex, Cursor, Gemini, OpenCode, VSCode}

// ParseAgent reads an agent's name as `--agent` takes it.
func ParseAgent(s string) (Agent, error) {
	for _, a := range All {
		if string(a) == s {
			return a, nil
		}
	}
	return "", fmt.Errorf("unknown agent %q: it is one of claude, codex, cursor, gemini, opencode, vscode", s)
}

// DisplayName is how a person names the agent.
func (a Agent) DisplayName() string {
	switch a {
	case Claude:
		return "Claude Code"
	case Codex:
		return "Codex"
	case Cursor:
		return "Cursor"
	case Gemini:
		return "Gemini CLI"
	case OpenCode:
		return "OpenCode"
	case VSCode:
		return "VS Code (GitHub Copilot)"
	}
	return string(a)
}

// MarshalText makes an agent a JSON string in the report.
func (a Agent) MarshalText() ([]byte, error) { return []byte(a), nil }

// markers are the agent's folder in the home directory and its command.
func (a Agent) markers() (dir, command string) {
	switch a {
	case Claude:
		return ".claude", "claude"
	case Codex:
		return ".codex", "codex"
	case Cursor:
		return ".cursor", "cursor"
	case Gemini:
		return ".gemini", "gemini"
	case VSCode:
		return ".vscode", "code"
	}
	return ".config/opencode", "opencode"
}

// ConfigFile is the settings file that holds the agent's MCP servers.
func (a Agent) ConfigFile(home string) string {
	switch a {
	case Claude:
		return filepath.Join(home, ".claude.json")
	case Codex:
		return filepath.Join(home, ".codex", "config.toml")
	case Cursor:
		return filepath.Join(home, ".cursor", "mcp.json")
	case Gemini:
		return filepath.Join(home, ".gemini", "settings.json")
	case VSCode:
		return copilotConfigFile(filepath.Join(home, ".copilot"))
	}
	return filepath.Join(home, ".config", "opencode", "opencode.json")
}

// SkillDir is where the workflow skill goes, for the agents that read skills.
func (a Agent) SkillDir(home string) (string, bool) {
	switch a {
	case Claude:
		return filepath.Join(home, ".claude", "skills", skills.Name), true
	case Codex:
		return filepath.Join(home, ".codex", "skills", skills.Name), true
	case OpenCode:
		return filepath.Join(home, ".config", "opencode", "skills", skills.Name), true
	case VSCode:
		return copilotSkillDir(filepath.Join(home, ".copilot")), true
	}
	return "", false
}

// setupSkillDir is where `setup` puts the workflow skill: SkillDir, and for Cursor
// ~/.cursor/skills/<name> too (upstream #2108; Gemini CLI gets none). `skills install` keeps to
// SkillDir.
func (a Agent) setupSkillDir(home string) (string, bool) {
	if a == Cursor {
		return filepath.Join(home, ".cursor", "skills", skills.Name), true
	}
	return a.SkillDir(home)
}

// Present says whether the agent seems installed: its folder exists or its command is on PATH.
func (a Agent) Present(home string) bool {
	dir, command := a.markers()
	dirs := []string{dir}
	if a == VSCode {
		// Copilot's own folder is there once a Copilot session ran, in VS Code or in a terminal.
		dirs = append(dirs, ".copilot")
	}
	for _, dir := range dirs {
		if info, err := os.Stat(filepath.Join(home, filepath.FromSlash(dir))); err == nil && info.IsDir() {
			return true
		}
	}
	_, err := exec.LookPath(command)
	return err == nil
}

// Options are what one run of Setup does.
type Options struct {
	Home string
	// CopilotHome is COPILOT_HOME when it is set: the folder GitHub Copilot reads instead of
	// ~/.copilot. The caller reads the variable, so a run on another home never leaves it.
	CopilotHome string
	// Agents to set up; empty means every agent found.
	Agents []Agent
	// Command is the executable the agents run.
	Command string
	Remove  bool
	DryRun  bool
	// Backup saves `<file>.go-anything.bak` before an existing file is changed.
	Backup bool
	// Version is this binary's version: a copy run by npx is set up to start `go-anything@<Version>`.
	Version string
	// Dir is the folder setup runs in. When it is a Laravel application, the report points to
	// Laravel Go's own agent skills (setup installs none of them).
	Dir string
}

// LaravelGoSkills is where Laravel Go keeps its own agent skills: the `.agents/skills` folder of
// its application skeleton (writing, testing and upgrading Laravel Go apps, among others).
const LaravelGoSkills = "https://github.com/laravel/go/tree/0.x/.agents/skills"

// Change is one change: which agent, which file, and what happened.
type Change struct {
	Agent Agent  `json:"agent"`
	File  string `json:"file"`
	// Action is added, updated, unchanged, removed or absent.
	Action string `json:"action"`
	// Backup is the copy of the file as it was, when an existing file was changed.
	Backup string `json:"backup,omitempty"`
	// Paste is the entry to add by hand, set when the file has comments that rewriting would lose:
	// the file is left as it is (action `skipped`).
	Paste string `json:"paste,omitempty"`
}

// Report is what Setup did.
type Report struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Agents  []Agent  `json:"agents"`
	Changes []Change `json:"changes"`
	Remove  bool     `json:"remove"`
	DryRun  bool     `json:"dry_run"`
	// LaravelGoSkills is set when setup ran in a Laravel application: where Laravel Go's own
	// agent skills are, which the user may add beside go-anything's.
	LaravelGoSkills string `json:"laravel_go_skills,omitempty"`
}

// Launcher is the command and arguments an agent runs to start the server.
type Launcher struct {
	Command string
	Args    []string
}

// NPXPackage is the npm package and version `npx` starts: `go-anything@<version>`.
func NPXPackage(version string) string { return Name + "@" + version }

// LauncherFor is how an agent starts the server of the executable at exe. A copy that npx runs
// lives in npm's `_npx` cache, which npm may clear, so the agents start it through npx with the
// version of this binary instead of by its path (rust-anything's `launcher`, setup.rs).
func LauncherFor(exe, version string) Launcher {
	for _, part := range strings.FieldsFunc(exe, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == "_npx" {
			args := []string{"-y", NPXPackage(version), "mcp"}
			if runtime.GOOS == "windows" {
				return Launcher{Command: "cmd", Args: append([]string{"/c", "npx"}, args...)}
			}
			return Launcher{Command: "npx", Args: args}
		}
	}
	return Launcher{Command: exe, Args: []string{"mcp"}}
}

// Home is the home directory: HOME, or USERPROFILE on Windows.
func Home() (string, error) {
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if v := os.Getenv(key); v != "" {
			return v, nil
		}
	}
	return "", fmt.Errorf("no home directory (HOME is not set)")
}

// Setup registers the server and the skill with each agent.
func Setup(opts Options) (*Report, error) {
	var agents []Agent
	seen := map[Agent]bool{}
	if len(opts.Agents) == 0 {
		for _, a := range All {
			if a.Present(opts.Home) || a == VSCode && opts.CopilotHome != "" {
				agents = append(agents, a)
			}
		}
	} else {
		// `--agent` is repeatable, and naming an agent twice is not setting it up twice: keep
		// each where it first appears.
		for _, a := range opts.Agents {
			if !seen[a] {
				seen[a] = true
				agents = append(agents, a)
			}
		}
	}
	if len(agents) == 0 {
		return nil, fmt.Errorf("no coding agent found (looked for ~/.claude, ~/.codex, ~/.cursor, ~/.gemini, ~/.config/opencode, ~/.vscode, ~/.copilot and their commands); " +
			"name one with --agent claude|codex|cursor|gemini|opencode|vscode")
	}
	run := LauncherFor(opts.Command, opts.Version)
	var changes []Change
	var failed []error
	for _, a := range agents {
		config, skillDir, hasSkill := a.places(opts)
		var c Change
		var err error
		switch a {
		case Codex:
			c, err = codexServer(a, config, run, opts)
		case OpenCode:
			c, err = opencodeServer(a, config, run, opts)
		default:
			c, err = jsonServer(a, config, run, opts, a == Claude)
		}
		if err != nil {
			// Go on with the other agents: one unreadable file must not leave the rest unset up
			// (upstream #2226); the failures are returned at the end.
			failed = append(failed, err)
			continue
		}
		changes = append(changes, c)
		if c.Action == "skipped" {
			todo := "add the server"
			if opts.Remove {
				todo = "take the server out"
			}
			failed = append(failed, fmt.Errorf("%s has comments, so it was left as it is: %s by hand", c.File, todo))
		}
		if hasSkill {
			c, err := installSkill(a, skillDir, opts)
			if err != nil {
				failed = append(failed, err)
				continue
			}
			changes = append(changes, c)
		}
	}
	report := &Report{Command: run.Command, Args: run.Args, Agents: agents, Changes: changes,
		Remove: opts.Remove, DryRun: opts.DryRun}
	if !opts.Remove && opts.Dir != "" && laravel.Detect(opts.Dir) != nil {
		report.LaravelGoSkills = LaravelGoSkills
	}
	if len(failed) > 0 {
		return report, errors.Join(failed...)
	}
	return report, nil
}

// Text is the report for people.
func Text(r *Report) string {
	var out strings.Builder
	verb, prep := "Set up", "for"
	switch {
	case r.Remove && r.DryRun:
		verb, prep = "Would remove", "from"
	case r.Remove:
		verb, prep = "Removed", "from"
	case r.DryRun:
		verb = "Would set up"
	}
	var names []string
	width := 0
	for _, a := range r.Agents {
		names = append(names, a.DisplayName())
		width = max(width, len(a.DisplayName()))
	}
	// Nothing to change: it was already set up, and "Set up ..." would say it had just been done.
	already := !r.Remove && len(r.Changes) > 0
	for _, c := range r.Changes {
		already = already && c.Action == "unchanged"
		width = max(width, len(c.Agent.DisplayName()))
	}
	absent := r.Remove && len(r.Changes) > 0
	for _, c := range r.Changes {
		absent = absent && c.Action == "absent"
	}
	if already {
		fmt.Fprintf(&out, "%s is already set up for %s\n", Name, strings.Join(names, ", "))
	} else if absent {
		// Nothing was there to take out (upstream #1659), a dry run included.
		fmt.Fprintf(&out, "%s is not set up for %s\n", Name, strings.Join(names, ", "))
	} else {
		fmt.Fprintf(&out, "%s %s %s %s\n", verb, Name, prep, strings.Join(names, ", "))
	}
	for _, c := range r.Changes {
		action := c.Action
		if r.DryRun {
			// A dry run writes nothing: `would add`, not `added` (upstream #1371).
			switch action {
			case "added":
				action = "would add"
			case "updated":
				action = "would update"
			case "removed":
				action = "would remove"
			}
		}
		fmt.Fprintf(&out, "  %-*s %-9s %s\n", width, c.Agent.DisplayName(), action, c.File)
		if c.Paste != "" {
			fmt.Fprintf(&out, "  %-*s the file has comments and was left as it is; add this entry by hand:\n%s\n", width, "", c.Paste)
		}
		if c.Backup != "" {
			fmt.Fprintf(&out, "  %-*s %-9s %s\n", width, "", "backup", c.Backup)
		}
	}
	// Only a file that was written needs the agents restarted to pick it up.
	if !r.DryRun {
		for _, c := range r.Changes {
			if c.Action == "added" || c.Action == "updated" {
				fmt.Fprintf(&out, "\nThe agents run `%s %s`. Restart them, then ask, for example:\n  "+
					"\"Analyze this repo with go-anything and port the first unit to Go.\"\n",
					r.Command, strings.Join(r.Args, " "))
				break
			}
		}
	}
	if r.LaravelGoSkills != "" {
		fmt.Fprintf(&out, "\nThis is a Laravel app. Laravel Go has its own agent skills for writing, testing and upgrading\n"+
			"Laravel Go apps, in %s.\n%s does not install them: copy the ones you want into your agent's skills folder.\n",
			r.LaravelGoSkills, Name)
	}
	return out.String()
}

// installSkill puts the workflow skill in an agent's skills folder.
func installSkill(a Agent, dir string, opts Options) (Change, error) {
	files := skills.Files()
	have := make([]*string, len(files))
	any, all := false, true
	for i, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Name)))
		if err != nil {
			all = false
			continue
		}
		s := string(data)
		have[i] = &s
		any = true
	}
	action := "updated"
	switch {
	case opts.Remove && any:
		action = "removed"
	case opts.Remove:
		action = "absent"
	case !any:
		action = "added"
	default:
		same := all
		for i, f := range files {
			same = same && have[i] != nil && *have[i] == f.Text
		}
		if same {
			action = "unchanged"
		}
	}
	if !opts.DryRun {
		for _, f := range files {
			path := filepath.Join(dir, filepath.FromSlash(f.Name))
			switch action {
			case "added", "updated":
				if err := writeFile(path, []byte(f.Text)); err != nil {
					return Change{}, err
				}
			case "removed":
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					return Change{}, fmt.Errorf("removing %s: %w", path, err)
				}
			}
		}
		if action == "removed" {
			// The folder is ours; leave it only if someone put other files in it.
			_ = os.Remove(filepath.Join(dir, "languages"))
			_ = os.Remove(dir)
		}
	}
	return Change{Agent: a, File: filepath.Join(dir, "SKILL.md"), Action: action}, nil
}

// backup copies an existing settings file to `<file>.go-anything.bak` before it is changed. A
// copy already there is the file as it was before the first change, and is kept.
func backup(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil
	}
	copyPath := path + ".go-anything.bak"
	if _, err := os.Stat(copyPath); err != nil {
		if err := os.WriteFile(copyPath, data, 0o600); err != nil {
			return "", fmt.Errorf("backing up %s: %w", path, err)
		}
	}
	return copyPath, nil
}

// finish writes the new text of a settings file when the action changed it.
func finish(a Agent, path, action, text string, opts Options) (Change, error) {
	c := Change{Agent: a, File: path, Action: action}
	if opts.DryRun || (action != "added" && action != "updated" && action != "removed") {
		return c, nil
	}
	if opts.Backup {
		saved, err := backup(path)
		if err != nil {
			return c, err
		}
		c.Backup = saved
	}
	return c, writeFile(path, []byte(text))
}

// writeFile writes through a temporary file, so a failed write never leaves half a file. A
// symlinked file (a dotfiles repo) is written at its target, and an existing file keeps its
// permissions (a settings file holding tokens stays private).
func writeFile(path string, data []byte) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".go-anything.*.tmp")
	if err != nil {
		return fmt.Errorf("writing %s: %w", dir, err)
	}
	fail := func(err error) error {
		tmp.Close()
		os.Remove(tmp.Name())
		return fmt.Errorf("writing %s: %w", tmp.Name(), err)
	}
	if err := tmp.Chmod(mode); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("writing %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

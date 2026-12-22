package setup

import (
	"path/filepath"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/skills"
)

// VS Code runs GitHub Copilot's agent, which reads its servers and skills from Copilot's own
// folder, shared with the Copilot CLI: `mcp-config.json` (a top-level `mcpServers` object) and
// `skills/`, in $COPILOT_HOME, or in ~/.copilot when that is not set. VS Code's documentation of
// 2026-12-15 (docs/agents/reference/mcp-configuration) says to use this file for new
// configurations; `.vscode/mcp.json` and a profile's `mcp.json` (a `servers` object) belong to the
// older Local agent, which it removes in February 2027, so setup writes neither.

func copilotConfigFile(dir string) string { return filepath.Join(dir, "mcp-config.json") }

func copilotSkillDir(dir string) string { return filepath.Join(dir, "skills", skills.Name) }

// places are the files of one agent in this run: its settings file, and the folder of its skill
// when it has one. Only Copilot's can be outside the home folder.
func (a Agent) places(opts Options) (config, skillDir string, hasSkill bool) {
	if a == VSCode && opts.CopilotHome != "" {
		return copilotConfigFile(opts.CopilotHome), copilotSkillDir(opts.CopilotHome), true
	}
	skillDir, hasSkill = a.setupSkillDir(opts.Home)
	return a.ConfigFile(opts.Home), skillDir, hasSkill
}

// skillsRoot is SkillsRoot, in copilotHome for VS Code when that is set.
func (a Agent) skillsRoot(home, copilotHome string) (string, bool) {
	if a == VSCode && copilotHome != "" {
		return filepath.Dir(copilotSkillDir(copilotHome)), true
	}
	return a.SkillsRoot(home)
}

// copilotEntry completes a server's entry for Copilot: its transport, and which of its tools are
// offered. A list of tools already there is the user's choice and is kept.
func copilotEntry(entry jsonv.Value) jsonv.Value {
	entry = set(entry, "type", jsonv.StringValue("stdio"))
	if _, ok := entry.Get("tools"); !ok {
		entry = set(entry, "tools", strings_("*"))
	}
	return entry
}

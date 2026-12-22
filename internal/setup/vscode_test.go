package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/skills"
)

func copilotFiles(home string) (config, skill string) {
	dir := filepath.Join(home, ".copilot")
	return filepath.Join(dir, "mcp-config.json"), filepath.Join(dir, "skills", "go-anything", "SKILL.md")
}

func TestVSCodeGetsCopilotsServerAndTheSkillAndGivesThemBack(t *testing.T) {
	home := t.TempDir()
	config, skill := copilotFiles(home)
	write(t, config, `{"future": {"a": 1}, "mcpServers": {"other": {"type": "http", "url": "https://example.test/mcp", "tools": ["read"]}}}`)
	o := opts(home, VSCode)

	dry := o
	dry.DryRun = true
	before := read(t, config)
	r, err := Setup(dry)
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, r, "added")
	if len(r.Changes) != 2 || r.Changes[0].File != config || r.Changes[1].File != skill {
		t.Fatalf("%+v", r.Changes)
	}
	if read(t, config) != before {
		t.Fatal("a dry run changed the settings")
	}
	if _, err := os.Stat(filepath.Dir(filepath.Dir(skill))); err == nil {
		t.Fatal("a dry run wrote the skill")
	}

	if r, err = Setup(o); err != nil {
		t.Fatal(err)
	}
	doc := parse(t, config)
	entry := get(doc, "mcpServers", "go-anything")
	for key, want := range map[string]string{
		"type": `"stdio"`, "command": `"/opt/bin/go-anything"`, "args": `["mcp"]`, "tools": `["*"]`,
	} {
		if got := get(entry, key).String(); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	if _, ok := doc.Get("servers"); ok {
		t.Error("the older Local agent's `servers` object was written to Copilot's file")
	}
	if get(doc, "future", "a").String() != "1" || get(doc, "mcpServers", "other", "tools").String() != `["read"]` ||
		get(doc, "mcpServers", "other", "url").Str() != "https://example.test/mcp" {
		t.Fatalf("other settings changed: %s", doc)
	}
	if r.Changes[0].Backup == "" || read(t, r.Changes[0].Backup) != before {
		t.Fatalf("no copy of the file as it was: %+v", r.Changes[0])
	}
	if read(t, skill) != skills.Skill() {
		t.Fatal("the skill is not the embedded one")
	}
	if !strings.Contains(Text(r), "Set up go-anything for VS Code (GitHub Copilot)\n") {
		t.Fatalf("%s", Text(r))
	}
	again, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, again, "unchanged")

	o.Remove = true
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	doc = parse(t, config)
	if _, ok := get(doc, "mcpServers").Get("go-anything"); ok || get(doc, "mcpServers", "other", "type").Str() != "http" {
		t.Fatalf("after a removal: %s", doc)
	}
	if _, err := os.Stat(filepath.Dir(skill)); err == nil {
		t.Fatal("the skill was left behind")
	}
	again, err = Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, again, "absent")
}

// A user who offers Copilot only some of the tools, or passes an environment, keeps both.
func TestVSCodeKeepsTheToolsAndEnvironmentTheUserChose(t *testing.T) {
	home := t.TempDir()
	config, _ := copilotFiles(home)
	write(t, config, `{"mcpServers":{"go-anything":{"type":"stdio","command":"old","args":["mcp"],"env":{"MODE":"custom"},"tools":["gate","diff"]}}}`)
	r, err := Setup(opts(home, VSCode))
	if err != nil || r.Changes[0].Action != "updated" {
		t.Fatalf("%v %+v", err, r)
	}
	entry := get(parse(t, config), "mcpServers", "go-anything")
	if get(entry, "tools").String() != `["gate","diff"]` || get(entry, "env", "MODE").Str() != "custom" ||
		get(entry, "command").Str() != "/opt/bin/go-anything" {
		t.Fatalf("%s", entry)
	}
}

// Rewriting a file as JSON would lose its comments: it stays byte for byte as it is, the entry to
// paste is printed and the run fails. Once pasted, the entry is `unchanged` and no failure.
func TestVSCodeLeavesAFileWithCommentsAlone(t *testing.T) {
	home := t.TempDir()
	config, _ := copilotFiles(home)
	text := "{\n  // work servers\n  \"mcpServers\": {\n    \"other\": { \"command\": \"x\" }, /* keep */\n  },\n}\n"
	write(t, config, text)
	o := opts(home, VSCode)
	r, err := Setup(o)
	if err == nil || !strings.Contains(err.Error(), "has comments") {
		t.Fatalf("err %v", err)
	}
	if read(t, config) != text {
		t.Fatalf("the file was changed:\n%s", read(t, config))
	}
	if r.Changes[0].Action != "skipped" || !strings.Contains(r.Changes[0].Paste, `"tools"`) || !strings.Contains(Text(r), "add this entry by hand") {
		t.Fatalf("%+v", r.Changes[0])
	}

	// Nothing of ours is in the file: a removal has nothing to do and nothing to fail on.
	o.Remove = true
	if r, err = Setup(o); err != nil || r.Changes[0].Action != "absent" {
		t.Fatalf("remove: %v %+v", err, r)
	}

	pasted := strings.Replace(text, "/* keep */", "\"go-anything\": {\"type\": \"stdio\", \"command\": \"/opt/bin/go-anything\", \"args\": [\"mcp\"], \"tools\": [\"*\"]}", 1)
	write(t, config, pasted)
	o.Remove = false
	if r, err = Setup(o); err != nil || r.Changes[0].Action != "unchanged" {
		t.Fatalf("pasted by hand: %v %+v", err, r)
	}
	// Ours is there and the file has comments: say to take it out, and touch nothing.
	o.Remove = true
	if r, err = Setup(o); err == nil || !strings.Contains(err.Error(), "take the server out by hand") || r.Changes[0].Paste != "" {
		t.Fatalf("remove a pasted entry: %v %+v", err, r)
	}
	if read(t, config) != pasted {
		t.Fatal("a removal rewrote a file with comments")
	}
}

func TestVSCodeRefusesAFileItCannotRead(t *testing.T) {
	for text, want := range map[string]string{
		"{ not json":          "not valid JSON",
		"[]":                  "not a JSON object",
		`{"mcpServers": "x"}`: "not an object",
	} {
		home := t.TempDir()
		config, _ := copilotFiles(home)
		write(t, config, text)
		if _, err := Setup(opts(home, VSCode)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
		if read(t, config) != text {
			t.Errorf("%s: the file was changed", text)
		}
	}
}

func TestVSCodeIsFoundByItsFolderOrCopilots(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if VSCode.Present(t.TempDir()) {
		t.Fatal("found in an empty home")
	}
	for _, dir := range []string{".vscode", ".copilot"} {
		home := t.TempDir()
		if err := os.Mkdir(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if !VSCode.Present(home) {
			t.Errorf("not found by ~/%s", dir)
		}
		// Only VS Code is there: the run without --agent sets up it and nothing else.
		o := opts(home)
		r, err := Setup(o)
		if err != nil || len(r.Agents) != 1 || r.Agents[0] != VSCode {
			t.Errorf("%s: %v %+v", dir, err, r)
		}
	}
}

// COPILOT_HOME replaces ~/.copilot, for the servers and for the skills, in both commands.
func TestVSCodeFollowsCopilotHome(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home, moved := t.TempDir(), filepath.Join(t.TempDir(), "copilot")
	o := opts(home)
	o.CopilotHome = moved
	r, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != 2 || r.Changes[0].File != filepath.Join(moved, "mcp-config.json") ||
		r.Changes[1].File != filepath.Join(moved, "skills", "go-anything", "SKILL.md") {
		t.Fatalf("%+v", r.Changes)
	}
	rep, err := InstallSkills(InstallSkillsOptions{Home: home, CopilotHome: moved, Names: []string{"port-cli"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Targets) != 1 || rep.Changes[0].File != filepath.Join(moved, "skills", "port-cli", "SKILL.md") {
		t.Fatalf("%+v", rep)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("the home folder was written to: %v", entries)
	}
}

func TestSkillsInstallReachesVSCode(t *testing.T) {
	home := t.TempDir()
	if _, err := InstallSkills(InstallSkillsOptions{Home: home, Agents: []Agent{VSCode}, Names: []string{"port-cli"}}); err != nil {
		t.Fatal(err)
	}
	doc, _ := skills.Get("port-cli")
	if read(t, filepath.Join(home, ".copilot", "skills", "port-cli", "SKILL.md")) != doc.Content {
		t.Fatal("not the embedded guide")
	}
}

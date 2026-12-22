package setup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/skills"
)

func opts(home string, agents ...Agent) Options {
	return Options{Home: home, Agents: agents, Command: "/opt/bin/go-anything", Backup: true}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func parse(t *testing.T, path string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(read(t, path)))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func get(v jsonv.Value, keys ...string) jsonv.Value {
	for _, k := range keys {
		v, _ = v.Get(k)
	}
	return v
}

func actions(r *Report) []string {
	var out []string
	for _, c := range r.Changes {
		out = append(out, c.Action)
	}
	return out
}

func allActions(t *testing.T, r *Report, want string) {
	t.Helper()
	for _, c := range r.Changes {
		if c.Action != want {
			t.Fatalf("want every change %q, got %v", want, actions(r))
		}
	}
}

func TestEveryAgentIsAddedKeptIdempotentAndRemoved(t *testing.T) {
	home := t.TempDir()
	// Existing settings that must survive, in their own order.
	write(t, filepath.Join(home, ".claude.json"), `{"zeta": 1, "mcpServers": {"other": {"command": "x"}}, "alpha": true}`)
	write(t, filepath.Join(home, ".codex/config.toml"), "model = \"o4\"\n\n[mcp_servers.other]\ncommand = \"x\"\n")

	r, err := Setup(opts(home, All...))
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, r, "added")

	claude := parse(t, filepath.Join(home, ".claude.json"))
	if got := get(claude, "mcpServers", "go-anything", "args").String(); got != `["mcp"]` {
		t.Fatalf("args %s", got)
	}
	if get(claude, "mcpServers", "other", "command").Str() != "x" {
		t.Fatal("another server was lost")
	}
	var keys []string
	for _, m := range claude.Members() {
		keys = append(keys, m.Key)
	}
	if strings.Join(keys, ",") != "zeta,mcpServers,alpha" {
		t.Fatalf("key order not kept: %v", keys)
	}
	// The existing file was copied before the change; new files need no copy.
	if r.Changes[0].Backup == "" || !strings.HasPrefix(read(t, r.Changes[0].Backup), `{"zeta": 1`) {
		t.Fatalf("no backup of the existing file: %+v", r.Changes[0])
	}
	codex := read(t, filepath.Join(home, ".codex/config.toml"))
	if !strings.HasPrefix(codex, "model = \"o4\"") ||
		!strings.Contains(codex, "[mcp_servers.go-anything]\ncommand = \"/opt/bin/go-anything\"\nargs = [\"mcp\"]") ||
		!strings.Contains(codex, "[mcp_servers.other]") {
		t.Fatalf("codex:\n%s", codex)
	}
	for _, base := range []string{".claude/skills", ".codex/skills", ".config/opencode/skills", ".copilot/skills"} {
		if read(t, filepath.Join(home, base, "go-anything/SKILL.md")) != skills.Skill() {
			t.Fatalf("%s: the skill is not the embedded one", base)
		}
		for _, f := range skills.Files() {
			if _, err := os.Stat(filepath.Join(home, base, "go-anything", filepath.FromSlash(f.Name))); err != nil {
				t.Fatalf("%s: %v", base, err)
			}
		}
	}
	if get(parse(t, filepath.Join(home, ".cursor/mcp.json")), "mcpServers", "go-anything", "command").Str() != "/opt/bin/go-anything" {
		t.Fatal("cursor entry")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini/settings.json")); err != nil {
		t.Fatal(err)
	}

	again, err := Setup(opts(home, All...))
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, again, "unchanged")
	if !strings.HasPrefix(Text(again), "go-anything is already set up for Claude Code, Codex, Cursor, Gemini CLI, OpenCode, VS Code (GitHub Copilot)\n") || strings.Contains(Text(again), "Restart") {
		t.Fatalf("%s", Text(again))
	}

	// A moved binary updates the entry.
	moved := opts(home, Codex)
	moved.Command = "/usr/local/bin/go-anything"
	if r, _ := Setup(moved); r == nil || r.Changes[0].Action != "updated" {
		t.Fatalf("moved binary: %+v", r)
	}

	// Remove takes out only our entries.
	rm := opts(home, All...)
	rm.Remove = true
	if _, err := Setup(rm); err != nil {
		t.Fatal(err)
	}
	claude = parse(t, filepath.Join(home, ".claude.json"))
	if _, ok := get(claude, "mcpServers").Get("go-anything"); ok {
		t.Fatal("entry not removed")
	}
	if get(claude, "mcpServers", "other", "command").Str() != "x" {
		t.Fatal("another server was removed")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude/skills/go-anything")); err == nil {
		t.Fatal("skill folder left behind")
	}
	codex = read(t, filepath.Join(home, ".codex/config.toml"))
	if strings.Contains(codex, "go-anything") || !strings.Contains(codex, "[mcp_servers.other]") || !strings.HasPrefix(codex, "model") {
		t.Fatalf("codex after remove:\n%s", codex)
	}
}

func TestAnAgentNamedTwiceIsSetUpOnce(t *testing.T) {
	home := t.TempDir()
	o := opts(home, Cursor, Claude, Cursor, Claude)
	o.DryRun = true
	r, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Agents) != 2 || r.Agents[0] != Cursor || r.Agents[1] != Claude || len(r.Changes) != 4 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor")); err == nil {
		t.Fatal("a dry run wrote")
	}
}

func TestTheBackupKeepsTheFileAsItWasBeforeTheFirstChange(t *testing.T) {
	home := t.TempDir()
	cursor := filepath.Join(home, ".cursor/mcp.json")
	pristine := `{"mcpServers":{"other":{"command":"x"}}}`
	write(t, cursor, pristine)
	o := opts(home, Cursor)
	for _, remove := range []bool{false, true, false} {
		o.Remove = remove
		if _, err := Setup(o); err != nil {
			t.Fatal(err)
		}
	}
	if read(t, cursor+".go-anything.bak") != pristine {
		t.Fatal("the backup is not the first version")
	}
	// No backup when asked for none.
	home2 := t.TempDir()
	write(t, filepath.Join(home2, ".cursor/mcp.json"), pristine)
	o = opts(home2, Cursor)
	o.Backup = false
	r, err := Setup(o)
	if err != nil || r.Changes[0].Backup != "" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := os.Stat(filepath.Join(home2, ".cursor/mcp.json.go-anything.bak")); err == nil {
		t.Fatal("a copy was made")
	}
}

func TestACustomEntryKeepsItsOtherOptions(t *testing.T) {
	home := t.TempDir()
	cursor := filepath.Join(home, ".cursor/mcp.json")
	codex := filepath.Join(home, ".codex/config.toml")
	write(t, cursor, `{"mcpServers":{"go-anything":{"command":"old","args":["mcp"],"env":{"MODE":"custom"},"url":"x"}}}`)
	write(t, codex, "[mcp_servers.go-anything]\ncommand = \"old\"\nargs = [\"mcp\"]\ntool_timeout_sec = 120\n")
	o := opts(home, Cursor, Codex)
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	entry := get(parse(t, cursor), "mcpServers", "go-anything")
	if get(entry, "env", "MODE").Str() != "custom" || get(entry, "command").Str() != "/opt/bin/go-anything" {
		t.Fatalf("%s", entry)
	}
	if _, ok := entry.Get("url"); ok {
		t.Fatal("url kept")
	}
	text := read(t, codex)
	if !strings.Contains(text, "tool_timeout_sec = 120") || !strings.Contains(text, `command = "/opt/bin/go-anything"`) {
		t.Fatalf("%s", text)
	}
	again, _ := Setup(o)
	allActions(t, again, "unchanged")
}

func TestCodexEditsAnInlineEntryAndKeepsTheRest(t *testing.T) {
	home := t.TempDir()
	codex := filepath.Join(home, ".codex/config.toml")
	write(t, codex, "# my settings\nmodel = \"o4\"\n\n[mcp_servers]\ngo-anything = { command = \"old\", args = [\"mcp\"], env = { MODE = \"custom\" } }\nother = { command = \"x\" }\n\n[tui]\ntheme = \"dark\"\n")
	o := opts(home, Codex)
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	text := read(t, codex)
	for _, want := range []string{"# my settings", `other = { command = "x" }`, "[tui]\ntheme = \"dark\"", `command = "/opt/bin/go-anything"`, "MODE"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, `command = "old"`) {
		t.Fatalf("old command kept:\n%s", text)
	}
	again, _ := Setup(o)
	allActions(t, again, "unchanged")
	o.Remove = true
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	text = read(t, codex)
	if strings.Contains(text, "go-anything") || !strings.Contains(text, "other = {") || !strings.Contains(text, "[tui]") {
		t.Fatalf("after remove:\n%s", text)
	}
}

func TestCodexIgnoresHeadersInsideStringsAndArrays(t *testing.T) {
	home := t.TempDir()
	codex := filepath.Join(home, ".codex/config.toml")
	write(t, codex, "notes = \"\"\"\n[mcp_servers.go-anything]\n\"\"\"\nlist = [\n  [\"a\"],\n]\n")
	if _, err := Setup(opts(home, Codex)); err != nil {
		t.Fatal(err)
	}
	text := read(t, codex)
	if !strings.HasPrefix(text, "notes = \"\"\"\n[mcp_servers.go-anything]\n\"\"\"\nlist = [\n  [\"a\"],\n]\n") || strings.Count(text, "[mcp_servers.go-anything]") != 2 {
		t.Fatalf("%s", text)
	}
}

func TestOpenCodeGetsALocalServerAndKeepsItsShape(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config/opencode/opencode.json")
	write(t, config, `{"$schema":"https://opencode.ai/config.json","mcp":{"servers":{"other":{"type":"local","command":["x"]}}},"model":"a/b"}`)
	o := opts(home, OpenCode)
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	doc := parse(t, config)
	entry := get(doc, "mcp", "servers", "go-anything")
	if get(entry, "type").Str() != "local" || get(entry, "command").String() != `["/opt/bin/go-anything","mcp"]` {
		t.Fatalf("%s", entry)
	}
	if get(doc, "mcp", "servers", "other", "command").String() != `["x"]` || get(doc, "model").Str() != "a/b" {
		t.Fatal("other settings changed")
	}
	if again, _ := Setup(o); again.Changes[0].Action != "unchanged" {
		t.Fatal("not idempotent")
	}
	// A disabled server is turned back on.
	text := read(t, config)
	at := strings.LastIndex(text, `"type": "local"`)
	write(t, config, text[:at]+`"disabled": true, `+text[at:])
	r, _ := Setup(o)
	if r.Changes[0].Action != "updated" {
		t.Fatalf("%v", actions(r))
	}
	if _, ok := get(parse(t, config), "mcp", "servers", "go-anything").Get("disabled"); ok {
		t.Fatal("still disabled")
	}

	// The older shape, servers listed directly in `mcp`, is kept.
	flat := t.TempDir()
	flatConfig := filepath.Join(flat, ".config/opencode/opencode.json")
	write(t, flatConfig, `{"mcp":{"other":{"type":"local","command":["x"]},"go-anything":{"type":"local","command":["/old/go-anything","mcp"],"enabled":true}}}`)
	if _, err := Setup(opts(flat, OpenCode)); err != nil {
		t.Fatal(err)
	}
	doc = parse(t, flatConfig)
	if _, ok := get(doc, "mcp").Get("servers"); ok {
		t.Fatalf("shapes mixed: %s", doc)
	}
	if get(doc, "mcp", "go-anything", "command").String() != `["/opt/bin/go-anything","mcp"]` {
		t.Fatalf("%s", doc)
	}
	if _, ok := get(doc, "mcp", "go-anything").Get("enabled"); ok {
		t.Fatal("enabled kept")
	}
}

func TestAMalformedConfigIsLeftAloneWithAnError(t *testing.T) {
	for _, tc := range []struct {
		agent Agent
		file  string
		text  string
		want  string
	}{
		{Cursor, ".cursor/mcp.json", "{ not json", "not valid JSON"},
		{Claude, ".claude.json", "[1]", "not a JSON object"},
		{Gemini, ".gemini/settings.json", `{"mcpServers": 5}`, "not an object"},
		{OpenCode, ".config/opencode/opencode.json", "{ not json", "not valid JSON"},
		{Codex, ".codex/config.toml", "= nope [", "not valid TOML"},
		{Codex, ".codex/config.toml", "mcp_servers = 5\n", "not a table"},
	} {
		home := t.TempDir()
		write(t, filepath.Join(home, tc.file), tc.text)
		_, err := Setup(opts(home, tc.agent))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s %q: %v", tc.agent, tc.text, err)
		}
		if read(t, filepath.Join(home, tc.file)) != tc.text {
			t.Fatalf("%s: the file was changed", tc.agent)
		}
	}
}

func TestADryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	o := opts(home, Gemini, Codex, Claude)
	o.DryRun = true
	r, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Changes {
		if c.Action != "added" {
			t.Fatalf("%v", actions(r))
		}
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 0 {
		t.Fatalf("a dry run wrote %v", entries)
	}
	if strings.Contains(Text(r), "Restart") || !strings.HasPrefix(Text(r), "Would set up go-anything for Gemini CLI, Codex, Claude Code\n") {
		t.Fatalf("%s", Text(r))
	}
}

func TestNoAgentFoundIsAnErrorThatNamesTheFlag(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Setup(Options{Home: t.TempDir(), Command: "x"})
	if err == nil || !strings.Contains(err.Error(), "--agent") {
		t.Fatal(err)
	}
}

func TestASymlinkedFileKeepsItsLinkAndPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits")
	}
	home := t.TempDir()
	real := filepath.Join(home, "dotfiles/claude.json")
	write(t, real, `{"token": "secret"}`)
	if err := os.Chmod(real, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(home, ".claude.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Setup(opts(home, Claude)); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(filepath.Join(home, ".claude.json")); info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
	if !strings.Contains(read(t, real), "go-anything") {
		t.Fatal("the target was not written")
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode().Perm())
	}
}

func TestAgentsAreFoundByTheirFolder(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	write(t, filepath.Join(home, ".cursor/mcp.json"), "{ not json")
	if !Cursor.Present(home) || Gemini.Present(home) {
		t.Fatal("detection")
	}
}

func TestTextAlignsTheFileColumnAndNamesRemovals(t *testing.T) {
	r := &Report{Command: "/opt/bin/go-anything", Args: []string{"mcp"}, Agents: []Agent{Claude, Cursor}, Remove: true,
		Changes: []Change{
			{Agent: Claude, File: "claude.json", Action: "removed", Backup: "claude.json.go-anything.bak"},
			{Agent: Cursor, File: "mcp.json", Action: "removed"},
		}}
	text := Text(r)
	if !strings.HasPrefix(text, "Removed go-anything from Claude Code, Cursor\n") {
		t.Fatal(text)
	}
	rows := strings.Split(strings.TrimRight(text, "\n"), "\n")[1:]
	if len(rows) != 3 || rows[0][24:] != "claude.json" || rows[1][24:] != "claude.json.go-anything.bak" || rows[2][24:] != "mcp.json" {
		t.Fatalf("%q", rows)
	}
	r.Remove, r.DryRun = true, true
	if !strings.HasPrefix(Text(r), "Would remove go-anything from") {
		t.Fatal(Text(r))
	}
}

// Run in a Laravel application, setup points to Laravel Go's own agent skills and installs none
// of them; elsewhere, and with --remove, it says nothing of them.
func TestSetupInALaravelAppPointsToLaravelGosSkills(t *testing.T) {
	app := t.TempDir()
	write(t, filepath.Join(app, "composer.json"), `{"require": {"php": "^8.2", "laravel/framework": "^11.9"}}`)
	write(t, filepath.Join(app, "artisan"), "#!/usr/bin/env php\n")
	home := t.TempDir()
	o := opts(home, Claude)
	o.Dir = app
	r, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	text := Text(r)
	if r.LaravelGoSkills != LaravelGoSkills || !strings.Contains(text, "Laravel Go has its own agent skills") ||
		!strings.Contains(text, LaravelGoSkills) || !strings.Contains(text, "does not install them") {
		t.Fatalf("%+v\n%s", r, text)
	}
	for _, c := range r.Changes {
		if strings.Contains(c.File, "laravel") {
			t.Fatalf("setup wrote %s", c.File)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".claude", "skills"))
	if len(entries) != 1 || entries[0].Name() != skills.Name {
		t.Fatalf("skills installed: %v", entries)
	}
	o.Dir = t.TempDir()
	if r, _ := Setup(o); r.LaravelGoSkills != "" || strings.Contains(Text(r), "Laravel Go") {
		t.Fatalf("outside a Laravel app: %+v", r)
	}
	o.Dir, o.Remove = app, true
	if r, _ := Setup(o); r.LaravelGoSkills != "" {
		t.Fatalf("with --remove: %+v", r)
	}
}

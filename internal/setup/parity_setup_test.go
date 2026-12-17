package setup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// Ports of the tests of rust-anything's src/setup.rs that the tests in setup_test.go cover only
// in part. Each names its reference test.

// no_backup_changes_the_file_without_a_copy: without a backup the file changes and no copy is
// made; a later run with a backup makes the copy and names it.
func TestParityNoBackupChangesTheFileWithoutACopy(t *testing.T) {
	home := t.TempDir()
	cursor := filepath.Join(home, ".cursor/mcp.json")
	write(t, cursor, `{"mcpServers":{"other":{"command":"x"}}}`)
	copyPath := cursor + ".go-anything.bak"

	o := opts(home, Cursor)
	o.Backup = false
	r, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	if r.Changes[0].Action != "added" || r.Changes[0].Backup != "" {
		t.Fatalf("%+v", r.Changes[0])
	}
	if _, err := os.Stat(copyPath); err == nil {
		t.Fatal("a copy was made without a backup")
	}
	if !strings.Contains(read(t, cursor), "go-anything") {
		t.Fatal("the file was not changed")
	}

	o.Remove, o.Backup = true, true
	r, err = Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	if r.Changes[0].Backup != copyPath {
		t.Fatalf("backup %q, want %q", r.Changes[0].Backup, copyPath)
	}
	if _, err := os.Stat(copyPath); err != nil {
		t.Fatal(err)
	}
}

// an_agent_named_twice_is_set_up_once_in_the_order_it_first_appears: the same changes as naming
// each agent once, and no file twice.
func TestParityAnAgentNamedTwiceChangesWhatNamingItOnceDoes(t *testing.T) {
	home := t.TempDir()
	twice := opts(home, Cursor, Claude, Cursor, Claude)
	twice.DryRun = true
	once := opts(home, Cursor, Claude)
	once.DryRun = true
	r, err := Setup(twice)
	if err != nil {
		t.Fatal(err)
	}
	o, err := Setup(once)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != len(o.Changes) {
		t.Fatalf("%d changes, naming each once gives %d", len(r.Changes), len(o.Changes))
	}
	seen := map[string]bool{}
	for _, c := range r.Changes {
		if seen[c.File] {
			t.Fatalf("a file appears twice: %+v", r.Changes)
		}
		seen[c.File] = true
	}
}

// reinstall_preserves_custom_options_for_the_same_server and reinstall_keeps_an_inline_codex_entry,
// on the inline entry alone: the custom option stays and the command is the new one, and a second
// run changes nothing.
func TestParityReinstallKeepsAnInlineCodexEntry(t *testing.T) {
	home := t.TempDir()
	codex := filepath.Join(home, ".codex/config.toml")
	write(t, codex, "[mcp_servers]\ngo-anything = { command = \"old\", args = [\"mcp\"], env = { MODE = \"custom\" } }\n")
	o := opts(home, Codex)
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	text := read(t, codex)
	var doc struct {
		Servers map[string]struct {
			Command string
			Env     map[string]string
		} `toml:"mcp_servers"`
	}
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	if e := doc.Servers["go-anything"]; e.Env["MODE"] != "custom" || e.Command != "/opt/bin/go-anything" {
		t.Fatalf("%s", text)
	}
	again, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, again, "unchanged")
}

// a_copy_run_by_npx_is_set_up_to_start_through_npx: a binary in npm's `_npx` cache is started
// through `npx -y go-anything@<version> mcp`, in every agent's format, and the report says so.
func TestParityACopyRunByNpxIsSetUpToStartThroughNpx(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows npx is started through cmd /c")
	}
	const version = "1.2.3"
	pkg := "go-anything@" + version
	cached := "/home/u/.npm/_npx/0a1b2c/node_modules/go-anything/binaries/linux-x64/go-anything"
	if got := LauncherFor(cached, version); got.Command != "npx" || strings.Join(got.Args, " ") != "-y "+pkg+" mcp" {
		t.Fatalf("%+v", got)
	}
	if got := LauncherFor("/opt/bin/go-anything", version); got.Command != "/opt/bin/go-anything" || strings.Join(got.Args, " ") != "mcp" {
		t.Fatalf("%+v", got)
	}

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	o := opts(home, Claude, Codex, OpenCode)
	o.Command, o.Version = cached, version
	r, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	claude := get(parse(t, filepath.Join(home, ".claude.json")), "mcpServers", "go-anything")
	if get(claude, "command").Str() != "npx" || get(claude, "args").String() != `["-y","`+pkg+`","mcp"]` {
		t.Fatalf("claude: %s", claude)
	}
	codex := read(t, filepath.Join(home, ".codex/config.toml"))
	if !strings.Contains(codex, "command = \"npx\"\nargs = [\"-y\", \""+pkg+"\", \"mcp\"]") {
		t.Fatalf("codex:\n%s", codex)
	}
	opencode := get(parse(t, filepath.Join(home, ".config/opencode/opencode.json")), "mcp", "servers", "go-anything", "command")
	if opencode.String() != `["npx","-y","`+pkg+`","mcp"]` {
		t.Fatalf("opencode: %s", opencode)
	}
	if !strings.Contains(Text(r), "`npx -y "+pkg+" mcp`") {
		t.Fatalf("%s", Text(r))
	}
	again, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	allActions(t, again, "unchanged")
}

// a_setup_that_changed_nothing_says_so_and_does_not_ask_for_a_restart.
func TestParityASetupThatChangedNothingSaysSoAndDoesNotAskForARestart(t *testing.T) {
	report := func(actions []string, remove, dryRun bool) string {
		r := &Report{Command: "/opt/bin/go-anything", Args: []string{"mcp"}, Agents: []Agent{Cursor}, Remove: remove, DryRun: dryRun}
		for _, a := range actions {
			r.Changes = append(r.Changes, Change{Agent: Cursor, File: "mcp.json", Action: a})
		}
		return Text(r)
	}
	again := report([]string{"unchanged", "unchanged"}, false, false)
	if !strings.HasPrefix(again, "go-anything is already set up for Cursor\n") || strings.Contains(again, "Restart them") {
		t.Fatalf("%s", again)
	}
	for _, actions := range [][]string{{"added"}, {"updated"}, {"unchanged", "added"}} {
		first := report(actions, false, false)
		if !strings.HasPrefix(first, "Set up go-anything for Cursor\n") || !strings.Contains(first, "Restart them") {
			t.Fatalf("%v: %s", actions, first)
		}
	}
	if strings.Contains(report([]string{"added"}, false, true), "Restart them") {
		t.Fatal("a dry run asks for a restart")
	}
	removal := report([]string{"removed"}, true, false)
	if !strings.HasPrefix(removal, "Removed go-anything from Cursor\n") || strings.Contains(removal, "Restart them") {
		t.Fatalf("%s", removal)
	}
}

// removal_reports_say_removed_and_line_up: the four headings (the alignment is
// TestTextAlignsTheFileColumnAndNamesRemovals).
func TestParityReportsSaySetUpOrRemovedAndWould(t *testing.T) {
	for _, c := range []struct {
		remove, dryRun bool
		want           string
	}{
		{true, false, "Removed go-anything from Claude Code, Cursor\n"},
		{true, true, "Would remove go-anything from Claude Code, Cursor\n"},
		{false, false, "Set up go-anything for Claude Code, Cursor\n"},
		{false, true, "Would set up go-anything for Claude Code, Cursor\n"},
	} {
		r := &Report{Command: "/opt/bin/go-anything", Args: []string{"mcp"}, Agents: []Agent{Claude, Cursor}, Remove: c.remove, DryRun: c.dryRun,
			Changes: []Change{
				{Agent: Claude, File: "claude.json", Action: "removed", Backup: "claude.json.go-anything.bak"},
				{Agent: Cursor, File: "mcp.json", Action: "removed"},
			}}
		if text := Text(r); !strings.HasPrefix(text, c.want) {
			t.Errorf("remove=%v dry-run=%v: %s", c.remove, c.dryRun, text)
		}
	}
}

// opencode_gets_a_local_server_and_the_skill: the parts TestOpenCodeGetsALocalServerAndKeepsItsShape
// leaves out: the key order, the skill, a moved binary, a removal that keeps the other server, and
// a file that does not parse.
func TestParityOpenCodeGetsALocalServerAndTheSkill(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config/opencode/opencode.json")
	write(t, config, `{"$schema":"https://opencode.ai/config.json","mcp":{"servers":{"other":{"type":"local","command":["x"]}}},"model":"a/b"}`)
	o := opts(home, OpenCode)
	if _, err := Setup(o); err != nil {
		t.Fatal(err)
	}
	doc := parse(t, config)
	var keys []string
	for _, m := range doc.Members() {
		keys = append(keys, m.Key)
	}
	if strings.Join(keys, ",") != "$schema,mcp,model" {
		t.Fatalf("key order: %v", keys)
	}
	if _, ok := get(doc, "mcp", "servers", "go-anything").Get("disabled"); ok {
		t.Fatal("disabled was written")
	}
	skill := filepath.Join(home, ".config/opencode/skills/go-anything/SKILL.md")
	if _, err := os.Stat(skill); err != nil {
		t.Fatal(err)
	}
	moved := o
	moved.Command = "/usr/local/bin/go-anything"
	if r, err := Setup(moved); err != nil || r.Changes[0].Action != "updated" {
		t.Fatalf("%v %+v", err, r)
	}
	moved.Remove = true
	if _, err := Setup(moved); err != nil {
		t.Fatal(err)
	}
	doc = parse(t, config)
	if _, ok := get(doc, "mcp", "servers").Get("go-anything"); ok {
		t.Fatal("not removed")
	}
	if get(doc, "mcp", "servers", "other", "command").String() != `["x"]` {
		t.Fatal("the other server was changed")
	}
	if _, err := os.Stat(filepath.Dir(skill)); err == nil {
		t.Fatal("the skill was left behind")
	}
	write(t, config, "{ not json")
	if _, err := Setup(opts(home, OpenCode)); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("%v", err)
	}
	if read(t, config) != "{ not json" {
		t.Fatal("a file that does not parse was changed")
	}
}

// Upstream 6.0.0 #2226: Gemini CLI and OpenCode settings may hold comments and trailing commas.
// A file with trailing commas only is read and written as JSON; a file with comments is left as
// it is and the entry to paste is printed; one failing agent does not stop the others, and the
// failure is returned at the end.
func TestGapSetupReadsCommentsAndTrailingCommasAndGoesOn(t *testing.T) {
	home := t.TempDir()
	write := func(rel, text string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	gemini := write(".gemini/settings.json", "{\n  \"theme\": \"x\", // keep\n}\n")
	opencode := write(".config/opencode/opencode.json", "{\n  \"a\": 1,\n}\n")
	cursor := write(".cursor/mcp.json", "{ not json")
	o := opts(home, Gemini)
	o.Agents = []Agent{Cursor, Gemini, OpenCode}
	report, err := Setup(o)
	if err == nil || !strings.Contains(err.Error(), "not valid JSON") || report == nil {
		t.Fatalf("report %v, err %v", report, err)
	}
	if data, _ := os.ReadFile(gemini); !strings.Contains(string(data), "// keep") || strings.Contains(string(data), "go-anything") {
		t.Errorf("a file with comments must stay as it is:\n%s", data)
	}
	if data, _ := os.ReadFile(opencode); !strings.Contains(string(data), "go-anything") || !strings.Contains(string(data), "\"a\": 1") {
		t.Errorf("opencode went unset up after an earlier agent failed:\n%s", data)
	}
	if data, _ := os.ReadFile(cursor); string(data) != "{ not json" {
		t.Errorf("%s", data)
	}
	text := Text(report)
	if !strings.Contains(text, "skipped") || !strings.Contains(text, "add this entry by hand") || !strings.Contains(text, `"go-anything"`) {
		t.Errorf("%s", text)
	}
}

// Upstream 5.3.0 #1371 and #1659: a dry run says `would add`, and a removal that finds nothing
// says go-anything is not set up, as a dry run does too.
func TestGapSetupDryRunWordsAndNothingToRemove(t *testing.T) {
	home := t.TempDir()
	o := opts(home, Cursor)
	o.DryRun = true
	report, err := Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	if text := Text(report); !strings.Contains(text, "would add") || strings.Contains(text, " added ") {
		t.Errorf("%s", text)
	}
	o.Remove = true
	report, err = Setup(o)
	if err != nil {
		t.Fatal(err)
	}
	if text := Text(report); !strings.Contains(text, "go-anything is not set up for Cursor") || strings.Contains(text, "Would remove") {
		t.Errorf("%s", text)
	}
}

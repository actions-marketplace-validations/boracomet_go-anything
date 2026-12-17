package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/boracomet/go-anything/internal/mcp"
	"github.com/boracomet/go-anything/internal/spec"
	"github.com/boracomet/go-anything/skills"
)

// The command line, the MCP tools and the skill are three doors to the same commands. These tests
// keep them in agreement, so a command added without its tool, or a tool or skill line that names
// something the command line lacks, fails here. They port rust-anything's tests/tools.rs,
// tests/skill.rs and tests/plugin.rs.

// referenceTools are the tools of rust-anything's `tools/list`: 5.1.1's 31, `explore`, added with
// state exploration (#1228), `result`, which its result budget added, and `coverage` (v6). Every one is either
// offered (spec.Tools) or listed as not offered yet (spec.NotOffered).
var referenceTools = []string{"analyze", "bridge", "refresh", "record", "explore", "build", "diff", "profile", "go", "enable",
	"disable", "report", "bench", "fuzz", "shadow", "map", "log", "rules", "package", "gate", "selftest",
	"app_record", "app_replay", "app_front_door", "app_wire", "obligations", "obligations_check",
	"obligations_fallbacks", "app_lift", "app_drift", "new", "spec_check", "result",
	"app_capture", "app_inspect", "app_shadow", "app_shadow_replay", "app_client_check"}

// ownTools are go-anything's own, which the reference's table above does not have.
var ownTools = []string{"coverage", "mutate", "confidence", "next", "explain", "app_report", "deps", "security", "skills"}
	"obligations_fallbacks", "app_lift", "app_drift", "new", "spec_check", "result", "coverage"}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEveryReferenceToolIsOfferedOrListedAsNotOfferedYet(t *testing.T) {
	var have []string
	for _, tool := range spec.Tools() {
		have = append(have, tool.Name)
	}
	for _, p := range spec.NotOffered {
		if spec.Offered(p.Tool) {
			t.Errorf("%s is offered and still listed in spec.NotOffered: delete its row", p.Tool)
		}
		have = append(have, p.Tool)
	}
	sort.Strings(have)
	want := append(append([]string(nil), referenceTools...), ownTools...)
	sort.Strings(want)
	if strings.Join(have, ",") != strings.Join(want, ",") {
		t.Fatalf("spec.Tools and spec.NotOffered name\n%v\nbut referenceTools and ownTools are\n%v", have, want)
	}
}

func TestEveryCommandHasATool(t *testing.T) {
	root := NewRoot()
	covered := map[string]bool{}
	for _, tool := range spec.Tools() {
		covered[tool.Command[0]] = true
	}
	for _, p := range spec.NotOffered {
		covered[strings.Fields(p.Command)[0]] = true
	}
	for _, name := range spec.NoTool {
		covered[name] = true
	}
	for _, c := range root.Commands() {
		if !covered[c.Name()] {
			t.Errorf("`%s %s` has no tool: add its entry to spec.Tools (or to spec.NotOffered or spec.NoTool, with the reason)", root.Name(), c.Name())
		}
	}
	// And the other way: a tool whose command was removed would be offered to nobody.
	for _, tool := range spec.Tools() {
		if c, rest, err := root.Find(tool.Command); err != nil || c == root || len(rest) > 0 {
			t.Errorf("tool %s runs `%s`, which does not exist", tool.Name, strings.Join(tool.Command, " "))
		}
	}
}

func canonical(name string) string {
	name = strings.ReplaceAll(strings.ToLower(name), "-", "_")
	name = strings.TrimPrefix(name, "no_")
	switch name {
	case "node_arg":
		return "node_args"
	case "arg": // app record's --arg, the tool's args
		return "args"
	case "crate", "crate_dir":
		return "module"
	case "command", "route", "interval": // repeated options: --command, --route, --interval; the tools' commands, routes, intervals
		return name + "s"
	}
	return name
}

func TestEveryToolArgumentHasACommandLineOptionAndBack(t *testing.T) {
	root := NewRoot()
	for _, tool := range spec.Tools() {
		cmd, _, err := root.Find(tool.Command)
		if err != nil {
			t.Fatal(err)
		}
		cli := map[string]bool{}
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			if f.Hidden || f.Name == "help" || f.Name == "version" || f.Name == "json" {
				return
			}
			cli[canonical(f.Name)] = true
		})
		for _, name := range tool.CLIOnly {
			if !cli[canonical(name)] {
				t.Errorf("%s: CLIOnly names `%s`, which is not an option of the command", tool.Name, name)
			}
			delete(cli, canonical(name))
		}
		positional := 0
		mcpArgs := map[string]bool{}
		for _, p := range tool.Params {
			if p.Pos > 0 {
				positional++
				continue
			}
			if p.Rest {
				// The words after `--`, with the option that takes them: `[-- test command]` in
				// the usage line and --from-tests among the options.
				// Without an option, the words are the command's own: `go [root] -- <workload>`.
				positional++
				if p.Flag == "" {
					continue
				}
				if cmd.Flags().Lookup(p.Flag) == nil {
					t.Errorf("%s: argument `%s` has no option --%s in `%s`", tool.Name, p.Name, p.Flag, strings.Join(tool.Command, " "))
				}
				mcpArgs[canonical(p.Flag)] = true
				continue
			}
			mcpArgs[canonical(p.Name)] = true
			flag := cmd.Flags().Lookup(p.Flag)
			if flag == nil {
				t.Errorf("%s: argument `%s` has no option --%s in `%s`", tool.Name, p.Name, p.Flag, strings.Join(tool.Command, " "))
				continue
			}
			if canonical(flag.Name) != canonical(p.Name) {
				t.Errorf("%s: argument `%s` stands for --%s", tool.Name, p.Name, flag.Name)
			}
			if p.Negatable && cmd.Flags().Lookup("no-"+p.Flag) == nil {
				t.Errorf("%s: `%s` is negatable but --no-%s does not exist", tool.Name, p.Name, p.Flag)
			}
		}
		for name := range cli {
			if !mcpArgs[name] {
				t.Errorf("%s: option `%s` is not a tool argument (add it, or list it in CLIOnly)", tool.Name, name)
			}
		}
		// The positional arguments of the command: `analyze [root]`, `bridge <repo> <unit>`.
		usage := cmd.Use
		if got := strings.Count(usage, "<") + strings.Count(usage, "["); got != positional {
			t.Errorf("%s: the command takes %d positional arguments (%q), the tool has %d", tool.Name, got, usage, positional)
		}
		if tool.JSON && cmd.Flags().Lookup("json") == nil {
			t.Errorf("%s: the tool asks for --json and the command has none", tool.Name)
		}
		if !tool.JSON && cmd.Flags().Lookup("json") != nil {
			t.Errorf("%s: the command has --json and the tool does not use it", tool.Name)
		}
	}
}

func TestMCPServesTheTableThroughTheRealCommand(t *testing.T) {
	root := NewRoot()
	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	srv := mcp.New(mcp.Config{HasCommand: commandExists(root), Version: "t"})
	if err := srv.Serve(in, &out); err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Result.Tools) != len(spec.Tools()) {
		t.Fatalf("offered %d of %d tools", len(resp.Result.Tools), len(spec.Tools()))
	}
}

// --- the skill ---

func skillDir(t *testing.T) string { return filepath.Join(repoRoot(t), "skills", "go-anything") }

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// codeSnippets are the code in a markdown file: fenced lines whole, and inline backtick spans.
func codeSnippets(markdown string) []string {
	var found []string
	inFence := false
	for _, line := range strings.Split(markdown, "\n") {
		switch {
		case strings.HasPrefix(strings.TrimSpace(line), "```"):
			inFence = !inFence
		case inFence:
			found = append(found, line)
		default:
			parts := strings.Split(line, "`")
			for i := 1; i < len(parts); i += 2 {
				found = append(found, parts[i])
			}
		}
	}
	return found
}

func TestTheSkillFrontMatterNamesTheFolderAndSaysWhenToUseIt(t *testing.T) {
	text := readFile(t, filepath.Join(skillDir(t), "SKILL.md"))
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		t.Fatal("no front matter")
	}
	front, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatal("front matter does not end")
	}
	field := func(key string) string {
		for _, line := range strings.Split(front, "\n") {
			if v, ok := strings.CutPrefix(line, key+": "); ok {
				return v
			}
		}
		t.Fatalf("front matter has no %s", key)
		return ""
	}
	if field("name") != "go-anything" || len(field("description")) > 1024 || !strings.Contains(field("description"), "Use when") {
		t.Fatalf("%q", front)
	}
	for _, lang := range []string{"Python", "TypeScript"} {
		if !strings.Contains(field("description"), lang) {
			t.Errorf("the description does not name %s", lang)
		}
	}
}

func TestEveryCommandAndOptionTheSkillNamesExists(t *testing.T) {
	root := NewRoot()
	top := map[string]bool{}
	for _, c := range root.Commands() {
		top[c.Name()] = true
	}
	word := regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	checked := 0
	var problems []string
	files, _ := filepath.Glob(filepath.Join(skillDir(t), "*.md"))
	more, _ := filepath.Glob(filepath.Join(skillDir(t), "languages", "*.md"))
	for _, file := range append(files, more...) {
		text := readFile(t, file)
		for _, snippet := range codeSnippets(text) {
			words := strings.Fields(snippet)
			for i, w := range words {
				if w != "go-anything" || i+1 >= len(words) || !word.MatchString(words[i+1]) {
					continue
				}
				if !top[words[i+1]] {
					problems = append(problems, fmt.Sprintf("%s: go-anything %s", filepath.Base(file), words[i+1]))
					continue
				}
				// The deepest command the words name: `go-anything spec check --case` is `spec check`'s.
				end := i + 1
				for end < len(words) && word.MatchString(words[end]) {
					end++
				}
				cmd, _, _ := root.Find(words[i+1 : end])
				for _, flag := range words[i+2:] {
					if flag == "--" {
						break
					}
					if !strings.HasPrefix(flag, "--") {
						continue
					}
					name, _, _ := strings.Cut(strings.TrimRight(flag, ",.;)"), "=")
					if cmd.Flags().Lookup(strings.TrimPrefix(name, "--")) == nil {
						problems = append(problems, fmt.Sprintf("%s: `go-anything %s` cites %s, which `--help` does not list", filepath.Base(file), cmd.Name(), name))
					}
					checked++
				}
			}
		}
	}
	if len(problems) > 0 {
		t.Fatalf("the skill names commands or options the command line lacks:\n%s", strings.Join(problems, "\n"))
	}
	if checked < 3 {
		t.Fatalf("only %d options checked: the extraction found too little", checked)
	}
}

func TestTheSkillNamesEveryToolTheServerOffers(t *testing.T) {
	skill := readFile(t, filepath.Join(skillDir(t), "SKILL.md"))
	for _, tool := range spec.Tools() {
		if !strings.Contains(skill, "`"+tool.Name+"`") {
			t.Errorf("SKILL.md does not name the MCP tool `%s`", tool.Name)
		}
	}
}

func TestLinksBetweenSkillFilesResolve(t *testing.T) {
	var broken []string
	_ = filepath.Walk(skillDir(t), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		for _, part := range strings.Split(readFile(t, path), "](")[1:] {
			target, _, _ := strings.Cut(part, ")")
			if strings.HasPrefix(target, "http") || strings.HasPrefix(target, "#") {
				continue
			}
			file, _, _ := strings.Cut(target, "#")
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), file)); err != nil {
				broken = append(broken, filepath.Base(path)+": "+target)
			}
		}
		return nil
	})
	if len(broken) > 0 {
		t.Fatalf("%v", broken)
	}
}

func TestTheBinaryCarriesEveryFileOfTheSkillFolder(t *testing.T) {
	var onDisk []string
	_ = filepath.Walk(skillDir(t), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(skillDir(t), path)
			onDisk = append(onDisk, filepath.ToSlash(rel))
		}
		return nil
	})
	var embedded []string
	for _, f := range skills.Files() {
		embedded = append(embedded, f.Name)
		if f.Text != readFile(t, filepath.Join(skillDir(t), filepath.FromSlash(f.Name))) {
			t.Errorf("%s: the embedded copy differs from the file (rebuild)", f.Name)
		}
	}
	sort.Strings(onDisk)
	sort.Strings(embedded)
	if strings.Join(onDisk, ",") != strings.Join(embedded, ",") {
		t.Fatalf("on disk %v, embedded %v", onDisk, embedded)
	}
}

// --- the plugin ---

func TestThePluginShipsTheSameSkillAndMCPServer(t *testing.T) {
	root := repoRoot(t)
	for _, f := range skills.Files() {
		a := readFile(t, filepath.Join(root, "skills", "go-anything", filepath.FromSlash(f.Name)))
		b := readFile(t, filepath.Join(root, "plugin", "skills", "go-anything", filepath.FromSlash(f.Name)))
		if a != b {
			t.Errorf("plugin/skills/go-anything/%s differs from skills/go-anything/%s", f.Name, f.Name)
		}
	}
	if readFile(t, filepath.Join(root, "plugin", ".mcp.json")) != readFile(t, filepath.Join(root, ".mcp.json")) {
		t.Error("plugin/.mcp.json differs from .mcp.json")
	}
	var mcpConfig struct {
		Servers map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, ".mcp.json"))), &mcpConfig); err != nil {
		t.Fatal(err)
	}
	if s := mcpConfig.Servers["go-anything"]; s.Command != "go-anything" || len(s.Args) != 1 || s.Args[0] != "mcp" {
		t.Errorf("%+v", mcpConfig)
	}
}

func TestThePluginVersionIsTheToolVersion(t *testing.T) {
	root := repoRoot(t)
	for _, file := range []string{"plugin/.claude-plugin/plugin.json", "plugin/.codex-plugin/plugin.json", "server.json"} {
		var doc struct{ Version string }
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, file))), &doc); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if doc.Version != Version {
			t.Errorf("%s says version %s, the tool's default is %s: change both at a release", file, doc.Version, Version)
		}
	}
}

func TestNothingOfTheReferencesIdentityIsCarriedOver(t *testing.T) {
	root := repoRoot(t)
	banned := []string{"rustanything.ai", "erkamyaman", "Erkam", "hello@", "discord", "npmjs", "\"registryType\""}
	for _, dir := range []string{".claude-plugin", ".agents", "plugin", "skills"} {
		_ = filepath.Walk(filepath.Join(root, dir), func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || strings.HasSuffix(path, ".png") {
				return nil
			}
			text := strings.ToLower(readFile(t, path))
			for _, b := range banned {
				if strings.Contains(text, strings.ToLower(b)) {
					t.Errorf("%s mentions %q", path, b)
				}
			}
			return nil
		})
	}
	for _, file := range []string{".mcp.json", "server.json"} {
		text := strings.ToLower(readFile(t, filepath.Join(root, file)))
		for _, b := range banned {
			if strings.Contains(text, strings.ToLower(b)) {
				t.Errorf("%s mentions %q", file, b)
			}
		}
	}
}

// --- docs/tools.md ---

// toolsDoc is docs/tools.md, generated from the tool table.
func toolsDoc() string {
	var b strings.Builder
	b.WriteString("# Tools\n\nGenerated from the MCP server's tool list by `internal/cli/cmd_agents_test.go`; do not edit by hand " +
		"(`UPDATE_TOOLS_DOC=1 go test ./internal/cli -run DocsToolsMd` rewrites it). Every tool is also a command " +
		"with the same options.\n")
	for _, tool := range spec.Tools() {
		fmt.Fprintf(&b, "\n## %s\n\nTool `%s` · CLI `go-anything %s`\n\n%s\n", tool.Title, tool.Name, strings.Join(tool.Command, " "), tool.Description)
		var marks []string
		if tool.Hints.ReadOnly {
			marks = append(marks, "Read-only")
		}
		if tool.Hints.Destructive {
			if len(marks) == 0 {
				marks = append(marks, "May overwrite files")
			} else {
				marks = append(marks, "may overwrite files")
			}
		}
		if tool.Hints.OpenWorld {
			if len(marks) == 0 {
				marks = append(marks, "Runs the original's code or commands")
			} else {
				marks = append(marks, "runs the original's code or commands")
			}
		}
		if len(marks) > 0 {
			fmt.Fprintf(&b, "\n%s.\n", strings.Join(marks, ", "))
		}
		if len(tool.Params) > 0 {
			b.WriteString("\n| Parameter | Type | Required | Description |\n| --- | --- | --- | --- |\n")
			for _, p := range tool.Params {
				ty := string(p.Kind)
				if p.Kind == spec.Strings {
					ty = "string[]"
				}
				required := ""
				if p.Required {
					required = "yes"
				}
				fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", p.Name, ty, required, strings.ReplaceAll(p.Description, "|", `\|`))
			}
		}
	}
	b.WriteString("\n## Not offered yet\n\nTools of rust-anything's server whose command is a later milestone.\n\n" +
		"| Reference tool | Command | Milestone |\n| --- | --- | --- |\n")
	for _, p := range spec.NotOffered {
		fmt.Fprintf(&b, "| `%s` | `go-anything %s` | %s |\n", p.Tool, p.Command, p.Milestone)
	}
	return b.String()
}

func TestDocsToolsMdMatchesTheToolTable(t *testing.T) {
	path := filepath.Join(repoRoot(t), "docs", "tools.md")
	want := toolsDoc()
	if os.Getenv("UPDATE_TOOLS_DOC") != "" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, _ := os.ReadFile(path)
	if string(have) != want {
		t.Fatal("docs/tools.md is out of date: run `UPDATE_TOOLS_DOC=1 go test ./internal/cli -run DocsToolsMd`")
	}
}

func TestSetupAndMCPAreRegistered(t *testing.T) {
	root := NewRoot()
	for _, name := range []string{"setup", "mcp"} {
		var cmd *cobra.Command
		for _, c := range root.Commands() {
			if c.Name() == name {
				cmd = c
			}
		}
		if cmd == nil {
			t.Fatalf("`%s` is not registered", name)
		}
	}
}

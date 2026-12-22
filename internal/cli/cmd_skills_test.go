package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/skills"
)

func runSkillsCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out, errBuf bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetArgs(append([]string{"skills"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestSkillsListAndShowCLI(t *testing.T) {
	// Plain list includes every skill.
	out, err := runSkillsCmd(t)
	if err != nil {
		t.Fatalf("skills list: %v", err)
	}
	for _, name := range skills.Names() {
		if !strings.Contains(out, name) {
			t.Errorf("skills list missing %s", name)
		}
	}

	// JSON list returns structured skills array.
	jsonOut, err := runSkillsCmd(t, "--json")
	if err != nil {
		t.Fatalf("skills --json: %v", err)
	}
	var listed struct {
		Skills []skills.Entry `json:"skills"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &listed); err != nil {
		t.Fatalf("parse json list: %v", err)
	}
	// skills_test.go compares the catalog with the folders; 16 is what the first release had.
	if want := len(skills.Names()); len(listed.Skills) != want || want < 16 {
		t.Fatalf("got %d skills, want %d (at least 16)", len(listed.Skills), want)
	}

	// `skills show <name>` prints exact SKILL.md.
	shown, err := runSkillsCmd(t, "show", "verify-json-ids")
	if err != nil {
		t.Fatalf("skills show: %v", err)
	}
	wantDoc, _ := skills.Get("verify-json-ids")
	if shown != wantDoc.Content {
		t.Fatalf("skills show content differs from embedded doc")
	}

	// `--action get --name <name> --json` matches `skills show --json`.
	gotAction, err := runSkillsCmd(t, "--action", "get", "--name", "verify-json-ids", "--json")
	if err != nil {
		t.Fatalf("skills --action get: %v", err)
	}
	var gotDoc skills.Doc
	if err := json.Unmarshal([]byte(gotAction), &gotDoc); err != nil {
		t.Fatal(err)
	}
	if gotDoc.Name != wantDoc.Name || gotDoc.Content != wantDoc.Content {
		t.Fatalf("skills --action get mismatch: %+v", gotDoc)
	}

	// Unknown skill returns an error.
	if _, err := runSkillsCmd(t, "show", "no-such-skill"); err == nil {
		t.Fatal("expected error for unknown skill")
	}
}

func TestSkillsInstallCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out-skills")

	// Dry run creates nothing.
	out, err := runSkillsCmd(t, "install", "port-cli", "--dir", dir, "--dry-run")
	if err != nil {
		t.Fatalf("dry-run install: %v", err)
	}
	if !strings.Contains(out, "Would install") {
		t.Fatalf("expected dry-run banner, got:\n%s", out)
	}
	target := filepath.Join(dir, "port-cli", "SKILL.md")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote file")
	}

	// Real install writes the file.
	if _, err := runSkillsCmd(t, "install", "port-cli", "--dir", dir); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected installed file: %v", err)
	}

	// Local edit is protected unless --force is passed.
	if err := os.WriteFile(target, []byte("custom user edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	skipJSON, err := runSkillsCmd(t, "install", "port-cli", "--dir", dir, "--json")
	if err != nil {
		t.Fatalf("install over edit: %v", err)
	}
	if !strings.Contains(skipJSON, `"action": "skipped"`) {
		t.Fatalf("expected skipped action, got:\n%s", skipJSON)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "custom user edit\n" {
		t.Fatalf("edited file overwritten without --force")
	}

	// With --force, file is updated.
	if _, err := runSkillsCmd(t, "install", "port-cli", "--dir", dir, "--force"); err != nil {
		t.Fatalf("force install: %v", err)
	}
	wantDoc, _ := skills.Get("port-cli")
	data, _ = os.ReadFile(target)
	if string(data) != wantDoc.Content {
		t.Fatalf("expected --force to restore embedded skill")
	}
}

func checkCommandsInMarkdown(root *cobra.Command, label, markdown string) ([]string, int) {
	top := map[string]bool{}
	for _, c := range root.Commands() {
		top[c.Name()] = true
	}
	word := regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	var problems []string
	checked := 0
	for _, snippet := range codeSnippets(markdown) {
		words := strings.Fields(snippet)
		for i, w := range words {
			if w != "go-anything" || i+1 >= len(words) || !word.MatchString(words[i+1]) {
				continue
			}
			if !top[words[i+1]] {
				problems = append(problems, fmt.Sprintf("%s: unknown command `go-anything %s`", label, words[i+1]))
				continue
			}
			// Walk deepest registered subcommand matching the command words.
			cur := root
			j := i + 1
			for j < len(words) && word.MatchString(words[j]) {
				var next *cobra.Command
				for _, sub := range cur.Commands() {
					if sub.Name() == words[j] {
						next = sub
						break
					}
				}
				if next == nil {
					break
				}
				cur = next
				j++
			}
			checked++
			// Check every --flag until `--` or another command on the same line.
			for _, tok := range words[j:] {
				if tok == "--" || tok == "&&" || tok == ";" || tok == "|" {
					break
				}
				if !strings.HasPrefix(tok, "--") {
					continue
				}
				flagName, _, _ := strings.Cut(strings.TrimRight(tok, ",.;)"), "=")
				if cur.Flags().Lookup(strings.TrimPrefix(flagName, "--")) == nil {
					problems = append(problems, fmt.Sprintf("%s: `go-anything %s` cites unknown flag %s", label, cur.CommandPath(), flagName))
				}
				checked++
			}
		}
	}
	return problems, checked
}

func TestEveryMigrationSkillCommandAndFlagExists(t *testing.T) {
	root := NewRoot()
	var problems []string
	totalChecked := 0
	for _, entry := range skills.Catalog() {
		doc, ok := skills.Get(entry.Name)
		if !ok {
			t.Fatalf("missing skill %s", entry.Name)
		}
		p, n := checkCommandsInMarkdown(root, entry.Name+"/SKILL.md", doc.Content)
		problems = append(problems, p...)
		if n == 0 {
			problems = append(problems, fmt.Sprintf("%s/SKILL.md: cites no go-anything command", entry.Name))
		}
		totalChecked += n
	}

	// Also verify docs/skills.md commands.
	docsBytes, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "skills.md"))
	if err != nil {
		t.Fatal(err)
	}
	p, n := checkCommandsInMarkdown(root, "docs/skills.md", string(docsBytes))
	problems = append(problems, p...)
	totalChecked += n

	if len(problems) > 0 {
		t.Fatalf("skills cite commands or flags that do not exist:\n%s", strings.Join(problems, "\n"))
	}
	if totalChecked < 30 {
		t.Fatalf("expected many commands/flags checked, only saw %d", totalChecked)
	}

	// Planted bugs: nonexistent command and nonexistent flag must fail.
	if badCmd, _ := checkCommandsInMarkdown(root, "planted", "`go-anything teleport --now`"); len(badCmd) == 0 {
		t.Fatal("expected unknown command to be caught")
	}
	if badFlag, _ := checkCommandsInMarkdown(root, "planted", "`go-anything gate --nonexistent-flag`"); len(badFlag) == 0 {
		t.Fatal("expected unknown flag to be caught")
	}
}

package skills_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/skills"
)

// firstSkills are the guides of the first release. A guide may be added without touching this
// list; none of these may disappear.
var firstSkills = []string{
	"port-cli",
	"port-database-layer",
	"port-http-service",
	"port-partial-updates",
	"port-protobuf",
	"port-python-extension",
	"port-queue-worker",
	"port-scheduled-jobs",
	"port-streams",
	"review-migration",
	"verify-benchmarks",
	"verify-child-processes",
	"verify-concurrency",
	"verify-fallback",
	"verify-file-state",
	"verify-json-ids",
}

// skillFolders lists the guides in root, a folder each, sorted by name. A folder without a
// SKILL.md is an error: the embed pattern would leave it out of the binary without a word.
func skillFolders(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() || e.Name() == skills.Name {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, e.Name(), "SKILL.md")); err != nil {
			return nil, fmt.Errorf("skills/%s: %w", e.Name(), err)
		}
		names = append(names, e.Name())
	}
	return names, nil
}

// allSkills is skillFolders of this package, with every guide of the first release in it.
func allSkills(t *testing.T) []string {
	t.Helper()
	names, err := skillFolders(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < len(firstSkills) {
		t.Fatalf("%d skill folders, want at least %d", len(names), len(firstSkills))
	}
	for _, want := range firstSkills {
		if !slices.Contains(names, want) {
			t.Fatalf("skills/%s is gone", want)
		}
	}
	return names
}

func TestCatalogListsEverySkillFolderAndGetsEach(t *testing.T) {
	want := allSkills(t)
	cat := skills.Catalog()
	if got := skills.Names(); !slices.Equal(got, want) {
		t.Fatalf("the binary holds %v, the folders are %v", got, want)
	}
	for _, entry := range cat {
		if entry.Description == "" {
			t.Errorf("%s: empty description", entry.Name)
		}
		doc, ok := skills.Get(entry.Name)
		if !ok {
			t.Errorf("Get(%q) returned false", entry.Name)
			continue
		}
		if doc.Name != entry.Name || doc.Description != entry.Description || doc.Content == "" {
			t.Errorf("Get(%q) mismatch: %+v", entry.Name, doc)
		}
	}
	for _, bad := range []string{"", skills.Name, "missing", "../go-anything", "port-cli/SKILL.md"} {
		if _, ok := skills.Get(bad); ok {
			t.Errorf("Get(%q) unexpectedly succeeded", bad)
		}
	}

	// Planted bug: a folder whose guide was never written.
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "port-nothing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := skillFolders(root); err == nil {
		t.Error("a skill folder without SKILL.md was accepted")
	}
}

func validateSkillDoc(folderName, text string) error {
	fmName, desc, ok := skills.ParseFrontmatter(text)
	if !ok {
		return fmt.Errorf("%s: missing or invalid frontmatter", folderName)
	}
	if fmName != folderName {
		return fmt.Errorf("%s: frontmatter name %q != folder %q", folderName, fmName, folderName)
	}
	if len(desc) > 1024 {
		return fmt.Errorf("%s: description exceeds 1024 bytes (%d)", folderName, len(desc))
	}
	// An agent reads the header as YAML, where ": " or " #" ends an unquoted value.
	if strings.Contains(desc, ": ") || strings.Contains(desc, " #") {
		return fmt.Errorf("%s: description is not plain YAML text: %q", folderName, desc)
	}
	if !strings.Contains(strings.ToLower(desc), "use ") {
		return fmt.Errorf("%s: description does not say when to use it: %q", folderName, desc)
	}
	lines := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
	if lines < 60 || lines > 150 {
		return fmt.Errorf("%s: %d lines (must be 60-150)", folderName, lines)
	}
	requiredSections := []string{
		"## When to use",
		"## Inspect the original",
		"## Go traps and fixes",
		"## Prove it with go-anything",
		"## Checklist",
		"## Does not cover",
	}
	for _, sec := range requiredSections {
		if !strings.Contains(text, sec) {
			return fmt.Errorf("%s: missing section %q", folderName, sec)
		}
	}
	return nil
}

func TestSkillFrontmatterLengthAndSections(t *testing.T) {
	for _, name := range allSkills(t) {
		doc, ok := skills.Get(name)
		if !ok {
			t.Fatalf("missing skill %s", name)
		}
		if err := validateSkillDoc(name, doc.Content); err != nil {
			t.Error(err)
		}
	}
}

func TestValidateSkillDocCatchesPlantedBugs(t *testing.T) {
	valid, ok := skills.Get("port-cli")
	if !ok {
		t.Fatal("missing port-cli")
	}
	if err := validateSkillDoc("port-cli", valid.Content); err != nil {
		t.Fatalf("valid skill failed: %v", err)
	}
	badFrontmatter := strings.Replace(valid.Content, "name: port-cli", "name: wrong-name", 1)
	if err := validateSkillDoc("port-cli", badFrontmatter); err == nil {
		t.Error("expected mismatched frontmatter name to fail")
	}
	tooShort := "---\nname: tiny\ndescription: Use when testing.\n---\n# Tiny\n"
	if err := validateSkillDoc("tiny", tooShort); err == nil {
		t.Error("expected <60 line skill to fail")
	}
	notYAML := strings.Replace(valid.Content, "description: ", "description: Use for this: ", 1)
	if err := validateSkillDoc("port-cli", notYAML); err == nil {
		t.Error("expected a description with a colon and a space to fail")
	}
	missingSection := strings.Replace(valid.Content, "## Checklist", "## Notes", 1)
	if err := validateSkillDoc("port-cli", missingSection); err == nil {
		t.Error("expected missing Checklist section to fail")
	}
}

func checkMarkdownLinks(baseDir, path, text string) []string {
	var broken []string
	// Go code is not Markdown: `run[T any](ctx` in a code block is no link.
	var prose []string
	inCode := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
			continue
		}
		if !inCode {
			prose = append(prose, line)
		}
	}
	for _, part := range strings.Split(strings.Join(prose, "\n"), "](")[1:] {
		target, _, found := strings.Cut(part, ")")
		if !found || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "#") {
			continue
		}
		file, _, _ := strings.Cut(target, "#")
		if file == "" {
			continue
		}
		full := filepath.Join(baseDir, file)
		if _, err := os.Stat(full); err != nil {
			broken = append(broken, fmt.Sprintf("%s -> %s", path, target))
		}
	}
	return broken
}

func TestSkillLinksAndDocsSkillsMd(t *testing.T) {
	var broken []string
	for _, name := range allSkills(t) {
		skillPath := filepath.Join(name, "SKILL.md")
		data, err := os.ReadFile(skillPath)
		if err != nil {
			t.Fatalf("read %s: %v", skillPath, err)
		}
		doc, ok := skills.Get(name)
		if !ok || doc.Content != string(data) {
			t.Errorf("%s: embedded copy differs from disk", name)
		}
		broken = append(broken, checkMarkdownLinks(name, skillPath, string(data))...)
	}

	docsPath := filepath.Join("..", "docs", "skills.md")
	docsData, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatalf("read docs/skills.md: %v", err)
	}
	docsText := string(docsData)
	for _, problem := range checkDocsTable(docsText, allSkills(t)) {
		t.Error(problem)
	}
	broken = append(broken, checkMarkdownLinks(filepath.Dir(docsPath), "docs/skills.md", docsText)...)
	if len(broken) > 0 {
		t.Fatalf("broken links:\n%s", strings.Join(broken, "\n"))
	}

	// Planted bug: a broken relative link must be caught.
	if got := checkMarkdownLinks("port-cli", "planted.md", "see [nope](../does-not-exist/SKILL.md)"); len(got) == 0 {
		t.Fatal("expected checkMarkdownLinks to catch a broken relative link")
	}
	after := "```go\nfunc run[T any](ctx string)\n```\nsee [nope](../does-not-exist/SKILL.md)"
	if got := checkMarkdownLinks("port-cli", "planted.md", after); len(got) != 1 {
		t.Fatalf("expected the one broken link after a code block, got %v", got)
	}

	// Planted bugs in the table: each must be named.
	row := "| [`port-cli`](../skills/port-cli/SKILL.md) | Porting a tool. |\n"
	names := []string{"port-cli"}
	if got := checkDocsTable(row, names); len(got) != 0 {
		t.Fatalf("a right row was refused: %v", got)
	}
	for label, table := range map[string]string{
		"no row":                  "port-cli is only named in the text\n",
		"twice":                   row + row,
		"a skill that is not one": row + strings.ReplaceAll(row, "port-cli", "port-nothing"),
		"another skill's link":    strings.Replace(row, "skills/port-cli", "skills/port-streams", 1),
		"no description":          strings.Replace(row, "Porting a tool.", "", 1),
	} {
		if len(checkDocsTable(table, names)) == 0 {
			t.Errorf("planted in the docs table, not found: %s", label)
		}
	}
}

var docsRow = regexp.MustCompile("^\\| \\[`([^`]+)`\\]\\(([^)]+)\\) \\|(.*)\\|$")

// checkDocsTable requires exactly one row per skill in docs/skills.md: the name, a link to that
// skill's own file and a description.
func checkDocsTable(text string, names []string) []string {
	var problems []string
	rows := map[string]int{}
	for line := range strings.Lines(text) {
		m := docsRow.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		name, link, description := m[1], m[2], strings.TrimSpace(m[3])
		rows[name]++
		if !slices.Contains(names, name) {
			problems = append(problems, fmt.Sprintf("docs/skills.md: row for %s, which is no skill", name))
		}
		if want := "../skills/" + name + "/SKILL.md"; link != want {
			problems = append(problems, fmt.Sprintf("docs/skills.md: %s links to %s, want %s", name, link, want))
		}
		if description == "" {
			problems = append(problems, fmt.Sprintf("docs/skills.md: %s says nothing about when to use it", name))
		}
	}
	for _, name := range names {
		if rows[name] != 1 {
			problems = append(problems, fmt.Sprintf("docs/skills.md: %d rows for %s, want 1", rows[name], name))
		}
	}
	return problems
}

func extractGoFences(markdown string) []string {
	var blocks []string
	var cur []string
	inGo := false
	for _, line := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inGo && trimmed == "```go":
			inGo = true
			cur = nil
		case inGo && trimmed == "```":
			inGo = false
			blocks = append(blocks, strings.TrimSpace(strings.Join(cur, "\n")))
		case inGo:
			cur = append(cur, line)
		}
	}
	return blocks
}

func TestEverySkillGoSnippetIsCompiled(t *testing.T) {
	files, err := filepath.Glob("snippets*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no snippets*_test.go: %v", err)
	}
	var compiled string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		compiled += strings.ReplaceAll(string(data), "\r\n", "\n") + "\n"
	}

	totalBlocks := 0
	for _, name := range allSkills(t) {
		doc, ok := skills.Get(name)
		if !ok {
			t.Fatalf("missing skill %s", name)
		}
		blocks := extractGoFences(doc.Content)
		if len(blocks) == 0 {
			t.Errorf("%s: has no ```go code block", name)
			continue
		}
		for i, block := range blocks {
			totalBlocks++
			if !strings.Contains(compiled, block) {
				t.Errorf("%s: Go snippet #%d is not present verbatim in a skills/snippets*_test.go:\n%s", name, i+1, block)
			}
		}
	}
	if want := len(allSkills(t)); totalBlocks < want {
		t.Fatalf("expected at least %d Go snippets, checked %d", want, totalBlocks)
	}

	// Planted bug: an uncompiled Go snippet must fail the check.
	fake := extractGoFences("```go\nfunc definitelyNotInSnippetsFile() {}\n```")
	if len(fake) != 1 || strings.Contains(compiled, fake[0]) {
		t.Fatal("expected planted uncompiled snippet to be rejected")
	}
}

package skills_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/skills"
)

// expectedSkills are the folders beside this file that hold a guide, in name order: a new guide needs
// no list to update.
var expectedSkills = skillFolders()

func skillFolders() []string {
	files, err := filepath.Glob(filepath.Join("*", "SKILL.md"))
	if err != nil {
		panic(err)
	}
	var names []string
	for _, file := range files {
		if name := filepath.Dir(file); name != skills.Name {
			names = append(names, name)
		}
	}
	return names
}

func TestCatalogListsAll16SkillsAndGetsEach(t *testing.T) {
	// The first 16 guides are the floor: a folder that went missing must not pass by being gone.
	if len(expectedSkills) < 16 {
		t.Fatalf("found %d guide folders, want at least 16: %v", len(expectedSkills), expectedSkills)
	}
	cat := skills.Catalog()
	if len(cat) != len(expectedSkills) {
		t.Fatalf("got %d skills, want %d", len(cat), len(expectedSkills))
	}
	for i, want := range expectedSkills {
		if cat[i].Name != want {
			t.Errorf("Catalog()[%d] = %q, want %q", i, cat[i].Name, want)
		}
		if cat[i].Description == "" {
			t.Errorf("%s: empty description", want)
		}
		doc, ok := skills.Get(want)
		if !ok {
			t.Errorf("Get(%q) returned false", want)
			continue
		}
		if doc.Name != want || doc.Description != cat[i].Description || doc.Content == "" {
			t.Errorf("Get(%q) mismatch: %+v", want, doc)
		}
	}
	for _, bad := range []string{"", skills.Name, "missing", "../go-anything", "port-cli/SKILL.md"} {
		if _, ok := skills.Get(bad); ok {
			t.Errorf("Get(%q) unexpectedly succeeded", bad)
		}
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
	for _, name := range expectedSkills {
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
	for _, name := range expectedSkills {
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
	for _, name := range expectedSkills {
		if !strings.Contains(docsText, name) {
			t.Errorf("docs/skills.md does not list %s", name)
		}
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
	// snippets_test.go, and one snippets_<group>_test.go for each group of guides added since.
	files, err := filepath.Glob("snippets*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no snippets file: %v", err)
	}
	var compiled string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		compiled += strings.ReplaceAll(string(data), "\r\n", "\n") + "\n"
	}

	totalBlocks := 0
	for _, name := range expectedSkills {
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
	if totalBlocks < len(expectedSkills) {
		t.Fatalf("expected at least %d Go snippets, checked %d", len(expectedSkills), totalBlocks)
	}

	// Planted bug: an uncompiled Go snippet must fail the check.
	fake := extractGoFences("```go\nfunc definitelyNotInSnippetsFile() {}\n```")
	if len(fake) != 1 || strings.Contains(compiled, fake[0]) {
		t.Fatal("expected planted uncompiled snippet to be rejected")
	}
}

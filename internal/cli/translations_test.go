package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	fenced     = regexp.MustCompile("(?s)```.*?```")
	linkTarget = regexp.MustCompile(`\]\(([^)]+)\)`)
	numbered   = regexp.MustCompile("(?m)^[0-9]\\. `[^`]+`")
)

// skeleton is what every translation shares: its code blocks, its steps' commands and the files it
// links to (the other languages aside, since a file does not link to itself).
func skeleton(text string) []string {
	out := append(fenced.FindAllString(text, -1), numbered.FindAllString(text, -1)...)
	var links []string
	for _, m := range linkTarget.FindAllStringSubmatch(text, -1) {
		if !strings.HasPrefix(m[1], "README_") {
			links = append(links, m[1])
		}
	}
	slices.Sort(links)
	return append(out, slices.Compact(links)...)
}

// The translations of the README hold the same commands and links, the links lead somewhere, and
// the README and docs/translations.md list each of them.
func TestTranslationsOfTheReadmeAgree(t *testing.T) {
	root := filepath.Join("..", "..")
	files, err := filepath.Glob(filepath.Join(root, "docs", "README_*.md"))
	if err != nil || len(files) < 15 {
		t.Fatalf("%d translations (%v)", len(files), err)
	}
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	readme, list := read(filepath.Join(root, "README.md")), read(filepath.Join(root, "docs", "translations.md"))
	want := skeleton(read(files[0]))
	for _, file := range files {
		name, text := filepath.Base(file), read(file)
		if got := skeleton(text); !slices.Equal(got, want) {
			t.Errorf("%s has other commands or links than %s:\n%q\n%q", name, filepath.Base(files[0]), got, want)
		}
		for _, m := range linkTarget.FindAllStringSubmatch(text, -1) {
			if strings.HasPrefix(m[1], "https://") {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, "docs", m[1])); err != nil {
				t.Errorf("%s links to %s: %v", name, m[1], err)
			}
		}
		if !strings.Contains(readme, `"docs/`+name+`"`) || !strings.Contains(list, "("+name+")") {
			t.Errorf("%s is not listed in README.md and docs/translations.md", name)
		}
	}
	// The prompt for the agent is the README's own.
	for _, block := range fenced.FindAllString(read(files[0]), 1) {
		if !strings.Contains(readme, block) {
			t.Errorf("the README has another first command:\n%s", block)
		}
	}
}

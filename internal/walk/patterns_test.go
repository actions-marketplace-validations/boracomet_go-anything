package walk

import "testing"

func TestPatternsMatchLikeAnIgnoreFile(t *testing.T) {
	p, err := ParsePatterns([]string{"docs/", "*.gen.ts", "/top.ts", "src/**/fixtures"})
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{
		"docs/a.ts":             true, // a folder pattern covers what is below it
		"pkg/docs/a.ts":         true, // no slash inside: anywhere
		"x/y.gen.ts":            true,
		"top.ts":                true,
		"pkg/top.ts":            false, // anchored at the root
		"src/a/b/fixtures/c.ts": true,
		"src/a.ts":              false,
		"documents/a.ts":        false,
	} {
		if got := p.Match(file); got != want {
			t.Errorf("%s: %v, want %v", file, got, want)
		}
	}
	if _, err := ParsePatterns([]string{"!a"}); err == nil {
		t.Error("negation accepted")
	}
	if (*Patterns)(nil).Match("a") {
		t.Error("no patterns match nothing")
	}
}

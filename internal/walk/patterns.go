package walk

import (
	"fmt"
	"strings"
)

// Patterns are gitignore-style patterns given on the command line (`analyze --include`,
// `--exclude`), matched the way an ignore file matches: a pattern without a slash matches a
// name anywhere, one with a slash is anchored at the root, `dir/` matches a folder and so
// everything below it, `**` crosses folders. Negation (`!`) is refused: a list of patterns here
// is a union, with no order to decide by.
type Patterns struct {
	rules []rule
}

// ParsePatterns compiles patterns; an empty or unusable one is an error, not a silent no-op.
func ParsePatterns(patterns []string) (*Patterns, error) {
	p := &Patterns{}
	for _, text := range patterns {
		if strings.HasPrefix(strings.TrimSpace(text), "!") {
			return nil, fmt.Errorf("pattern %q: negation is not supported, list what to include or exclude", text)
		}
		r, ok := parseRule(strings.TrimSpace(text))
		if !ok {
			return nil, fmt.Errorf("pattern %q is empty or not a usable glob", text)
		}
		p.rules = append(p.rules, r)
	}
	return p, nil
}

// Empty is whether there is no pattern.
func (p *Patterns) Empty() bool { return p == nil || len(p.rules) == 0 }

// Match is whether any pattern matches the file (a slash-separated path relative to the root)
// or a folder above it.
func (p *Patterns) Match(file string) bool {
	if p.Empty() {
		return false
	}
	parts := strings.Split(file, "/")
	for i := range parts {
		rel := strings.Join(parts[:i+1], "/")
		isDir := i < len(parts)-1
		for _, r := range p.rules {
			if r.dirOnly && !isDir {
				continue
			}
			if r.re.MatchString(rel) {
				return true
			}
		}
	}
	return false
}

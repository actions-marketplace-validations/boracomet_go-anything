package skills

import (
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Entry describes one free migration skill in the catalog.
type Entry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Doc is one free migration skill with its full SKILL.md content.
type Doc struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

// ParseFrontmatter extracts the required name and description fields from a SKILL.md header.
func ParseFrontmatter(text string) (name, description string, ok bool) {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	rest, hasPrefix := strings.CutPrefix(norm, "---\n")
	if !hasPrefix {
		return "", "", false
	}
	header, _, closed := strings.Cut(rest, "\n---\n")
	if !closed {
		return "", "", false
	}
	for _, line := range strings.Split(header, "\n") {
		k, v, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "name":
			name = v
		case "description":
			description = v
		}
	}
	return name, description, name != "" && description != ""
}

// Catalog lists every embedded migration skill (excluding the main go-anything workflow skill),
// sorted by name.
func Catalog() []Entry {
	entries, err := fs.ReadDir(catalogEmbedded, ".")
	if err != nil {
		panic("go-anything: embedded migration skills cannot be listed: " + err.Error())
	}
	var out []Entry
	for _, e := range entries {
		if !e.IsDir() || e.Name() == Name {
			continue
		}
		data, err := fs.ReadFile(catalogEmbedded, path.Join(e.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		name, desc, ok := ParseFrontmatter(string(data))
		if !ok {
			panic("go-anything: embedded skill " + e.Name() + " has invalid frontmatter")
		}
		out = append(out, Entry{Name: name, Description: desc})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Names returns the sorted names of every embedded migration skill.
func Names() []string {
	cat := Catalog()
	names := make([]string, len(cat))
	for i, e := range cat {
		names[i] = e.Name
	}
	return names
}

// Get returns the embedded migration skill with the given name.
func Get(name string) (Doc, bool) {
	if name == "" || name == Name || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return Doc{}, false
	}
	data, err := fs.ReadFile(catalogEmbedded, path.Join(name, "SKILL.md"))
	if err != nil {
		return Doc{}, false
	}
	text := string(data)
	fmName, desc, ok := ParseFrontmatter(text)
	if !ok || fmName != name {
		return Doc{}, false
	}
	return Doc{Name: fmName, Description: desc, Content: text}, true
}

package recording

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// ImportedClosure is the unit's files and the repository files they import, directly or not:
// what a recording depends on (rust-anything's `imported_closure`). A change to a helper the
// unit calls changes what the original does, so the recording's fingerprint covers these too.
// Which imports a file has is the language's Source.Imports; a language without a Source is
// fingerprinted on the unit's own files. Files outside root, and under node_modules, .git,
// site-packages or __pycache__, are not followed.
func ImportedClosure(lang core.Lang, root string, files []string) []string {
	src, ok := Sources.Lookup(lang)
	if !ok {
		return files
	}
	seen := map[string]bool{}
	var todo []string
	for _, f := range files {
		if !seen[f] {
			seen[f] = true
			todo = append(todo, f)
		}
	}
	for len(todo) > 0 {
		file := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, found := range src.Imports(root, file, string(data)) {
			if !within(root, found) || seen[found] || inSkipped(found) {
				continue
			}
			seen[found] = true
			todo = append(todo, found)
		}
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func inSkipped(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		switch part {
		case "node_modules", ".git", "site-packages", "__pycache__":
			return true
		}
	}
	return false
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

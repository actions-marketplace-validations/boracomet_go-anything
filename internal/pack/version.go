package pack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/core"
)

// originalVersion is the version of the package the unit belongs to: the nearest package.json for
// TypeScript/JavaScript, the pyproject.toml (or setup.cfg, or `__version__`) for Python. Empty
// when there is none.
func originalVersion(moduleDir string, m *core.Manifest) string {
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return ""
	}
	unit := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(m.Unit, "/")))
	if m.Language == core.LangPython {
		return pythonVersion(root, unit)
	}
	dir := unit
	if info, err := os.Stat(unit); err != nil || !info.IsDir() {
		dir = filepath.Dir(unit)
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
			var pkg struct {
				Version string `json:"version"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(string(data), "\ufeff")), &pkg) == nil && pkg.Version != "" {
				return pkg.Version
			}
		}
		if dir == root || !within(dir, root) {
			return ""
		}
		dir = filepath.Dir(dir)
	}
}

func pythonVersion(root, unit string) string {
	if data, err := os.ReadFile(filepath.Join(root, "pyproject.toml")); err == nil {
		var doc struct {
			Project struct {
				Version string `toml:"version"`
			} `toml:"project"`
			Tool struct {
				Poetry struct {
					Version string `toml:"version"`
				} `toml:"poetry"`
			} `toml:"tool"`
		}
		if toml.Unmarshal(data, &doc) == nil {
			if doc.Project.Version != "" {
				return doc.Project.Version
			}
			if doc.Tool.Poetry.Version != "" {
				return doc.Tool.Poetry.Version
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "setup.cfg")); err == nil {
		inMetadata := false
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") {
				inMetadata = line == "[metadata]"
			} else if key, value, ok := strings.Cut(line, "="); ok && inMetadata && strings.TrimSpace(key) == "version" {
				if v := strings.TrimSpace(value); !strings.HasPrefix(v, "attr:") {
					return v
				}
			}
		}
	}
	init := unit
	if info, err := os.Stat(unit); err == nil && info.IsDir() {
		init = filepath.Join(unit, "__init__.py")
	}
	for _, path := range []string{init, filepath.Join(filepath.Dir(unit), "__init__.py")} {
		if data, err := os.ReadFile(path); err == nil {
			if m := versionAttr.FindSubmatch(data); m != nil {
				return string(m[2])
			}
		}
	}
	return ""
}

var versionAttr = regexp.MustCompile(`(?m)^__version__\s*=\s*(["'])([^"']+)["']`)

// pythonModule is the dotted module the original unit is imported as: `src/textkit/` is `textkit`,
// `src/textkit/words.py` is `textkit.words`. Folders above count while they are packages (hold
// `__init__.py`); without the sources, a leading `src/` or `lib/` is dropped.
func pythonModule(moduleDir string, m *core.Manifest) string {
	unit := strings.TrimSuffix(m.Unit, "/")
	unit = strings.TrimSuffix(unit, "/__init__.py")
	unit = strings.TrimSuffix(unit, ".py")
	var parts []string
	for _, p := range strings.Split(unit, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return strings.ReplaceAll(m.ModuleName, "-", "_")
	}
	start := len(parts) - 1
	root, err := m.OriginalRoot(moduleDir)
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil
	}
	if err == nil && (exists(unit) || exists(unit+".py")) {
		for start > 0 && exists(strings.Join(parts[:start], "/")+"/__init__.py") {
			start--
		}
	} else if (parts[0] == "src" || parts[0] == "lib") && len(parts) > 1 {
		start = 1
	} else {
		start = 0
	}
	return strings.Join(parts[start:], ".")
}

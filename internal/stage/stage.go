// Package stage makes the private copies of a port module that `mutate`, `equiv` and
// `profile --hotpath` build and run changed ports in. The module they were given is only read.
package stage

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Copy copies the port module in src into the folder dst, which exists and is empty, without its
// work folder, its build, its history and its node_modules. The copy works from anywhere: its
// manifest names the original's repository by absolute path (root), and so does its go.mod the
// local folders outside the module that it replaces modules with. The koffi the wrapper of a
// TS/JS port loads its library with is linked, not copied, when the module has it.
func Copy(src, dst, root string) error {
	src, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			switch d.Name() {
			case ".go-anything", "build", ".git":
				return filepath.SkipDir
			case "node_modules":
				if err := modules(path, to); err != nil {
					return err
				}
				return filepath.SkipDir
			}
			return os.MkdirAll(to, 0o755)
		}
		// A linked file is read through the link, as the compiler reads it.
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return nil
		}
		return copyFile(path, to)
	})
	if err != nil {
		return err
	}
	if err := rebase(filepath.Join(dst, "go.mod"), src); err != nil {
		return err
	}
	return absoluteRoot(filepath.Join(dst, core.ManifestFile), root)
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}

// modules gives the copy the module's node_modules: a link when it holds koffi, else nothing, and
// the build then installs koffi in the copy. Without koffi there, that install would write
// through a link into the module.
func modules(from, to string) error {
	if _, err := os.Stat(filepath.Join(from, "koffi", "package.json")); err != nil {
		return nil
	}
	if os.Symlink(from, to) == nil {
		return nil
	}
	// Windows gives links to administrators only.
	return os.CopyFS(to, os.DirFS(from))
}

var localReplace = regexp.MustCompile(`(=>\s*)("?)(\.\.[^\s"]*)("?)`)

// rebase makes the replaced folders outside the module absolute in a copied go.mod; one inside it
// (`./third_party/x`) was copied along.
func rebase(gomod, src string) error {
	data, err := os.ReadFile(gomod)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	text := localReplace.ReplaceAllStringFunc(string(data), func(m string) string {
		p := localReplace.FindStringSubmatch(m)
		return p[1] + `"` + strings.ReplaceAll(filepath.ToSlash(filepath.Join(src, filepath.FromSlash(p[3]))), `"`, `\"`) + `"`
	})
	return os.WriteFile(gomod, []byte(text), 0o644)
}

func absoluteRoot(manifest, root string) error {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("%s: %w", core.ManifestFile, err)
	}
	raw["root"] = filepath.ToSlash(root)
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(manifest, append(out, '\n'), 0o644)
}

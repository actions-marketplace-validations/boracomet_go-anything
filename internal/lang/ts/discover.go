package ts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/walk"
)

// skipDirs are the folders that never hold product code.
var skipDirs = set("node_modules", "fixtures", "__fixtures__", "__snapshots__", "playground", "examples")

// outputDirs are build output, skipped beside a `package.json` (or at the root): `src/commands/build`
// is code.
var outputDirs = set("dist", "build", "out", "target", "coverage")

var (
	sourceExts = set("ts", "mts", "cts", "js", "mjs", "cjs")
	uiExts     = set("tsx", "jsx", "vue", "svelte", "astro")
	testDirs   = set("test", "tests", "__tests__", "e2e")
)

// skips reports whether discovery skips the folder named `name` under `parent` (an absolute
// path), in the repository `top`, because of that name.
func skips(top, parent, name string) bool {
	if skipDirs[name] {
		return true
	}
	return outputDirs[name] && (parent == top || isFile(filepath.Join(parent, "package.json")))
}

// Discover finds the packages and source files of a JS/TS repository.
func Discover(root string) (*lang.Workspace, error) {
	top := filepath.Clean(root)
	keep := func(rel string, isDir bool) bool {
		if !isDir {
			return true
		}
		name := rel
		parent := top
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			name = rel[i+1:]
			parent = filepath.Join(top, filepath.FromSlash(rel[:i]))
		}
		return !skips(top, parent, name)
	}
	files, err := walk.Files(root, keep)
	if err != nil {
		return nil, err
	}
	var manifests []string
	type candidate struct {
		path string
		kind lang.FileKind
	}
	var candidates []candidate
	for _, rel := range files {
		if rel == "package.json" || strings.HasSuffix(rel, "/package.json") {
			manifests = append(manifests, rel)
		} else if kind, ok := classify(rel); ok {
			candidates = append(candidates, candidate{rel, kind})
		} else if lang.Shebang(root, rel) == core.LangTS {
			// An executable script without an extension (`bin/cli` with `#!/usr/bin/env node`).
			candidates = append(candidates, candidate{rel, scriptKind(rel)})
		}
	}
	var packages []lang.Package
	for _, rel := range manifests {
		if p, err := readPackage(root, rel); err == nil {
			packages = append(packages, p)
		}
	}
	hasRoot := false
	for _, p := range packages {
		if p.Dir == "" {
			hasRoot = true
		}
	}
	if !hasRoot {
		name := "root"
		if abs, err := filepath.Abs(root); err == nil {
			if real, err := filepath.EvalSymlinks(abs); err == nil {
				abs = real
			}
			if b := filepath.Base(abs); b != "" && b != "." && b != string(filepath.Separator) {
				name = b
			}
		}
		srcRoot := ""
		if isDir(filepath.Join(root, "src")) {
			srcRoot = "src"
		}
		packages = append(packages, lang.Package{Name: name, SrcRoot: srcRoot})
	}
	sort.SliceStable(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].path < candidates[j].path })
	ws := &lang.Workspace{Packages: packages}
	for _, c := range candidates {
		ws.Files = append(ws.Files, lang.SourceFile{Path: c.path, Package: owningPackage(packages, c.path), Kind: c.kind})
	}
	return ws, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// classify says what a file is, or false when it is not code we analyze.
func classify(rel string) (lang.FileKind, bool) {
	name := rel
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		name = rel[i+1:]
	}
	dot := strings.LastIndex(name, ".")
	if dot < 0 {
		return 0, false
	}
	ext := name[dot+1:]
	if strings.HasSuffix(name, ".d.ts") || strings.HasSuffix(name, ".d.mts") || strings.HasSuffix(name, ".d.cts") {
		return 0, false
	}
	// Tool configs (`vite.config.ts`, `eslint.config.js`) are not product code.
	if strings.Contains(name, ".config.") || strings.HasPrefix(name, ".") {
		return 0, false
	}
	isTest := strings.Contains(name, ".test.") || strings.Contains(name, ".spec.")
	for _, part := range strings.Split(rel, "/") {
		if testDirs[part] {
			isTest = true
		}
	}
	switch {
	case sourceExts[ext]:
		if isTest {
			return lang.Test, true
		}
		return lang.Source, true
	case uiExts[ext]:
		if isTest {
			return lang.Test, true
		}
		return lang.UI, true
	}
	return 0, false
}

// scriptKind is what an extensionless script is: a test under a test folder, else source.
func scriptKind(rel string) lang.FileKind {
	for _, part := range strings.Split(rel, "/") {
		if testDirs[part] {
			return lang.Test
		}
	}
	return lang.Source
}

func readPackage(root, rel string) (lang.Package, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return lang.Package{}, err
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return lang.Package{}, fmt.Errorf("parsing %s: %w", rel, err)
	}
	dir := strings.TrimRight(strings.TrimSuffix(rel, "package.json"), "/")
	keys := func(field string) []string {
		var obj map[string]json.RawMessage
		if raw, ok := doc[field]; ok && json.Unmarshal(raw, &obj) == nil {
			out := make([]string, 0, len(obj))
			for k := range obj {
				out = append(out, k)
			}
			sort.Strings(out)
			return out
		}
		return nil
	}
	deps := keys("dependencies")
	deps = append(deps, keys("peerDependencies")...)
	deps = append(deps, keys("optionalDependencies")...)
	name, hasName := "", false
	if raw, ok := doc["name"]; ok && json.Unmarshal(raw, &name) == nil {
		hasName = true
	}
	if !hasName {
		name = dir
		if dir == "" {
			name = "root"
		}
	}
	src := lang.Join(dir, "src")
	srcRoot := dir
	if isDir(filepath.Join(root, filepath.FromSlash(src))) {
		srcRoot = src
	}
	return lang.Package{Name: name, Dir: dir, SrcRoot: srcRoot, Deps: deps, DevDeps: keys("devDependencies")}, nil
}

// owningPackage is the package whose folder is the longest prefix of `path`.
func owningPackage(packages []lang.Package, path string) int {
	best, bestLen := 0, -1
	for i, p := range packages {
		if p.Dir == "" || strings.HasPrefix(path, p.Dir+"/") {
			if len(p.Dir) > bestLen {
				best, bestLen = i, len(p.Dir)
			}
		}
	}
	return best
}

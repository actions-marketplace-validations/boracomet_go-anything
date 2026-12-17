// Package python is the Python source-language plugin: packages and imports, the facts
// `analyze` scores, the PyPI-to-Go table lookup, and the exported functions and classes of a
// unit with type hints mapped into the TS-like type dialect. It is the counterpart of
// rust-anything's `lang/python.rs` and the Python parts of `lang/effects.rs`.
//
// It parses with tree-sitter (`internal/syntax`), as the reference does.
package python

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is Python as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

// Lang is core.LangPython.
func (Plugin) Lang() core.Lang { return core.LangPython }

// Name is the language as plans print it.
func (Plugin) Name() string { return "Python" }

// Registry is where third-party dependencies come from.
func (Plugin) Registry() string { return "PyPI" }

// Extensions are the extensions of Python source files.
func (Plugin) Extensions() []string { return []string{"py"} }

// SkipsDir reports whether Python discovery skips the folder dir (relative to root, with `/`)
// because of its name: a dependency tree, a virtual environment, build output.
func (Plugin) SkipsDir(root, dir string) bool {
	return skipsName(dir[strings.LastIndex(dir, "/")+1:])
}

// Detect scores a repository: a Python manifest at the root beats everything (the reference
// detects by manifest first, Python before `package.json`), otherwise the number of `.py`
// files a standard walk finds.
func (Plugin) Detect(root string) int {
	for _, name := range []string{"pyproject.toml", "setup.py", "setup.cfg"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			return 1_000_000
		}
	}
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".py") || lang.Shebang(root, f) == core.LangPython {
			n++
		}
	}
	return n
}

// Discover finds the packages and source files under root.
func (Plugin) Discover(root string) (*lang.Workspace, error) { return discover(root) }

// Scan reads one file: path is relative to the root, text is already decoded.
func (Plugin) Scan(path, text string) *lang.FileFacts { return scanFile(text) }

// Resolve says where an import of `from` points. A standard-library module is ToPlatform.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	return resolve(from, spec, ix.Files, pathIndexFor(ix))
}

// Lookup is the Go counterpart of a PyPI package (or import name), when the table knows it.
func (Plugin) Lookup(dep string) (modules.Match, bool) { return lookup(dep) }

// UnitBridge: every Python unit reaches Go through the C shared library.
func (Plugin) UnitBridge(portable bool) core.BridgeKind { return core.BridgeCShared }

// NeedsHost is always false: Python has no portable/host split.
func (Plugin) NeedsHost(platforms []lang.Platform) bool { return false }

var (
	indexMu    sync.Mutex
	lastIndex  *lang.Index
	lastPaths  *pathIndex
	wsMu       sync.Mutex
	wsCache    = map[string]cachedWorkspace{}
	wsCacheTTL = 3 * time.Second
)

type cachedWorkspace struct {
	ws *lang.Workspace
	at time.Time
}

// pathIndexFor keeps the path index of the run's current lang.Index, which a run builds once.
func pathIndexFor(ix *lang.Index) *pathIndex {
	indexMu.Lock()
	defer indexMu.Unlock()
	if lastIndex != ix || lastPaths == nil {
		lastIndex, lastPaths = ix, newPathIndex(ix.Files, ix.Workspace)
	}
	return lastPaths
}

// workspace is Discover for root, kept for a few seconds so that reading the exports of every
// unit of one run walks the repository once.
func workspace(root string) (*lang.Workspace, error) {
	key := canon(root)
	wsMu.Lock()
	defer wsMu.Unlock()
	if c, ok := wsCache[key]; ok && time.Since(c.at) < wsCacheTTL {
		return c.ws, nil
	}
	ws, err := discover(root)
	if err != nil {
		return nil, err
	}
	wsCache[key] = cachedWorkspace{ws, time.Now()}
	return ws, nil
}

// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
// sorts what it offers into what can cross the bridge and what stays in the original.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := workspace(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		// A test file or a file the walk skipped can still be bridged on its own when it exists.
		rel := strings.TrimPrefix(unit, "./")
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".py") {
			files = []string{rel}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	plan := lang.NewPlanner(files)
	for _, f := range files {
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		fns, classes := fileExports(f, data)
		plan.AddFile(fns, classes, nil, false)
	}
	return plan.Finish(true, nil), nil
}

// FileExports reads the public module-level functions and classes of one file's text, before
// they are sorted into exports and kept. The tests and `profile` read through it.
func FileExports(path string, source []byte) ([]lang.Fn, []lang.Class) {
	return fileExports(path, source)
}

package swift

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is Swift as a source language: it implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang      { return core.LangSwift }
func (Plugin) Name() string         { return "Swift" }
func (Plugin) Registry() string     { return "Swift Package Index" }
func (Plugin) Extensions() []string { return []string{"swift"} }
func (Plugin) SkipsDir(root, dir string) bool {
	return skipsName(dir[strings.LastIndex(dir, "/")+1:])
}

// Detect scores a repository: a `Package.swift` at the root beats everything, otherwise the
// number of `.swift` files a standard walk finds.
func (Plugin) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, "Package.swift")); err == nil {
		return 1_000_000
	}
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".swift") {
			n++
		}
	}
	return n
}

func (Plugin) Discover(root string) (*lang.Workspace, error)             { return discover(root) }
func (Plugin) Scan(path, text string) *lang.FileFacts                    { return scan(text) }
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution { return resolve(spec, ix) }

// Lookup: the reference has no Swift section in its dependency table here yet.
func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("swift", dep) }

func (Plugin) UnitBridge(portable bool) core.BridgeKind { return core.BridgeCShared }
func (Plugin) NeedsHost(platforms []lang.Platform) bool { return false }

// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
// sorts what it offers into what can cross the bridge and what stays in the original.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := discover(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		rel := strings.TrimPrefix(unit, "./")
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".swift") {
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
		plan.AddFile(FileExports(f, data), nil, nil, false)
	}
	return plan.Finish(true, nil), nil
}

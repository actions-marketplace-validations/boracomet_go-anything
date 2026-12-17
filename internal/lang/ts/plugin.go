// Package ts is the TypeScript/JavaScript language plugin: discovery, scanning, import
// resolution and the exports of a unit, over tree-sitter (rust-anything uses oxc here).
//
// It implements lang.Analyzer and registers itself as core.LangTS from init.
package ts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/walk"
)

// Plugin is the TS/JS language. The zero value is ready to use.
type Plugin struct {
	resolvers sync.Map // *lang.Workspace -> *resolver
	// discovered is the workspace of the latest Discover of each root: Exports and CountExports
	// of the units of one `analyze` run reuse it instead of walking the repository per unit.
	// Files changed after Discover are not seen by them.
	discovered sync.Map // cleaned root -> *lang.Workspace
}

var _ lang.Analyzer = (*Plugin)(nil)

func init() { core.RegisterPlugin(&Plugin{}) }

func (*Plugin) Lang() core.Lang { return core.LangTS }

// Name is the language as plans print it.
func (*Plugin) Name() string { return core.LangTS.DisplayName() }

// Registry is where its third-party dependencies come from.
func (*Plugin) Registry() string { return "npm" }

// Extensions are the extensions (without the dot) of its source files.
func (*Plugin) Extensions() []string {
	return []string{"ts", "mts", "cts", "js", "mjs", "cjs", "tsx", "jsx", "vue", "svelte", "astro"}
}

// SkipsDir reports whether discovery skips the folder `dir` of the repository `root` (a path
// relative to the root, with `/`) because of its name. A build-output name is skipped only at
// the root or beside a `package.json`.
func (*Plugin) SkipsDir(root, dir string) bool {
	parent, name := "", dir
	if i := strings.LastIndex(dir, "/"); i >= 0 {
		parent, name = dir[:i], dir[i+1:]
	}
	top := filepath.Clean(root)
	return skips(top, filepath.Join(top, filepath.FromSlash(parent)), name)
}

// Detect scores how well the repository at root is TS/JS: 500000 for a `package.json` at the
// root, else the number of TS/JS source files found (0 when none).
func (p *Plugin) Detect(root string) int {
	if isFile(filepath.Join(root, "package.json")) {
		return 500_000
	}
	exts := set(p.Extensions()...)
	files, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && filepath.Base(rel) == "node_modules")
	})
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if exts[strings.TrimPrefix(filepath.Ext(f), ".")] || lang.Shebang(root, f) == core.LangTS {
			n++
		}
	}
	return n
}

// Discover finds the packages and source files under root.
func (p *Plugin) Discover(root string) (*lang.Workspace, error) {
	ws, err := Discover(root)
	if err != nil {
		return nil, err
	}
	p.resolvers.Store(ws, &resolver{root: root, aliases: map[string]PathAliases{}})
	p.discovered.Store(filepath.Clean(root), ws)
	return ws, nil
}

// Scan reads one file (a path relative to the root, its text decoded).
func (*Plugin) Scan(path, text string) *lang.FileFacts { return ScanFile(path, text) }

// Resolve says where an import of `from` points.
func (p *Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	var r *resolver
	if v, ok := p.resolvers.Load(ix.Workspace); ok {
		r = v.(*resolver)
	} else {
		r = &resolver{aliases: map[string]PathAliases{}}
		p.resolvers.Store(ix.Workspace, r)
	}
	return r.resolve(from, spec, ix)
}

// Lookup is the Go counterpart of an npm package, when the table knows it.
func (*Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("ts", dep) }

// UnitBridge is wasm for portable code and the C shared library for code that needs Node.
func (*Plugin) UnitBridge(portable bool) core.BridgeKind {
	if portable {
		return core.BridgeWasm
	}
	return core.BridgeCShared
}

// NeedsHost reports whether a file's platforms need Node.
func (*Plugin) NeedsHost(platforms []lang.Platform) bool {
	for _, p := range platforms {
		if p == lang.Node {
			return true
		}
	}
	return false
}

// unitFiles lists the source files of a unit id or of one source file, relative to root.
func (p *Plugin) unitFiles(root, unit string) ([]string, error) {
	var ws *lang.Workspace
	if v, ok := p.discovered.Load(filepath.Clean(root)); ok {
		ws = v.(*lang.Workspace)
	} else {
		var err error
		if ws, err = Discover(root); err != nil {
			return nil, err
		}
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`; `go-anything analyze` lists unit ids, and any source file inside a unit can be bridged on its own", unit)
	}
	return files, nil
}

// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
// sorts what it offers into what can cross the bridge and what stays in the original. Single-file
// components (`.vue`, `.svelte`, `.astro`) are skipped, as `bridge` does.
func (p *Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	files, err := p.unitFiles(root, unit)
	if err != nil {
		return nil, err
	}
	planner := lang.NewPlanner(files)
	cache := newTypeCache()
	for _, file := range files {
		if isSFC(file) {
			continue
		}
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", file, err)
		}
		fns, classes, env := planFile(root, file, string(data), cache)
		planner.AddFile(fns, classes, env, true)
	}
	return planner.Finish(false, nil), nil
}

// planFile reads one file's functions and classes with the types `bridge` judges them by.
func planFile(root, file, text string, cache *typeCache) ([]lang.Fn, []lang.Class, lang.TypeEnv) {
	types := cache.typesInScope(root, file, text)
	env := newTypesByName(types)
	aliases := newAliasIndex(types)
	var classes []lang.Class
	for _, c := range exportedClasses(file, text) {
		out := c.Class
		if reason := c.reason(env); reason != "" {
			out.Blocker = &reason
		} else {
			for i := range out.Constructor {
				out.Constructor[i].TSType = resolveAliasesWith(out.Constructor[i].TSType, aliases)
			}
			for m := range out.Methods {
				for i := range out.Methods[m].Params {
					out.Methods[m].Params[i].TSType = resolveAliasesWith(out.Methods[m].Params[i].TSType, aliases)
				}
				out.Methods[m].Returns = resolveAliasesWith(out.Methods[m].Returns, aliases)
			}
		}
		classes = append(classes, out)
	}
	return tsFunctions(root, file, text, types), classes, env
}

// CountExports counts what `analyze` reports for a unit: the exported functions and classes,
// and how many of them can cross the bridge unchanged. Unlike Exports it reads the `<script>`
// blocks of single-file components too, as `analyze` does.
func (p *Plugin) CountExports(root, unit string) (exports, bridgeable int, err error) {
	files, err := p.unitFiles(root, unit)
	if err != nil {
		return 0, 0, err
	}
	cache := newTypeCache()
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			continue
		}
		code := ScriptOf(file, string(data))
		fns, classes, env := planFile(root, file, code, cache)
		for i := range fns {
			exports++
			if lang.KeptReason(&fns[i], env) == "" {
				bridgeable++
			}
		}
		for i := range classes {
			exports++
			if lang.ClassReason(&classes[i], env, true) == "" {
				bridgeable++
			}
		}
	}
	return exports, bridgeable, nil
}

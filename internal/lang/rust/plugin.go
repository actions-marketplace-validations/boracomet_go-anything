// Package rust is the Rust source-language plugin: where rust-anything has Go as a source
// language (`lang/go.rs`), go-anything has Rust. A unit is a file of a library crate; its
// exports are the file's top-level `pub fn`s, reachable through `pub mod`s from the library's
// root, with their types mapped into the TS-like dialect (docs/wire.md, "Types"):
//
//   - `String`, `&str`, `&String`: string; every integer up to 64 bits: int (an `int64` in Go,
//     so the port reproduces the width's overflow); `f32`, `f64`: number; `bool`: boolean;
//   - `Vec<T>`, `&Vec<T>`, `&[T]`: `T[]`; `Option<T>`: `T | null`; `HashMap` and `BTreeMap` with
//     `String` keys: `Record<string, V>`; `()`: void;
//   - `Result<T, E>`: T, with `Err` as the error path (`Err: <message>`), when the wrapper can
//     rebuild E from text (`String`, `Box<dyn Error>`); a panic is the other error path
//     (`panic: <message>`).
//
// Everything else stays in Rust with its reason: structs, tuples, generics, `&mut`, `async`,
// `unsafe`, functions that print, methods (classes are not bridged for Rust yet).
package rust

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/syntax"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is Rust as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

// Lang is core.LangRust.
func (Plugin) Lang() core.Lang { return core.LangRust }

// Name is the language as plans print it.
func (Plugin) Name() string { return "Rust" }

// Registry is where third-party dependencies come from.
func (Plugin) Registry() string { return "crates.io" }

// Extensions are the extensions of Rust source files.
func (Plugin) Extensions() []string { return []string{"rs"} }

// SkipsDir skips build output and version control.
func (Plugin) SkipsDir(root, dir string) bool {
	switch dir[strings.LastIndex(dir, "/")+1:] {
	case "target", ".git", "node_modules", ".go-anything":
		return true
	}
	return false
}

// Detect scores a repository: a Cargo.toml at the root beats everything, otherwise the number
// of `.rs` files.
func (Plugin) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, "Cargo.toml")); err == nil {
		return 1_000_000
	}
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".rs") {
			n++
		}
	}
	return n
}

// Discover finds the packages (folders with a Cargo.toml that has a [package]) and their `.rs`
// files: `src/` is source; `tests/`, `benches/` and `examples/` are tests.
func (p Plugin) Discover(root string) (*lang.Workspace, error) {
	files, err := walk.Files(root, nil)
	if err != nil {
		return nil, err
	}
	ws := &lang.Workspace{}
	pkgOf := map[string]int{}
	for _, f := range files {
		if filepath.Base(f) != "Cargo.toml" {
			continue
		}
		dir := lang.Dir(filepath.ToSlash(f))
		data, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		c := readCargo(dir, string(data))
		if c == nil {
			continue
		}
		pkgOf[dir] = len(ws.Packages)
		ws.Packages = append(ws.Packages, lang.Package{Name: c.Package, Dir: dir, SrcRoot: lang.Join(dir, "src"), Deps: cargoDeps(string(data), "dependencies"), DevDeps: cargoDeps(string(data), "dev-dependencies")})
	}
	for _, f := range files {
		f = filepath.ToSlash(f)
		if !strings.HasSuffix(f, ".rs") || p.SkipsDir(root, lang.Dir(f)) {
			continue
		}
		best, bestDir := -1, ""
		for dir, i := range pkgOf {
			if (dir == "" || strings.HasPrefix(f, dir+"/")) && (best < 0 || len(dir) > len(bestDir)) {
				best, bestDir = i, dir
			}
		}
		if best < 0 {
			continue
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(f, bestDir), "/")
		kind := lang.Source
		if !strings.HasPrefix(rel, "src/") || rel == "src/main.rs" || strings.HasPrefix(rel, "src/bin/") {
			kind = lang.Test
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: f, Package: best, Kind: kind})
	}
	sort.Slice(ws.Files, func(i, j int) bool { return ws.Files[i].Path < ws.Files[j].Path })
	return ws, nil
}

var cargoDep = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=`)

func cargoDeps(text, section string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			in = strings.Trim(t, "[] ") == section
			continue
		}
		if m := cargoDep.FindStringSubmatch(line); in && m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

var (
	useDecl = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+([A-Za-z_][A-Za-z0-9_]*)`)
	modDecl = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_][A-Za-z0-9_]*)\s*;`)
	loopKw  = regexp.MustCompile(`\b(for|while|loop)\b`)
)

// Scan reads one file: lines of code, `use` and `mod` declarations, loops, parse errors.
func (Plugin) Scan(path, text string) *lang.FileFacts {
	f := &lang.FileFacts{LOC: syntax.CodeLines(text, []string{"//"})}
	if tree, err := syntax.Parse(syntax.Rust, []byte(text)); err == nil {
		if tree.HasError() {
			f.ParseErrors = 1
		}
		tree.Close()
	}
	for _, m := range useDecl.FindAllStringSubmatch(text, -1) {
		f.Imports = append(f.Imports, lang.Import{Specifier: m[1]})
	}
	for _, m := range modDecl.FindAllStringSubmatch(text, -1) {
		f.Imports = append(f.Imports, lang.Import{Specifier: "mod " + m[1]})
	}
	f.Loops = len(loopKw.FindAllString(text, -1))
	scanEffects(text, f)
	return f
}

var platformCrates = map[string]bool{"std": true, "core": true, "alloc": true, "proc_macro": true, "test": true}

// Resolve says where a `use` or `mod` of `from` points: `crate`, `self` and `super` are the
// package's own files (the module they name is not followed), `mod x;` is the file of module
// x, std/core/alloc are the platform, any other name is a dependency.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	if name, ok := strings.CutPrefix(spec, "mod "); ok {
		dir := lang.Dir(from)
		base := filepath.Base(from)
		if base != "lib.rs" && base != "main.rs" && base != "mod.rs" {
			dir = lang.Join(dir, strings.TrimSuffix(base, ".rs"))
		}
		for _, c := range []string{lang.Join(dir, name+".rs"), lang.Join(dir, name+"/mod.rs")} {
			if i, ok := ix.Files[c]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
		}
		return lang.Resolution{Kind: lang.Unresolved}
	}
	switch {
	case spec == "crate" || spec == "self" || spec == "super":
		return lang.Resolution{Kind: lang.Unresolved}
	case platformCrates[spec]:
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: strings.ReplaceAll(spec, "_", "-")}
}

// Lookup: there is no crates.io-to-Go table yet.
func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Match{}, false }

// UnitBridge: a Rust unit reaches its Go port through the C shared library.
func (Plugin) UnitBridge(portable bool) core.BridgeKind { return core.BridgeCShared }

// NeedsHost is always false.
func (Plugin) NeedsHost(platforms []lang.Platform) bool { return false }

// Exports reads one unit, a `.rs` file of a library crate (relative to root), and sorts its
// public functions into what crosses the bridge and what stays in Rust.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	unit = strings.TrimPrefix(filepath.ToSlash(unit), "./")
	if !strings.HasSuffix(unit, ".rs") {
		ws, err := Plugin{}.Discover(root)
		if err != nil {
			return nil, err
		}
		files := lang.UnitFiles(ws, unit)
		if len(files) != 1 {
			return nil, fmt.Errorf("a Rust unit is one source file (`src/text.rs`); `%s` holds %d", unit, len(files))
		}
		unit = files[0]
	}
	path := filepath.Join(root, filepath.FromSlash(unit))
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	fns, err := Functions(source)
	if err != nil {
		return nil, err
	}
	tree, err := syntax.Parse(syntax.Rust, source)
	if err == nil {
		bad := tree.HasError()
		tree.Close()
		if bad {
			return nil, fmt.Errorf("%s does not parse as Rust (parse error): fix it, then bridge again", unit)
		}
	}
	unreachable := ""
	if c, err := CrateOf(root, unit); err != nil {
		unreachable = err.Error()
	} else if _, err := c.ModulePath(path); err != nil {
		unreachable = err.Error()
	}
	ux := &core.UnitExports{Files: []string{unit}, Exports: []core.Export{}, Classes: []core.Class{}, Kept: []core.Kept{}}
	for _, f := range fns {
		why := f.Kept
		if why == "" && unreachable != "" {
			why = unreachable
		}
		if why != "" {
			ux.Kept = append(ux.Kept, core.Kept{Name: f.Name, File: unit, Line: f.Line, Reason: why})
			continue
		}
		e := core.Export{Name: f.Name, File: unit, Line: f.Line, Returns: "void", Params: []core.Param{}, TypeParams: []string{}, Mutates: []string{}}
		for _, p := range f.Params {
			d, _ := Dialect(p.Type, false)
			e.Params = append(e.Params, core.Param{Name: p.Name, TSType: d})
		}
		if f.Returns != nil {
			e.Returns, _ = Dialect(f.Returns, true)
		}
		ux.Exports = append(ux.Exports, e)
	}
	return ux, nil
}

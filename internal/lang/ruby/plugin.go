// Package ruby is the Ruby source-language plugin: the gem and its files, requires, and the
// module functions of a unit (`def self.x`, `module_function`, `extend self`, `class << self`)
// with YARD types mapped into the TS-like type dialect. It is the counterpart of
// rust-anything's `lang/ruby.rs` and the Ruby parts of `lang/effects.rs`.
package ruby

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

// Plugin is Ruby as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

// skipDirs are the folders discovery leaves out (rust-anything's `SKIP_DIRS`).
var skipDirs = []string{"vendor", "node_modules", "tmp", "log", "coverage", "pkg", "target", ".bundle", "go"}

// Lang is core.LangRuby.
func (Plugin) Lang() core.Lang { return core.LangRuby }

// Name is the language as plans print it.
func (Plugin) Name() string { return "Ruby" }

// Registry is where third-party dependencies come from.
func (Plugin) Registry() string { return "RubyGems" }

// Extensions are the extensions of Ruby source files.
func (Plugin) Extensions() []string { return []string{"rb"} }

// SkipsDir reports whether discovery skips the folder dir because of its name.
func (Plugin) SkipsDir(root, dir string) bool {
	name := dir[strings.LastIndex(dir, "/")+1:]
	for _, s := range skipDirs {
		if s == name {
			return true
		}
	}
	return false
}

// Detect scores a repository: a Gemfile or a gemspec at the root beats file counts.
func (Plugin) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, "Gemfile")); err == nil {
		return 1_000_000
	}
	if m, _ := filepath.Glob(filepath.Join(root, "*.gemspec")); len(m) > 0 {
		return 1_000_000
	}
	n := 0
	files, _ := rubyFiles(root)
	for range files {
		n++
	}
	return n
}

func rubyFiles(root string) ([]string, error) {
	p := Plugin{}
	return walk.Files(root, func(rel string, isDir bool) bool {
		if isDir {
			return !p.SkipsDir(root, rel)
		}
		return strings.HasSuffix(rel, ".rb") || lang.Shebang(root, rel) == core.LangRuby
	})
}

// Discover finds the gem (one package at the root, with `lib/` as its source root when it is
// there) and its Ruby files; files under test/ or spec/, and `*_test.rb`/`*_spec.rb`, are tests.
func (Plugin) Discover(root string) (*lang.Workspace, error) {
	files, err := rubyFiles(root)
	if err != nil {
		return nil, err
	}
	pkg := lang.Package{Name: filepath.Base(root)}
	// A gem is named after its gemspec (rust-anything's `discover`).
	if specs, _ := filepath.Glob(filepath.Join(root, "*.gemspec")); len(specs) > 0 {
		pkg.Name = strings.TrimSuffix(filepath.Base(specs[0]), ".gemspec")
	}
	if st, err := os.Stat(filepath.Join(root, "lib")); err == nil && st.IsDir() {
		pkg.SrcRoot = "lib"
	}
	pkg.Deps, pkg.DevDeps = gems(root)
	ws := &lang.Workspace{Packages: []lang.Package{pkg}}
	for _, f := range files {
		f = filepath.ToSlash(f)
		kind := lang.Source
		if strings.HasPrefix(f, "test/") || strings.HasPrefix(f, "spec/") || strings.HasSuffix(f, "_test.rb") || strings.HasSuffix(f, "_spec.rb") {
			kind = lang.Test
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: f, Kind: kind})
	}
	return ws, nil
}

// gems are the runtime and development gems of the root's Gemfile and gemspecs (gemNames).
func gems(root string) (deps, dev []string) {
	files, _ := filepath.Glob(filepath.Join(root, "*.gemspec"))
	files = append(files, filepath.Join(root, "Gemfile"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		d, v := gemNames(strings.TrimPrefix(string(data), "\ufeff"))
		deps, dev = append(deps, d...), append(dev, v...)
	}
	return deps, dev
}

// Scan reads one file.
func (Plugin) Scan(path, text string) *lang.FileFacts { return scanFile(text) }

// Resolve says where a `require` or `require_relative` points: a file of the workspace (from the
// requiring file's folder, or the gem's source root), else a gem.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	relative := strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")
	var bases []string
	if relative {
		bases = []string{lang.Dir(from)}
	} else {
		bases = []string{"lib", "", lang.Dir(from)}
	}
	for _, base := range bases {
		p, ok := lang.Normalize(lang.Join(base, spec))
		if !ok {
			continue
		}
		if !strings.HasSuffix(p, ".rb") {
			p += ".rb"
		}
		if i, ok := ix.Files[p]; ok {
			return lang.Resolution{Kind: lang.ToFile, File: i}
		}
	}
	if relative {
		return lang.Resolution{Kind: lang.Unresolved}
	}
	name := strings.SplitN(spec, "/", 2)[0]
	if stdlib[name] {
		return lang.Resolution{Kind: lang.ToPlatform, Name: name}
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: name}
}

// stdlib are standard-library features a `require` names (rust-anything's `STDLIB`, by first
// path segment).
var stdlib = map[string]bool{"json": true, "set": true, "time": true, "date": true, "securerandom": true,
	"digest": true, "base64": true, "erb": true, "fileutils": true, "pathname": true, "tempfile": true,
	"stringio": true, "strscan": true, "uri": true, "net": true, "open3": true, "optparse": true,
	"logger": true, "yaml": true, "psych": true, "csv": true, "bigdecimal": true, "forwardable": true,
	"singleton": true, "observer": true, "English": true, "shellwords": true, "zlib": true, "socket": true,
	"timeout": true, "benchmark": true, "pp": true, "prettyprint": true, "ostruct": true, "open-uri": true,
	"tmpdir": true, "etc": true, "io": true, "monitor": true, "weakref": true, "objspace": true,
	"ripper": true, "coverage": true, "openssl": true, "cgi": true, "rbconfig": true}

// Lookup is the Go counterpart of a gem, from the modules table.
func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("ruby", dep) }

// UnitBridge: every Ruby unit reaches Go through the C shared library.
func (Plugin) UnitBridge(portable bool) core.BridgeKind { return core.BridgeCShared }

// NeedsHost is always false.
func (Plugin) NeedsHost(platforms []lang.Platform) bool { return false }

// Exports reads one unit (a unit id, or a source file) and sorts its module functions into what
// crosses the bridge and what stays in Ruby.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := Plugin{}.Discover(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		rel := strings.TrimPrefix(unit, "./")
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".rb") {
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

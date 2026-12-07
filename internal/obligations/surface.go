package obligations

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// File is what a detector is given: one source file of the repository.
type File struct {
	// Path is relative to the repository, with `/` separators.
	Path   string
	Source []byte
	Lang   core.Lang

	tree    *syntax.Tree
	treeErr error
	parsed  bool
}

// Tree is the file parsed with the grammar its extension names. Every detector that reads the
// same file gets the same tree: it is parsed once and closed by the registry.
func (f *File) Tree() (*syntax.Tree, error) {
	if !f.parsed {
		f.parsed = true
		g, ok := GrammarOf(f.Path)
		if !ok {
			// A script with no extension: its `#!` line names the language (Laravel's `artisan`
			// is `#!/usr/bin/env php`), else the language it was read as.
			l := lang.ShebangLine(f.Source)
			if l == "" && path.Ext(f.Path) == "" {
				l = f.Lang
			}
			switch l {
			case core.LangPython:
				g, ok = syntax.Python, true
			case core.LangPHP:
				g, ok = syntax.PHP, true
			case core.LangTS:
				g, ok = syntax.JavaScript, true
			}
		}
		if !ok {
			f.treeErr = fmt.Errorf("no grammar for %s", f.Path)
		} else {
			f.tree, f.treeErr = syntax.Parse(g, f.Source)
		}
	}
	return f.tree, f.treeErr
}

func (f *File) close() {
	if f.tree != nil {
		f.tree.Close()
		f.tree = nil
	}
}

// GrammarOf picks the tree-sitter grammar of a source file by its extension.
func GrammarOf(p string) (syntax.Grammar, bool) {
	switch strings.ToLower(path.Ext(p)) {
	case ".py":
		return syntax.Python, true
	case ".ts", ".mts", ".cts":
		return syntax.TypeScript, true
	case ".tsx":
		return syntax.TSX, true
	case ".js", ".mjs", ".cjs", ".jsx":
		return syntax.JavaScript, true
	case ".php":
		return syntax.PHP, true
	case ".java":
		return syntax.Java, true
	}
	return "", false
}

// Surface is what a source file declares of the original's surface. Only the Command, Flag,
// Route and Env families come from here: exports and error paths are read by the registry itself.
type Surface struct {
	// Found are the enumerated items.
	Found []Found
	// Unresolved are the places where the surface exists but cannot be enumerated: a dynamic or
	// non-literal site, or a surface with no detector (raw argv, an unknown parser or framework).
	Unresolved []UnresolvedInFile
	// Recognised are the libraries a detector saw in use, for example (Command, "commander"): they
	// are listed in the family's `detectors`, and a parser seen in use that declares nothing makes
	// `none-found` of the commands and flags.
	Recognised []Recognised
	// UnknownPackages are the external packages the file imports and the detector cannot classify
	// (not a module built into the language, not a library it reads or reports, not a package
	// known to declare nothing), with the line of the import. Such a package may declare
	// commands, flags or routes, or read the environment: the registry makes it a site.
	UnknownPackages []UnknownPackage
}

// Found is a surface item found in a file.
type Found struct {
	Family Family
	// Name enters the id: the command, the flag (`--out`), the environment variable, or for a
	// route `METHOD path` (`GET /users/:id`).
	Name string
	Line int
	// Scope is the command that owns a flag; "" for a global flag.
	Scope string
	// Detail is free: a flag's alias, a route's handler, a default value.
	Detail string
}

// UnresolvedInFile is a surface site a detector could not enumerate.
type UnresolvedInFile struct {
	Family Family
	Line   int
	Reason string
}

// Recognised is a library a detector saw in use for a family.
type Recognised struct {
	Family Family
	Name   string
}

// UnknownPackage is an external package a detector cannot classify.
type UnknownPackage struct {
	Package string
	Line    int
}

// A Detector reads the surface of the source files of one language: the commands, flags, routes
// and environment variables they declare. The registry calls Detect on every source file it
// reads. A detector fails on the safe side: a site it sees but cannot enumerate goes in
// Surface.Unresolved with its reason, never ignored.
//
// A detector is one file under internal/obligations/python or internal/obligations/ts, and
// registers itself from init:
//
//	type env struct{}
//
//	func (env) Name() string           { return "python-env" }
//	func (env) Lang() core.Lang        { return core.LangPython }
//	func (env) Families() []obligations.Family { return []obligations.Family{obligations.Env} }
//	func (env) Detect(f *obligations.File) obligations.Surface { ... }
//
//	func init() { obligations.RegisterDetector(env{}) }
//
// Families says which families the detector reads in full for its language: a family no
// registered detector lists reads as `unknown`, never as `none-found`.
type Detector interface {
	// Name is what the family's `detectors` lists.
	Name() string
	Lang() core.Lang
	Families() []Family
	Detect(f *File) Surface
}

var (
	detectorsMu sync.RWMutex
	detectors   = map[core.Lang][]Detector{}
)

// RegisterDetector adds a detector. A detector's package calls it from init; two detectors of one
// language may not share a name.
func RegisterDetector(d Detector) {
	detectorsMu.Lock()
	defer detectorsMu.Unlock()
	for _, x := range detectors[d.Lang()] {
		if x.Name() == d.Name() {
			panic(fmt.Sprintf("obligations: detector %q registered twice for %s", d.Name(), d.Lang()))
		}
	}
	detectors[d.Lang()] = append(detectors[d.Lang()], d)
	sort.Slice(detectors[d.Lang()], func(i, j int) bool { return detectors[d.Lang()][i].Name() < detectors[d.Lang()][j].Name() })
}

// UnregisterDetector removes a detector: for tests that register a stand-in and must leave the
// registry as they found it.
func UnregisterDetector(l core.Lang, name string) {
	detectorsMu.Lock()
	defer detectorsMu.Unlock()
	var kept []Detector
	for _, d := range detectors[l] {
		if d.Name() != name {
			kept = append(kept, d)
		}
	}
	detectors[l] = kept
}

// DetectorsFor lists the registered detectors of a language, by name.
func DetectorsFor(l core.Lang) []Detector {
	detectorsMu.RLock()
	defer detectorsMu.RUnlock()
	return append([]Detector(nil), detectors[l]...)
}

// covers lists the detectors of a language that read a family.
func covers(l core.Lang, f Family, ds []Detector) []Detector {
	var out []Detector
	for _, d := range ds {
		for _, x := range d.Families() {
			if x == f {
				out = append(out, d)
				break
			}
		}
	}
	return out
}

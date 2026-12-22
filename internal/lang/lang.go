// Package lang holds what the source-language plugins share with `analyze`: the shape of a
// workspace (packages, source files), the facts a scan collects from one file, how an import
// resolves, and the machinery that sorts a unit's exports into what crosses the bridge and what
// stays in the original.
//
// A language lives in a subpackage (`lang/python`, `lang/ts`) that implements Analyzer, which
// extends core.Plugin, and registers itself with core.RegisterPlugin from init. rust-anything's
// `lang/mod.rs` plays this role; TypeScript has no special place here.
package lang

import (
	"path"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/risks"
)

// Package is a folder with a manifest (`package.json`, `pyproject.toml`).
type Package struct {
	Name string
	// Dir is relative to the root, `/`-separated; empty for the root.
	Dir string
	// SrcRoot is `Dir/src` when it exists, else `Dir`.
	SrcRoot string
	// Deps are the runtime dependencies, DevDeps the ones for tests and tooling.
	Deps, DevDeps []string
}

// FileKind sorts a source file.
type FileKind int

const (
	Source FileKind = iota
	Test
	// UI is a component or single-file component: flagged, not ported.
	UI
)

// SourceFile is one source file of the workspace.
type SourceFile struct {
	Path    string // relative to the root, `/`-separated
	Package int    // index into Workspace.Packages
	Kind    FileKind
}

// Workspace is what discovery finds: packages and the source files in them.
type Workspace struct {
	Packages []Package
	Files    []SourceFile
}

// Platform is a runtime a file depends on directly.
type Platform string

const (
	Node    Platform = "node"
	Browser Platform = "browser"
	Editor  Platform = "editor"
	Ui      Platform = "ui"
)

// Import is one import of a file.
type Import struct {
	Specifier string
	TypeOnly  bool
	Dynamic   bool
}

// Decoded is a parameter of an exported function passed, directly or through one local, to a
// decoder (`JSON.parse`, `atob`, `Buffer.from(x, "base64")`, ...): generated strings would
// miss cases that depend on the decoded content.
type Decoded struct {
	Function string
	Param    string
	Call     string // the outermost decoding call as written, on one line
	Line     int
}

// DecodedInputAdvice ends the note `analyze` writes for a Decoded.
const DecodedInputAdvice = "generated strings may miss cases that depend on the decoded content. " +
	"Record real payloads with `--inputs`."

// Note is a remark about one place in a file that `analyze` adds to its unit's notes, written
// without the location: analyze appends ` (path:line)`.
type Note struct {
	Line int
	Text string
}

// FileFacts is what a scan reads from one file.
type FileFacts struct {
	LOC     int // lines of code: not blank, not comment
	Imports []Import
	// Risks maps each risk to the 1-based lines where it shows up. A risk that shows up twice
	// on a line lists the line twice.
	Risks     map[risks.Risk][]int
	Platforms []Platform
	Loops     int
	// ParseErrors is 1 when the file has a syntax error, else 0.
	ParseErrors int
	Decoded     []Decoded
	// Notes are remarks about places that are not risks, such as a parameter typed `number`
	// that the body also tells ints from floats with.
	Notes []Note
	// UnfollowedRequires are the lines that load a file whose path is fixed when the source file
	// loads, but is built in a way the scan does not work out.
	UnfollowedRequires []int
}

// AddRisk records a risk on a line.
func (f *FileFacts) AddRisk(r risks.Risk, line int) {
	if f.Risks == nil {
		f.Risks = map[risks.Risk][]int{}
	}
	f.Risks[r] = append(f.Risks[r], line)
}

// ResolutionKind says what an import specifier points at.
type ResolutionKind int

const (
	// ToFile is a source file of the workspace (Resolution.File indexes Workspace.Files).
	ToFile ResolutionKind = iota
	// ToWorkspacePackage is another package of the workspace (Resolution.Name).
	ToWorkspacePackage
	// ToExternal is a third-party dependency (Resolution.Name is its package name).
	ToExternal
	// ToPlatform is the standard library or a platform module: nothing to port, nothing to
	// look up.
	ToPlatform
	// Unresolved is an alias, a virtual module, or something the plugin could not follow.
	Unresolved
)

// Resolution is where an import points.
type Resolution struct {
	Kind ResolutionKind
	File int
	Name string
}

// Index is what Resolve needs of a run: the files by path, and the workspace. Keep one per run.
type Index struct {
	Files     map[string]int
	Workspace *Workspace
}

// NewIndex indexes a workspace's files by path.
func NewIndex(ws *Workspace) *Index {
	ix := &Index{Files: make(map[string]int, len(ws.Files)), Workspace: ws}
	for i, f := range ws.Files {
		ix.Files[f.Path] = i
	}
	return ix
}

// Analyzer is a source language as `analyze` uses it: core.Plugin plus discovery, scanning and
// import resolution. Each language package implements it on its plugin type.
type Analyzer interface {
	core.Plugin

	// Name is the language as plans print it (`Python`, `TypeScript/JavaScript`).
	Name() string
	// Registry is where its third-party dependencies come from (`PyPI`, `npm`).
	Registry() string
	// Extensions are the extensions (without the dot) of its source files.
	Extensions() []string
	// SkipsDir reports whether discovery skips the folder `dir` (relative to root, with `/`)
	// because of its name; `analyze` uses it to count other languages' files honestly.
	SkipsDir(root, dir string) bool

	// Discover finds the packages and source files under root.
	Discover(root string) (*Workspace, error)
	// Scan reads one file: path is relative to the root. A file that is not valid UTF-8 has
	// been decoded with replacement characters before it gets here.
	Scan(path, text string) *FileFacts
	// Resolve says where an import of `from` points.
	Resolve(from, spec string, ix *Index) Resolution
	// Lookup is the Go counterpart of a third-party dependency, when the table knows it.
	Lookup(dep string) (modules.Match, bool)
	// UnitBridge says how a unit of the language reaches Go once ported; `portable` tells
	// whether neither it nor anything it imports needs the host runtime (Node, ...).
	// TypeScript answers wasm for portable code; the other languages always answer cshared.
	UnitBridge(portable bool) core.BridgeKind
	// NeedsHost reports whether a file's platforms need the host runtime: TS/JS code that uses
	// Node APIs. Always false for languages with no portable/host split.
	NeedsHost(platforms []Platform) bool
}

// UnitID is the unit a file belongs to: its folder, or the file itself when it sits directly at
// the package's source root.
func UnitID(pkg Package, file string) string {
	base := pkg.Dir
	if pkg.SrcRoot != "" && strings.HasPrefix(file, pkg.SrcRoot+"/") {
		base = pkg.SrcRoot
	}
	rel := file
	if base != "" {
		rest, under := strings.CutPrefix(file, base+"/")
		if under {
			rel = rest
		} else {
			// A file beside the only package (`Cli.java` next to `original/pom.xml`) has no
			// package of its own: its folder in the repository is its unit.
			base = ""
		}
	}
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return file
	}
	return Join(base, rel[:i]) + "/"
}

// Join joins root-relative path parts with `/`, skipping empty ones.
func Join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "/" + b
}

// Normalize collapses `.` and `..` segments; ok is false when the path leaves the root.
func Normalize(p string) (string, bool) {
	var parts []string
	for _, part := range strings.Split(p, "/") {
		switch part {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return "", false
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/"), true
}

// Dir is the folder of a root-relative file path ("" for the root).
func Dir(file string) string {
	d := path.Dir(file)
	if d == "." {
		return ""
	}
	return d
}

// UnitFiles lists the non-test source files of a unit: the files whose UnitID is `unit`, or the
// file itself when `unit` names a source file. The result is sorted by path.
func UnitFiles(ws *Workspace, unit string) []string {
	unit = strings.TrimPrefix(unit, "./")
	var out []string
	for _, f := range ws.Files {
		if f.Kind == Test {
			continue
		}
		if f.Path == unit || UnitID(ws.Packages[f.Package], f.Path) == unit ||
			strings.TrimSuffix(UnitID(ws.Packages[f.Package], f.Path), "/") == strings.TrimSuffix(unit, "/") {
			out = append(out, f.Path)
		}
	}
	sortStrings(out)
	return out
}

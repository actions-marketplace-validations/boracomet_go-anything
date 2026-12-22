package gate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/syntax"
)

// RaiseSite is a place where an export of the original fails on purpose.
type RaiseSite struct {
	// Export is the function's name; `Class.method` in a class, whose constructor has the name the
	// original gives it (`Tally.__init__`, `Tally.constructor`).
	Export string
	File   string // relative to the original's repository
	Line   int
	Text   string // the source line, trimmed
}

// ErrUnsupported is what Original answers for a source language it cannot read yet. A check that
// gets it fails and says which language: it never reads as "the original fails nowhere".
var ErrUnsupported = errors.New("this source language has no reader for that yet")

// Original is what gate needs to know about the original program. The language plugins of the
// `analyze` area will answer these for every language; SourceOriginal answers them for Python
// and TypeScript/JavaScript with internal/syntax until they do.
type Original interface {
	// SourceFiles are the original files the port stands in for: the unit and the repository
	// files it imports, directly or not. Absolute paths.
	SourceFiles(m *core.Manifest, moduleDir string) ([]string, error)
	// Fingerprint is the hash `record` saved in recorded-from.json (FNV-1a over the unit's
	// files, relative path and contents, in path order) and how many files went into it.
	Fingerprint(m *core.Manifest, moduleDir string) (hash string, files int, err error)
	// RaiseSites lists, per export and per constructor and method of a class, where the original
	// fails on purpose.
	RaiseSites(m *core.Manifest, moduleDir string) ([]RaiseSite, error)
}

// SourceOriginal reads the original's source files with tree-sitter.
type SourceOriginal struct{}

var _ Original = SourceOriginal{}

func sourceExtensions(l core.Lang) []string { return recording.Extensions(l) }

func hasExt(path string, exts []string) bool {
	for _, e := range exts {
		if strings.HasSuffix(path, e) {
			return true
		}
	}
	return false
}

var ignoredInUnit = map[string]bool{"node_modules": true, "target": true, ".git": true, "__pycache__": true}

// walkUnit lists the files of the unit (one file, or a folder without its dependencies and
// caches), sorted.
func walkUnit(unit string, keep func(string) bool) ([]string, error) {
	info, err := os.Stat(unit)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{unit}, nil
	}
	var files []string
	err = filepath.WalkDir(unit, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != unit && ignoredInUnit[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && keep(path) {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func (SourceOriginal) unit(m *core.Manifest, moduleDir string) (root, unit string, err error) {
	root, err = m.OriginalRoot(moduleDir)
	if err != nil {
		return "", "", err
	}
	return root, filepath.Join(root, filepath.FromSlash(m.Unit)), nil
}

// SourceFiles implements Original.
func (o SourceOriginal) SourceFiles(m *core.Manifest, moduleDir string) ([]string, error) {
	exts := sourceExtensions(m.Language)
	if exts == nil {
		return nil, fmt.Errorf("%s: %w", m.Language.DisplayName(), ErrUnsupported)
	}
	root, unit, err := o.unit(m, moduleDir)
	if err != nil {
		return nil, err
	}
	files, err := walkUnit(unit, func(p string) bool { return hasExt(p, exts) })
	if err != nil {
		return nil, err
	}
	return importedClosure(m.Language, root, files), nil
}

// sourceText is the text of the original's files, one after the other, for the checks that ask what
// the original spells out. A UTF-16 file is decoded, as `bridge` reads it.
func sourceText(files []string) string {
	var text strings.Builder
	for _, p := range files {
		if data, err := lang.ReadSource(p); err == nil {
			text.Write(data)
			text.WriteByte('\n')
		}
	}
	return text.String()
}

// Fingerprint implements Original with recording.Fingerprint, the one `record` writes
// recorded-from.json by.
func (o SourceOriginal) Fingerprint(m *core.Manifest, moduleDir string) (string, int, error) {
	hash, files, ok := recording.Fingerprint(moduleDir, m)
	if !ok {
		_, unit, err := o.unit(m, moduleDir)
		if err != nil {
			return "", 0, err
		}
		if _, err := os.Stat(unit); err != nil {
			return "", 0, err
		}
		return "", 0, fmt.Errorf("the original unit %s could not be read", m.Unit)
	}
	return hash, files, nil
}

// importedClosure adds the repository files the files import, so a change to a helper the unit
// uses makes the recording stale: recording's ImportedClosure, the one the fingerprint takes.
func importedClosure(lang core.Lang, root string, files []string) []string {
	return recording.ImportedClosure(lang, root, files)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func walk(n *sitter.Node, visit func(*sitter.Node) bool) {
	if n == nil || !visit(n) {
		return
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		walk(n.Child(i), visit)
	}
}

// RaiseSites implements Original: every `raise` of a Python export and every `throw` of a
// TS/JS one, found in the syntax tree of the function the manifest points at, so a `throw` in a
// comment, a string or another function does not count. The constructor and the methods of a
// class are looked up in that class's own body. rust-anything reads the functions only.
func (o SourceOriginal) RaiseSites(m *core.Manifest, moduleDir string) ([]RaiseSite, error) {
	lang, ok := Languages.Lookup(m.Language)
	if !ok {
		_, err := Languages.For(m.Language, m, moduleDir)
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	var out []RaiseSite
	type listed struct {
		exports []core.Export
		classes []core.Class
	}
	byFile := map[string]*listed{}
	var order []string
	in := func(file string) *listed {
		if byFile[file] == nil {
			byFile[file] = &listed{}
			order = append(order, file)
		}
		return byFile[file]
	}
	for _, e := range m.Exports {
		f := in(e.File)
		f.exports = append(f.exports, e)
	}
	for _, c := range m.Classes {
		f := in(c.File)
		f.classes = append(f.classes, c)
	}
	for _, rel := range order {
		path := filepath.Join(root, filepath.FromSlash(rel))
		src, err := os.ReadFile(path)
		if err != nil {
			continue // a missing file is the stale check's to report
		}
		// Strip any block `enable` added so its `throw e` is not counted as an original error path.
		src = []byte(block.Original(string(src)))
		g, ok := recording.Grammar(path)
		if !ok {
			continue
		}
		tree, err := syntax.Parse(g, src)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(string(src), "\n")
		add := func(name string, fn *sitter.Node) {
			for _, at := range raiseRowsFor(lang, fn, src) {
				text := ""
				if at < len(lines) {
					text = strings.TrimSpace(lines[at])
				}
				out = append(out, RaiseSite{Export: name, File: rel, Line: at + 1, Text: text})
			}
		}
		funcs := functionNodesFor(lang, tree)
		for _, e := range byFile[rel].exports {
			if fn := pickFunction(funcs, e); fn != nil {
				add(e.Name, fn.node)
			}
		}
		classes, inside := classNodes(tree), map[string]string{}
		if m.Language == core.LangTS && len(byFile[rel].classes) > 0 {
			// `export { Inner as Box }`: the manifest has the name callers see.
			for local, public := range obligations.PublicNames(root, rel) {
				for _, name := range public {
					inside[name] = local
				}
			}
		}
		for _, c := range byFile[rel].classes {
			named := core.Export{Name: c.Name, Line: c.Line}
			if local, ok := inside[c.Name]; ok {
				named.Name = local
			}
			class := pickFunction(classes, named)
			if class == nil {
				continue
			}
			members := classMembers(tree, class.node)
			ctor := constructorName(m.Language)
			if fn := members[ctor]; fn != nil {
				add(c.Name+"."+ctor, fn)
			}
			for _, e := range c.Methods {
				if fn := members[e.Name]; fn != nil {
					add(c.Name+"."+e.Name, fn)
				}
			}
		}
		tree.Close()
	}
	return out, nil
}

type funcNode struct {
	name string
	node *sitter.Node
	row  int // the row the definition starts on
}

// functionNodes lists the named functions of a file: Python `def`s, JS/TS function declarations,
// methods, and variables holding an arrow or function expression.
func functionNodes(tree *syntax.Tree) []funcNode {
	var out []funcNode
	walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_definition", "function_declaration", "generator_function_declaration", "method_definition":
			if name := n.ChildByFieldName("name"); name != nil {
				out = append(out, funcNode{tree.Text(name), n, int(n.StartPosition().Row)})
			}
		case "variable_declarator":
			if v := n.ChildByFieldName("value"); v != nil {
				switch v.Kind() {
				case "arrow_function", "function_expression", "function", "generator_function":
					if name := n.ChildByFieldName("name"); name != nil {
						out = append(out, funcNode{tree.Text(name), v, int(n.StartPosition().Row)})
					}
				}
			}
		}
		return true
	})
	return out
}

// pickFunction finds the function (or the class) an export names: the one of that name whose definition is at
// the export's line, else the nearest one (decorators and comments move the line).
func pickFunction(funcs []funcNode, e core.Export) *funcNode {
	var best *funcNode
	bestDist := -1
	for i := range funcs {
		f := &funcs[i]
		if f.name != e.Name {
			continue
		}
		d := f.row - (e.Line - 1)
		if d < 0 {
			d = -d
		}
		if bestDist < 0 || d < bestDist {
			best, bestDist = f, d
		}
	}
	return best
}

// classNodes lists the named classes of a file, those inside a function or a class too.
func classNodes(tree *syntax.Tree) []funcNode {
	var out []funcNode
	walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "class_definition", "class_declaration", "abstract_class_declaration":
			if name := n.ChildByFieldName("name"); name != nil {
				out = append(out, funcNode{tree.Text(name), n, int(n.StartPosition().Row)})
			}
		}
		return true
	})
	return out
}

// classMembers are the functions written directly in the body of a class, by name: its
// constructor and its methods, not those of a class or function inside it. The last of two
// definitions of one name is the one that runs; Python's `@overload`s come before it.
func classMembers(tree *syntax.Tree, class *sitter.Node) map[string]*sitter.Node {
	out := map[string]*sitter.Node{}
	body := class.ChildByFieldName("body")
	if body == nil {
		return out
	}
	for _, n := range syntax.NamedChildren(body) {
		if n.Kind() == "decorated_definition" {
			n = n.ChildByFieldName("definition")
		}
		if n == nil || n.Kind() != "function_definition" && n.Kind() != "method_definition" {
			continue
		}
		if name := n.ChildByFieldName("name"); name != nil {
			out[strings.Trim(tree.Text(name), `"'`)] = n
		}
	}
	return out
}

// raiseRows are the 0-based rows of every `raise` or `throw` statement inside the function.
func raiseRows(fn *sitter.Node, kind string) []int {
	var rows []int
	walk(fn, func(n *sitter.Node) bool {
		if n.Kind() == kind {
			rows = append(rows, int(n.StartPosition().Row))
		}
		return true
	})
	return rows
}

// sourceLines counts the lines of code in the original's source, as `gate` measures size: not
// blank and not a comment line (the language's Language.CodeLines). A block `enable` put in the
// file is not the original's code: an enabled unit is measured as the original it was.
func sourceLines(text string, lang core.Lang) int {
	l, ok := Languages.Lookup(lang)
	if !ok {
		return 0
	}
	return l.CodeLines(block.Original(text))
}

// Language is how gate reads a source language's original beyond what `record` reads
// (recording.Source, which also gives each file's grammar): the statement that raises, which lines
// are code, and whether the text of a port's error, as Go returned it and before any wrapper
// rebuilt it (the batch check), agrees with a recorded error. A language registers one from an
// init function in its own file (python.go, ts.go).
type Language interface {
	// RaiseKind is the node kind of a statement that raises or throws (`raise_statement`).
	RaiseKind() string
	// CodeLines counts the lines of text that are neither blank nor a comment.
	CodeLines(text string) int
	// ErrorTextAgrees is whether the error text a port returned ("Class: message") agrees
	// with the error want recorded, by the rules diff compares errors with.
	ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool
}

// Languages are the registered languages' Language parts.
var Languages = core.NewRegistry[Language](core.StepOriginal, func(l core.Lang, have []core.Lang) string {
	return fmt.Sprintf("gate reads the originals of %s; it cannot read %s's error paths and lines yet", core.ShortList(have), l.DisplayName())
})

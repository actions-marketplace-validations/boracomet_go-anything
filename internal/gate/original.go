package gate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// RaiseSite is a place where an export of the original fails on purpose.
type RaiseSite struct {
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
	// RaiseSites lists, per export, where the original fails on purpose.
	RaiseSites(m *core.Manifest, moduleDir string) ([]RaiseSite, error)
}

// SourceOriginal reads the original's source files with tree-sitter.
type SourceOriginal struct{}

var _ Original = SourceOriginal{}

func sourceExtensions(l core.Lang) []string {
	switch l {
	case core.LangPython:
		return []string{".py"}
	case core.LangTS:
		return []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}
	}
	return nil
}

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

const (
	fnvOffset = 0xcbf29ce484222325
	fnvPrime  = 0x100000001b3
)

func fnvAdd(h uint64, b []byte) uint64 {
	for _, c := range b {
		h ^= uint64(c)
		h *= fnvPrime
	}
	return h
}

// Fingerprint implements Original.
func (o SourceOriginal) Fingerprint(m *core.Manifest, moduleDir string) (string, int, error) {
	root, unit, err := o.unit(m, moduleDir)
	if err != nil {
		return "", 0, err
	}
	files, err := walkUnit(unit, func(string) bool { return true })
	if err != nil {
		return "", 0, err
	}
	files = importedClosure(m.Language, root, files)
	sort.Strings(files)
	h := uint64(fnvOffset)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", 0, err
		}
		rel, err := filepath.Rel(root, f)
		if err != nil {
			rel = f
		}
		h = fnvAdd(h, []byte(filepath.ToSlash(rel)))
		h = fnvAdd(h, []byte{0})
		h = fnvAdd(h, data)
		h = fnvAdd(h, []byte{0})
	}
	return fmt.Sprintf("%016x", h), len(files), nil
}

// importedClosure adds the repository files the files import, so a change to a helper the unit
// uses makes the recording stale.
func importedClosure(lang core.Lang, root string, files []string) []string {
	var imports func(file string, text string) []string
	switch lang {
	case core.LangPython:
		imports = func(file, text string) []string { return pythonImports(root, file, text) }
	case core.LangTS:
		imports = tsImports
	default:
		return files
	}
	seen := map[string]bool{}
	var todo []string
	for _, f := range files {
		seen[f] = true
		todo = append(todo, f)
	}
	for len(todo) > 0 {
		file := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, found := range imports(file, string(data)) {
			if !within(root, found) || seen[found] || inSkipped(found) {
				continue
			}
			seen[found] = true
			todo = append(todo, found)
		}
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func inSkipped(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		switch part {
		case "node_modules", ".git", "site-packages", "__pycache__":
			return true
		}
	}
	return false
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

var pythonImport = regexp.MustCompile(`(?m)^[ \t]*(?:from[ \t]+(\.*)([\w.]*)[ \t]+import[ \t]+\(?([\w, \t]+)|import[ \t]+([\w., \t]+))`)

// pythonImports finds the repository's own modules a Python file imports, the way `record`
// fingerprints them: `import a.b`, `from a import b` and relative forms.
func pythonImports(root, file, text string) []string {
	here := filepath.Dir(file)
	moduleFiles := func(base, dotted string) []string {
		parts := strings.FieldsFunc(dotted, func(r rune) bool { return r == '.' })
		if len(parts) == 0 {
			return nil
		}
		p := filepath.Join(append([]string{base}, parts...)...)
		var out []string
		for _, c := range []string{p + ".py", filepath.Join(p, "__init__.py")} {
			if isFile(c) {
				out = append(out, c)
			}
		}
		return out
	}
	first := func(s string) string {
		f := strings.Fields(s)
		if len(f) == 0 {
			return ""
		}
		return f[0]
	}
	var found []string
	for _, c := range pythonImport.FindAllStringSubmatch(text, -1) {
		if c[4] != "" {
			for _, module := range strings.Split(c[4], ",") {
				module = first(module)
				found = append(found, moduleFiles(here, module)...)
				found = append(found, moduleFiles(root, module)...)
			}
			continue
		}
		dots, module := len(c[1]), c[2]
		bases := []string{here, root}
		if dots > 0 {
			base := here
			for i := 1; i < dots; i++ {
				base = filepath.Dir(base)
			}
			bases = []string{base}
		}
		for _, base := range bases {
			found = append(found, moduleFiles(base, module)...)
			for _, name := range strings.Split(c[3], ",") {
				if n := first(name); n != "" {
					found = append(found, moduleFiles(base, module+"."+n)...)
				}
			}
		}
	}
	return found
}

// grammarFor picks the tree-sitter grammar of a source file.
func grammarFor(path string) (syntax.Grammar, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py":
		return syntax.Python, true
	case ".ts", ".mts", ".cts":
		return syntax.TypeScript, true
	case ".tsx":
		return syntax.TSX, true
	case ".js", ".mjs", ".cjs", ".jsx":
		return syntax.JavaScript, true
	}
	return "", false
}

var tsTries = []string{"", ".ts", ".tsx", ".mts", ".cts", ".js", ".mjs", ".cjs", "/index.ts", "/index.tsx", "/index.js", "/index.mjs"}

// tsImports finds the relative modules a TS/JS file imports, re-exports, requires or imports
// dynamically. Type-only imports are left out: they are erased.
func tsImports(file, text string) []string {
	g, ok := grammarFor(file)
	if !ok {
		return nil
	}
	tree, err := syntax.Parse(g, []byte(text))
	if err != nil {
		return nil
	}
	defer tree.Close()
	var specs []string
	walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_statement", "export_statement":
			src := n.ChildByFieldName("source")
			if src == nil {
				return true
			}
			if strings.HasPrefix(strings.TrimSpace(tree.Text(n)), "import type") || strings.HasPrefix(strings.TrimSpace(tree.Text(n)), "export type") {
				return false
			}
			specs = append(specs, stringValue(tree.Text(src)))
		case "call_expression":
			fn := n.ChildByFieldName("function")
			args := n.ChildByFieldName("arguments")
			if fn == nil || args == nil || args.NamedChildCount() == 0 {
				return true
			}
			if name := tree.Text(fn); name == "require" || name == "import" {
				if a := args.NamedChild(0); a != nil && a.Kind() == "string" {
					specs = append(specs, stringValue(tree.Text(a)))
				}
			}
		}
		return true
	})
	var out []string
	for _, spec := range specs {
		if !strings.HasPrefix(spec, ".") {
			continue
		}
		base := filepath.Join(filepath.Dir(file), spec)
		cands := make([]string, 0, len(tsTries)+1)
		for _, t := range tsTries {
			cands = append(cands, base+t)
		}
		if ext := filepath.Ext(base); ext == ".js" || ext == ".mjs" || ext == ".cjs" {
			cands = append(cands, strings.TrimSuffix(base, ext)+".ts")
		}
		for _, c := range cands {
			if isFile(c) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

func stringValue(lit string) string {
	if len(lit) >= 2 {
		return lit[1 : len(lit)-1]
	}
	return lit
}

// walk visits n and its children depth first while visit returns true.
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
// comment, a string or another function does not count.
func (o SourceOriginal) RaiseSites(m *core.Manifest, moduleDir string) ([]RaiseSite, error) {
	if m.Language != core.LangPython && m.Language != core.LangTS {
		return nil, fmt.Errorf("%s: %w", m.Language.DisplayName(), ErrUnsupported)
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	var out []RaiseSite
	byFile := map[string][]core.Export{}
	var order []string
	for _, e := range m.Exports {
		if _, ok := byFile[e.File]; !ok {
			order = append(order, e.File)
		}
		byFile[e.File] = append(byFile[e.File], e)
	}
	for _, rel := range order {
		path := filepath.Join(root, filepath.FromSlash(rel))
		src, err := os.ReadFile(path)
		if err != nil {
			continue // a missing file is the stale check's to report
		}
		g, ok := grammarFor(path)
		if !ok {
			continue
		}
		tree, err := syntax.Parse(g, src)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(string(src), "\n")
		funcs := functionNodes(tree)
		for _, e := range byFile[rel] {
			fn := pickFunction(funcs, e)
			if fn == nil {
				continue
			}
			for _, at := range raiseRows(fn.node, m.Language) {
				text := ""
				if at < len(lines) {
					text = strings.TrimSpace(lines[at])
				}
				out = append(out, RaiseSite{Export: e.Name, File: rel, Line: at + 1, Text: text})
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

// pickFunction finds the function an export names: the one of that name whose definition is at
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

// raiseRows are the 0-based rows of every `raise` or `throw` statement inside the function.
func raiseRows(fn *sitter.Node, lang core.Lang) []int {
	kind := "throw_statement"
	if lang == core.LangPython {
		kind = "raise_statement"
	}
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
// blank and not a comment line.
func sourceLines(text string, lang core.Lang) int {
	n := 0
	inBlock := false
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		if lang == core.LangTS {
			if inBlock {
				if i := strings.Index(l, "*/"); i >= 0 {
					inBlock = false
					l = strings.TrimSpace(l[i+2:])
				} else {
					continue
				}
			}
			if strings.HasPrefix(l, "/*") {
				if i := strings.Index(l, "*/"); i >= 0 {
					l = strings.TrimSpace(l[i+2:])
				} else {
					inBlock = true
					continue
				}
			}
			if l == "" || strings.HasPrefix(l, "//") {
				continue
			}
			n++
			continue
		}
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		n++
	}
	return n
}

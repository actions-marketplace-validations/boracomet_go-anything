package gate

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/pin"
)

// Folders of a port module that hold no Go the build compiles.
var skippedDirs = map[string]bool{
	".git": true, "node_modules": true, "build": true, "python": true, ".go-anything": true,
	"testdata": true, "target": true, "__pycache__": true,
}

// goFile is one Go source file of the port module, parsed.
type goFile struct {
	Path string // absolute
	Rel  string // relative to the module, with /
	Src  []byte
	Fset *token.FileSet
	AST  *ast.File
	// ParseErr is the first syntax error; AST still holds what could be read.
	ParseErr error
	Test     bool // a _test.go file
	// Generated: a file the tool writes, at the place it writes it (codegen.GeneratedGoFiles, and
	// the helper `record --pin-clock` writes): known by where it is, never by its contents, as
	// rust-anything's `is_generated` (src/gate.rs:296-302). It is not the port and the checks about
	// the port's own code leave it out, so a file an older `bridge` wrote is not read as port code.
	Generated bool
	// Stale: a Generated file whose contents are not what this go-anything writes there: older,
	// or changed by hand. The `generated` check names it.
	Stale bool

	lines []string
	// comments maps a line to the text of every comment that starts or runs through it.
	comments map[int][]string
}

// generatedFiles are the Go files the tool writes into a port module, by path relative to the
// module, with what this go-anything writes there: what `bridge` writes (codegen.GeneratedGoFiles)
// and the pinned helper of `record --pin-clock` (rust-anything's `src/port/pinned.rs`). err is
// codegen's, when the manifest does not say what `bridge` writes; the helper is in the map anyway.
func generatedFiles(m *core.Manifest) (map[string][]byte, error) {
	files, err := codegen.GeneratedGoFiles(m)
	if files == nil {
		files = map[string][]byte{}
	}
	files[pin.HelperPath] = pin.HelperGo
	return files, err
}

// loadGoFiles reads and parses every Go file of the module, hidden folders and ignored files
// included: `go build` does not look at `.gitignore`, so neither may the guard. A file at one of
// the paths of `generated` (relative to the module, with /) is marked Generated, whatever it
// holds, and Stale when it does not hold exactly those contents. Files are ordered by path.
func loadGoFiles(moduleDir string, generated map[string][]byte) []*goFile {
	var files []*goFile
	_ = filepath.WalkDir(moduleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(moduleDir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		f := parseGoFile(path, rel)
		if want, ok := generated[rel]; ok {
			f.Generated = true
			f.Stale = !bytes.Equal(want, f.Src)
		}
		files = append(files, f)
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Rel < files[j].Rel })
	return files
}

func parseGoFile(path, rel string) *goFile {
	f := &goFile{Path: path, Rel: rel, Test: strings.HasSuffix(rel, "_test.go"), comments: map[int][]string{}}
	src, err := os.ReadFile(path)
	if err != nil {
		f.ParseErr = err
		return f
	}
	f.Src = src
	f.lines = strings.Split(string(src), "\n")
	f.Fset = token.NewFileSet()
	f.AST, f.ParseErr = parser.ParseFile(f.Fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if f.AST != nil {
		for _, g := range f.AST.Comments {
			for _, c := range g.List {
				start, end := f.Fset.Position(c.Pos()).Line, f.Fset.Position(c.End()).Line
				for l := start; l <= end; l++ {
					f.comments[l] = append(f.comments[l], c.Text)
				}
			}
		}
	}
	return f
}

// production returns the files that are the port's own code compiled into it: not tests, not
// what bridge generates.
func production(files []*goFile) []*goFile {
	var out []*goFile
	for _, f := range files {
		if !f.Test && !f.Generated {
			out = append(out, f)
		}
	}
	return out
}

// owned returns the files that are not generated: the port's code and its tests.
func owned(files []*goFile) []*goFile {
	var out []*goFile
	for _, f := range files {
		if !f.Generated {
			out = append(out, f)
		}
	}
	return out
}

// differsFromGenerated names the generated files whose contents are not what this go-anything
// writes there: written by an older one, or changed. They are not read as port code (code hidden
// in one is not the port's), and someone should know.
func differsFromGenerated(files []*goFile, generated map[string][]byte) []string {
	var out []string
	for _, f := range files {
		if _, ok := generated[f.Rel]; ok && f.Stale {
			out = append(out, f.Rel)
		}
	}
	return out
}

// parseProblems names the files that could not be read as Go, in the order of the files.
func parseProblems(files []*goFile) []string {
	var out []string
	for _, f := range files {
		if f.ParseErr != nil {
			out = append(out, f.Rel+": "+firstLine(f.ParseErr.Error()))
		}
	}
	return out
}

func firstLine(s string) string {
	first, _, _ := strings.Cut(s, "\n")
	return first
}

func (f *goFile) line(pos token.Pos) int { return f.Fset.Position(pos).Line }

func (f *goFile) at(pos token.Pos) string { return f.Rel + ":" + itoa(f.line(pos)) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// isLineComment reports whether the source line is nothing but a `//` comment.
func (f *goFile) isLineComment(line int) bool {
	if line < 1 || line > len(f.lines) {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(f.lines[line-1]), "//")
}

// reasonMarker looks for `marker` followed by a reason in a real comment on `line` or in the
// comment lines directly above it; text in a string never counts. A marker without a reason
// excuses nothing and is reported as bare.
func (f *goFile) reasonMarker(marker string, line int) (marked, bare bool) {
	check := func(l int) {
		for _, text := range f.comments[l] {
			if i := strings.Index(text, marker); i >= 0 {
				if hasReason(text[i+len(marker):]) {
					marked = true
				} else {
					bare = true
				}
			}
		}
	}
	check(line)
	for l := line - 1; f.isLineComment(l); l-- {
		check(l)
	}
	return marked, bare && !marked
}

// markerLines are the lines that carry a real comment with the marker and a reason.
func (f *goFile) markerLines(marker string) (marked, bare []int) {
	var lines []int
	for l := range f.comments {
		lines = append(lines, l)
	}
	sort.Ints(lines)
	for _, l := range lines {
		for _, text := range f.comments[l] {
			if i := strings.Index(text, marker); i >= 0 {
				if hasReason(text[i+len(marker):]) {
					marked = append(marked, l)
				} else {
					bare = append(bare, l)
				}
				break
			}
		}
	}
	return marked, bare
}

// hasReason: some letters or digits after the marker, not an empty comment.
func hasReason(text string) bool {
	n := 0
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n >= 3
}

// enclosingFunc finds the function declaration whose body holds pos.
func enclosingFunc(f *goFile, pos token.Pos) *ast.FuncDecl {
	if f.AST == nil {
		return nil
	}
	var found *ast.FuncDecl
	for _, d := range f.AST.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Pos() <= pos && pos <= fd.End() {
			found = fd
		}
	}
	return found
}

// importAliases maps the local name of each import to its path (`exec` -> `os/exec`); a dot or
// blank import has no name to map and is returned by path in dotOrBlank.
func importAliases(f *goFile) (alias map[string]string, byPath map[string]*ast.ImportSpec) {
	alias = map[string]string{}
	byPath = map[string]*ast.ImportSpec{}
	if f.AST == nil {
		return
	}
	for _, imp := range f.AST.Imports {
		path := unquote(imp.Path.Value)
		byPath[path] = imp
		name := lastElem(path)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		alias[name] = path
	}
	return
}

func lastElem(path string) string {
	name := path[strings.LastIndex(path, "/")+1:]
	// A major version suffix names the package before it: example.com/x/v2.
	if len(name) >= 2 && name[0] == 'v' && isDigits(name[1:]) {
		trimmed := strings.TrimSuffix(path, "/"+name)
		return trimmed[strings.LastIndex(trimmed, "/")+1:]
	}
	// gopkg.in/yaml.v3 is package yaml.
	if i := strings.LastIndex(name, ".v"); i > 0 && isDigits(name[i+2:]) {
		name = name[:i]
	}
	return name
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func unquote(lit string) string {
	if len(lit) >= 2 && (lit[0] == '"' || lit[0] == '`') {
		return lit[1 : len(lit)-1]
	}
	return lit
}

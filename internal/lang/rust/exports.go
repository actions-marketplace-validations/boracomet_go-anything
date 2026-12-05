package rust

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/syntax"
)

// Param is a parameter of a public function.
type Param struct {
	Name string
	Type *Type
}

// Func is a public function of a file, with what `bridge` needs to judge it.
type Func struct {
	Name    string
	Line    int
	Params  []Param
	Returns *Type // nil for a function that returns `()`
	// Kept is why the function stays in Rust, empty when it can cross the bridge.
	Kept string
}

var printMacro = regexp.MustCompile(`\b(print|println)!\s*[(\[{]`)

// errMacro writes to standard error, which no recording reads (rust-anything keeps a Go `log.` or
// `os.Stderr` writer the same way, tests/unobserved_effects.rs).
var errMacro = regexp.MustCompile(`\b(eprint|eprintln|dbg)!\s*[(\[{]|\bstd::io::stderr\s*\(|\bio::stderr\s*\(`)

// Functions reads the top-level `pub fn`s of one file's text.
func Functions(source []byte) ([]Func, error) {
	tree, err := syntax.Parse(syntax.Rust, source)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	var out []Func
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() != "function_item" {
			continue
		}
		public := false
		var modifiers string
		for _, c := range syntax.Children(n) {
			switch c.Kind() {
			case "visibility_modifier":
				public = syntax.Text(c, source) == "pub"
			case "function_modifiers":
				modifiers = syntax.Text(c, source)
			}
		}
		if !public {
			continue
		}
		f := Func{Name: syntax.Text(syntax.Field(n, "name"), source), Line: syntax.Line(n)}
		if rt := syntax.Field(n, "return_type"); rt != nil {
			f.Returns = readType(rt, source)
			if f.Returns.Name == "()" {
				f.Returns = nil
			}
		}
		if params := syntax.Field(n, "parameters"); params != nil {
			for _, p := range syntax.NamedChildren(params) {
				switch p.Kind() {
				case "parameter":
					name := syntax.Text(syntax.Field(p, "pattern"), source)
					f.Params = append(f.Params, Param{Name: strings.TrimPrefix(name, "mut "), Type: readType(syntax.Field(p, "type"), source)})
				case "line_comment", "block_comment", "attribute_item":
				default:
					f.Kept = "takes a parameter written as `" + syntax.Text(p, source) + "`, which the bridge does not read"
				}
			}
		}
		body := ""
		if b := syntax.Field(n, "body"); b != nil {
			body = syntax.Text(b, source)
		}
		switch {
		case f.Kept != "":
		case syntax.Field(n, "type_parameters") != nil:
			f.Kept = "is generic: the bridge needs one concrete signature"
		case strings.Contains(modifiers, "async"):
			f.Kept = "is `async`: a future crosses no bridge yet"
		case strings.Contains(modifiers, "unsafe"):
			f.Kept = "is `unsafe`: its contract is the caller's, which the recording cannot check"
		case strings.Contains(modifiers, "extern"):
			f.Kept = "is `extern`: it is a C ABI function already"
		case printMacro.MatchString(body):
			f.Kept = "prints to standard output, which the Rust driver does not capture yet"
		case errMacro.MatchString(body):
			f.Kept = "prints to standard error (`" + strings.TrimRight(errMacro.FindString(body), "([{ ") + "`): the recording only compares return values, not output"
		default:
			f.Kept = effectReason(len(f.Params), body)
		}
		if f.Kept == "" {
			for _, p := range f.Params {
				if _, why := Dialect(p.Type, false); why != "" {
					f.Kept = why
					break
				}
			}
		}
		if f.Kept == "" && f.Returns != nil {
			if _, why := Dialect(f.Returns, true); why != "" {
				f.Kept = why
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// Crate is the library crate that holds a file.
type Crate struct {
	// Dir is the crate's folder (it holds Cargo.toml), absolute.
	Dir string
	// Package is the package name in Cargo.toml, Lib the library's name as code writes it
	// (`[lib] name`, else the package name with `-` as `_`).
	Package, Lib string
	// LibFile is the library's root file (`src/lib.rs` unless `[lib] path` says otherwise),
	// relative to Dir with `/`.
	LibFile string
	// Deps are the names in [dependencies]: a crate without any builds with no registry.
	Deps []string
}

// tomlKey is a `key = "value"` line (or a 'literal' value), a comment after it allowed.
var tomlKey = regexp.MustCompile(`^\s*([A-Za-z_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)

// CrateOf is the crate of a file: the nearest folder above it, inside root, with a Cargo.toml
// that has a [package].
func CrateOf(root, file string) (*Crate, error) {
	dir := filepath.Dir(filepath.Join(root, filepath.FromSlash(file)))
	rootAbs, _ := filepath.Abs(root)
	for {
		abs, _ := filepath.Abs(dir)
		if data, err := os.ReadFile(filepath.Join(abs, "Cargo.toml")); err == nil {
			if c := readCargo(abs, string(data)); c != nil {
				return c, nil
			}
		}
		if abs == rootAbs || filepath.Dir(abs) == abs || !strings.HasPrefix(abs, rootAbs) {
			break
		}
		dir = filepath.Dir(abs)
	}
	return nil, fmt.Errorf("%s is in no Rust package: no Cargo.toml with a [package] above it", file)
}

func readCargo(dir, text string) *Crate {
	c := &Crate{Dir: dir, LibFile: "src/lib.rs"}
	section := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			// `[package] # a comment`: the header ends at its `]`.
			if end := strings.Index(line, "]"); end > 0 {
				line = line[:end]
			}
			section = strings.TrimSpace(strings.Trim(line, "[] \t"))
			continue
		}
		m := tomlKey.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		m[2] += m[3]
		switch {
		case section == "package" && m[1] == "name":
			c.Package = m[2]
		case section == "lib" && m[1] == "name":
			c.Lib = m[2]
		case section == "lib" && m[1] == "path":
			c.LibFile = filepath.ToSlash(filepath.Clean(m[2]))
		}
	}
	if c.Package == "" {
		return nil
	}
	if c.Lib == "" {
		c.Lib = strings.ReplaceAll(c.Package, "-", "_")
	}
	c.Deps = cargoDeps(text, "dependencies")
	return c
}

// ModulePath is the path code outside the crate calls a file's functions by: “ for the
// library's root file, `a::b` for `src/a/b.rs` (or `src/a/b/mod.rs`). It fails when the crate
// has no library, the file is not the library's, or a module on the way is not `pub`.
func (c *Crate) ModulePath(file string) (string, error) {
	abs, _ := filepath.Abs(file)
	rel, err := filepath.Rel(c.Dir, abs)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if _, err := os.Stat(filepath.Join(c.Dir, filepath.FromSlash(c.LibFile))); err != nil {
		return "", fmt.Errorf("the package `%s` has no library (%s): a binary crate's functions cannot be called from outside it", c.Package, c.LibFile)
	}
	if rel == c.LibFile {
		return "", nil
	}
	base := strings.TrimSuffix(c.LibFile, filepath.Base(c.LibFile)) // `src/`
	if !strings.HasPrefix(rel, base) || !strings.HasSuffix(rel, ".rs") {
		return "", fmt.Errorf("%s is not a module of the library %s", rel, c.LibFile)
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(rel, base), ".rs")
	inner = strings.TrimSuffix(inner, "/mod")
	segments := strings.Split(inner, "/")
	parent := c.LibFile
	for i, seg := range segments {
		text, err := os.ReadFile(filepath.Join(c.Dir, filepath.FromSlash(parent)))
		if err != nil {
			return "", err
		}
		decl := regexp.MustCompile(`(?m)^\s*(pub(\([^)]*\))?\s+)?mod\s+` + regexp.QuoteMeta(seg) + `\s*;`).FindStringSubmatch(string(text))
		if decl == nil {
			return "", fmt.Errorf("%s declares no `mod %s;`, so %s is not part of the library", parent, seg, rel)
		}
		if strings.TrimSpace(decl[1]) != "pub" {
			return "", fmt.Errorf("module `%s` is not `pub` in %s, so its functions cannot be called from outside the crate", seg, parent)
		}
		dir := base + strings.Join(segments[:i+1], "/")
		parent = dir + ".rs"
		if _, err := os.Stat(filepath.Join(c.Dir, filepath.FromSlash(parent))); err != nil {
			parent = dir + "/mod.rs"
		}
	}
	return strings.Join(segments, "::"), nil
}

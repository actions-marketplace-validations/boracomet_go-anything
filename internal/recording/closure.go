package recording

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// ImportedClosure is the unit's files and the repository files they import, directly or not:
// what a recording depends on (rust-anything's `imported_closure`). A change to a helper the
// unit calls changes what the original does, so the recording's fingerprint covers these too.
// TS/JS follows relative imports, re-exports, `require` and dynamic `import` (type-only imports
// are erased and left out); Python follows `import a.b`, `from a import b` and the relative
// forms, from the importing file's folder and from the repository root. Files outside root, and
// under node_modules, .git, site-packages or __pycache__, are not followed.
func ImportedClosure(lang core.Lang, root string, files []string) []string {
	var imports func(file, text string) []string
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
		if !seen[f] {
			seen[f] = true
			todo = append(todo, f)
		}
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

// pythonImports finds the repository's own modules a Python file imports.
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
		if f := strings.Fields(s); len(f) > 0 {
			return f[0]
		}
		return ""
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
			// `from pkg import sub`: a name that is itself a module.
			for _, name := range strings.Split(c[3], ",") {
				if n := first(name); n != "" {
					found = append(found, moduleFiles(base, module+"."+n)...)
				}
			}
		}
	}
	return found
}

func grammarFor(path string) (syntax.Grammar, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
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
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		switch n.Kind() {
		case "import_statement", "export_statement":
			if src := n.ChildByFieldName("source"); src != nil {
				head := strings.TrimSpace(tree.Text(n))
				if !strings.HasPrefix(head, "import type") && !strings.HasPrefix(head, "export type") {
					specs = append(specs, unquoteSpec(tree.Text(src)))
				}
				return
			}
		case "call_expression":
			fn, args := n.ChildByFieldName("function"), n.ChildByFieldName("arguments")
			if fn != nil && args != nil && args.NamedChildCount() > 0 {
				if name := tree.Text(fn); name == "require" || name == "import" {
					if a := args.NamedChild(0); a != nil && a.Kind() == "string" {
						specs = append(specs, unquoteSpec(tree.Text(a)))
					}
				}
			}
		}
		for i := uint(0); i < n.ChildCount(); i++ {
			if c := n.Child(i); c != nil {
				walk(c)
			}
		}
	}
	walk(tree.Root())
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

func unquoteSpec(lit string) string {
	if len(lit) >= 2 {
		return lit[1 : len(lit)-1]
	}
	return lit
}

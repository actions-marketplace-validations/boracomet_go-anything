package recording

import (
	"path/filepath"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangPython, pythonSource{}) }

// pythonSource is Python's Source: `import` and `from ... import` statements, the `re` module,
// ints passed for floats, keyword arguments.
type pythonSource struct{}

func (pythonSource) Imports(root, file, text string) []string { return pythonImports(root, file, text) }

func (pythonSource) UsesRegex(source string) bool {
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Python, b)
	if err != nil {
		return false
	}
	defer tree.Close()
	found := false
	isRegexMod := func(name string) bool {
		return name == "re" || name == "regex" || strings.HasPrefix(name, "re.") || strings.HasPrefix(name, "regex.")
	}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		if found {
			return false
		}
		switch n.Kind() {
		case "import_statement":
			for _, child := range syntax.NamedChildren(n) {
				target := child
				if child.Kind() == "aliased_import" {
					target = syntax.Field(child, "name")
				}
				if target != nil && isRegexMod(strings.TrimSpace(syntax.Text(target, b))) {
					found = true
					return false
				}
			}
		case "import_from_statement":
			if mod := syntax.Field(n, "module_name"); mod != nil {
				if isRegexMod(strings.TrimSpace(syntax.Text(mod, b))) {
					found = true
					return false
				}
			}
		case "call":
			if fn := syntax.Field(n, "function"); fn != nil {
				t := strings.TrimSpace(syntax.Text(fn, b))
				if t == "re.compile" || t == "regex.compile" {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func (pythonSource) Extensions() []string { return []string{".py"} }

func (pythonSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.Python, strings.ToLower(filepath.Ext(path)) == ".py"
}

func (pythonSource) IntsForFloats() bool    { return true }
func (pythonSource) KeywordArguments() bool { return true }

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

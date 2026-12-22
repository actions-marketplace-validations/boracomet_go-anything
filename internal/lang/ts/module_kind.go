package ts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
)

// ScanIn is ScanFile for a file of the repository at root, where its package.json says how Node
// loads it: a `return` outside a function ends a CommonJS file, and is a syntax error anywhere else.
func (*Plugin) ScanIn(root, path, text string) *lang.FileFacts {
	facts := ScanFile(path, text)
	if facts.ParseErrors == 0 && StrayReturn(root, path, text) > 0 {
		facts.ParseErrors = 1
	}
	return facts
}

// StrayReturn is the line of a `return` outside every function that stops the file from loading, 0
// when there is none. The grammar accepts one anywhere, as Node does in a CommonJS file only.
func StrayReturn(root, path, text string) int {
	if !strings.Contains(text, "return") {
		return 0
	}
	f := parseFile(path, ScriptOf(path, text))
	if f == nil {
		return 0
	}
	defer f.close()
	at := 0
	walkNodes(f.root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "arrow_function", "method_definition":
			return false
		case "return_statement":
			if at == 0 {
				at = line(n)
			}
		}
		return at == 0
	})
	if at == 0 || !f.moduleSyntax() && runsAsCommonJS(root, path) {
		return 0
	}
	return at
}

// moduleSyntax: the file imports or exports the way only an ES module can.
func (f *file) moduleSyntax() bool {
	for _, st := range named(f.root()) {
		if st.Kind() == "import_statement" || st.Kind() == "export_statement" {
			return true
		}
	}
	return false
}

// runsAsCommonJS says whether Node runs a file as CommonJS by its name: `.cjs` always, `.js` unless
// the nearest package.json says `"type": "module"`, no other extension. That package.json may sit
// above root, as Node looks there too, but not past the node_modules folder a package is installed
// in. One that cannot be read or does not parse decides nothing, so the strict reading stands.
func runsAsCommonJS(root, path string) bool {
	full := filepath.Join(root, filepath.FromSlash(path))
	if abs, err := filepath.Abs(full); err == nil {
		full = abs
	}
	switch filepath.Ext(full) {
	case ".cjs":
		return true
	case ".js":
	default:
		return false
	}
	for dir := filepath.Dir(full); filepath.Base(dir) != "node_modules"; dir = filepath.Dir(dir) {
		manifest := filepath.Join(dir, "package.json")
		if st, err := os.Stat(manifest); err == nil && st.Mode().IsRegular() {
			data, err := os.ReadFile(manifest)
			if err != nil || !utf8.Valid(data) {
				return false
			}
			var value any
			if json.Unmarshal([]byte(strings.TrimPrefix(string(data), "\ufeff")), &value) != nil {
				return false
			}
			object, _ := value.(map[string]any)
			return object["type"] != "module"
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return true
}

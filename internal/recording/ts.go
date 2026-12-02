package recording

import (
	"path/filepath"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangTS, tsSource{}) }

// tsSource is TS/JS's Source: relative imports, re-exports, `require` and dynamic `import`
// (type-only imports are erased and not followed), `RegExp(` and regex literals.
type tsSource struct{}

func (tsSource) Imports(_, file, text string) []string { return tsImports(file, text) }

func (tsSource) UsesRegex(source string) bool {
	return strings.Contains(source, "RegExp(") || jsRegexLiteral(source)
}

func (tsSource) Extensions() []string {
	return []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}
}
func (tsSource) IntsForFloats() bool { return false }

func (tsSource) Grammar(path string) (syntax.Grammar, bool) { return grammarFor(path) }

func (tsSource) KeywordArguments() bool { return false }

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

// jsRegexLiteral finds `/.../flags` after `=`, `(`, `,`, `:`, `!`, `&`, `|`, `?`, `{`, `;`,
// `return` or a line start.
func jsRegexLiteral(source string) bool {
	for i := 0; i < len(source); i++ {
		if source[i] != '/' {
			continue
		}
		j := i - 1
		for j >= 0 && (source[j] == ' ' || source[j] == '\t' || source[j] == '\r' || source[j] == '\n') {
			j--
		}
		after := j < 0 || strings.ContainsRune("=(,:!&|?{;", rune(source[j])) || strings.HasSuffix(source[:j+1], "return") || source[j] == '\n'
		if !after || i+1 >= len(source) {
			continue
		}
		c := source[i+1]
		if c == '/' || c == '*' || c == ' ' || c == '\n' || c == '\t' {
			continue
		}
		if end := strings.IndexAny(source[i+2:], "/\n"); end >= 0 && source[i+2+end] == '/' {
			return true
		}
	}
	return false
}

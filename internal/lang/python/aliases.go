package python

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// moduleBindingCounts is how often the module binds each name, in its blocks too: assignments,
// imports, `type` statements, functions, classes, loops, `with` and `except`. What a function or a
// class body binds is its own.
func moduleBindingCounts(root *sitter.Node, s src) map[string]int {
	out := map[string]int{}
	var target func(n *sitter.Node)
	target = func(n *sitter.Node) {
		if n = unwrapParens(n); n == nil {
			return
		}
		switch n.Kind() {
		case "identifier":
			out[s.text(n)]++
		case "tuple_pattern", "list_pattern", "pattern_list", "list_splat_pattern", "as_pattern_target":
			for _, c := range syntax.NamedChildren(n) {
				target(c)
			}
		}
	}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_definition", "class_definition":
			target(syntax.Field(n, "name"))
			return false
		case "lambda":
			return false
		case "type_alias_statement":
			if left := syntax.Field(n, "left"); left != nil {
				name, _, _ := strings.Cut(s.text(left), "[")
				out[strings.TrimSpace(name)]++
			}
		case "assignment":
			if syntax.Field(n, "right") != nil {
				target(syntax.Field(n, "left"))
			}
		case "augmented_assignment", "for_statement":
			target(syntax.Field(n, "left"))
		case "named_expression":
			target(syntax.Field(n, "name"))
		case "as_pattern":
			target(syntax.Field(n, "alias"))
		case "import_statement", "import_from_statement", "future_import_statement":
			module := syntax.Field(n, "module_name")
			for _, c := range syntax.NamedChildren(n) {
				switch {
				case module != nil && c.Id() == module.Id():
				case c.Kind() == "aliased_import":
					target(syntax.Field(c, "alias"))
				case c.Kind() == "dotted_name":
					first, _, _ := strings.Cut(s.text(c), ".")
					out[first]++
				}
			}
		}
		return true
	})
	return out
}

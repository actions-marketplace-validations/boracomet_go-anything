package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// How many times each name is bound in the file (declaration, parameter, `catch`, import, function
// or class name), and which names are parameters. Scopes are not followed: a name bound only once
// stands for the same thing everywhere, so its origin is proven; a name bound several times can
// stand for something else depending on the place, so its origin is unknown. rust-anything's
// `ts/bindings.rs`.
type bindings struct {
	counts map[string]int
	// params are the names bound by a function parameter: their value comes from the caller.
	params map[string]bool
}

// isAmbiguous: the name is bound more than once in the file.
func (b *bindings) isAmbiguous(name string) bool { return b.counts[name] > 1 }

// count is how many times the name is bound in the file.
func (b *bindings) count(name string) int { return b.counts[name] }

// isBound: the name is bound at least once in the file.
func (b *bindings) isBound(name string) bool { return b.counts[name] > 0 }

// isParam: the name is (at least once) a function parameter.
func (b *bindings) isParam(name string) bool { return b.params[name] }

func (c *collector) readBindings(root *sitter.Node) *bindings {
	b := &bindings{counts: map[string]int{}, params: map[string]bool{}}
	bind := func(p *sitter.Node, param bool) {
		var names []string
		c.bindingNames(p, &names, 0)
		for _, n := range names {
			b.counts[n]++
			if param {
				b.params[n] = true
			}
		}
	}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "variable_declarator":
			bind(field(n, "name"), false)
		case "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "class_declaration", "abstract_class_declaration", "class":
			if id := field(n, "name"); id != nil {
				b.counts[c.nodeText(id)]++
			}
		case "formal_parameters":
			for _, p := range children(n) {
				if p.Kind() == "identifier" {
					bind(p, true)
				} else {
					bind(p, true)
				}
			}
		case "arrow_function":
			if p := field(n, "parameter"); p != nil {
				bind(p, true)
			}
		case "catch_clause":
			bind(field(n, "parameter"), false)
		case "import_specifier":
			if a := field(n, "alias"); a != nil {
				b.counts[c.nodeText(a)]++
			} else if name := field(n, "name"); name != nil {
				b.counts[c.nodeText(name)]++
			}
		case "import_clause":
			for _, part := range children(n) {
				switch part.Kind() {
				case "identifier":
					b.counts[c.nodeText(part)]++
				case "namespace_import":
					if id := firstNamed(part); id != nil {
						b.counts[c.nodeText(id)]++
					}
				}
			}
		case "import_require_clause":
			if id := firstNamed(n); id != nil {
				b.counts[c.nodeText(id)]++
			}
		}
		return true
	})
	return b
}

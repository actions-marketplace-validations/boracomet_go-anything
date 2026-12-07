// Package java holds the obligations detectors of Java: the routes of a Spring MVC application
// (@RestController and @Controller classes, their @RequestMapping and @GetMapping family) and
// the environment variables the code reads (System.getenv, @Value placeholders, Environment
// lookups). They are written as the PHP, Python and TypeScript detectors are: closed-world, a
// form they cannot read is an unenumerated site, never silence (docs/pitfalls.md, "Obligations").
package java

import (
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// parsed is a Java file's tree, or nil with the reason it could not be read.
func parsed(f *obligations.File) (*syntax.Tree, string) {
	tree, err := f.Tree()
	if err != nil {
		return nil, "the file could not be parsed: " + err.Error()
	}
	return tree, ""
}

// literal is the value of a Java string literal, or of a `+` of string literals. ok is false for
// anything else: a constant, a method call, a text block with escapes it cannot read.
func literal(n *sitter.Node, src []byte) (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind() {
	case "parenthesized_expression":
		kids := syntax.NamedChildren(n)
		if len(kids) != 1 {
			return "", false
		}
		return literal(kids[0], src)
	case "binary_expression":
		op := n.ChildByFieldName("operator")
		if op == nil || syntax.Text(op, src) != "+" {
			return "", false
		}
		l, ok := literal(n.ChildByFieldName("left"), src)
		if !ok {
			return "", false
		}
		r, ok := literal(n.ChildByFieldName("right"), src)
		if !ok {
			return "", false
		}
		return l + r, true
	case "string_literal":
		text := syntax.Text(n, src)
		if strings.HasPrefix(text, `"""`) {
			// A text block: no route or variable name is written that way; read it plainly.
			body := strings.TrimSuffix(strings.TrimPrefix(text, `"""`), `"""`)
			if strings.Contains(body, `\`) {
				return "", false
			}
			if i := strings.IndexByte(body, '\n'); i >= 0 {
				body = body[i+1:]
			}
			return strings.TrimSpace(body), true
		}
		if len(text) < 2 {
			return "", false
		}
		body := text[1 : len(text)-1]
		if !strings.Contains(body, `\`) {
			return body, true
		}
		out, err := strconv.Unquote(`"` + body + `"`)
		if err != nil {
			return "", false
		}
		return out, true
	}
	return "", false
}

// simpleName is the last segment of a type or annotation name: `GetMapping` for
// `org.springframework.web.bind.annotation.GetMapping`.
func simpleName(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	text := syntax.Text(n, src)
	if i := strings.LastIndexByte(text, '.'); i >= 0 {
		text = text[i+1:]
	}
	return strings.TrimSpace(text)
}

// annotation is one annotation on a declaration.
type annotation struct {
	name string
	node *sitter.Node
	// value is the annotation's single unnamed argument (`@GetMapping("/x")`), nil for none.
	value *sitter.Node
	// pairs are its named arguments (`path = "/x"`).
	pairs map[string]*sitter.Node
}

// annotations are the annotations in the `modifiers` of a declaration.
func annotations(decl *sitter.Node, src []byte) []annotation {
	var out []annotation
	for _, k := range syntax.NamedChildren(decl) {
		if k.Kind() != "modifiers" {
			continue
		}
		for _, a := range syntax.NamedChildren(k) {
			switch a.Kind() {
			case "marker_annotation":
				out = append(out, annotation{name: simpleName(a.ChildByFieldName("name"), src), node: a, pairs: map[string]*sitter.Node{}})
			case "annotation":
				an := annotation{name: simpleName(a.ChildByFieldName("name"), src), node: a, pairs: map[string]*sitter.Node{}}
				if args := a.ChildByFieldName("arguments"); args != nil {
					for _, arg := range syntax.NamedChildren(args) {
						if arg.Kind() == "element_value_pair" {
							if key := arg.ChildByFieldName("key"); key != nil {
								an.pairs[syntax.Text(key, src)] = arg.ChildByFieldName("value")
							}
							continue
						}
						if arg.Kind() == "line_comment" || arg.Kind() == "block_comment" {
							continue
						}
						an.value = arg
					}
				}
				out = append(out, an)
			}
		}
	}
	return out
}

// find is the annotation of that simple name, if the declaration has it.
func find(list []annotation, name string) (annotation, bool) {
	for _, a := range list {
		if a.name == name {
			return a, true
		}
	}
	return annotation{}, false
}

// stringValues reads an annotation value that is a string or an array of strings: `"/x"`,
// `{"/x", "/y"}`. ok is false when one element is not a literal.
func stringValues(n *sitter.Node, src []byte) ([]string, bool) {
	if n == nil {
		return nil, true
	}
	if n.Kind() == "element_value_array_initializer" {
		var out []string
		for _, e := range syntax.NamedChildren(n) {
			if e.Kind() == "line_comment" || e.Kind() == "block_comment" {
				continue
			}
			s, ok := literal(e, src)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	s, ok := literal(n, src)
	if !ok {
		return nil, false
	}
	return []string{s}, true
}

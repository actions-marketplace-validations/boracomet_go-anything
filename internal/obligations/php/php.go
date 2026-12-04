// Package php holds the obligations detectors of PHP: Laravel's routes (routes/*.php and every
// `Route::` call), its artisan commands and the environment variables the code reads. They are
// written as the Python and TypeScript detectors are: closed-world, a form they cannot read is an
// unenumerated site, never silence (docs/pitfalls.md, "Obligations").
package php

import (
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// parsed is a PHP file's tree, or nil with the reason it could not be read.
func parsed(f *obligations.File) (*syntax.Tree, string) {
	tree, err := f.Tree()
	if err != nil {
		return nil, "the file could not be parsed: " + err.Error()
	}
	return tree, ""
}

// literal is the value of a PHP string literal: a single-quoted string, or a double-quoted one
// with no interpolation. ok is false for anything else.
func literal(n *sitter.Node, src []byte) (string, bool) {
	if n == nil {
		return "", false
	}
	if n.Kind() == "argument" {
		if n.ChildByFieldName("name") != nil {
			return "", false
		}
		kids := syntax.NamedChildren(n)
		if len(kids) != 1 {
			return "", false
		}
		return literal(kids[0], src)
	}
	text := syntax.Text(n, src)
	switch n.Kind() {
	case "string":
		if len(text) < 2 {
			return "", false
		}
		body := text[1 : len(text)-1]
		if strings.HasPrefix(text, `"`) {
			return doubleQuoted(body)
		}
		return strings.NewReplacer(`\\`, `\`, `\'`, `'`).Replace(body), true
	case "encapsed_string":
		for _, k := range syntax.NamedChildren(n) {
			if k.Kind() != "string_content" && k.Kind() != "escape_sequence" {
				return "", false
			}
		}
		if len(text) < 2 {
			return "", false
		}
		return doubleQuoted(text[1 : len(text)-1])
	}
	return "", false
}

func doubleQuoted(body string) (string, bool) {
	if strings.ContainsAny(body, "$") {
		return "", false
	}
	if !strings.Contains(body, `\`) {
		return body, true
	}
	out, err := strconv.Unquote(`"` + strings.ReplaceAll(body, `\$`, `$`) + `"`)
	if err != nil {
		return "", false
	}
	return out, true
}

// args are the argument nodes of a call.
func args(call *sitter.Node) []*sitter.Node {
	a := call.ChildByFieldName("arguments")
	if a == nil {
		return nil
	}
	var out []*sitter.Node
	for _, k := range syntax.NamedChildren(a) {
		if k.Kind() == "argument" || k.Kind() == "variadic_placeholder" {
			out = append(out, k)
		}
	}
	return out
}

// value is the expression of an argument.
func value(arg *sitter.Node) *sitter.Node {
	if arg == nil || arg.Kind() != "argument" {
		return arg
	}
	kids := syntax.NamedChildren(arg)
	if len(kids) == 0 {
		return nil
	}
	return kids[len(kids)-1]
}

// argName is a named argument's name (`apiPrefix: 'v1'`), "" for a positional one.
func argName(arg *sitter.Node, src []byte) string {
	if n := arg.ChildByFieldName("name"); n != nil {
		return syntax.Text(n, src)
	}
	return ""
}

// strings reads an argument that is a literal string or an array of literal strings.
func stringList(n *sitter.Node, src []byte) ([]string, bool) {
	n = value(n)
	if n == nil {
		return nil, false
	}
	if s, ok := literal(n, src); ok {
		return []string{s}, true
	}
	if n.Kind() == "class_constant_access_expression" {
		return []string{className(n, src)}, true
	}
	if n.Kind() != "array_creation_expression" {
		return nil, false
	}
	var out []string
	for _, e := range syntax.NamedChildren(n) {
		if e.Kind() != "array_element_initializer" {
			continue
		}
		kids := syntax.NamedChildren(e)
		if len(kids) != 1 {
			return nil, false
		}
		if s, ok := literal(kids[0], src); ok {
			out = append(out, s)
		} else if kids[0].Kind() == "class_constant_access_expression" {
			out = append(out, className(kids[0], src))
		} else {
			return nil, false
		}
	}
	return out, true
}

// className is `Foo` for `Foo::class` (the last segment of a qualified name).
func className(n *sitter.Node, src []byte) string {
	text := syntax.Text(n, src)
	text = strings.TrimSuffix(text, "::class")
	if i := strings.LastIndex(text, `\`); i >= 0 {
		text = text[i+1:]
	}
	return text
}

// arrayPairs reads `['prefix' => 'x', 'middleware' => [...]]`: the key and the value node of
// every element; ok is false when a key is not a literal.
func arrayPairs(n *sitter.Node, src []byte) (map[string]*sitter.Node, []string, bool) {
	n = value(n)
	if n == nil || n.Kind() != "array_creation_expression" {
		return nil, nil, false
	}
	out := map[string]*sitter.Node{}
	var order []string
	for _, e := range syntax.NamedChildren(n) {
		if e.Kind() != "array_element_initializer" {
			continue
		}
		kids := syntax.NamedChildren(e)
		if len(kids) != 2 {
			return nil, nil, false
		}
		k, ok := literal(kids[0], src)
		if !ok {
			return nil, nil, false
		}
		out[k] = kids[1]
		order = append(order, k)
	}
	return out, order, true
}

// staticCall is the class and method of `Class::method(...)`, the class as written without a
// leading namespace.
func staticCall(n *sitter.Node, src []byte) (string, string, bool) {
	if n.Kind() != "scoped_call_expression" {
		return "", "", false
	}
	scope, name := n.ChildByFieldName("scope"), n.ChildByFieldName("name")
	if scope == nil || name == nil {
		return "", "", false
	}
	class := syntax.Text(scope, src)
	if i := strings.LastIndex(class, `\`); i >= 0 {
		class = class[i+1:]
	}
	return class, syntax.Text(name, src), true
}

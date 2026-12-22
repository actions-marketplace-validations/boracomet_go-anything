package python

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// attributeWrite is one write of an attribute on `self` that callers can read: its name, or, when
// the source does not spell the name out, what the write goes through (`setattr`, `__dict__`).
type attributeWrite struct{ name, through string }

// publicAttributeWrites are the public attributes a method's body sets on its own `self`. The
// wrapper has the class's methods and nothing else, so callers would lose them. A nested function
// with a `self` parameter and the methods of a nested class have another `self`; a nested function
// without one, and the body of a nested class, write this method's.
func publicAttributeWrites(body *sitter.Node, s src) []attributeWrite {
	var out []attributeWrite
	syntax.Walk(body, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_definition":
			return !bindsSelf(n, s) && !isMethod(n)
		case "lambda":
			return !bindsSelf(n, s)
		case "assignment", "augmented_assignment", "for_statement", "for_in_clause":
			out = append(out, targetWrites(syntax.Field(n, "left"), s)...)
		case "as_pattern_target":
			out = append(out, targetWrites(n, s)...)
		case "call":
			if w, ok := callWrite(n, s); ok {
				out = append(out, w)
			}
		}
		return true
	})
	return out
}

// targetWrites are the public attributes that assigning to target sets: `self.a`,
// `self.a, (self.b, *self.c)`, `self.__dict__` and `self.__dict__["a"]`.
func targetWrites(target *sitter.Node, s src) []attributeWrite {
	if target == nil {
		return nil
	}
	switch target.Kind() {
	case "attribute":
		if through := instanceDict(target, s); through != "" {
			return []attributeWrite{{through: through}}
		}
		name := s.text(syntax.Field(target, "attribute"))
		// The grammar reads some starred targets (`*self.a, b = ...`) as `(*self).a`.
		object := strings.TrimPrefix(s.text(syntax.Field(target, "object")), "*")
		if object == "self" && name != "" && !strings.HasPrefix(name, "_") {
			return []attributeWrite{{name: name}}
		}
	case "subscript":
		if through := instanceDict(syntax.Field(target, "value"), s); through != "" && !privateName(syntax.Field(target, "subscript"), s) {
			return []attributeWrite{{through: through}}
		}
	case "pattern_list", "tuple_pattern", "list_pattern", "list_splat_pattern", "as_pattern_target", "tuple", "list", "list_splat", "parenthesized_expression":
		var out []attributeWrite
		for _, c := range syntax.NamedChildren(target) {
			out = append(out, targetWrites(c, s)...)
		}
		return out
	}
	return nil
}

// callWrite is the attribute a call sets on `self`: `setattr(self, "a", v)`,
// `object.__setattr__(self, "a", v)`, `super().__setattr__("a", v)`, or a method that adds to
// `self.__dict__`.
func callWrite(call *sitter.Node, s src) (attributeWrite, bool) {
	f, arguments := syntax.Field(call, "function"), syntax.Field(call, "arguments")
	if f == nil || arguments == nil {
		return attributeWrite{}, false
	}
	var args []*sitter.Node
	for _, a := range syntax.NamedChildren(arguments) {
		if a.Kind() != "comment" {
			args = append(args, a)
		}
	}
	through := s.text(f)
	if f.Kind() == "attribute" {
		object := syntax.Field(f, "object")
		switch through = s.text(syntax.Field(f, "attribute")); through {
		case "update", "setdefault", "__setitem__":
			dict := instanceDict(object, s)
			private := through != "update" && len(args) > 0 && privateName(args[0], s)
			return attributeWrite{through: dict}, dict != "" && !private
		case "__setattr__":
			if o := s.text(object); o == "self" || strings.HasPrefix(o, "super(") {
				return namedWrite(args, through, s)
			}
		default:
			return attributeWrite{}, false
		}
	} else if through != "setattr" {
		return attributeWrite{}, false
	}
	if len(args) < 2 || s.text(args[0]) != "self" {
		return attributeWrite{}, false
	}
	return namedWrite(args[1:], through, s)
}

// namedWrite is the write of the attribute the first of args names.
func namedWrite(args []*sitter.Node, through string, s src) (attributeWrite, bool) {
	if len(args) == 0 || privateName(args[0], s) {
		return attributeWrite{}, false
	}
	if name, ok := plainStringLiteral(args[0], s); ok {
		return attributeWrite{name: name}, true
	}
	return attributeWrite{through: through}, true
}

// privateName reports whether an attribute's name, as an expression, starts with an underscore
// whatever it computes: `"_a"`, `f"_{key}"`, `"_" + key`, `"_%s" % key`.
func privateName(name *sitter.Node, s src) bool {
	for name != nil && name.Kind() == "binary_operator" {
		name = syntax.Field(name, "left")
	}
	if name == nil {
		return false
	}
	if v, ok := plainStringLiteral(name, s); ok {
		return strings.HasPrefix(v, "_")
	}
	if name.Kind() != "string" {
		return false
	}
	parts := syntax.NamedChildren(name)
	return len(parts) > 1 && parts[1].Kind() == "string_content" && strings.HasPrefix(s.text(parts[1]), "_")
}

// instanceDict is how node names the dict that holds the attributes of `self`, or "".
func instanceDict(node *sitter.Node, s src) string {
	if node == nil {
		return ""
	}
	switch s.text(node) {
	case "self.__dict__":
		return "__dict__"
	case "vars(self)":
		return "vars(self)"
	}
	return ""
}

// bindsSelf reports whether a nested function or lambda has a parameter named `self`.
func bindsSelf(function *sitter.Node, s src) bool {
	params := syntax.Field(function, "parameters")
	if params == nil {
		return false
	}
	for _, p := range syntax.NamedChildren(params) {
		// The name comes first; a type or a default follows it.
		for p != nil && p.Kind() != "identifier" {
			p = p.NamedChild(0)
		}
		if p != nil && s.text(p) == "self" {
			return true
		}
	}
	return false
}

// isMethod reports whether a function is defined in the body of a class, also inside an `if` there.
func isMethod(function *sitter.Node) bool {
	for p := function.Parent(); p != nil; p = p.Parent() {
		switch p.Kind() {
		case "class_definition":
			return true
		case "function_definition", "lambda":
			return false
		}
	}
	return false
}

package python

import (
	"strings"
	"unicode/utf8"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// opaqueClasses are the module-level classes of a file whose instances would cross the bridge as
// plain data and not as the class: every class but a `@dataclass`, which the recorder builds from
// its fields, and a `TypedDict`, which is a dict at run time (rust-anything #2860). A class whose
// bases are all TypedDicts of the file is a dict too.
func opaqueClasses(root *sitter.Node, s src) map[string]bool {
	out, typedDicts := map[string]bool{}, map[string]bool{}
	for _, item := range syntax.NamedChildren(root) {
		decorators, def := unwrapDecorated(item, s)
		name := syntax.Field(def, "name")
		if def.Kind() != "class_definition" || name == nil {
			continue
		}
		dataclass := false
		for _, d := range decorators {
			dataclass = dataclass || d == "dataclass" || strings.HasSuffix(d, ".dataclass")
		}
		dict := false
		if bases := syntax.Field(def, "superclasses"); bases != nil {
			dict = strings.Contains(s.text(bases), "TypedDict") || allNamed(bases, s, typedDicts)
		}
		if dict {
			typedDicts[s.text(name)] = true
		}
		if !dataclass && !dict {
			out[s.text(name)] = true
		}
	}
	return out
}

// allNamed reports whether a class has bases and each is one of names. `total=False` is no base.
func allNamed(bases *sitter.Node, s src, names map[string]bool) bool {
	found := false
	for _, b := range syntax.NamedChildren(bases) {
		if b.Kind() == "keyword_argument" || b.Kind() == "comment" {
			continue
		}
		if !names[s.text(b)] {
			return false
		}
		found = true
	}
	return found
}

// typeParameterNames are the names a function declares in brackets (`def f[T, *Ts](x: T)`): in
// its signature they hide a class of the module with the same name.
func typeParameterNames(def *sitter.Node, s src) map[string]bool {
	out := map[string]bool{}
	params := syntax.Field(def, "type_parameters")
	if params == nil {
		return out
	}
	for _, p := range syntax.NamedChildren(params) {
		// The name comes first; a bound or a default (`T: Color = Color`) follows it.
		found := false
		syntax.Walk(p, func(n *sitter.Node) bool {
			if !found && n.Kind() == "identifier" {
				found = true
				out[s.text(n)] = true
			}
			return !found
		})
	}
	return out
}

// parameterClass is the first class of classes that a parameter's type hint names, or "".
func parameterClass(def *sitter.Node, s src, classes map[string]bool, aliases map[string]pyAlias) string {
	params := syntax.Field(def, "parameters")
	if params == nil || len(classes) == 0 {
		return ""
	}
	hidden := typeParameterNames(def, s)
	for _, p := range syntax.NamedChildren(params) {
		if hint := syntax.Field(p, "type"); hint != nil {
			if c := hintClass(s.text(hint), classes, aliases, hidden, nil); c != "" {
				return c
			}
		}
	}
	return ""
}

// hintClass is the first class of classes that a type hint names, through the file's aliases and
// in a quoted forward reference; "" when it names none. The values of a `Literal[...]`, the
// metadata of an `Annotated[...]` and a dotted name (`other.Color`) are not the file's classes.
// hidden are the function's type parameters: they hide a class in the hint itself, not inside an
// alias, which the module defines.
func hintClass(hint string, classes map[string]bool, aliases map[string]pyAlias, hidden, seen map[string]bool) string {
	isWord := func(r rune) bool { return r == '_' || isAlnum(r) }
	for i := 0; i < len(hint); {
		rest := hint[i:]
		n := strings.IndexFunc(rest, func(r rune) bool { return !isWord(r) })
		if n < 0 {
			n = len(rest)
		}
		if n == 0 {
			_, size := utf8.DecodeRuneInString(rest)
			i += size
			continue
		}
		word, start := rest[:n], i
		i += n
		after := strings.TrimLeft(hint[i:], " \t\r\n")
		if strings.HasPrefix(after, "[") && (word == "Literal" || word == "Annotated") {
			open := len(hint) - len(after) + 1
			end := open + closingBracket(hint[open:])
			if word == "Annotated" {
				first := splitTop(hint[open:end], ',')
				if len(first) > 0 {
					if c := hintClass(first[0], classes, aliases, hidden, seen); c != "" {
						return c
					}
				}
			}
			i = end
			continue
		}
		if strings.HasPrefix(hint[i:], ".") || strings.HasSuffix(hint[:start], ".") || hidden[word] {
			continue
		}
		if a, ok := aliases[word]; ok && !seen[word] {
			inside := map[string]bool{word: true}
			for k := range seen {
				inside[k] = true
			}
			if c := hintClass(a.target, classes, aliases, nil, inside); c != "" {
				return c
			}
			continue
		}
		if classes[word] {
			return word
		}
	}
	return ""
}

// closingBracket is where the bracket that opened just before text closes, brackets in quotes
// left out; the end of text when it never does.
func closingBracket(text string) int {
	depth := 0
	var quote rune
	escaped := false
	for i, c := range text {
		switch {
		case escaped:
			escaped = false
		case quote != 0 && c == '\\':
			escaped = true
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '[' || c == '(':
			depth++
		case c == ']' || c == ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return len(text)
}

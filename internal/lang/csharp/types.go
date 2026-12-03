package csharp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Member is one property of a record or plain class: its name and C# type.
type Member struct{ Name, Type string }

// Shapes are the project's records and plain classes by name: the properties of each, or nil
// when it cannot cross as a JSON object (generic, inherited, constructor arguments, public
// fields, declared twice). A method that takes or returns one crosses it as an object.
type Shapes map[string][]Member

// ProjectShapes reads the records and plain classes of every source file of the workspace.
func ProjectShapes(root string, ws *lang.Workspace) Shapes {
	shapes := Shapes{}
	for _, f := range ws.Files {
		if f.Kind != lang.Source {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil {
			continue
		}
		tree, err := syntax.Parse(syntax.CSharp, data)
		if err != nil {
			continue
		}
		collectShapes(tree.Root(), data, shapes)
		tree.Close()
	}
	return shapes
}

func modifiers(node *sitter.Node, s []byte) []string {
	var out []string
	for _, c := range syntax.NamedChildren(node) {
		if c.Kind() == "modifier" {
			out = append(out, syntax.Text(c, s))
		}
	}
	return out
}

func has(list []string, x string) bool {
	for _, s := range list {
		if s == x {
			return true
		}
	}
	return false
}

// shapeMembers are a record's or class's properties, or nil when it cannot cross.
func shapeMembers(node *sitter.Node, s []byte) []Member {
	mods := modifiers(node, s)
	if !has(mods, "public") || has(mods, "static") || has(mods, "abstract") {
		return nil
	}
	kids := syntax.NamedChildren(node)
	for _, c := range kids {
		if c.Kind() == "type_parameter_list" || c.Kind() == "base_list" {
			return nil
		}
	}
	var members []Member
	for _, list := range kids {
		if list.Kind() != "parameter_list" {
			continue
		}
		if node.Kind() != "record_declaration" {
			return nil
		}
		for _, p := range syntax.NamedChildren(list) {
			ty, name := syntax.Field(p, "type"), syntax.Field(p, "name")
			if ty == nil || name == nil {
				return nil
			}
			members = append(members, Member{syntax.Text(name, s), syntax.Text(ty, s)})
		}
	}
	if body := syntax.Field(node, "body"); body != nil {
		for _, m := range syntax.NamedChildren(body) {
			mm := modifiers(m, s)
			public := has(mm, "public") && !has(mm, "static")
			switch m.Kind() {
			case "constructor_declaration":
				if l := syntax.Field(m, "parameters"); l != nil && len(syntax.NamedChildren(l)) > 0 {
					return nil
				}
			case "property_declaration":
				if !public {
					continue
				}
				accessors := syntax.Field(m, "accessors")
				if accessors == nil {
					continue
				}
				var names []string
				auto := true
				for _, a := range syntax.NamedChildren(accessors) {
					if n := syntax.Field(a, "name"); n != nil {
						names = append(names, syntax.Text(n, s))
					}
					if syntax.Field(a, "body") != nil {
						auto = false
					}
				}
				if !(auto && has(names, "get") && (has(names, "set") || has(names, "init"))) {
					continue
				}
				ty, name := syntax.Field(m, "type"), syntax.Field(m, "name")
				if ty == nil || name == nil {
					return nil
				}
				members = append(members, Member{syntax.Text(name, s), syntax.Text(ty, s)})
			case "field_declaration":
				if public {
					return nil
				}
			}
		}
	}
	return members
}

func collectShapes(node *sitter.Node, s []byte, out Shapes) {
	for _, child := range syntax.NamedChildren(node) {
		switch child.Kind() {
		case "record_declaration", "class_declaration", "struct_declaration":
			if n := syntax.Field(child, "name"); n != nil {
				name := syntax.Text(n, s)
				if _, seen := out[name]; seen {
					out[name] = nil
				} else {
					out[name] = shapeMembers(child, s)
				}
			}
			if body := syntax.Field(child, "body"); body != nil {
				collectShapes(body, s, out)
			}
		case "namespace_declaration", "file_scoped_namespace_declaration", "declaration_list":
			collectShapes(child, s, out)
		}
	}
}

// splitTop splits at the commas outside `<>` and `()`.
func splitTop(text string) []string {
	var out []string
	depth := 0
	var cur strings.Builder
	for _, c := range text {
		switch c {
		case '<', '(':
			depth++
		case '>', ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
		}
		cur.WriteRune(c)
	}
	if strings.TrimSpace(cur.String()) != "" {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// ToTS is a C# type in the type dialect, or why the bridge cannot carry it.
func (sh Shapes) ToTS(t string) (string, error) { return sh.toTS(t, 0) }

func arrayOf(inner string) string {
	if strings.Contains(inner, " ") {
		return "(" + inner + ")[]"
	}
	return inner + "[]"
}

func (sh Shapes) toTS(t string, depth int) (string, error) {
	t = strings.TrimSpace(t)
	if inner, ok := strings.CutSuffix(t, "?"); ok {
		i, err := sh.toTS(inner, depth)
		return i + " | undefined", err
	}
	if inner, ok := strings.CutSuffix(t, "[]"); ok {
		i, err := sh.toTS(inner, depth)
		return arrayOf(i), err
	}
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		// A value tuple crosses as a JSON array (`[3, 10]`): the element names are compile-time
		// only, so an object would promise names the recording cannot check.
		elements := splitTop(t[1 : len(t)-1])
		// `ValueTuple<T1..T7, TRest>` reports the last slot as one nested `ValueTuple`, so the
		// generated converter cannot read a tuple longer than seven back.
		if len(elements) > 7 {
			return "", fmt.Errorf("uses a tuple of %d elements, whose tail `ValueTuple` the converter cannot read back", len(elements))
		}
		for _, element := range elements {
			ty := element
			// A named element writes its type first: `(int Count, int Width)`.
			if i := strings.LastIndexFunc(element, unicode.IsSpace); i > 0 {
				head, name := strings.TrimSpace(element[:i]), element[i+1:]
				plain := name != ""
				for _, c := range name {
					plain = plain && (unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '@')
				}
				if head != "" && plain {
					ty = head
				}
			}
			if _, err := sh.toTS(ty, depth+1); err != nil {
				return "", fmt.Errorf("`%s` %v", element, err)
			}
		}
		return "unknown", nil
	}
	if strings.HasPrefix(t, "(") {
		return "", fmt.Errorf("uses a tuple")
	}
	head, args := t, []string(nil)
	if i := strings.IndexByte(t, '<'); i >= 0 && strings.HasSuffix(t, ">") {
		head, args = t[:i], splitTop(t[i+1:len(t)-1])
	}
	head = strings.TrimSpace(head)
	head = head[strings.LastIndex(head, ".")+1:]
	arg := func(i int) (string, error) {
		if i >= len(args) {
			return "", fmt.Errorf("raw `%s`", head)
		}
		return sh.toTS(args[i], depth)
	}
	switch head {
	case "string", "String":
		return "string", nil
	case "int", "long", "short", "byte", "sbyte", "uint", "ushort", "Int32", "Int64", "Int16", "Byte", "SByte", "UInt32", "UInt16":
		return "int", nil
	case "ulong", "UInt64", "nint", "nuint":
		return "", fmt.Errorf("uses `%s`, wider than a JSON-safe integer", head)
	case "double", "float", "Double", "Single":
		return "number", nil
	case "decimal", "Decimal":
		return "", fmt.Errorf("uses `decimal`, a 128-bit decimal no JSON number keeps exactly")
	case "bool", "Boolean":
		return "boolean", nil
	case "void":
		return "void", nil
	case "List", "IList", "IReadOnlyList", "ICollection", "IReadOnlyCollection", "IEnumerable", "HashSet", "ISet":
		inner, err := arg(0)
		return arrayOf(inner), err
	case "Dictionary", "IDictionary", "IReadOnlyDictionary", "SortedDictionary":
		k, err := arg(0)
		if err != nil {
			return "", err
		}
		if k != "string" {
			return "", fmt.Errorf("`%s`: JSON object keys are strings", t)
		}
		v, err := arg(1)
		return "Record<string, " + v + ">", err
	case "Nullable":
		inner, err := arg(0)
		return inner + " | undefined", err
	case "char", "Char":
		return "", fmt.Errorf("uses `char`, a UTF-16 code unit")
	case "object", "Object", "dynamic":
		return "", fmt.Errorf("takes or returns `object`: values of any type")
	case "Func", "Action", "Predicate", "Comparison", "Delegate":
		return "", fmt.Errorf("takes or returns a delegate")
	case "Task", "ValueTask":
		return "", fmt.Errorf("is async (`Task`)")
	case "IAsyncEnumerable", "IEnumerator", "Span", "ReadOnlySpan", "Memory":
		return "", fmt.Errorf("uses `%s`", head)
	}
	if len(args) == 0 {
		if members, known := sh[head]; known {
			return sh.shapeTS(head, members, depth)
		}
	}
	return "", fmt.Errorf("uses the type `%s`", head)
}

func (sh Shapes) shapeTS(name string, members []Member, depth int) (string, error) {
	if members == nil {
		return "", fmt.Errorf("uses the type `%s`, which is not a plain record or class (generic, inherited, "+
			"with constructor arguments, public fields, or declared twice)", name)
	}
	if depth > 8 {
		return "", fmt.Errorf("uses the recursive type `%s`", name)
	}
	fields := make([]string, 0, len(members))
	for _, m := range members {
		t, err := sh.toTS(m.Type, depth+1)
		if err != nil {
			return "", fmt.Errorf("`%s.%s` %v", name, m.Name, err)
		}
		fields = append(fields, m.Name+": "+t)
	}
	return "{ " + strings.Join(fields, "; ") + " }", nil
}

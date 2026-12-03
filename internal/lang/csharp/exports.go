package csharp

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Param is a parameter as C# declares it.
type Param struct {
	Name, Type string
	Default    string // as written, "" when it has none
}

// Decl is where a `public static` method is declared and its C# signature: what the wrapper and
// the driver need to write it again and to call it (core.Export has no place for it; the
// reference keeps it as the export's `prototype` and `native_type`s).
type Decl struct {
	Namespace string // `Acme.Text`, "" for the global namespace
	Class     string
	Name      string
	Line      int
	Params    []Param
	Return    string // the C# return type, `void` included
}

// Qualified is the declaring class's full name: `Acme.Text.Slug`.
func (d Decl) Qualified() string {
	if d.Namespace == "" {
		return d.Class
	}
	return d.Namespace + "." + d.Class
}

// Prototype is the reference's `prototype`: `Acme.Text.Slug.Slugify(string text)`.
func (d Decl) Prototype() string {
	sig := make([]string, len(d.Params))
	for i, p := range d.Params {
		sig[i] = p.Type + " " + p.Name
	}
	return d.Qualified() + "." + d.Name + "(" + strings.Join(sig, ", ") + ")"
}

func methodFn(method *sitter.Node, namespace, class, path string, s []byte, shapes Shapes) (lang.Fn, Decl, bool) {
	mods := modifiers(method, s)
	if !has(mods, "public") || !has(mods, "static") {
		return lang.Fn{}, Decl{}, false
	}
	nameNode := syntax.Field(method, "name")
	if nameNode == nil {
		return lang.Fn{}, Decl{}, false
	}
	d := Decl{Namespace: namespace, Class: class, Name: syntax.Text(nameNode, s), Line: syntax.Line(method)}
	blocker := ""
	set := func(why string) {
		if blocker == "" {
			blocker = why
		}
	}
	if syntax.Field(method, "type_parameters") != nil {
		blocker = "generic"
	}
	var params []core.Param
	if list := syntax.Field(method, "parameters"); list != nil {
		for _, p := range syntax.NamedChildren(list) {
			if p.Kind() != "parameter" {
				set("is variadic (`params`)")
				continue
			}
			words := strings.Fields(syntax.Text(p, s))
			if len(words) > 0 {
				switch words[0] {
				case "ref", "out", "in":
					set("takes a parameter by reference")
				case "params":
					set("is variadic (`params`)")
				}
			}
			ty, pname := "", ""
			if t := syntax.Field(p, "type"); t != nil {
				ty = syntax.Text(t, s)
			}
			after := ^uint(0)
			if n := syntax.Field(p, "name"); n != nil {
				pname = syntax.Text(n, s)
				after = n.EndByte()
			}
			def := ""
			for _, c := range syntax.NamedChildren(p) {
				if c.StartByte() >= after {
					def = syntax.Text(c, s)
					break
				}
			}
			ts, err := shapes.ToTS(ty)
			if err != nil {
				set(err.Error())
				ts = "unknown"
			}
			d.Params = append(d.Params, Param{Name: pname, Type: ty, Default: def})
			params = append(params, core.Param{Name: pname, TSType: ts, Optional: def != "", Default: def})
		}
	}
	d.Return = "void"
	if r := syntax.Field(method, "returns"); r != nil {
		d.Return = syntax.Text(r, s)
	}
	returns, err := shapes.ToTS(d.Return)
	if err != nil {
		set(err.Error())
		returns = "unknown"
	}
	code := syntax.Text(method, s)
	if blocker == "" {
		names := make([]string, len(d.Params))
		for i, p := range d.Params {
			names[i] = p.Name
		}
		blocker = Reason(names, code)
	}
	mutates, printsOut := Observed(d.Params, code)
	fn := lang.Fn{
		Export: core.Export{
			Name: d.Name, File: path, Line: d.Line, Params: params, Returns: returns,
			Mutates: mutates, Prints: printsOut,
		},
		Blocker: blocker,
	}
	return fn, d, true
}

func collect(node *sitter.Node, namespace, path string, s []byte, shapes Shapes, fns *[]lang.Fn, decls *[]Decl) {
	for _, child := range syntax.NamedChildren(node) {
		switch child.Kind() {
		case "file_scoped_namespace_declaration":
			namespace = ""
			if n := syntax.Field(child, "name"); n != nil {
				namespace = syntax.Text(n, s)
			}
		case "namespace_declaration":
			name := ""
			if n := syntax.Field(child, "name"); n != nil {
				name = syntax.Text(n, s)
			}
			inner := name
			if namespace != "" {
				inner = namespace + "." + name
			}
			if body := syntax.Field(child, "body"); body != nil {
				collect(body, inner, path, s, shapes, fns, decls)
			}
		case "class_declaration":
			if !has(modifiers(child, s), "public") {
				continue
			}
			n := syntax.Field(child, "name")
			body := syntax.Field(child, "body")
			if n == nil || body == nil {
				continue
			}
			for _, member := range syntax.NamedChildren(body) {
				if member.Kind() != "method_declaration" {
					continue
				}
				if fn, d, ok := methodFn(member, namespace, syntax.Text(n, s), path, s, shapes); ok {
					*fns, *decls = append(*fns, fn), append(*decls, d)
				}
			}
		}
	}
}

// Read is the `public static` methods of the file's public classes, each with the reason it must
// stay in C# when it has one, and where and how it is declared. shapes are the project's records
// and plain classes (ProjectShapes); nil reads none.
func Read(path string, source []byte, shapes Shapes) ([]lang.Fn, []Decl) {
	if !strings.HasSuffix(path, ".cs") {
		return nil, nil
	}
	tree, err := syntax.Parse(syntax.CSharp, source)
	if err != nil {
		return nil, nil
	}
	defer tree.Close()
	var fns []lang.Fn
	var decls []Decl
	collect(tree.Root(), "", path, source, shapes, &fns, &decls)
	// The Go side names each export by its name alone: an overload would pick one signature.
	// Every overload of a method is blocked, not just the later declaration. Methods are told
	// apart by class, so `Json.Parse` and `Xml.Parse` are not overloads.
	counts := map[string]int{}
	for _, d := range decls {
		counts[d.Qualified()+"."+d.Name]++
	}
	for i, d := range decls {
		if counts[d.Qualified()+"."+d.Name] > 1 {
			fns[i].Blocker = lang.Overloaded
		}
	}
	return fns, decls
}

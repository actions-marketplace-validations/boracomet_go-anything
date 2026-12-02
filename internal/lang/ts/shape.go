package ts

import (
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// ShapeKind tells which shape a Shape is.
type ShapeKind int

const (
	ShapeAny ShapeKind = iota // `any`, `unknown`, or what this module does not model
	ShapeStr
	ShapeNum
	ShapeInt // `int` in the type dialect
	ShapeBool
	ShapeBytes // `pybytes` in the type dialect
	ShapePath  // `pypath` in the type dialect: a `pathlib` path
	ShapeNull
	ShapeUndefined
	ShapeLitStr
	ShapeLitNum
	ShapeLitBool
	ShapeUnion
	ShapeArray
	ShapeTuple
	ShapeObject
	ShapeRef // a named type, resolved against the types in scope when values are generated
)

// ShapeProp is a named property of an object shape.
type ShapeProp struct {
	Name     string
	Optional bool
	Shape    Shape
}

// Shape is the shape of a TS type, for generating values that fit it.
type Shape struct {
	Kind  ShapeKind
	Str   string      // ShapeLitStr; the name of a ShapeRef
	Num   float64     // ShapeLitNum
	Bool  bool        // ShapeLitBool
	Items []Shape     // union members, tuple elements, [element] of an array, type arguments of a ref
	Props []ShapeProp // ShapeObject
	Index *Shape      // ShapeObject: the value shape of an index signature
}

// ParseShape parses a type as written in TS source.
func ParseShape(text string) Shape {
	tree, err := syntax.Parse(syntax.TypeScript, []byte("type __T = "+text+";"))
	if err != nil {
		return Shape{}
	}
	defer tree.Close()
	f := &file{tree: tree, src: tree.Source}
	for _, st := range named(f.root()) {
		if st.Kind() == "type_alias_declaration" {
			return f.convertType(st.ChildByFieldName("value"))
		}
	}
	return Shape{}
}

// ResolveShape is the shape a named type stands for, from the types in scope.
func ResolveShape(name string, args []Shape, types []LocalType) Shape {
	switch {
	case (name == "Array" || name == "ReadonlyArray" || name == "Set" || name == "ReadonlySet") && len(args) == 1:
		return Shape{Kind: ShapeArray, Items: []Shape{args[0]}}
	case name == "Record" && len(args) == 2:
		v := args[1]
		return Shape{Kind: ShapeObject, Index: &v}
	case (name == "Readonly" || name == "Promise" || name == "NonNullable") && len(args) == 1:
		return args[0]
	case name == "Partial" && len(args) == 1:
		inner := args[0]
		if inner.Kind != ShapeObject {
			return inner
		}
		props := make([]ShapeProp, len(inner.Props))
		for i, p := range inner.Props {
			props[i] = ShapeProp{p.Name, true, p.Shape}
		}
		return Shape{Kind: ShapeObject, Props: props, Index: inner.Index}
	case name == "int" && len(args) == 0:
		return Shape{Kind: ShapeInt}
	case name == "pybytes" && len(args) == 0:
		return Shape{Kind: ShapeBytes}
	case name == "pypath" && len(args) == 0:
		return Shape{Kind: ShapePath}
	}
	for _, t := range types {
		if t.Name != name {
			continue
		}
		if t.Alias {
			return ParseShape(t.Text)
		}
		// An interface: its body is a type literal (`extends` is not followed).
		if i := strings.Index(t.Text, "{"); i >= 0 {
			return ParseShape(t.Text[i:])
		}
		return Shape{}
	}
	return Shape{}
}

func (f *file) convertType(n *sitter.Node) Shape {
	if n == nil {
		return Shape{}
	}
	switch n.Kind() {
	case "predefined_type":
		switch f.text(n) {
		case "string":
			return Shape{Kind: ShapeStr}
		case "number":
			return Shape{Kind: ShapeNum}
		case "boolean":
			return Shape{Kind: ShapeBool}
		case "void":
			return Shape{Kind: ShapeUndefined}
		}
		return Shape{}
	case "literal_type":
		inner := named(n)
		if len(inner) == 0 {
			return Shape{}
		}
		switch l := inner[0]; l.Kind() {
		case "null":
			return Shape{Kind: ShapeNull}
		case "undefined":
			return Shape{Kind: ShapeUndefined}
		case "string":
			s, _ := f.stringValue(l)
			return Shape{Kind: ShapeLitStr, Str: s}
		case "number":
			v, _ := strconv.ParseFloat(strings.ReplaceAll(f.text(l), "_", ""), 64)
			return Shape{Kind: ShapeLitNum, Num: v}
		case "true", "false":
			return Shape{Kind: ShapeLitBool, Bool: l.Kind() == "true"}
		}
		return Shape{}
	case "union_type":
		var items []Shape
		var flatten func(*sitter.Node)
		flatten = func(u *sitter.Node) {
			if u.Kind() == "union_type" {
				for _, c := range named(u) {
					flatten(c)
				}
				return
			}
			items = append(items, f.convertType(u))
		}
		flatten(n)
		return Shape{Kind: ShapeUnion, Items: items}
	case "array_type":
		if c := named(n); len(c) > 0 {
			return Shape{Kind: ShapeArray, Items: []Shape{f.convertType(c[0])}}
		}
	case "readonly_type", "parenthesized_type", "optional_type", "rest_type":
		if c := named(n); len(c) > 0 {
			return f.convertType(c[0])
		}
	case "tuple_type":
		var items []Shape
		for _, c := range named(n) {
			items = append(items, f.convertType(c))
		}
		return Shape{Kind: ShapeTuple, Items: items}
	case "object_type":
		return f.objectShape([]*sitter.Node{n})
	case "intersection_type":
		// `A & { b: string }`: merge the object parts.
		var parts []*sitter.Node
		var flatten func(*sitter.Node)
		flatten = func(u *sitter.Node) {
			if u.Kind() == "intersection_type" {
				for _, c := range named(u) {
					flatten(c)
				}
				return
			}
			parts = append(parts, u)
		}
		flatten(n)
		var props []ShapeProp
		var index *Shape
		for _, p := range parts {
			s := f.convertType(p)
			if s.Kind != ShapeObject {
				return s
			}
			props = append(props, s.Props...)
			if index == nil {
				index = s.Index
			}
		}
		return Shape{Kind: ShapeObject, Props: props, Index: index}
	case "type_identifier":
		return Shape{Kind: ShapeRef, Str: f.text(n)}
	case "generic_type":
		name := n.ChildByFieldName("name")
		if name == nil || name.Kind() != "type_identifier" {
			return Shape{}
		}
		var args []Shape
		if ta := n.ChildByFieldName("type_arguments"); ta != nil {
			for _, c := range named(ta) {
				args = append(args, f.convertType(c))
			}
		}
		return Shape{Kind: ShapeRef, Str: f.text(name), Items: args}
	}
	return Shape{}
}

func (f *file) objectShape(nodes []*sitter.Node) Shape {
	var props []ShapeProp
	var index *Shape
	for _, n := range nodes {
		for _, m := range named(n) {
			switch m.Kind() {
			case "property_signature":
				key := m.ChildByFieldName("name")
				var name string
				switch {
				case key == nil:
					continue
				case key.Kind() == "property_identifier":
					name = f.text(key)
				case key.Kind() == "string":
					name, _ = f.stringValue(key)
				default:
					continue
				}
				shape := Shape{}
				if t := m.ChildByFieldName("type"); t != nil {
					if inner := named(t); len(inner) > 0 {
						shape = f.convertType(inner[0])
					}
				}
				props = append(props, ShapeProp{name, hasChildKind(m, "?"), shape})
			case "index_signature":
				if t := m.ChildByFieldName("type"); t != nil {
					if inner := named(t); len(inner) > 0 {
						s := f.convertType(inner[0])
						index = &s
					}
				}
			}
		}
	}
	return Shape{Kind: ShapeObject, Props: props, Index: index}
}

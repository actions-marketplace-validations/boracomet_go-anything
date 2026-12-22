package ts

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// ExportShape is what an export is, for one that `bridge` does not read as a function or a class.
type ExportShape struct {
	// Constant is a value no caller can call: a literal, or a list or an object of them.
	Constant bool
	// Reason says what any other value is.
	Reason string
	// Module and Name are set for an export that comes from another file: the name there, `*` for
	// the module as one object, `=` for whatever `require(module)` gives.
	Module, Name string
}

const (
	aFunction   = "a function"
	aClass      = "a class"
	setWhenRead = "set when the module loads"
)

// Exported is the shape of an export that is the function or the class itself: `bridge` reads
// those, so it is one exported in a way it does not.
func (s ExportShape) Exported() bool { return s.Reason == aFunction || s.Reason == aClass }

// ExportAt is an export and its line.
type ExportAt struct {
	Name string
	Line int
}

// FileShapes is what a TS/JS file's exports are.
type FileShapes struct {
	Shapes map[string]ExportShape
	// CommonJS are the exports the file's CommonJS assignments leave.
	CommonJS []ExportAt
	// Gone are the names a later assignment took off the exports, and `default` for a module that
	// is an object with a name (`module.exports = api`), whose properties are the exports.
	Gone []string
}

// maxHops bounds how far a value is followed through names, lists and objects.
const maxHops = 16

type shapeReader struct {
	*file
	values map[string]*sitter.Node // names bound to a value
	shapes map[string]ExportShape  // names bound to anything else
	known  map[shapeKey]ExportShape
}

type shapeKey struct {
	name string
	hops int
}

// ReadExportShapes says what each export of a TS/JS file is.
func ReadExportShapes(path, source string) FileShapes {
	out := FileShapes{Shapes: map[string]ExportShape{}}
	f := parseFile(path, source)
	if f == nil {
		return out
	}
	defer f.close()
	r := &shapeReader{file: f, values: map[string]*sitter.Node{}, shapes: map[string]ExportShape{}, known: map[shapeKey]ExportShape{}}
	var names []listed
	exported := map[string]*sitter.Node{}
	for _, st := range named(f.root()) {
		switch st.Kind() {
		case "import_statement":
			r.imported(st)
		case "export_statement":
			names = append(names, r.export(st, out.Shapes, exported)...)
		default:
			r.declare(st)
		}
	}
	for _, n := range names {
		out.Shapes[n.exported] = r.local(n.local, 0)
	}
	for name, value := range exported {
		out.Shapes[name] = r.shape(value, 0)
	}
	kept := map[string]bool{}
	for _, e := range f.commonJS() {
		kept[e.name] = true
		out.CommonJS = append(out.CommonJS, ExportAt{e.name, line(e.at)})
		out.Shapes[e.name] = r.shape(e.value, 0)
	}
	for _, e := range f.expressions() {
		for value := inner(e); value != nil && value.Kind() == "assignment_expression"; value = inner(value.ChildByFieldName("right")) {
			if name, whole, ok := f.commonTarget(value.ChildByFieldName("left")); ok && !whole && !kept[name] {
				out.Gone = append(out.Gone, name)
			}
		}
	}
	if name := f.wholeName(f.assigned()); name != "" && f.objectNamed(name) != nil {
		out.Gone = append(out.Gone, WholeModule)
	}
	return out
}

// imported binds the names of an import to what they are in their module.
func (r *shapeReader) imported(st *sitter.Node) {
	module, _ := r.stringValue(st.ChildByFieldName("source"))
	for _, part := range named(st) {
		if part.Kind() == "import_require_clause" { // import x = require('m')
			source, _ := r.stringValue(part.ChildByFieldName("source"))
			for _, id := range named(part) {
				if id.Kind() == "identifier" {
					r.shapes[r.text(id)] = ExportShape{Module: source, Name: "="}
				}
			}
			continue
		}
		if part.Kind() != "import_clause" {
			continue
		}
		for _, c := range named(part) {
			switch c.Kind() {
			case "identifier":
				r.shapes[r.text(c)] = ExportShape{Module: module, Name: "default"}
			case "namespace_import":
				for _, id := range named(c) {
					r.shapes[r.text(id)] = ExportShape{Module: module, Name: "*"}
				}
			case "named_imports":
				for _, spec := range named(c) {
					name := r.moduleName(spec.ChildByFieldName("name"))
					local := name
					if a := spec.ChildByFieldName("alias"); a != nil {
						local = r.text(a)
					}
					r.shapes[local] = ExportShape{Module: module, Name: name}
				}
			}
		}
	}
}

// moduleName is a name in an import or export list, which may be written as a string.
func (r *shapeReader) moduleName(n *sitter.Node) string {
	if s, ok := r.stringValue(n); ok {
		return s
	}
	return r.text(n)
}

// export reads one export statement: into shapes what it says by itself, into values the
// expressions it exports; it returns the names of the file it exports.
func (r *shapeReader) export(st *sitter.Node, shapes map[string]ExportShape, values map[string]*sitter.Node) []listed {
	if source := st.ChildByFieldName("source"); source != nil {
		module, _ := r.stringValue(source)
		for _, clause := range named(st) {
			if clause.Kind() != "export_clause" {
				continue
			}
			for _, spec := range named(clause) {
				name := r.moduleName(spec.ChildByFieldName("name"))
				as := name
				if a := spec.ChildByFieldName("alias"); a != nil {
					as = r.moduleName(a)
				}
				shapes[as] = ExportShape{Module: module, Name: name}
			}
		}
		return nil
	}
	declaration := st.ChildByFieldName("declaration")
	switch {
	case hasChildKind(st, "default"):
		value := inner(st.ChildByFieldName("value"))
		switch {
		case declaration != nil && isFunctionDecl(declaration.Kind()):
			shapes["default"] = ExportShape{Reason: aFunction}
			r.declare(declaration)
		case declaration != nil || value != nil && value.Kind() == "class":
			shapes["default"] = ExportShape{Reason: "a class exported as the default"}
			if declaration != nil {
				r.declare(declaration)
			}
		case value != nil:
			values["default"] = value
		}
		return nil
	case hasChildKind(st, "="): // export = x
		if parts := named(st); len(parts) > 0 {
			values["default"] = parts[0]
		}
		return nil
	case declaration != nil:
		var out []listed
		for _, name := range r.declare(declaration) {
			out = append(out, listed{name, name})
		}
		return out
	}
	return r.exportList(st)
}

// declare binds the names a statement declares, and returns them.
func (r *shapeReader) declare(st *sitter.Node) []string {
	shape := ExportShape{}
	switch st.Kind() {
	case "lexical_declaration", "variable_declaration":
		return r.declareVariables(st)
	case "ambient_declaration":
		var out []string
		for _, inside := range named(st) {
			out = append(out, r.declare(inside)...)
		}
		return out
	case "function_declaration", "generator_function_declaration":
		shape.Reason = aFunction
	case "class_declaration", "abstract_class_declaration":
		shape.Reason = aClass
	case "enum_declaration":
		shape.Constant = true
	case "internal_module", "module":
		shape.Reason = "a namespace"
	case "expression_statement": // `namespace a {}` that is not exported is one
		if parts := named(st); len(parts) == 1 && parts[0].Kind() == "internal_module" {
			return r.declare(parts[0])
		}
		return nil
	default:
		return nil
	}
	name := r.text(st.ChildByFieldName("name"))
	if name == "" {
		return nil
	}
	r.shapes[name] = shape
	return []string{name}
}

func (r *shapeReader) declareVariables(st *sitter.Node) []string {
	var names []string
	for _, d := range named(st) {
		if d.Kind() != "variable_declarator" {
			continue
		}
		target, value := d.ChildByFieldName("name"), d.ChildByFieldName("value")
		if name := r.bindingName(target); name != "" && value != nil {
			r.values[name] = value
			names = append(names, name)
			continue
		}
		walkNodes(target, func(n *sitter.Node) bool {
			switch n.Kind() {
			case "identifier", "shorthand_property_identifier_pattern":
				r.shapes[r.text(n)] = ExportShape{Reason: setWhenRead}
				names = append(names, r.text(n))
			case "assignment_pattern", "object_assignment_pattern":
				// The default value binds nothing: read the target alone.
				walkNodes(n.ChildByFieldName("left"), func(l *sitter.Node) bool {
					if l.Kind() == "identifier" || l.Kind() == "shorthand_property_identifier_pattern" {
						r.shapes[r.text(l)] = ExportShape{Reason: setWhenRead}
						names = append(names, r.text(l))
					}
					return true
				})
				return false
			}
			return true
		})
	}
	return names
}

func (r *shapeReader) local(name string, hops int) ExportShape {
	if value, ok := r.values[name]; ok && hops < maxHops {
		key := shapeKey{name, hops}
		if s, ok := r.known[key]; ok {
			return s
		}
		s := r.shape(value, hops+1)
		r.known[key] = s
		return s
	}
	if s, ok := r.shapes[name]; ok {
		return s
	}
	return ExportShape{Reason: setWhenRead}
}

func (r *shapeReader) shape(value *sitter.Node, hops int) ExportShape {
	value = inner(value)
	constant := func(n *sitter.Node) bool { return hops < maxHops && r.shape(n, hops+1).Constant }
	if value == nil {
		return ExportShape{Reason: setWhenRead}
	}
	switch value.Kind() {
	case "string", "number", "true", "false", "null", "undefined", "regex", "template_string", "unary_expression":
		return ExportShape{Constant: true}
	case "binary_expression":
		// `a || b` gives one of its sides, which can be a function; the other operators give data.
		if op := r.text(value.ChildByFieldName("operator")); op != "||" && op != "&&" && op != "??" {
			return ExportShape{Constant: true}
		}
	case "arrow_function", "function_expression", "generator_function", "method_definition":
		return ExportShape{Reason: aFunction}
	case "class":
		return ExportShape{Reason: aClass}
	case "array":
		for _, e := range named(value) {
			if e.Kind() == "spread_element" || !constant(e) {
				return ExportShape{Reason: "a list that can hold functions"}
			}
		}
		return ExportShape{Constant: true}
	case "object":
		for _, p := range named(value) {
			held := p
			if p.Kind() == "pair" {
				held = p.ChildByFieldName("value")
			}
			if p.Kind() == "spread_element" || !constant(held) {
				return ExportShape{Reason: "an object that can hold functions"}
			}
		}
		return ExportShape{Constant: true}
	case "identifier", "shorthand_property_identifier":
		name := r.text(value)
		if name == "undefined" {
			return ExportShape{Constant: true}
		}
		s := r.local(name, hops)
		if s.Exported() {
			return ExportShape{Reason: fmt.Sprintf("the %s `%s`, exported in a way `bridge` does not port", strings.TrimPrefix(s.Reason, "a "), name)}
		}
		return s
	case "call_expression":
		return r.called(value, hops)
	case "new_expression":
		made := value.ChildByFieldName("constructor")
		switch name := r.identifier(made); name {
		case "Map", "Set", "Date", "RegExp":
			return ExportShape{Constant: true}
		case "":
			return ExportShape{Reason: "an object made by `new`"}
		default:
			return ExportShape{Reason: "an object made by `new " + name + "`"}
		}
	}
	return ExportShape{Reason: setWhenRead}
}

func (r *shapeReader) called(call *sitter.Node, hops int) ExportShape {
	callee := call.ChildByFieldName("function")
	var first *sitter.Node
	if args := call.ChildByFieldName("arguments"); args != nil && args.Kind() == "arguments" {
		if list := named(args); len(list) > 0 {
			first = list[0]
		}
	}
	if name := r.identifier(callee); name != "" {
		if module, ok := r.stringValue(first); ok && name == "require" {
			return ExportShape{Module: module, Name: "="}
		}
		if name == "Symbol" {
			return ExportShape{Constant: true}
		}
		return ExportShape{Reason: madeBy(name)}
	}
	if object, name, ok := r.member(callee); ok && callee.Kind() == "member_expression" {
		if name == "freeze" && r.identifier(object) == "Object" && first != nil && hops < maxHops {
			return r.shape(first, hops+1)
		}
		return ExportShape{Reason: madeBy(name)}
	}
	return ExportShape{Reason: "made by a call when the module loads, so it may be a function"}
}

func madeBy(callee string) string {
	return "made by calling `" + callee + "` when the module loads, so it may be a function"
}

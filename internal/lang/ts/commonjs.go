package ts

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

// WholeModule is the name of the export a CommonJS file is as a whole (`module.exports = f`): what
// `import f from './f.js'` gives, and `require('./f.js')` itself.
const WholeModule = "default"

// commonExport is one export of a CommonJS file.
type commonExport struct {
	name string
	// value is the expression exported, without parentheses and type assertions. It is a
	// method_definition for `{ f(s) {..} }`, and a shorthand property for `{ f }`.
	value *sitter.Node
	// at is the assignment or the property: its line, and where its JSDoc stands.
	at *sitter.Node
	// whole says the value replaces the module (`module.exports = f`) and is no property of it.
	whole bool
}

// inner is the expression inside parentheses and type assertions (`(f as F)!` is `f`).
func inner(n *sitter.Node) *sitter.Node {
	for n != nil {
		switch n.Kind() {
		case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression", "instantiation_expression":
			if parts := named(n); len(parts) > 0 {
				n = parts[0]
				continue
			}
		case "type_assertion": // `<F>f`: the type comes first
			if parts := named(n); len(parts) > 0 {
				n = parts[len(parts)-1]
				continue
			}
		}
		break
	}
	return n
}

// identifier is the name an expression is, "" for any other expression.
func (f *file) identifier(n *sitter.Node) string {
	if n != nil && (n.Kind() == "identifier" || n.Kind() == "shorthand_property_identifier") {
		return f.text(n)
	}
	return ""
}

// staticKey is the name of a property key written out in full; ok is false for a computed key.
func (f *file) staticKey(n *sitter.Node) (name string, ok bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind() {
	case "property_identifier", "identifier", "number":
		return f.text(n), true
	case "string":
		return f.stringValue(n)
	case "computed_property_name":
		if parts := named(n); len(parts) == 1 {
			return f.stringValue(parts[0])
		}
	}
	return "", false
}

func (f *file) isModuleExports(n *sitter.Node) bool {
	if n == nil || n.Kind() != "member_expression" {
		return false
	}
	return f.text(n.ChildByFieldName("property")) == "exports" && f.identifier(n.ChildByFieldName("object")) == "module"
}

// isExports: `exports` or `module.exports`.
func (f *file) isExports(n *sitter.Node) bool {
	return f.isModuleExports(n) || f.identifier(n) == "exports"
}

// member is the object and the property name of `object.name` and `object["name"]`; ok is false for
// any other target.
func (f *file) member(n *sitter.Node) (object *sitter.Node, name string, ok bool) {
	if n == nil {
		return nil, "", false
	}
	switch n.Kind() {
	case "member_expression":
		if p := n.ChildByFieldName("property"); p != nil && p.Kind() == "property_identifier" {
			return n.ChildByFieldName("object"), f.text(p), true
		}
	case "subscript_expression":
		if name, ok := f.stringValue(n.ChildByFieldName("index")); ok {
			return n.ChildByFieldName("object"), name, true
		}
	}
	return nil, "", false
}

// commonTarget is what an assignment's left side is of a CommonJS module: the module itself
// (whole), or the export name; ok is false when it is neither.
func (f *file) commonTarget(left *sitter.Node) (name string, whole, ok bool) {
	if f.isModuleExports(left) {
		return "", true, true
	}
	if object, name, ok := f.member(left); ok && f.isExports(object) {
		return name, false, true
	}
	return "", false, false
}

// throughExports: the target is written through the name `exports` (`exports.f`), which no longer
// is the module once `module.exports` has another value.
func (f *file) throughExports(left *sitter.Node) bool {
	if left == nil || left.Kind() != "member_expression" && left.Kind() != "subscript_expression" {
		return false
	}
	return f.identifier(left.ChildByFieldName("object")) == "exports"
}

// fillsExports: `Object.assign(module.exports, ..)`, which gives back the exports it filled.
func (f *file) fillsExports(value *sitter.Node) bool {
	if value == nil || value.Kind() != "call_expression" {
		return false
	}
	object, name, ok := f.member(value.ChildByFieldName("function"))
	if !ok || name != "assign" || f.identifier(object) != "Object" {
		return false
	}
	args := value.ChildByFieldName("arguments")
	return args != nil && len(named(args)) > 0 && f.isExports(inner(named(args)[0]))
}

// namesExports: the expression mentions `exports` or `module`, so what was exported before may
// still be part of it.
func (f *file) namesExports(value *sitter.Node) bool {
	found := false
	walkNodes(value, func(n *sitter.Node) bool {
		if name := f.identifier(n); name == "exports" || name == "module" {
			found = true
		}
		return !found
	})
	return found
}

func isFunctionValue(n *sitter.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "arrow_function", "function_expression", "generator_function":
		return true
	}
	return false
}

// commonReader collects a file's CommonJS exports as its statements run.
type commonReader struct {
	f   *file
	out []commonExport
	// attached: `exports` is still the module's exports.
	attached bool
}

func (r *commonReader) drop(name string) {
	r.out = slices.DeleteFunc(r.out, func(e commonExport) bool { return e.name == name })
}

// assign reads one expression statement: a chain of `=` that ends in the value.
func (r *commonReader) assign(expression *sitter.Node) {
	f := r.f
	type target struct {
		name  string
		whole bool
		at    *sitter.Node
	}
	var targets []target
	whole, again := false, false
	value := inner(expression)
	for value != nil && value.Kind() == "assignment_expression" {
		left := value.ChildByFieldName("left")
		name, isWhole, ok := f.commonTarget(left)
		whole = whole || ok && isWhole
		again = again || f.identifier(left) == "exports"
		if ok && (r.attached || !f.throughExports(left)) {
			targets = append(targets, target{name, isWhole, value})
		}
		value = inner(value.ChildByFieldName("right"))
	}
	if value == nil || value.Kind() == "augmented_assignment_expression" {
		return
	}
	same := f.isExports(value) || f.fillsExports(value)
	switch {
	case whole && !same:
		r.attached = again
	case whole && f.identifier(value) == "exports":
		r.attached = true
	case again:
		r.attached = whole || f.isModuleExports(value) || r.attached && same
	}
	for _, t := range targets {
		switch {
		case !t.whole:
			r.name(t.name, value, t.at)
		case f.isExports(value):
		case value.Kind() == "object":
			r.object(value)
		default:
			if value.Kind() != "class" && !isFunctionValue(value) && f.identifier(value) == "" && f.namesExports(value) {
				r.drop(WholeModule)
			} else {
				r.out = nil
			}
			r.out = append(r.out, commonExport{name: WholeModule, value: value, at: t.at, whole: true})
		}
	}
}

// name sets one property of the exports: the last one written wins, and one named `default` does
// not hide the module itself.
func (r *commonReader) name(name string, value, at *sitter.Node) {
	if slices.ContainsFunc(r.out, func(e commonExport) bool { return e.whole && e.name == name }) {
		return
	}
	r.drop(name)
	r.out = append(r.out, commonExport{name: name, value: value, at: at})
}

// object sets the exports to an object literal's properties. An accessor has no value to export, a
// computed key no name.
func (r *commonReader) object(object *sitter.Node) {
	properties := named(object)
	if !slices.ContainsFunc(properties, func(p *sitter.Node) bool { return p.Kind() == "spread_element" }) {
		r.out = nil
	}
	for _, p := range properties {
		var key, value *sitter.Node
		switch p.Kind() {
		case "shorthand_property_identifier":
			r.drop(r.f.text(p))
			r.out = append(r.out, commonExport{name: r.f.text(p), value: p, at: p})
			continue
		case "pair":
			key, value = p.ChildByFieldName("key"), inner(p.ChildByFieldName("value"))
		case "method_definition":
			key = p.ChildByFieldName("name")
			if !hasChildKind(p, "get") && !hasChildKind(p, "set") {
				value = p
			}
		default:
			continue
		}
		name, ok := r.f.staticKey(key)
		if !ok {
			continue
		}
		r.drop(name)
		if value != nil {
			r.out = append(r.out, commonExport{name: name, value: value, at: p})
		}
	}
}

// expressions are the expressions that are statements at file level.
func (f *file) expressions() []*sitter.Node {
	var out []*sitter.Node
	for _, st := range named(f.root()) {
		if st.Kind() == "expression_statement" {
			if parts := named(st); len(parts) > 0 {
				out = append(out, parts[0])
			}
		}
	}
	return out
}

// assigned are the CommonJS exports the file's assignments leave, before a name `module.exports` is
// set to is followed.
func (f *file) assigned() []commonExport {
	r := &commonReader{f: f, attached: true}
	for _, e := range f.expressions() {
		r.assign(e)
	}
	return r.out
}

// wholeName is the name `module.exports` is set to, "" when it is set to none.
func (f *file) wholeName(exports []commonExport) string {
	for _, e := range exports {
		if e.whole {
			return f.identifier(e.value)
		}
	}
	return ""
}

// objectNamed is the object literal a name is declared with at file level, or nil.
func (f *file) objectNamed(name string) *sitter.Node {
	for _, st := range named(f.root()) {
		if !isVarDecl(st) {
			continue
		}
		for _, d := range named(st) {
			if d.Kind() != "variable_declarator" || f.bindingName(d.ChildByFieldName("name")) != name {
				continue
			}
			if v := inner(d.ChildByFieldName("value")); v != nil && v.Kind() == "object" {
				return v
			}
			return nil
		}
	}
	return nil
}

// commonJS lists the CommonJS exports of a file: `module.exports = f` (the export named
// WholeModule), `module.exports = {..}`, `module.exports.f = ..` and `exports.f = ..`, at file
// level only. `const api = {..}; module.exports = api` exports the object's properties, and
// `f.sync = g` beside `module.exports = f` exports `sync`.
func (f *file) commonJS() []commonExport {
	out := f.assigned()
	local := f.wholeName(out)
	if local == "" {
		return out
	}
	r := &commonReader{f: f}
	var writes []commonExport
	object := f.objectNamed(local)
	for _, e := range out {
		switch {
		case !e.whole:
			writes = append(writes, e)
		case object == nil:
			r.out = append(r.out, e)
		}
	}
	if object != nil {
		r.object(object)
	}
	for _, e := range f.expressions() {
		value := inner(e)
		var names []commonExport
		for value != nil && value.Kind() == "assignment_expression" {
			if o, name, ok := f.member(value.ChildByFieldName("left")); ok && f.identifier(o) == local && name != "prototype" {
				names = append(names, commonExport{name: name, at: value})
			}
			value = inner(value.ChildByFieldName("right"))
		}
		for _, n := range names {
			n.value = value
			writes = append(writes, n)
		}
	}
	slices.SortStableFunc(writes, func(a, b commonExport) int { return int(a.at.StartByte()) - int(b.at.StartByte()) })
	for _, w := range writes {
		if w.value != nil {
			r.name(w.name, w.value, w.at)
		}
	}
	return r.out
}

// commonFunctions are the exported functions among a file's CommonJS exports. local are the
// functions and variables declared at file level.
func (f *file) commonFunctions(path, source string, local map[string]localDef) []lang.Fn {
	var out []lang.Fn
	for _, e := range f.commonJS() {
		var entry exportedFn
		var ok, ownThis bool
		if name := f.identifier(e.value); name != "" {
			def, found := local[name]
			switch {
			case !found:
				continue
			case def.fn != nil:
				entry, ok = f.functionEntry(path, def.fn, def.doc, e.name)
				ownThis = usesThis(def.fn)
			default:
				value := inner(def.decl.ChildByFieldName("value"))
				entry, ok = f.valueEntry(path, e.name, value, def.doc)
				ownThis = ok && usesThis(value)
			}
		} else {
			entry, ok = f.valueEntry(path, e.name, e.value, leadingDoc(source, int(e.at.StartByte())))
			ownThis = ok && usesThis(e.value)
		}
		if !ok {
			continue
		}
		if ownThis && entry.Blocker == "" {
			entry.Blocker = "uses `this`, the object it is called on"
		}
		entry.WholeModule = e.whole
		out = append(out, entry)
	}
	return out
}

// usesThis: the function reads its own `this`. That of a function or class inside it is another
// object; an arrow function's is the one around it.
func usesThis(fn *sitter.Node) bool {
	found := false
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if found {
			return
		}
		switch n.Kind() {
		case "this":
			// `function f(this: Window)` only types it.
			if p := n.Parent(); p == nil || p.Kind() != "required_parameter" {
				found = true
			}
			return
		case "function_declaration", "generator_function_declaration", "function_expression", "generator_function":
			return
		case "method_definition", "field_definition", "public_field_definition":
			// The key is computed outside the member.
			for _, c := range named(n) {
				if c.Kind() == "computed_property_name" {
					visit(c)
				}
			}
			return
		case "class_static_block":
			return
		}
		for _, c := range children(n) {
			visit(c)
		}
	}
	for _, c := range children(fn) {
		visit(c)
	}
	return found
}

// identifierName: the text can follow a dot in JavaScript (reserved words can).
func identifierName(s string) bool {
	for i, c := range s {
		switch {
		case c == '_' || c == '$' || unicode.IsLetter(c):
		case i > 0 && (unicode.IsDigit(c) || unicode.Is(unicode.Mn, c) || unicode.Is(unicode.Mc, c) || c == '\u200c' || c == '\u200d'):
		default:
			return false
		}
	}
	return s != ""
}

// NotAName is why an export stays whose name JavaScript cannot write after a dot.
const NotAName = "its export name is not a JavaScript identifier"

// isCommonJS: the file assigns to `module.exports` or `exports` at file level.
func (f *file) isCommonJS() bool {
	for _, e := range f.expressions() {
		value := inner(e)
		for value != nil && value.Kind() == "assignment_expression" {
			if _, _, ok := f.commonTarget(value.ChildByFieldName("left")); ok {
				return true
			}
			value = inner(value.ChildByFieldName("right"))
		}
	}
	return false
}

// IsCommonJS says a file exports through `module.exports` or `exports`.
func IsCommonJS(path, source string) bool {
	if !strings.Contains(source, "exports") {
		return false
	}
	f := parseFile(path, source)
	if f == nil {
		return false
	}
	defer f.close()
	return f.isCommonJS()
}

// CommonJSBinding is the name inside the file behind one of its CommonJS exports: what `enable`
// changes. found is false when the file has no such CommonJS export; the error says why one has no
// name to change.
func CommonJSBinding(path, source, exported string) (local string, found bool, err error) {
	if !strings.Contains(source, "exports") {
		return "", false, nil
	}
	f := parseFile(path, source)
	if f == nil {
		return "", false, nil
	}
	defer f.close()
	for _, e := range f.commonJS() {
		if e.name != exported {
			continue
		}
		if name := f.identifier(e.value); name != "" {
			return name, true, nil
		}
		form := "exports." + exported
		if e.whole {
			form = "module.exports"
		}
		return "", true, fmt.Errorf("%s gives the function straight to `%s`, so the file has no name for it that the switch could change. "+
			"Declare it (`function name(..) {..}`), then write `%s = name`, or import the module `%s shadow` writes", path, form, form, core.Name)
	}
	return "", false, nil
}

// ExportLocal is an exported name and the name inside the file it takes its value from.
type ExportLocal struct{ Exported, Local string }

// ExportLocals lists the exports of a file that have a name inside it, CommonJS and ES ones.
func ExportLocals(path, source string) []ExportLocal {
	f := parseFile(path, source)
	if f == nil {
		return nil
	}
	defer f.close()
	var out []ExportLocal
	for _, e := range f.commonJS() {
		if name := f.identifier(e.value); name != "" {
			out = append(out, ExportLocal{e.name, name})
		}
	}
	for _, st := range named(f.root()) {
		if st.Kind() != "export_statement" || hasChildKind(st, "type") || st.ChildByFieldName("source") != nil {
			continue
		}
		decl := st.ChildByFieldName("declaration")
		if hasChildKind(st, "default") {
			if decl != nil && isFunctionDecl(decl.Kind()) {
				if id := decl.ChildByFieldName("name"); id != nil {
					out = append(out, ExportLocal{"default", f.text(id)})
				}
			} else if name := f.identifier(st.ChildByFieldName("value")); name != "" {
				out = append(out, ExportLocal{"default", name})
			}
			continue
		}
		if decl != nil {
			if isFunctionDecl(decl.Kind()) {
				if id := decl.ChildByFieldName("name"); id != nil {
					out = append(out, ExportLocal{f.text(id), f.text(id)})
				}
			}
			continue
		}
		for _, l := range f.exportList(st) {
			out = append(out, ExportLocal{l.exported, l.local})
		}
	}
	return out
}

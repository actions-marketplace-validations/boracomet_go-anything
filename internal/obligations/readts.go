package obligations

import (
	"fmt"
	"path"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Reading of a TS/JS file for the registry: everything it exports and names, what it exports
// without being able to name it, and every `throw` with the function that contains it. The
// exported functions come from ts.ExportedFunctions (one source of truth with the bridge); the
// rest (values, enums, classes, namespaces, `export default`, re-exports, CommonJS) comes from
// the syntax tree read here.

// tsExtensions are the extensions a relative import may omit or rewrite (`./x.js` for `x.ts`).
var tsExtensions = []string{"ts", "tsx", "mts", "cts", "js", "jsx", "mjs", "cjs"}

// tsCandidates are the paths that specifier, written in file, can stand for: as is, with an
// extension added or rewritten, or as a folder holding `index`. Empty when it would leave the
// root.
func tsCandidates(file, specifier string) []string {
	dir := ""
	if i := strings.LastIndex(file, "/"); i >= 0 {
		dir = file[:i]
	}
	base, ok := normalize(dir + "/" + specifier)
	if !ok {
		return nil
	}
	return tsExpand(base)
}

// tsExpand are the paths that a path without an extension, already from the root, can stand for.
func tsExpand(base string) []string {
	bare := base
	switch path.Ext(base) {
	case ".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs":
		bare = strings.TrimSuffix(base, path.Ext(base))
	}
	out := []string{base}
	for _, stem := range []string{base, bare} {
		for _, ext := range tsExtensions {
			out = append(out, stem+"."+ext, stem+"/index."+ext)
		}
	}
	return out
}

// tsResolves: specifier, written in file, points to a file of the inventory (known).
func tsResolves(file, specifier string, known map[string]bool) bool {
	for _, c := range tsCandidates(file, specifier) {
		if known[c] {
			return true
		}
	}
	return false
}

func isRelative(spec string) bool {
	return strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")
}

// maxBracketNesting is the nesting of parentheses, brackets and braces beyond which a file is not
// given to the parser.
const maxBracketNesting = 1000

// nestsTooDeep is the line where the open parentheses, brackets and braces exceed
// maxBracketNesting; 0 when they do not. An estimate that also counts those inside strings and
// comments: being wrong this way costs one site too many, never a file read halfway. Angle
// brackets do not count.
func nestsTooDeep(source []byte) int {
	depth, line := 0, 1
	for _, b := range source {
		switch b {
		case '\n':
			line++
		case '(', '[', '{':
			depth++
			if depth > maxBracketNesting {
				return line
			}
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		}
	}
	return 0
}

// readTS is what the registry knows about a TS/JS file.
func readTS(file string, source []byte) *fileFacts {
	facts := &fileFacts{}
	if line := nestsTooDeep(source); line > 0 {
		facts.Unreadable = append(facts.Unreadable, siteAt{line, fmt.Sprintf("the file nests brackets deeper than %d levels: it is not read", maxBracketNesting)})
		return facts
	}
	g, ok := GrammarOf(file)
	if !ok {
		g = syntax.TypeScript
	}
	tree, err := syntax.Parse(g, source)
	if err != nil {
		facts.ParseErrors = 1
		return facts
	}
	defer tree.Close()
	r := &tsReader{src: source, locals: map[string]*sitter.Node{}, localKind: map[string]string{}}
	root := tree.Root()
	facts.ParseErrors = countErrors(root)

	var functions []named
	functionNames := map[string]bool{}
	for _, f := range ts.ExportedFunctions(file, string(source)) {
		functions = append(functions, newNamed(f.Name, f.Line, ""))
		functionNames[f.Name] = true
	}
	r.functions = functionNames
	top := syntax.NamedChildren(root)
	r.collectLocals(top)
	for _, st := range top {
		r.statement(st)
	}
	// A CommonJS assignment read here replaces what ExportedFunctions says about it: it gives the
	// line of the assignment and, for a reassignment, the last one wins.
	w := &tsWalk{r: r, src: source, topExprs: map[uint]bool{}, handled: map[uint]bool{}}
	for _, st := range top {
		if st.Kind() == "expression_statement" {
			if e := firstNamed(st); e != nil {
				w.topExprs[e.StartByte()] = true
			}
		}
	}
	for n, k := range r.localKind {
		if k == "class" {
			w.localClasses = append(w.localClasses, n)
		}
	}
	w.visit(root, 0)

	commonjs := map[string]bool{}
	for _, n := range w.named {
		commonjs[n.Name] = true
	}
	var all []named
	for _, f := range functions {
		if !commonjs[f.Name] {
			all = append(all, f)
		}
	}
	all = append(all, r.named...)
	all = append(all, w.named...)
	facts.Named = dedupeLast(all)
	facts.Unresolved = append(r.unresolved, w.unresolved...)
	facts.RelativeReexports = r.relative
	facts.Raises = w.raises
	facts.Unreadable = append(facts.Unreadable, w.unreadable...)
	return facts
}

func countErrors(root *sitter.Node) int {
	n := 0
	syntax.Walk(root, func(x *sitter.Node) bool {
		if x.IsError() || x.IsMissing() {
			n++
		}
		return true
	})
	return n
}

func firstNamed(n *sitter.Node) *sitter.Node {
	if n.NamedChildCount() == 0 {
		return nil
	}
	return n.NamedChild(0)
}

// hasToken reports whether a node has an anonymous child of the given kind (`default`, `type`...).
func hasToken(n *sitter.Node, kind string) bool {
	for _, c := range syntax.Children(n) {
		if !c.IsNamed() && c.Kind() == kind {
			return true
		}
	}
	return false
}

type tsReader struct {
	src        []byte
	functions  map[string]bool
	locals     map[string]*sitter.Node // class declarations by name
	localKind  map[string]string       // class, value, enum, function
	named      []named
	unresolved []siteAt
	relative   []reexport
}

func (r *tsReader) text(n *sitter.Node) string { return syntax.Text(n, r.src) }

func (r *tsReader) push(name string, line int, detail string) {
	r.named = append(r.named, newNamed(name, line, detail))
}

func (r *tsReader) unresolve(line int, reason string) {
	r.unresolved = append(r.unresolved, siteAt{line, reason})
}

// bindingNames are the names a binding pattern declares; false when the pattern is deeper than
// the bound.
func (r *tsReader) bindingNames(n *sitter.Node, out *[]string, depth int) bool {
	if n == nil {
		return true
	}
	if depth >= maxDepth {
		return false
	}
	ok := true
	switch n.Kind() {
	case "identifier", "shorthand_property_identifier_pattern":
		*out = append(*out, r.text(n))
	case "object_pattern", "array_pattern":
		for _, c := range syntax.NamedChildren(n) {
			ok = r.bindingNames(c, out, depth+1) && ok
		}
	case "pair_pattern":
		ok = r.bindingNames(n.ChildByFieldName("value"), out, depth+1)
	case "assignment_pattern", "object_assignment_pattern":
		ok = r.bindingNames(n.ChildByFieldName("left"), out, depth+1)
	case "rest_pattern":
		if c := firstNamed(n); c != nil {
			ok = r.bindingNames(c, out, depth+1)
		}
	}
	return ok
}

func isFunctionValue(n *sitter.Node) bool {
	return n != nil && (n.Kind() == "arrow_function" || n.Kind() == "function_expression" || n.Kind() == "function" || n.Kind() == "generator_function")
}

// staticKey is the name of a key written out in full; ok is false for a computed key.
func (r *tsReader) staticKey(n *sitter.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind() {
	case "property_identifier", "identifier", "private_property_identifier":
		return r.text(n), true
	case "string":
		return stringContent(r.text(n)), true
	case "number":
		return r.text(n), true
	}
	return "", false
}

func stringContent(lit string) string {
	if len(lit) >= 2 {
		return lit[1 : len(lit)-1]
	}
	return lit
}

func (r *tsReader) collectLocals(body []*sitter.Node) {
	for _, st := range body {
		switch st.Kind() {
		case "class_declaration", "abstract_class_declaration":
			if id := st.ChildByFieldName("name"); id != nil {
				r.locals[r.text(id)] = st
				r.localKind[r.text(id)] = "class"
			}
		case "lexical_declaration", "variable_declaration":
			for _, d := range syntax.NamedChildren(st) {
				if d.Kind() != "variable_declarator" {
					continue
				}
				var names []string
				r.bindingNames(d.ChildByFieldName("name"), &names, 0)
				for _, n := range names {
					r.localKind[n] = "value"
				}
			}
		case "enum_declaration":
			if id := st.ChildByFieldName("name"); id != nil {
				r.localKind[r.text(id)] = "enum"
			}
		case "function_declaration", "generator_function_declaration":
			if id := st.ChildByFieldName("name"); id != nil {
				r.localKind[r.text(id)] = "function"
			}
		}
	}
}

func (r *tsReader) statement(st *sitter.Node) {
	if st.Kind() != "export_statement" {
		return
	}
	line := syntax.Line(st)
	typeOnly := hasToken(st, "type")
	source := st.ChildByFieldName("source")
	decl := st.ChildByFieldName("declaration")
	switch {
	case hasToken(st, "="):
		// `export = x`
		e := firstNamed(st)
		switch {
		case e == nil:
		case e.Kind() == "identifier":
			r.push("default", line, "export = "+r.text(e))
			if r.localKind[r.text(e)] == "class" {
				r.classMembers(r.locals[r.text(e)], "default")
			}
		case isFunctionValue(e) || e.Kind() == "class" || e.Kind() == "object":
			r.push("default", line, "export =")
		default:
			r.unresolve(line, "`export =` of an expression the scan cannot read")
		}
	case hasToken(st, "default"):
		r.defaultExport(st, line)
	case decl != nil:
		r.declaration(decl, "", true, line)
	case typeOnly:
		// Types only: no surface at run time.
	case source != nil && hasChild(st, "namespace_export"):
		ns := ""
		for _, c := range syntax.NamedChildren(st) {
			if c.Kind() == "namespace_export" {
				ns = r.text(firstNamed(c))
			}
		}
		spec := stringContent(r.text(source))
		r.unresolve(line, fmt.Sprintf("`export * as %s from '%s'` re-exports names this scan does not list", ns, spec))
	case source != nil && hasChild(st, "export_clause"):
		spec := stringContent(r.text(source))
		for _, c := range syntax.NamedChildren(st) {
			if c.Kind() != "export_clause" {
				continue
			}
			for _, s := range syntax.NamedChildren(c) {
				if s.Kind() != "export_specifier" || hasToken(s, "type") {
					continue
				}
				local, exported := r.specifierNames(s)
				r.push(exported, line, fmt.Sprintf("re-export of %s from '%s'", local, spec))
			}
		}
	case source != nil:
		// `export * from '...'`
		spec := stringContent(r.text(source))
		if isRelative(spec) {
			r.relative = append(r.relative, reexport{line, spec})
		} else {
			r.unresolve(line, fmt.Sprintf("`export * from '%s'` re-exports names this scan does not list", spec))
		}
	default:
		for _, c := range syntax.NamedChildren(st) {
			if c.Kind() != "export_clause" {
				continue
			}
			for _, s := range syntax.NamedChildren(c) {
				if s.Kind() != "export_specifier" || hasToken(s, "type") {
					continue
				}
				local, exported := r.specifierNames(s)
				r.listed(local, exported, line)
			}
		}
	}
}

func hasChild(n *sitter.Node, kind string) bool {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == kind {
			return true
		}
	}
	return false
}

func (r *tsReader) specifierNames(s *sitter.Node) (local, exported string) {
	local = r.text(s.ChildByFieldName("name"))
	exported = local
	if a := s.ChildByFieldName("alias"); a != nil {
		exported = r.text(a)
	}
	return
}

// listed is `export { local as exported }`.
func (r *tsReader) listed(local, exported string, line int) {
	if r.functions[exported] {
		return
	}
	switch r.localKind[local] {
	case "class":
		r.class(r.locals[local], exported, line)
	case "enum":
		r.push(exported, line, "enum")
	case "value":
		r.push(exported, line, "value")
	case "function":
		r.push(exported, line, "")
	default:
		r.push(exported, line, "binding")
	}
}

func (r *tsReader) defaultExport(st *sitter.Node, line int) {
	if d := st.ChildByFieldName("declaration"); d != nil {
		switch d.Kind() {
		case "function_declaration", "generator_function_declaration":
			local := ""
			if id := d.ChildByFieldName("name"); id != nil {
				local = r.text(id)
			}
			r.push("default", line, local)
		case "class_declaration", "abstract_class_declaration":
			local := ""
			if id := d.ChildByFieldName("name"); id != nil {
				local = r.text(id)
			}
			r.push("default", line, local)
			r.classMembers(d, "default")
		case "interface_declaration":
		}
		return
	}
	v := st.ChildByFieldName("value")
	local := ""
	var class *sitter.Node
	if v != nil {
		if v.Kind() == "identifier" {
			local = r.text(v)
			if r.localKind[local] == "class" {
				class = r.locals[local]
			}
		} else if v.Kind() == "class" {
			class = v
		}
	}
	r.push("default", line, local)
	if class != nil {
		r.classMembers(class, "default")
	}
}

// declaration is an exported declaration. top: at file level, where ExportedFunctions already
// listed the functions; inside a namespace, they are listed here.
func (r *tsReader) declaration(d *sitter.Node, prefix string, top bool, line int) {
	switch d.Kind() {
	case "lexical_declaration", "variable_declaration":
		for _, decl := range syntax.NamedChildren(d) {
			if decl.Kind() != "variable_declarator" {
				continue
			}
			var names []string
			id := decl.ChildByFieldName("name")
			if !r.bindingNames(id, &names, 0) {
				r.unresolve(line, "a binding pattern nested too deeply to read")
			}
			function := isFunctionValue(decl.ChildByFieldName("value")) && id != nil && id.Kind() == "identifier"
			if function && top {
				continue
			}
			detail := "value"
			if function {
				detail = ""
			}
			for _, n := range names {
				r.push(prefix+n, line, detail)
			}
		}
	case "function_declaration", "generator_function_declaration":
		if !top {
			if id := d.ChildByFieldName("name"); id != nil && d.ChildByFieldName("body") != nil {
				r.push(prefix+r.text(id), line, "")
			}
		}
	case "class_declaration", "abstract_class_declaration":
		if id := d.ChildByFieldName("name"); id != nil {
			r.class(d, prefix+r.text(id), line)
		}
	case "enum_declaration":
		if id := d.ChildByFieldName("name"); id != nil {
			r.push(prefix+r.text(id), line, "enum")
		}
	case "internal_module", "module":
		r.namespace(d, prefix, line)
	case "import_alias":
		r.unresolve(line, "`export import` alias is not listed")
	}
	// Types, signatures and ambient declarations have no surface at run time.
}

func (r *tsReader) namespace(ns *sitter.Node, prefix string, line int) {
	if strings.Count(prefix, ".") >= maxDepth {
		r.unresolve(line, "namespaces nested too deeply to read")
		return
	}
	nameNode := ns.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	name := r.text(nameNode)
	inner := prefix + name + "."
	before := len(r.named)
	if body := ns.ChildByFieldName("body"); body != nil {
		for _, st := range syntax.NamedChildren(body) {
			switch st.Kind() {
			case "export_statement":
				if d := st.ChildByFieldName("declaration"); d != nil {
					r.declaration(d, inner, false, syntax.Line(st))
				}
			}
		}
	}
	if len(r.named) == before {
		r.push(prefix+name, line, "namespace")
	}
}

// class is an exported class: its public members, or the class itself when it has none.
func (r *tsReader) class(c *sitter.Node, name string, line int) {
	before := len(r.named)
	r.classMembers(c, name)
	if len(r.named) == before {
		r.push(name, line, "class")
	}
}

func (r *tsReader) classMembers(c *sitter.Node, name string) {
	if c == nil {
		return
	}
	body := c.ChildByFieldName("body")
	if body == nil {
		return
	}
	for _, el := range syntax.NamedChildren(body) {
		switch el.Kind() {
		case "method_definition":
			r.method(el, name)
		case "public_field_definition":
			if r.hiddenMember(el) {
				continue
			}
			kind := "field"
			if hasToken(el, "static") {
				kind = "static field"
			}
			if hasToken(el, "accessor") {
				kind = "accessor"
			}
			r.member(el.ChildByFieldName("name"), name, syntax.Line(el), kind)
		}
	}
}

// hiddenMember: a private member is not a surface.
func (r *tsReader) hiddenMember(el *sitter.Node) bool {
	if k := el.ChildByFieldName("name"); k != nil && k.Kind() == "private_property_identifier" {
		return true
	}
	for _, c := range syntax.NamedChildren(el) {
		if c.Kind() == "accessibility_modifier" {
			t := r.text(c)
			if t == "private" || t == "protected" {
				return true
			}
		}
	}
	return false
}

func (r *tsReader) method(m *sitter.Node, class string) {
	if r.hiddenMember(m) {
		return
	}
	line := syntax.Line(m)
	key := m.ChildByFieldName("name")
	if key != nil && key.Kind() == "property_identifier" && r.text(key) == "constructor" {
		r.push(class+".constructor", line, "constructor")
		return
	}
	kind := "method"
	switch {
	case hasToken(m, "get"):
		kind = "getter"
	case hasToken(m, "set"):
		kind = "setter"
	case hasToken(m, "static"):
		kind = "static method"
	}
	r.member(key, class, line, kind)
}

func (r *tsReader) member(key *sitter.Node, class string, line int, kind string) {
	if name, ok := r.staticKey(key); ok {
		r.push(class+"."+name, line, kind)
		return
	}
	r.unresolve(line, fmt.Sprintf("a computed member name in `%s`", class))
}

// tsWalk is the walk over the whole tree: CommonJS assignments at any depth and the `throw`s.
type tsWalk struct {
	r            *tsReader
	src          []byte
	localClasses []string
	// topExprs are the expressions that are statements at file level (by start byte).
	topExprs map[uint]bool
	// handled are the references to `exports` or `module.exports` whose use is understood.
	handled    map[uint]bool
	named      []named
	unresolved []siteAt
	raises     []raise
	owners     []string
	classes    []string
	unreadable []siteAt
	tooDeep    bool
}

func (w *tsWalk) text(n *sitter.Node) string { return syntax.Text(n, w.src) }

func (w *tsWalk) unresolve(n *sitter.Node, reason string) {
	w.unresolved = append(w.unresolved, siteAt{syntax.Line(n), reason})
}

func (w *tsWalk) owner() string {
	if len(w.owners) == 0 {
		return "(module)"
	}
	return w.owners[len(w.owners)-1]
}

func (w *tsWalk) className() string {
	if len(w.classes) == 0 {
		return ""
	}
	return w.classes[len(w.classes)-1]
}

func (w *tsWalk) exported(name string, at *sitter.Node, top bool) {
	if top {
		w.named = append(w.named, newNamed(name, syntax.Line(at), "commonjs"))
		return
	}
	w.unresolve(at, fmt.Sprintf("`%s` is exported inside a function or block", name))
}

// exportsRef: the start byte of the node if it is `exports` or `module.exports`.
func (w *tsWalk) exportsRef(n *sitter.Node) (uint, bool) {
	if n == nil {
		return 0, false
	}
	switch n.Kind() {
	case "identifier":
		if w.text(n) == "exports" {
			return n.StartByte(), true
		}
	case "member_expression":
		if w.isModuleExports(n) {
			return n.StartByte(), true
		}
	case "parenthesized_expression":
		return w.exportsRef(firstNamed(n))
	}
	return 0, false
}

func (w *tsWalk) isModuleExports(n *sitter.Node) bool {
	if n.Kind() != "member_expression" {
		return false
	}
	o, p := n.ChildByFieldName("object"), n.ChildByFieldName("property")
	return o != nil && p != nil && o.Kind() == "identifier" && w.text(o) == "module" && w.text(p) == "exports"
}

func (w *tsWalk) properties(obj *sitter.Node, top bool) {
	for _, p := range syntax.NamedChildren(obj) {
		switch p.Kind() {
		case "pair":
			if name, ok := w.r.staticKey(p.ChildByFieldName("key")); ok {
				w.exported(name, p, top)
			} else {
				w.unresolve(p, "a computed key in an exported object")
			}
		case "shorthand_property_identifier":
			w.exported(w.text(p), p, top)
		case "method_definition":
			if name, ok := w.r.staticKey(p.ChildByFieldName("name")); ok {
				w.exported(name, p, top)
			} else {
				w.unresolve(p, "a computed key in an exported object")
			}
		case "spread_element":
			w.unresolve(p, "a spread in an exported object")
		}
	}
}

func isRequireCall(n *sitter.Node, src []byte) bool {
	if n == nil || n.Kind() != "call_expression" {
		return false
	}
	f := n.ChildByFieldName("function")
	return f != nil && f.Kind() == "identifier" && syntax.Text(f, src) == "require"
}

func (w *tsWalk) moduleExports(right *sitter.Node, at *sitter.Node, top bool) {
	switch {
	case right != nil && right.Kind() == "object":
		w.properties(right, top)
	case isRequireCall(right, w.src):
		w.unresolve(at, "`module.exports` re-exports a `require(...)`")
	default:
		w.exported("default", at, top)
	}
}

func isFunctionNode(n *sitter.Node) bool {
	return n != nil && (n.Kind() == "arrow_function" || n.Kind() == "function_expression" || n.Kind() == "function" || n.Kind() == "generator_function")
}

// functionOwner is the name a function gives the `throw`s it contains; "" for an anonymous
// function, which adds none.
func (w *tsWalk) functionOwner(n *sitter.Node) string {
	switch n.Kind() {
	case "function_declaration", "generator_function_declaration":
		if id := n.ChildByFieldName("name"); id != nil {
			return w.text(id)
		}
	case "function_expression", "generator_function":
		if id := n.ChildByFieldName("name"); id != nil {
			return w.text(id)
		}
	case "method_definition":
		name := "(computed)"
		if k, ok := w.r.staticKey(n.ChildByFieldName("name")); ok {
			name = k
		}
		if c := w.className(); c != "" {
			return c + "." + name
		}
		return name
	}
	// An anonymous function takes the name of what it is assigned to.
	p := n.Parent()
	if p == nil {
		return ""
	}
	switch p.Kind() {
	case "variable_declarator":
		if id := p.ChildByFieldName("name"); id != nil && id.Kind() == "identifier" && p.ChildByFieldName("value") != nil && p.ChildByFieldName("value").Id() == n.Id() {
			return w.text(id)
		}
	case "assignment_expression":
		if r := p.ChildByFieldName("right"); r != nil && r.Id() == n.Id() {
			left := p.ChildByFieldName("left")
			// `module.exports = function (s) { ... }` is the export named `default`.
			if left != nil && w.isModuleExports(left) {
				return "default"
			}
			if left != nil && left.Kind() == "member_expression" {
				if o := left.ChildByFieldName("object"); o != nil {
					if _, ok := w.exportsRef(o); ok {
						if pr := left.ChildByFieldName("property"); pr != nil {
							return w.text(pr)
						}
					}
				}
				return collapse(w.text(left))
			}
			if left != nil && left.Kind() == "subscript_expression" {
				if o := left.ChildByFieldName("object"); o != nil {
					if _, ok := w.exportsRef(o); ok {
						if idx := left.ChildByFieldName("index"); idx != nil && idx.Kind() == "string" {
							return stringContent(w.text(idx))
						}
					}
				}
			}
		}
	case "export_statement":
		// `export default (s) => { ... }`
		if v := p.ChildByFieldName("value"); v != nil && v.Id() == n.Id() && hasToken(p, "default") {
			return "default"
		}
	case "pair":
		if v := p.ChildByFieldName("value"); v != nil && v.Id() == n.Id() {
			if k, ok := w.r.staticKey(p.ChildByFieldName("key")); ok {
				return k
			}
		}
	case "public_field_definition":
		if v := p.ChildByFieldName("value"); v != nil && v.Id() == n.Id() {
			if k, ok := w.r.staticKey(p.ChildByFieldName("name")); ok {
				if c := w.className(); c != "" {
					return c + "." + k
				}
				return k
			}
		}
	}
	return ""
}

func (w *tsWalk) visit(n *sitter.Node, depth int) {
	if depth >= maxDepth {
		if !w.tooDeep {
			w.tooDeep = true
			w.unreadable = append(w.unreadable, siteAt{syntax.Line(n), fmt.Sprintf("the file nests deeper than %d levels: the part below is not read", maxDepth)})
		}
		return
	}
	pushedOwner, pushedClass := false, false
	switch n.Kind() {
	case "throw_statement":
		w.raises = append(w.raises, raise{Owner: w.owner(), Line: syntax.Line(n), Statement: collapse(w.text(n))})
	case "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "arrow_function", "method_definition":
		if name := w.functionOwner(n); name != "" {
			w.owners = append(w.owners, name)
			pushedOwner = true
		}
	case "class_declaration", "abstract_class_declaration", "class":
		name := ""
		if id := n.ChildByFieldName("name"); id != nil {
			name = w.text(id)
		}
		w.classes = append(w.classes, name)
		pushedClass = true
	case "assignment_expression":
		w.assignment(n)
	case "call_expression":
		w.call(n)
	case "member_expression":
		if w.isModuleExports(n) && !w.handled[n.StartByte()] {
			w.unresolve(n, "`module.exports` is used in a way the scan cannot follow")
		}
	case "identifier":
		if w.text(n) == "exports" && !w.handled[n.StartByte()] && !w.isPropertyName(n) {
			w.unresolve(n, "`exports` is used in a way the scan cannot follow")
		}
	case "import":
		// handled with its call
	}
	for _, c := range syntax.Children(n) {
		w.visit(c, depth+1)
	}
	if pushedOwner {
		w.owners = w.owners[:len(w.owners)-1]
	}
	if pushedClass {
		w.classes = w.classes[:len(w.classes)-1]
	}
}

// isPropertyName: an identifier that names a property (`x.exports` is not the CommonJS object).
func (w *tsWalk) isPropertyName(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	if p.Kind() == "member_expression" {
		if pr := p.ChildByFieldName("property"); pr != nil && pr.Id() == n.Id() {
			return true
		}
	}
	return false
}

func (w *tsWalk) assignment(n *sitter.Node) {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	top := w.topExprs[n.StartByte()]
	exported := false
	switch {
	case left != nil && w.isModuleExports(left):
		w.handled[left.StartByte()] = true
		w.moduleExports(right, n, top)
		exported = true
	case left != nil && left.Kind() == "member_expression":
		if o := left.ChildByFieldName("object"); o != nil {
			if start, ok := w.exportsRef(o); ok {
				w.handled[start] = true
				exported = true
				if p := left.ChildByFieldName("property"); p != nil {
					w.exported(w.text(p), n, top)
				}
			}
		}
	case left != nil && left.Kind() == "subscript_expression":
		if o := left.ChildByFieldName("object"); o != nil {
			if start, ok := w.exportsRef(o); ok {
				w.handled[start] = true
				if idx := left.ChildByFieldName("index"); idx != nil && idx.Kind() == "string" {
					exported = true
					w.exported(stringContent(w.text(idx)), n, top)
				} else {
					w.unresolve(n, "a computed key on `exports`")
				}
			}
		}
	}
	if exported && top && right != nil && right.Kind() == "identifier" {
		for _, c := range w.localClasses {
			if c == w.text(right) {
				w.unresolve(n, fmt.Sprintf("the class `%s` is exported by assignment: its methods are not listed", c))
				break
			}
		}
	}
}

func (w *tsWalk) call(n *sitter.Node) {
	f := n.ChildByFieldName("function")
	args := n.ChildByFieldName("arguments")
	var argv []*sitter.Node
	if args != nil {
		argv = syntax.NamedChildren(args)
	}
	w.explicitFailure(n, f, argv)
	if f == nil {
		return
	}
	switch {
	case f.Kind() == "identifier" && w.text(f) == "eval" && len(argv) > 0:
		w.unresolve(n, "code is evaluated from a string: the exports it makes are not listed")
	case f.Kind() == "identifier" && w.text(f) == "require":
		if len(argv) > 0 && argv[0].Kind() != "string" {
			w.computedImport(n, argv[0])
		}
	case f.Kind() == "import":
		if len(argv) > 0 && argv[0].Kind() != "string" {
			w.computedImport(n, argv[0])
		}
	case f.Kind() == "member_expression":
		o, p := f.ChildByFieldName("object"), f.ChildByFieldName("property")
		if o != nil && o.Kind() == "identifier" && w.text(o) == "Object" && len(argv) > 0 && p != nil {
			if start, ok := w.exportsRef(argv[0]); ok {
				w.handled[start] = true
				w.objectCall(n, argv, w.text(p), w.topExprs[n.StartByte()])
			}
		}
	}
}

// computedImport: an `import(...)` or a `require(...)` whose specifier is not a string literal:
// the import scanner does not list it, so the closure does not follow it.
func (w *tsWalk) computedImport(at *sitter.Node, spec *sitter.Node) {
	reason := "an import whose specifier is not a literal: the module it loads is not known"
	if relativeHead(spec, w.src) {
		reason = "a relative import whose specifier is not a literal: the file it loads is not read"
	}
	w.unreadable = append(w.unreadable, siteAt{syntax.Line(at), reason})
}

// relativeHead: the static start of a computed specifier is a relative path (`./${name}`).
func relativeHead(n *sitter.Node, src []byte) bool {
	rel := func(s string) bool { return strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") }
	switch n.Kind() {
	case "string":
		return rel(stringContent(syntax.Text(n, src)))
	case "template_string":
		t := strings.TrimPrefix(syntax.Text(n, src), "`")
		return rel(t)
	case "binary_expression":
		return relativeHead(n.ChildByFieldName("left"), src)
	case "parenthesized_expression":
		return relativeHead(firstNamed(n), src)
	}
	return false
}

func (w *tsWalk) objectCall(call *sitter.Node, argv []*sitter.Node, method string, top bool) {
	switch method {
	case "defineProperty":
		if len(argv) > 1 && argv[1].Kind() == "string" {
			w.exported(stringContent(w.text(argv[1])), call, top)
		} else {
			w.unresolve(call, "`Object.defineProperty` on `exports` with a computed key")
		}
	case "assign":
		for _, a := range argv[1:] {
			if a.Kind() == "object" {
				w.properties(a, top)
			} else {
				w.unresolve(call, "`Object.assign` on `exports` with a value that is not an object literal")
			}
		}
	default:
		w.unresolve(call, "`exports` is passed to an `Object` method the scan cannot follow")
	}
}

// explicitFailure: an explicit stop other than a `throw`: `process.exit(2)`, `Promise.reject(...)`,
// `ctx.throw(...)`. `exit(0)` and `exit()` are a normal exit.
func (w *tsWalk) explicitFailure(call, f *sitter.Node, argv []*sitter.Node) {
	if f == nil || f.Kind() != "member_expression" {
		return
	}
	o, p := f.ChildByFieldName("object"), f.ChildByFieldName("property")
	if o == nil || p == nil || o.Kind() != "identifier" {
		return
	}
	fails := false
	switch w.text(o) + "." + w.text(p) {
	case "process.exit", "Deno.exit":
		switch {
		case len(argv) == 0:
		case argv[0].Kind() == "number":
			fails = w.text(argv[0]) != "0"
		default:
			fails = true
		}
	case "Promise.reject", "ctx.throw":
		fails = true
	}
	if fails {
		w.raises = append(w.raises, raise{Owner: w.owner(), Line: syntax.Line(call), Statement: collapse(w.text(call))})
	}
}

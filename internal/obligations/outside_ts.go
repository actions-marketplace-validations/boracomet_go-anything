package obligations

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// reference is what a name stands for: a module or another name, then members of it.
type reference struct {
	// module is set for a reference to a module (`fs`), name otherwise.
	module, name string
	members      []string
}

func moduleReference(specifier string) *reference {
	return &reference{module: strings.TrimPrefix(specifier, "node:")}
}

// member is the reference's member of that name; `default` is the module itself.
func (r *reference) member(name string) *reference {
	out := &reference{module: r.module, name: r.name, members: slices.Clone(r.members)}
	if name != "default" {
		out.members = append(out.members, name)
	}
	return out
}

func (r *reference) with(head string) string {
	return strings.Join(append([]string{head}, r.members...), ".")
}

var (
	// tsGlobals are the names with an effect that a file has without an import.
	tsGlobals = []string{"fetch", "XMLHttpRequest", "WebSocket", "EventSource", "process", "navigator", "Bun", "Deno"}
	// tsGlobalObjects are the names of the object that holds them.
	tsGlobalObjects = []string{"globalThis", "window", "self", "global"}
)

// maxFollowed is how many names a reference is followed through.
const maxFollowed = 16

// tsScope is a function, a block or the file, with what its names stand for (nil: something the
// scan does not follow).
type tsScope struct {
	parent   *tsScope
	function bool
	bound    map[string]*reference
}

// bind says what a name stands for; the first word on a name is kept.
func (s *tsScope) bind(name string, to *reference) {
	if _, ok := s.bound[name]; !ok {
		s.bound[name] = to
	}
}

// ofFunction is the scope a `var` belongs to.
func (s *tsScope) ofFunction() *tsScope {
	for s.parent != nil && !s.function {
		s = s.parent
	}
	return s
}

// resolve follows a reference to a module or a global; "" when it ends elsewhere.
func (s *tsScope) resolve(r *reference, followed int) string {
	if r == nil || followed > maxFollowed {
		return ""
	}
	if r.module != "" {
		return r.with(r.module)
	}
	for at := s; at != nil; at = at.parent {
		to, ok := at.bound[r.name]
		if !ok {
			continue
		}
		head := at.resolve(to, followed+1)
		if head == "" {
			return ""
		}
		return r.with(head)
	}
	switch {
	case slices.Contains(tsGlobalObjects, r.name) && len(r.members) > 0 && slices.Contains(tsGlobals, r.members[0]):
		return strings.Join(r.members, ".")
	case slices.Contains(tsGlobals, r.name):
		return r.with(r.name)
	}
	return ""
}

// body is where a function or a class is written: its name, as raise.Owner names it, and the line
// it starts on.
type body struct {
	name string
	line int
}

// fileCalls is what one source file runs: the calls it makes, the bodies it holds and the names
// it exports something of its own under.
type fileCalls struct {
	calls  []call
	bodies []body
	// aliases are the exports by their public name, then the local one; a later one wins.
	aliases [][2]string
}

// tsCalls is the walk over a TS/JS file that collects them. The owners are the ones readTS gives
// the file's errors: both ask the same tsWalk.
type tsCalls struct {
	fileCalls
	w     *tsWalk
	scope *tsScope
	// found are the calls with the scope and the reference to resolve once every name is bound:
	// a function can call what is declared further down.
	found []foundCall
}

type foundCall struct {
	scope  *tsScope
	callee *reference
	call   call
}

// readTSCalls reads the calls of a TS/JS file.
func readTSCalls(file string, source []byte) fileCalls {
	if nestsTooDeep(source) > 0 {
		return fileCalls{}
	}
	g, ok := GrammarOf(file)
	if !ok {
		g = syntax.TypeScript
	}
	tree, err := syntax.Parse(g, source)
	if err != nil {
		return fileCalls{}
	}
	defer tree.Close()
	r := &tsReader{src: source}
	c := &tsCalls{w: &tsWalk{r: r, src: source}, scope: &tsScope{bound: map[string]*reference{}}}
	c.children(tree.Root())
	for _, f := range c.found {
		f.call.target = f.scope.resolve(f.callee, 0)
		c.calls = append(c.calls, f.call)
	}
	return c.fileCalls
}

func (c *tsCalls) text(n *sitter.Node) string { return c.w.text(n) }

// open runs inside in a scope of its own.
func (c *tsCalls) open(function bool, inside func()) {
	outer := c.scope
	c.scope = &tsScope{parent: outer, function: function, bound: map[string]*reference{}}
	inside()
	c.scope = outer
}

func (c *tsCalls) children(n *sitter.Node) {
	for _, child := range syntax.NamedChildren(n) {
		c.visit(child)
	}
}

func (c *tsCalls) visit(n *sitter.Node) {
	switch n.Kind() {
	case "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "arrow_function", "method_definition":
		c.function(n)
		return
	case "class_declaration", "abstract_class_declaration", "class":
		c.class(n)
		return
	case "statement_block", "for_statement", "switch_body", "catch_clause":
		c.open(false, func() {
			if p := n.ChildByFieldName("parameter"); p != nil {
				c.bindNames(c.scope, p)
			}
			c.children(n)
		})
		return
	case "for_in_statement":
		c.open(false, func() {
			if k := n.ChildByFieldName("kind"); k != nil {
				to := c.scope
				if c.text(k) == "var" {
					to = to.ofFunction()
				}
				c.bindNames(to, n.ChildByFieldName("left"))
			}
			c.children(n)
		})
		return
	case "class_static_block":
		c.open(true, func() { c.children(n) })
		return
	case "internal_module", "module":
		if name := n.ChildByFieldName("name"); name != nil && name.Kind() == "identifier" {
			c.scope.bind(c.text(name), nil)
		}
		c.open(true, func() { c.children(n) })
		return
	case "enum_declaration":
		if name := n.ChildByFieldName("name"); name != nil {
			c.scope.bind(c.text(name), nil)
		}
	case "variable_declarator":
		c.declarator(n)
	case "import_statement":
		c.imports(n)
		return
	case "export_statement":
		c.exports(n)
	case "assignment_expression":
		c.commonJS(n)
	case "call_expression":
		c.call(n, n.ChildByFieldName("function"), false)
	case "new_expression":
		c.call(n, n.ChildByFieldName("constructor"), true)
	}
	c.children(n)
}

func (c *tsCalls) function(n *sitter.Node) {
	owner := c.w.functionOwner(n)
	if id := n.ChildByFieldName("name"); id != nil && strings.HasSuffix(n.Kind(), "_declaration") {
		c.scope.bind(c.text(id), nil)
	}
	if owner != "" {
		c.bodies = append(c.bodies, body{owner, syntax.Line(n)})
		c.w.owners = append(c.w.owners, owner)
		defer func() { c.w.owners = c.w.owners[:len(c.w.owners)-1] }()
	}
	c.open(true, func() {
		if id := n.ChildByFieldName("name"); id != nil && id.Kind() == "identifier" {
			c.scope.bind(c.text(id), nil)
		}
		if one := n.ChildByFieldName("parameter"); one != nil {
			c.bindNames(c.scope, one)
		}
		if all := n.ChildByFieldName("parameters"); all != nil {
			for _, p := range syntax.NamedChildren(all) {
				if inner := p.ChildByFieldName("pattern"); inner != nil {
					p = inner
				}
				c.bindNames(c.scope, p)
			}
		}
		c.children(n)
	})
}

func (c *tsCalls) class(n *sitter.Node) {
	name := ""
	if id := n.ChildByFieldName("name"); id != nil {
		name = c.text(id)
		c.scope.bind(name, nil)
		c.bodies = append(c.bodies, body{name, syntax.Line(n)})
	}
	c.w.classes = append(c.w.classes, name)
	c.children(n)
	c.w.classes = c.w.classes[:len(c.w.classes)-1]
}

// bindNames binds the names a pattern declares to something the scan does not follow.
func (c *tsCalls) bindNames(to *tsScope, pattern *sitter.Node) {
	var names []string
	c.w.r.bindingNames(pattern, &names, 0)
	for _, name := range names {
		to.bind(name, nil)
	}
}

func (c *tsCalls) declarator(n *sitter.Node) {
	to := c.scope
	if p := n.Parent(); p != nil && p.Kind() == "variable_declaration" {
		to = to.ofFunction()
	}
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	if value := c.reference(n.ChildByFieldName("value"), 0); value != nil {
		switch name.Kind() {
		case "identifier":
			to.bind(c.text(name), value)
		case "object_pattern":
			for _, p := range syntax.NamedChildren(name) {
				switch p.Kind() {
				case "shorthand_property_identifier_pattern":
					to.bind(c.text(p), value.member(c.text(p)))
				case "pair_pattern":
					key, ok := c.w.r.staticKey(p.ChildByFieldName("key"))
					if local := p.ChildByFieldName("value"); ok && local != nil && local.Kind() == "identifier" {
						to.bind(c.text(local), value.member(key))
					}
				}
			}
		}
	}
	c.bindNames(to, name)
}

// inner is an expression without its parentheses and type annotations.
func inner(n *sitter.Node) *sitter.Node {
	for n != nil {
		switch n.Kind() {
		case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression":
			n = firstNamed(n)
		case "type_assertion":
			n = n.NamedChild(n.NamedChildCount() - 1)
		default:
			return n
		}
	}
	return nil
}

func (c *tsCalls) reference(n *sitter.Node, depth int) *reference {
	n = inner(n)
	if n == nil || depth > maxFollowed {
		return nil
	}
	switch n.Kind() {
	case "identifier":
		return &reference{name: c.text(n)}
	case "member_expression":
		p := n.ChildByFieldName("property")
		if object := c.reference(n.ChildByFieldName("object"), depth+1); object != nil && p != nil {
			return object.member(c.text(p))
		}
	case "await_expression":
		return c.reference(firstNamed(n), depth+1)
	case "call_expression":
		// `require('fs')` and `import('fs')`.
		f := n.ChildByFieldName("function")
		args := arguments(n)
		if f != nil && (f.Kind() == "import" || isRequireCall(n, c.w.src)) && len(args) > 0 && args[0].Kind() == "string" {
			return moduleReference(stringContent(c.text(args[0])))
		}
	}
	return nil
}

// arguments are the arguments of a call, comments left out; none for a tagged template.
func arguments(call *sitter.Node) []*sitter.Node {
	args := call.ChildByFieldName("arguments")
	if args == nil || args.Kind() == "template_string" {
		return nil
	}
	return slices.DeleteFunc(syntax.NamedChildren(args), func(a *sitter.Node) bool { return a.Kind() == "comment" })
}

func (c *tsCalls) call(n, callee *sitter.Node, isNew bool) {
	callee = inner(callee)
	if callee == nil {
		return
	}
	made := call{owner: c.w.owner(), line: syntax.Line(n)}
	switch callee.Kind() {
	case "identifier":
		name := c.text(callee)
		if isNew {
			name += ".constructor"
		}
		made.names = append(made.names, name)
	case "member_expression":
		class := ""
		if object := inner(callee.ChildByFieldName("object")); object != nil {
			switch object.Kind() {
			case "this":
				class = c.w.className()
			case "identifier":
				class = c.text(object)
			case "new_expression":
				if of := object.ChildByFieldName("constructor"); of != nil && of.Kind() == "identifier" {
					class = c.text(of)
				}
			}
		}
		if p := callee.ChildByFieldName("property"); p != nil && class != "" {
			made.names = append(made.names, class+"."+c.text(p))
		}
	}
	spread := false
	for i, a := range arguments(n) {
		switch a.Kind() {
		case "identifier":
			made.names = append(made.names, c.text(a))
		case "spread_element":
			spread = true
			made.mode = openMode{computed: true}
		}
		if i != 1 || spread {
			continue
		}
		switch {
		case a.Kind() == "object" && c.onlyReads(a):
		case a.Kind() == "string":
			made.mode = openMode{written: stringContent(c.text(a))}
		default:
			made.mode = openMode{computed: true}
		}
	}
	c.found = append(c.found, foundCall{c.scope, c.reference(callee, 0), made})
}

// onlyReads: the options of `Deno.open` ask for nothing that can write.
func (c *tsCalls) onlyReads(options *sitter.Node) bool {
	reads := func(key string) bool { return key == "read" || key == "mode" }
	for _, p := range syntax.NamedChildren(options) {
		switch p.Kind() {
		case "comment":
		case "pair":
			key, _ := c.w.r.staticKey(p.ChildByFieldName("key"))
			if v := p.ChildByFieldName("value"); !reads(key) && (v == nil || v.Kind() != "false") {
				return false
			}
		case "shorthand_property_identifier":
			if !reads(c.text(p)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (c *tsCalls) imports(n *sitter.Node) {
	source := n.ChildByFieldName("source")
	for _, clause := range syntax.NamedChildren(n) {
		if clause.Kind() == "import_require_clause" { // `import fs = require('fs')`
			if name, from := firstNamed(clause), clause.ChildByFieldName("source"); name != nil && from != nil {
				c.scope.bind(c.text(name), moduleReference(stringContent(c.text(from))))
			}
			continue
		}
		if clause.Kind() != "import_clause" || source == nil {
			continue
		}
		module := moduleReference(stringContent(c.text(source)))
		for _, x := range syntax.NamedChildren(clause) {
			switch x.Kind() {
			case "identifier":
				c.scope.bind(c.text(x), module)
			case "namespace_import":
				if id := firstNamed(x); id != nil {
					c.scope.bind(c.text(id), module)
				}
			case "named_imports":
				for _, s := range syntax.NamedChildren(x) {
					name := s.ChildByFieldName("name")
					if s.Kind() != "import_specifier" || name == nil {
						continue
					}
					local := name
					if a := s.ChildByFieldName("alias"); a != nil {
						local = a
					}
					imported, _ := c.w.r.staticKey(name)
					c.scope.bind(c.text(local), module.member(imported))
				}
			}
		}
	}
}

func (c *tsCalls) alias(public, local string) {
	c.aliases = append(c.aliases, [2]string{public, local})
}

// exports notes `export { local as public }` and what `export default` names.
func (c *tsCalls) exports(n *sitter.Node) {
	if n.ChildByFieldName("source") != nil || hasToken(n, "type") {
		return
	}
	if hasToken(n, "default") {
		d := n.ChildByFieldName("declaration")
		if d != nil {
			d = d.ChildByFieldName("name")
		} else if d = inner(n.ChildByFieldName("value")); d != nil && d.Kind() != "identifier" {
			d = d.ChildByFieldName("name")
		}
		if d != nil {
			c.alias("default", c.text(d))
		}
		return
	}
	for _, clause := range syntax.NamedChildren(n) {
		if clause.Kind() != "export_clause" {
			continue
		}
		for _, s := range syntax.NamedChildren(clause) {
			if s.Kind() == "export_specifier" && !hasToken(s, "type") {
				local, public := c.w.r.specifierNames(s)
				c.alias(public, local)
			}
		}
	}
}

// commonJS notes `exports.public = local`, `module.exports = local` and
// `module.exports = { local, public: local }`.
func (c *tsCalls) commonJS(n *sitter.Node) {
	left, right := n.ChildByFieldName("left"), inner(n.ChildByFieldName("right"))
	if left == nil || right == nil || left.Kind() != "member_expression" {
		return
	}
	if !c.w.isModuleExports(left) {
		_, ok := c.w.exportsRef(left.ChildByFieldName("object"))
		if p := left.ChildByFieldName("property"); ok && p != nil && right.Kind() == "identifier" {
			c.alias(c.text(p), c.text(right))
		}
		return
	}
	switch right.Kind() {
	case "identifier":
		c.alias("default", c.text(right))
	case "object":
		for _, p := range syntax.NamedChildren(right) {
			switch p.Kind() {
			case "shorthand_property_identifier":
				c.alias(c.text(p), c.text(p))
			case "pair":
				key, ok := c.w.r.staticKey(p.ChildByFieldName("key"))
				if v := p.ChildByFieldName("value"); ok && v != nil && v.Kind() == "identifier" {
					c.alias(key, c.text(v))
				}
			}
		}
	}
}

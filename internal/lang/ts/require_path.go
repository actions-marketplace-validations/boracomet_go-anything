package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Which file a `require` loads when its path is not one string literal (rust-anything's
// `ts/require_path.rs`): `path.join(__dirname, "a.js")`, `"./" + "a"`, a template literal, or a
// `const` that holds one of them.

// requireArg is what the argument of a `require` says.
type requireArg int

const (
	// requireRuntime: the path is known only when the code runs.
	requireRuntime requireArg = iota
	// requireFollowed: the path is worked out.
	requireFollowed
	// requireFixed: the path is built from fixed parts when the file loads, in a way that is not
	// worked out here (`require(path.dirname(__filename) + "/a")`).
	requireFixed
)

// requirePath is a path worked out so far: some text, or a folder counted from the file's own.
type requirePath struct {
	dir  bool
	text string
}

// requireConsts reads path expressions, through the `const` names of a file that are bound once.
type requireConsts struct {
	f     *file
	bound map[string]int
	known map[string]knownConst
}

type knownConst struct {
	path  *requirePath
	fixed bool
}

func newRequireConsts(f *file) *requireConsts {
	c := &requireConsts{f: f, bound: map[string]int{}, known: map[string]knownConst{}}
	walkNodes(f.root(), func(n *sitter.Node) bool {
		c.count(n)
		return true
	})
	c.learn(f.root())
	return c
}

// count counts the names a node binds. One counted too many only leaves a path unfollowed.
func (c *requireConsts) count(n *sitter.Node) {
	bind := func(target *sitter.Node) {
		if target == nil {
			return
		}
		walkNodes(target, func(n *sitter.Node) bool {
			switch n.Kind() {
			case "identifier", "shorthand_property_identifier_pattern", "type_identifier":
				c.bound[c.f.text(n)]++
			case "type_annotation":
				return false
			}
			return true
		})
	}
	switch n.Kind() {
	case "variable_declarator", "function_declaration", "generator_function_declaration", "function_expression", "generator_function",
		"function_signature", "class_declaration", "abstract_class_declaration", "class", "enum_declaration", "internal_module":
		bind(n.ChildByFieldName("name"))
	case "formal_parameters":
		bind(n)
	case "arrow_function", "catch_clause":
		bind(n.ChildByFieldName("parameter"))
	case "for_in_statement":
		if n.ChildByFieldName("kind") != nil {
			bind(n.ChildByFieldName("left"))
		}
	case "import_specifier":
		if a := n.ChildByFieldName("alias"); a != nil {
			bind(a)
		} else {
			bind(n.ChildByFieldName("name"))
		}
	case "import_clause", "namespace_import", "import_require_clause", "import_alias":
		for _, id := range named(n) {
			if id.Kind() == "identifier" {
				bind(id)
				break
			}
		}
	}
}

// learn reads the `const` declarations in the order they are written.
func (c *requireConsts) learn(n *sitter.Node) {
	for _, child := range named(n) {
		c.learn(child)
	}
	if n.Kind() != "lexical_declaration" || c.f.text(n.ChildByFieldName("kind")) != "const" {
		return
	}
	for _, d := range named(n) {
		if d.Kind() != "variable_declarator" {
			continue
		}
		name, value := d.ChildByFieldName("name"), d.ChildByFieldName("value")
		if id := c.f.identifier(name); id != "" && value != nil && c.bound[id] == 1 {
			c.known[id] = knownConst{c.eval(value), c.fixed(value)}
		}
	}
}

// argument says what a `require` with these arguments loads, and its specifier when that is
// worked out.
func (c *requireConsts) argument(args []*sitter.Node) (requireArg, string) {
	if len(args) == 0 {
		return requireRuntime, ""
	}
	if p := c.eval(args[0]); p != nil {
		return requireFollowed, p.specifier()
	}
	if c.fixed(args[0]) {
		return requireFixed, ""
	}
	return requireRuntime, ""
}

// templateParts are the texts and the expressions of a template literal, in order: a string is the
// text between two expressions, as JavaScript reads it.
func (c *requireConsts) templateParts(n *sitter.Node, text func(string) bool, expression func(*sitter.Node) bool) bool {
	for _, part := range named(n) {
		switch part.Kind() {
		case "string_fragment":
			if !text(c.f.text(part)) {
				return false
			}
		case "escape_sequence":
			if !text(unescape(c.f.text(part))) {
				return false
			}
		case "template_substitution":
			if inside := named(part); len(inside) != 1 || !expression(inside[0]) {
				return false
			}
		}
	}
	return true
}

// eval is the path an expression gives, or nil.
func (c *requireConsts) eval(n *sitter.Node) *requirePath {
	if n = inner(n); n == nil {
		return nil
	}
	switch n.Kind() {
	case "string":
		s, _ := c.f.stringValue(n)
		return &requirePath{text: s}
	case "template_string":
		value := &requirePath{}
		add := func(next *requirePath) bool {
			value = value.concat(next)
			return value != nil
		}
		if !c.templateParts(n, func(s string) bool { return add(&requirePath{text: s}) }, func(e *sitter.Node) bool { return add(c.eval(e)) }) {
			return nil
		}
		return value
	case "binary_expression":
		if c.f.text(n.ChildByFieldName("operator")) == "+" {
			return c.eval(n.ChildByFieldName("left")).concat(c.eval(n.ChildByFieldName("right")))
		}
	case "identifier":
		name := c.f.text(n)
		if k, ok := c.known[name]; ok {
			return k.path
		}
		if name == "__dirname" && c.bound[name] == 0 {
			return &requirePath{dir: true}
		}
	case "call_expression":
		function := c.pathFunction(n.ChildByFieldName("function"))
		if function != "join" && function != "resolve" {
			return nil
		}
		var args []*requirePath
		for _, a := range c.arguments(n) {
			value := c.eval(a)
			if value == nil {
				return nil
			}
			args = append(args, value)
		}
		if function == "join" {
			return joinPaths(args)
		}
		return resolvePaths(args)
	}
	return nil
}

func (c *requireConsts) arguments(call *sitter.Node) []*sitter.Node {
	if a := call.ChildByFieldName("arguments"); a != nil && a.Kind() == "arguments" {
		return named(a)
	}
	return nil
}

// fixed says an expression has one value, decided when the file loads.
func (c *requireConsts) fixed(n *sitter.Node) bool {
	if n = inner(n); n == nil {
		return false
	}
	switch n.Kind() {
	case "string", "number", "true", "false":
		return true
	case "template_string":
		return c.templateParts(n, func(string) bool { return true }, c.fixed)
	case "binary_expression":
		return c.fixed(n.ChildByFieldName("left")) && c.fixed(n.ChildByFieldName("right"))
	case "identifier":
		name := c.f.text(n)
		if k, ok := c.known[name]; ok {
			return k.fixed
		}
		return (name == "__dirname" || name == "__filename") && c.bound[name] == 0
	case "member_expression":
		return c.fixed(n.ChildByFieldName("object"))
	case "call_expression":
		callee := n.ChildByFieldName("function")
		object, name, _ := c.f.member(callee)
		if c.pathFunction(callee) == "" && !c.isRequire(callee) && !(name == "resolve" && c.isRequire(object)) {
			return false
		}
		for _, a := range c.arguments(n) {
			if !c.fixed(a) {
				return false
			}
		}
		return true
	}
	return false
}

func (c *requireConsts) isRequire(n *sitter.Node) bool {
	return c.f.identifier(n) == "require" && c.bound["require"] == 0
}

// pathFunction is `join` for `path.join` and `path.posix.join`, "" for a callee that is no
// function of the `path` module.
func (c *requireConsts) pathFunction(callee *sitter.Node) string {
	if callee == nil || callee.Kind() != "member_expression" {
		return ""
	}
	object, name, _ := c.f.member(callee)
	if o, posix, ok := c.f.member(object); ok && posix == "posix" {
		object = o
	}
	if c.f.identifier(object) != "path" || c.bound["path"] > 1 {
		return ""
	}
	return name
}

func (p *requirePath) concat(next *requirePath) *requirePath {
	switch {
	case p == nil || next == nil:
		return nil
	case !p.dir && !next.dir:
		return &requirePath{text: p.text + next.text}
	case p.dir && !next.dir && (next.text == "" || strings.HasPrefix(next.text, "/")):
		return &requirePath{dir: true, text: below(p.text, next.text)}
	case !p.dir && p.text == "":
		return next
	}
	return nil
}

// specifier is the path as a `require` of the same file would write it.
func (p *requirePath) specifier() string {
	switch {
	case !p.dir:
		return p.text
	case p.text == "":
		return "."
	case p.text == ".." || strings.HasPrefix(p.text, "../"):
		return p.text
	}
	return "./" + p.text
}

// below is the folder dir with more path after it, `.` and `..` taken out.
func below(dir, more string) string {
	var parts []string
	for _, part := range strings.Split(dir, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	for _, part := range strings.Split(more, "/") {
		switch {
		case part == "" || part == ".":
		case part == ".." && len(parts) > 0 && parts[len(parts)-1] != "..":
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/")
}

// joinPaths is path.join.
func joinPaths(args []*requirePath) *requirePath {
	if len(args) == 0 {
		return nil
	}
	first := args[0]
	var more []string
	for _, a := range args[1:] {
		if a.dir {
			return nil
		}
		more = append(more, a.text)
	}
	if first.dir {
		dir := first.text
		for _, m := range more {
			dir = below(dir, m)
		}
		return &requirePath{dir: true, text: dir}
	}
	joined := strings.Join(append([]string{first.text}, more...), "/")
	relative := below("", joined)
	switch {
	case strings.HasPrefix(joined, "/"):
		relative = "/" + relative
	case relative == "":
		relative = "."
	}
	return &requirePath{text: relative}
}

// resolvePaths is path.resolve, for paths that start at the file's folder: one that starts at the
// folder the program runs in has no value here.
func resolvePaths(args []*requirePath) *requirePath {
	for i := len(args) - 1; i >= 0; i-- {
		if !args[i].dir {
			if strings.HasPrefix(args[i].text, "/") {
				return nil
			}
			continue
		}
		dir := args[i].text
		for _, a := range args[i+1:] {
			dir = below(dir, a.text)
		}
		return &requirePath{dir: true, text: dir}
	}
	return nil
}

// BuiltRequires are the specifiers of the `require` calls of a file whose path is worked out from
// fixed parts, those that are one string literal left out.
func BuiltRequires(path, source string) []string {
	if !strings.Contains(source, "require") {
		return nil
	}
	f := parseFile(path, source)
	if f == nil {
		return nil
	}
	defer f.close()
	var out []string
	c := newRequireConsts(f)
	walkNodes(f.root(), func(n *sitter.Node) bool {
		if n.Kind() == "call_expression" && f.identifier(n.ChildByFieldName("function")) == "require" {
			args := c.arguments(n)
			if kind, spec := c.argument(args); kind == requireFollowed && args[0].Kind() != "string" {
				out = append(out, spec)
			}
		}
		return true
	})
	return out
}

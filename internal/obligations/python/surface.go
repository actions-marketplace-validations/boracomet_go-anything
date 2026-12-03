package python

// Surface detector for Python: commands, flags, routes and environment variables. The port of
// rust-anything's `obligations/python.rs`, the dispatcher the detector files plug into.
//
// The file is read with tree-sitter, never with regular expressions, so neither a string nor a
// comment can pass for code. Names go through the file's `import`s (`import os as o` then
// `o.getenv("X")`), and variables that hold an argument parser or a web application are followed
// within the file. Every site that is seen but cannot be enumerated is put in `unresolved`: the
// registry fails on the safe side.

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// otherParsers are the argument parsers without a detector: their import alone is an
// unenumerated site.
var otherParsers = []string{
	"docopt", "fire", "optparse", "getopt", "cleo", "cement", "plac", "cyclopts", "tap",
	"configargparse", "jsonargparse", "clize", "arguably", "cappa", "simple_parsing", "hydra",
}

// envHelpers are the libraries that read the environment without a way to enumerate its
// variables.
var envHelpers = []string{"environs", "decouple", "dotenv", "envparse", "environ", "dynaconf"}

// nonParserModules are the standard library modules none of whose objects is an argument parser:
// a variable that receives one is not a parser.
var nonParserModules = []string{
	"csv", "json", "io", "re", "os", "sys", "pathlib", "collections", "configparser", "xml", "html",
	"sqlite3", "logging", "subprocess", "socket", "http", "urllib", "email", "datetime", "time",
	"random", "itertools", "functools", "string", "struct", "zipfile", "tarfile", "shutil",
	"tempfile", "threading", "queue",
}

// starInertStdlib are the standard library modules whose `from m import *` binds nothing that
// declares a command, a flag or a route, or reads the environment for the application.
var starInertStdlib = []string{
	"math", "cmath", "typing", "tkinter", "turtle", "ctypes", "decimal", "fractions", "itertools",
	"functools", "collections", "enum", "dataclasses", "string", "re", "random", "statistics",
	"struct", "operator", "types", "abc", "copy", "pprint", "textwrap", "json", "csv", "array",
	"bisect", "heapq", "numbers", "contextlib",
}

// plainBuilders are the built-in functions that build an ordinary value.
var plainBuilders = []string{"dict", "list", "set", "tuple", "str", "int", "float", "bool", "bytes", "open", "frozenset"}

// otherServers are the web frameworks without a detector.
var otherServers = []string{
	"tornado", "bottle", "falcon", "pyramid", "cherrypy", "litestar", "hug", "responder",
	"connexion", "sanic", "pecan",
}

// routeModules are the modules that define routes a detector can read.
var routeModules = []string{"flask", "fastapi", "starlette", "aiohttp", "django", "quart"}

const autoEnvvar = "options are read from environment variables under auto_envvar_prefix; their names are not enumerated"

func in(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// surfaceDetector is the Python detector of the registry: what the reference names
// `tree-sitter-surface`.
type surfaceDetector struct{}

func (surfaceDetector) Name() string    { return "tree-sitter-surface" }
func (surfaceDetector) Lang() core.Lang { return core.LangPython }
func (surfaceDetector) Families() []obligations.Family {
	return []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env}
}

func (surfaceDetector) Detect(f *obligations.File) obligations.Surface {
	tree, err := f.Tree()
	if err != nil {
		return obligations.Surface{}
	}
	return readSurface(f.Path, tree.Root(), f.Source)
}

func init() { obligations.RegisterDetector(surfaceDetector{}) }

// surface is the surface declared by a Python file (`path` relative to the repository, `/`
// separators).
func surface(path, source string) obligations.Surface { return surfaceOf(path, []byte(source)) }

// surfaceOf is surface over bytes: it parses the file itself.
func surfaceOf(path string, source []byte) obligations.Surface {
	tree, err := syntax.Parse(syntax.Python, source)
	if err != nil {
		return obligations.Surface{}
	}
	defer tree.Close()
	return readSurface(path, tree.Root(), source)
}

func readSurface(path string, root *sitter.Node, src []byte) obligations.Surface {
	c := newCtx(root, src)
	c.pkg = path == "__init__.py" || strings.HasSuffix(path, "/__init__.py")
	c.readImports()
	c.readDjangoMounts()
	c.readMounts()
	c.readConfigs()
	syntax.Walk(root, func(n *sitter.Node) bool {
		c.visit(n)
		return true
	})
	c.finish()
	c.unknownPackages()
	for r := range c.recognised {
		c.out.Recognised = append(c.out.Recognised, r)
	}
	sort.Slice(c.out.Recognised, func(i, j int) bool {
		a, b := c.out.Recognised[i], c.out.Recognised[j]
		if a.Family != b.Family {
			return a.Family < b.Family
		}
		return a.Name < b.Name
	})
	return c.out
}

func newCtx(root *sitter.Node, src []byte) *ctx {
	return &ctx{
		root:            root,
		src:             src,
		imp:             readImports(root, src),
		recognised:      map[obligations.Recognised]bool{},
		vars:            map[string]variable{},
		varNames:        map[string]bool{},
		envAliases:      map[string]bool{},
		nonParsers:      map[string]bool{},
		scopes:          readScopes(root, src),
		functions:       map[string]*sitter.Node{},
		parameters:      map[string]bool{},
		returns:         map[string][]*sitter.Node{},
		reported:        map[uintptr]bool{},
		settings:        map[string]*settingsClass{},
		foreignSettings: map[string]bool{},
		classes:         map[string]*sitter.Node{},
		callOwner:       map[uintptr]string{},
		moduleCalls:     map[string]bool{},
		received:        map[string]bool{},
		others:          map[string]bool{},
		drf:             map[string]bool{},
		routeAliases:    map[string]routeAlias{},
		djangoMounts:    map[uintptr][]*sitter.Node{},
		djangoLists:     map[string]bool{},
	}
}

// --- cmd ---

func rootCmd() cmd { return cmd{certain: true} }

// elsewhere is a parser that comes from elsewhere (parameter, import): its place is not known
// here.
func elsewhere() cmd { return cmd{} }

// scope is the command path as the scope of a flag; nil for the root.
func (m cmd) scope() *string { return m.path }

func (m cmd) child(name string) string {
	if m.path != nil {
		return *m.path + " " + name
	}
	return name
}

func (m cmd) named(name string) cmd {
	p := m.child(name)
	return cmd{path: &p, certain: m.certain}
}

// unnamed is a subcommand whose name is not a literal.
func (m cmd) unnamed() cmd { return cmd{path: m.path, certain: false} }

// --- the ctx's basic lookups ---

// qualify is the qualified name an expression stands for through an import, unless a local name
// of the same spelling hides it (`def f(os): os.environ`); "" when there is none.
func (c *ctx) qualify(n *sitter.Node) string {
	q := c.imp.qualify(n, c.src)
	if q == "" {
		return ""
	}
	if b := baseIdentifier(n); b != nil && c.scopes.shadowsImport(b, c.src) {
		return ""
	}
	return q
}

// varKey is the key under which a variable is followed: its name, followed by `@scope` when a
// function or a class binds it. `self.x` and `cls.x` stay at file level; "" when the node is not
// a name.
func (c *ctx) varKey(n *sitter.Node) string {
	plain := key(n, c.src)
	if plain == "" {
		return ""
	}
	base := baseIdentifier(n)
	if base == nil {
		return plain
	}
	if t := c.text(base); t == "self" || t == "cls" {
		return plain
	}
	if scope, ok := c.scopes.binding(base, c.src); ok {
		return fmt.Sprintf("%s@%s", plain, scope)
	}
	return plain
}

// trackedKey is the scope key of n if its name holds something followed; looking up the name
// first avoids resolving the scope of every identifier of the file.
func (c *ctx) trackedKey(n *sitter.Node) string {
	plain := key(n, c.src)
	if plain == "" || !c.varNames[plain] {
		return ""
	}
	return c.varKey(n)
}

// varOf is the followed variable that n stands for at this place.
func (c *ctx) varOf(n *sitter.Node) (variable, bool) {
	k := c.trackedKey(n)
	if k == "" {
		return variable{}, false
	}
	v, ok := c.vars[k]
	return v, ok
}

func (c *ctx) setVar(k string, v variable) {
	c.varNames[shown(k)] = true
	c.vars[k] = v
}

// found records an enumerated item; scope and detail are "" when there is none.
func (c *ctx) found(family obligations.Family, name string, line int, scope, detail string) {
	c.out.Found = append(c.out.Found, obligations.Found{Family: family, Name: name, Line: line, Scope: scope, Detail: detail})
}

// foundIn is found with the command scope of a parser (nil for the root) and an optional detail.
func (c *ctx) foundIn(family obligations.Family, name string, line int, scope *string, detail *string) {
	s, d := "", ""
	if scope != nil {
		s = *scope
	}
	if detail != nil {
		d = *detail
	}
	c.found(family, name, line, s, d)
}

func (c *ctx) unresolved(family obligations.Family, line int, reason string) {
	c.out.Unresolved = append(c.out.Unresolved, obligations.UnresolvedInFile{Family: family, Line: line, Reason: reason})
}

func (c *ctx) recognise(family obligations.Family, library string) {
	c.recognised[obligations.Recognised{Family: family, Name: library}] = true
}

var allFamilies = []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env}

// --- reading the file ---

// readImports reports the sites that a plain `import` is enough to report, and the table of
// functions.
func (c *ctx) readImports() {
	for _, module := range otherParsers {
		if line, ok := c.imp.lineOf(module); ok {
			reason := fmt.Sprintf("arguments are parsed by %s, which has no detector", module)
			c.unresolved(obligations.Flag, line, reason)
			c.unresolved(obligations.Command, line, reason)
		}
	}
	c.starImports()
	c.readDefinitions()
	c.exportedEnvironment()
}

// starImports: `from m import *`: the bound names are not visible. For a standard library module
// whose useful exports are known (starNames), they are bound and read as by a named import; for a
// standard module without a surface, nothing; for any other module (of the repository, of a
// package, or a standard one with a surface the detector reads by name: `argparse`,
// `http.server`...), a site on each surface family.
func (c *ctx) starImports() {
	for _, s := range c.imp.stars {
		bound := hasStarNames(s.module)
		h := head(s.module)
		inert := !strings.HasPrefix(s.module, ".") && isStdlib(h) && in(starInertStdlib, h)
		if bound || inert {
			continue
		}
		reason := fmt.Sprintf("names are imported with * from %s; what they declare or read is not followed", s.module)
		for _, f := range allFamilies {
			c.unresolved(f, s.line, reason)
		}
	}
}

// readDefinitions is a single walk, without recursion: the functions and their parameters, the
// classes, what each function returns, and for each call the function that contains it.
func (c *ctx) readDefinitions() {
	type item struct {
		node  *sitter.Node
		owner int
	}
	var names []string
	stack := []item{{c.root, -1}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node, owner := it.node, it.owner
		inner := owner
		switch node.Kind() {
		case "function_definition":
			if nm := node.ChildByFieldName("name"); nm != nil {
				name := c.text(nm)
				c.functions[name] = node
				for _, p := range parameterNames(node, c.src) {
					c.parameters[p] = true
				}
				names = append(names, name)
				inner = len(names) - 1
			}
		case "lambda":
			// The body of a lambda runs later, when it is called.
			names = append(names, "<lambda>")
			inner = len(names) - 1
		case "class_definition":
			if nm := node.ChildByFieldName("name"); nm != nil {
				c.classes[c.text(nm)] = node
			}
		case "return_statement":
			if cs := syntax.NamedChildren(node); owner >= 0 && len(cs) > 0 {
				c.returns[names[owner]] = append(c.returns[names[owner]], cs[0])
			}
		case "call":
			f := node.ChildByFieldName("function")
			if owner < 0 && f != nil && f.Kind() == "identifier" {
				c.moduleCalls[c.text(f)] = true
			}
			if owner >= 0 {
				c.callOwner[node.Id()] = names[owner]
			} else {
				c.callOwner[node.Id()] = ""
			}
		}
		children := syntax.Children(node)
		for i := len(children) - 1; i >= 0; i-- {
			stack = append(stack, item{children[i], inner})
		}
	}
}

// runsAtLoad: the call runs when the module loads: outside any function, or inside a function
// that the module itself calls (`def main(): cli()` then `main()`).
func (c *ctx) runsAtLoad(call *sitter.Node) bool {
	owner, ok := c.callOwner[call.Id()]
	if !ok {
		return false
	}
	return owner == "" || c.moduleCalls[owner]
}

// exportedEnvironment: `__all__` re-exports `environ`, `getenv` or `argv`: whoever imports them
// reads without it being visible.
func (c *ctx) exportedEnvironment() {
	type exp struct {
		name, qualified string
		line            int
	}
	var exported []exp
	for _, statement := range syntax.NamedChildren(c.root) {
		var assignment *sitter.Node
		for _, n := range syntax.NamedChildren(statement) {
			if n.Kind() == "assignment" || n.Kind() == "augmented_assignment" {
				assignment = n
				break
			}
		}
		if assignment == nil {
			continue
		}
		left, right := assignment.ChildByFieldName("left"), assignment.ChildByFieldName("right")
		if left == nil || right == nil || c.text(left) != "__all__" {
			continue
		}
		names, _ := literalStrings(right, c.src)
		c.hasAll = true
		c.all = append(c.all, names...)
		for _, name := range names {
			if q, ok := c.imp.resolve(name); ok {
				exported = append(exported, exp{name, q, syntax.Line(assignment)})
			}
		}
	}
	// Without `__all__`, an `__init__.py` re-exports everything it imports.
	if c.pkg && !c.hasAll {
		for _, statement := range syntax.NamedChildren(c.root) {
			if statement.Kind() != "import_from_statement" {
				continue
			}
			for _, item := range syntax.FieldChildren(statement, "name") {
				local := item
				if a := item.ChildByFieldName("alias"); a != nil {
					local = a
				}
				name := c.text(local)
				if q, ok := c.imp.resolve(name); ok && !strings.HasPrefix(name, "_") {
					exported = append(exported, exp{name, q, syntax.Line(statement)})
				}
			}
		}
	}
	for _, e := range exported {
		if isEnvironment(e.qualified) || isGetenv(e.qualified) {
			c.unresolved(obligations.Env, e.line, fmt.Sprintf("%s is exported as %s; what importers read is not enumerated", e.qualified, e.name))
		} else if e.qualified == "sys.argv" {
			reason := fmt.Sprintf("sys.argv is exported as %s; it is read elsewhere", e.name)
			c.unresolved(obligations.Flag, e.line, reason)
			c.unresolved(obligations.Command, e.line, reason)
		}
	}
}

// --- the dispatcher ---

func (c *ctx) visit(n *sitter.Node) {
	switch n.Kind() {
	case "call":
		c.call(n)
	case "assignment":
		c.handAssign(n)
		c.libraryAssign(n)
		c.assignment(n)
	case "comparison_operator":
		c.handCompare(n)
	case "match_statement":
		c.handMatch(n)
	case "augmented_assignment":
		c.urlpatterns(n)
	case "decorated_definition":
		c.decorated(n)
	case "function_definition":
		c.rawCallable(n)
	case "class_definition":
		c.class(n)
	case "identifier", "attribute":
		c.reference(n)
	}
}

func (c *ctx) call(call *sitter.Node) {
	c.dynamicImport(call)
	c.autoEnvvar(call)
	c.factoryCall(call)
	c.envCall(call)
	c.expansionCall(call)
	c.settingsCall(call)
	c.dynamicCode(call)
	c.argparseCall(call)
	c.clickCall(call)
	c.typerCall(call)
	c.routesCall(call)
	c.argvParseCall(call)
	c.handCall(call)
	c.libraryCall(call)
	c.configCall(call)
}

func (c *ctx) class(class *sitter.Node) {
	c.clickClass(class)
	c.settingsClass(class)
	c.rawServerClass(class)
}

// reference: a read of `os.environ` or `sys.argv`, or a reference to a followed object.
func (c *ctx) reference(n *sitter.Node) {
	c.trackedReference(n)
	c.routeMethodReference(n)
	c.djangoListReference(n)
	if n.Kind() == "identifier" {
		if k := c.trackedKey(n); k != "" && c.envAliases[k] && isReference(n) && !c.isParameter(n) {
			c.environUse(n)
			return
		}
	}
	// Resolving through imports is a simple lookup; climbing the tree (isReference,
	// isParameter) costs the depth of the node, so it is done only for an imported name.
	q := c.qualify(n)
	if q == "" {
		return
	}
	if n.Kind() == "identifier" && (!isReference(n) || c.isParameter(n)) {
		return
	}
	switch {
	case isEnvironment(q):
		c.environUse(n)
	case q == "sys.argv":
		c.argvReference(n)
	case isGetenv(q):
		c.getenvValue(n)
	default:
		c.routeConstructorReference(n, q)
		c.libraryReference(n, q)
	}
}

// dynamicCode: `exec`, `eval`, `compile` (built-in functions) and `runpy.run_path`/`run_module`:
// code read from a string or another file runs; what it declares or reads is not visible.
func (c *ctx) dynamicCode(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	var what string
	if q := c.qualify(function); q != "" {
		switch q {
		case "runpy.run_path", "runpy.run_module", "builtins.exec", "builtins.eval", "builtins.compile":
			what = q
		default:
			return
		}
	} else if function.Kind() == "identifier" {
		name := c.text(function)
		_, isFn := c.functions[name]
		_, isClass := c.classes[name]
		_, bound := c.scopes.binding(function, c.src)
		_, imported := c.imp.resolve(name)
		builtin := (name == "exec" || name == "eval" || name == "compile") && !isFn && !isClass &&
			!c.scopes.shadowsImport(function, c.src) && !bound && !imported
		if !builtin {
			return
		}
		what = name
	} else {
		return
	}
	reason := fmt.Sprintf("code is run from a string or another file (%s); what it declares or reads is not enumerated", what)
	at := syntax.Line(call)
	for _, f := range allFamilies {
		c.unresolved(f, at, reason)
	}
}

func (c *ctx) decorated(n *sitter.Node) {
	definition := n.ChildByFieldName("definition")
	if definition == nil {
		return
	}
	var decorators []*sitter.Node
	for _, d := range syntax.NamedChildren(n) {
		if d.Kind() == "decorator" {
			decorators = append(decorators, d)
		}
	}
	c.clickDecorated(definition, decorators)
	c.typerDecorated(definition, decorators)
	c.routeDecorated(definition, decorators)
}

// assignment follows the variables that hold a parser, an application or a command.
func (c *ctx) assignment(n *sitter.Node) {
	left := n.ChildByFieldName("left")
	if left == nil {
		return
	}
	plain, target := key(left, c.src), c.varKey(left)
	if plain == "" || target == "" {
		return
	}
	right := n.ChildByFieldName("right")
	if right == nil {
		return
	}
	c.environmentAlias(left, right, plain, target)
	c.routeAliasAssign(left, right, plain, target)
	c.urlpatterns(n)
	if right.Kind() == "call" {
		if f := right.ChildByFieldName("function"); f != nil {
			if q := c.qualify(f); q != "" && head(q) == "rest_framework" {
				c.drf[plain] = true
			}
		}
	}
	if c.provenOther(right) {
		c.others[plain] = true
	} else {
		delete(c.others, plain)
	}
	val := c.valueOf(right)
	if val.kind == valueUnknown && c.isReceived(right) {
		c.received[target] = true
	} else {
		delete(c.received, target)
	}
	if val.kind == valueUnknown && c.provenNonParser(right) {
		c.varNames[plain] = true
		c.nonParsers[target] = true
	} else {
		delete(c.nonParsers, target)
	}
	switch val.kind {
	case valueKnown:
		if val.v.kind == varTyper && val.v.key == "" {
			c.typerApp(target, right)
			c.setVar(target, variable{kind: varTyper, key: target})
		} else {
			c.setVar(target, val.v)
		}
	default:
		delete(c.vars, target)
	}
}

// environmentAlias: `env = os.environ`: reads of `env` are reads of the environment. At module
// level, under a public name, the alias can be imported elsewhere (`from .config import env`):
// what is read through it is not visible here.
func (c *ctx) environmentAlias(left, right *sitter.Node, plain, target string) {
	whole := false
	if left.Kind() == "identifier" {
		if q := c.qualify(right); q != "" && isEnvironment(q) {
			whole = true
		} else if right.Kind() == "identifier" {
			k := c.trackedKey(right)
			whole = k != "" && c.envAliases[k]
		}
	}
	if !whole {
		delete(c.envAliases, target)
		return
	}
	c.recognise(obligations.Env, "os")
	c.varNames[plain] = true
	c.envAliases[target] = true
	public := !strings.HasPrefix(plain, "_") && (!c.hasAll || in(c.all, plain))
	if target == plain && public {
		c.unresolved(obligations.Env, syntax.Line(left),
			fmt.Sprintf("module-level alias %s of the whole environment can be read from other modules", plain))
	}
}

// provenNonParser: the value is proven to be no parser: a literal, a value built by a built-in
// function or by a standard library module without a parser, an instance of a class of the file
// without a base.
func (c *ctx) provenNonParser(n *sitter.Node) bool {
	switch n.Kind() {
	case "string", "concatenated_string", "integer", "float", "true", "false", "none", "list",
		"dictionary", "set", "tuple", "list_comprehension", "dictionary_comprehension", "set_comprehension":
		return true
	case "call":
		function := n.ChildByFieldName("function")
		if function == nil {
			return false
		}
		if q := c.qualify(function); q != "" {
			return in(nonParserModules, head(q))
		}
		if function.Kind() != "identifier" {
			return false
		}
		name := c.text(function)
		if in(plainBuilders, name) {
			return true
		}
		class, ok := c.classes[name]
		if !ok {
			return false
		}
		bases := class.ChildByFieldName("superclasses")
		if bases == nil {
			return true
		}
		for _, b := range syntax.NamedChildren(bases) {
			if c.text(b) != "object" {
				return false
			}
		}
		return true
	}
	return false
}

// isReceived: the expression holds an object from another module: an imported name (not from a
// library the detector already reads), the result of an imported function, or a variable that
// received one.
func (c *ctx) isReceived(n *sitter.Node) bool {
	switch n.Kind() {
	case "identifier", "attribute":
		if q := c.qualify(n); q != "" && head(q) != "argparse" {
			return true
		}
		k := c.varKey(n)
		return k != "" && c.received[k]
	case "call":
		f := n.ChildByFieldName("function")
		if f == nil {
			return false
		}
		q := c.qualify(f)
		return q != "" && head(q) != "argparse" && !in(nonParserModules, head(q))
	}
	return false
}

func (c *ctx) valueOf(n *sitter.Node) value {
	if c.depth >= maxChain {
		return value{}
	}
	c.depth++
	v := c.valueOfInner(n)
	c.depth--
	return v
}

func (c *ctx) valueOfInner(n *sitter.Node) value {
	switch n.Kind() {
	case "identifier", "attribute":
		if n.Kind() == "identifier" && c.isParameter(n) {
			return value{kind: valueParam}
		}
		if v, ok := c.varOf(n); ok {
			return value{kind: valueKnown, v: v}
		}
		return value{}
	case "call":
		return c.callValue(n)
	case "parenthesized_expression":
		if cs := syntax.NamedChildren(n); len(cs) > 0 {
			return c.valueOf(cs[0])
		}
	}
	return value{}
}

// isParameter: the name is a parameter of a function that contains n.
func (c *ctx) isParameter(n *sitter.Node) bool {
	name := c.text(n)
	if name == "self" || name == "cls" || !c.parameters[name] {
		return false
	}
	for _, f := range enclosingFunctions(n) {
		for _, p := range parameterNames(f, c.src) {
			if p == name {
				return true
			}
		}
	}
	return false
}

// callValue is the object a call builds or returns, without emitting anything.
func (c *ctx) callValue(call *sitter.Node) value {
	function := call.ChildByFieldName("function")
	if function == nil {
		return value{}
	}
	if q := c.qualify(function); q != "" {
		if v, ok := constructed(q, int(call.Id())); ok {
			return value{kind: valueKnown, v: v}
		}
	}
	if v, ok := c.methodValue(call); ok {
		return v
	}
	return c.factoryValue(function)
}

// factoryValue: `build_parser()`: a function of the file that returns a followed object gives it
// back.
func (c *ctx) factoryValue(function *sitter.Node) value {
	if function.Kind() != "identifier" {
		return value{}
	}
	for _, v := range c.returns[c.text(function)] {
		if v.Kind() == "identifier" || v.Kind() == "attribute" {
			if found, ok := c.varOf(v); ok && found.kind != varWeb {
				return value{kind: valueKnown, v: found}
			}
		}
	}
	return value{}
}

// dynamicImport: `importlib.import_module("x")` and `__import__("x")` import `x` like `import x`;
// a computed name loads a module that is not known (plugins, commands loaded in a loop). The
// entry points of installed packages load plugins the same way.
func (c *ctx) dynamicImport(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	q := c.qualify(function)
	builtin := q == "" && function.Kind() == "identifier" && c.text(function) == "__import__"
	at := syntax.Line(call)
	switch {
	case builtin || q == "importlib.import_module" || q == "importlib.__import__":
		a := readArgs(call, c.src)
		var name string
		var ok bool
		if n := a.get(0, "name"); n != nil {
			name, ok = literalString(n, c.src)
		}
		switch {
		case ok && strings.HasPrefix(name, "."):
			// A relative import loads a module of the repository, read separately.
		case ok:
			c.loaded = append(c.loaded, moduleAt{strings.SplitN(name, ".", 2)[0], at})
		default:
			reason := "a module is imported by a computed name; what it declares is not enumerated"
			for _, f := range allFamilies {
				c.unresolved(f, at, reason)
			}
		}
	case q == "importlib.metadata.entry_points" || q == "importlib_metadata.entry_points" || q == "pkg_resources.iter_entry_points":
		reason := "commands may be loaded from installed plugins (entry points); they are not enumerated"
		c.unresolved(obligations.Command, at, reason)
		c.unresolved(obligations.Flag, at, reason)
	}
}

// autoEnvvar: `cli(auto_envvar_prefix="APP")`: click then reads each option from a variable
// `APP_<OPTION>` (and `APP_<COMMAND>_<OPTION>` under a group). The exact rule depends on the
// internal name of each option and on the context: a site, not guessed names.
func (c *ctx) autoEnvvar(call *sitter.Node) {
	if !c.clickImported() && !c.imp.has("typer") {
		return
	}
	a := readArgs(call, c.src)
	if prefix := a.keyword("auto_envvar_prefix"); prefix != nil && c.text(prefix) != "None" {
		c.unresolved(obligations.Env, syntax.Line(call), autoEnvvar)
	}
}

// unknownPackages: the imported packages that nothing classifies: neither standard, nor read or
// reported by the detector, nor known to be inert. One entry per package, at the first line.
func (c *ctx) unknownPackages() {
	first := map[string]int{}
	var order []string
	add := func(m moduleAt) {
		if l, ok := first[m.module]; !ok {
			first[m.module] = m.line
			order = append(order, m.module)
		} else if m.line < l {
			first[m.module] = m.line
		}
	}
	for _, m := range c.imp.moduleList() {
		add(m)
	}
	for _, m := range c.loaded {
		add(m)
	}
	c.loaded = nil
	sort.Strings(order)
	others := [][]string{otherParsers, envHelpers, otherServers, routeModules}
	for _, m := range order {
		if isUnknown(m, others...) {
			c.out.UnknownPackages = append(c.out.UnknownPackages, obligations.UnknownPackage{Package: m, Line: first[m]})
		}
	}
}

func (c *ctx) finish() {
	if at := c.scopes.dynamic; at != 0 {
		reason := "names are bound at run time (exec, globals()); which object a name holds is not known"
		if len(c.vars) > 0 || len(c.nonParsers) > 0 {
			c.unresolved(obligations.Flag, at, reason)
			c.unresolved(obligations.Command, at, reason)
		}
		if len(c.envAliases) > 0 {
			c.unresolved(obligations.Env, at, reason)
		}
	}
	c.argparseFinish()
	c.clickFinish()
	c.typerFinish()
	c.argvFinish()
	c.mountsFinish()
	c.configFinish()
}

// oncePerFunction: one unenumerated site per function: the later calls of the same function
// repeat it. It reports true the first time.
func (c *ctx) oncePerFunction(n *sitter.Node) bool {
	var id uintptr
	if fs := enclosingFunctions(n); len(fs) > 0 {
		id = fs[0].Id() + 1
	}
	if c.reported[id] {
		return false
	}
	c.reported[id] = true
	return true
}

// routeFrameworkImported: a module of one of the web frameworks whose routes can be read is
// imported.
func (c *ctx) routeFrameworkImported() bool {
	for _, m := range routeModules {
		if c.imp.has(m) {
			return true
		}
	}
	return false
}

// enclosingClass is the class that contains n, the nearest first.
func enclosingClass(n *sitter.Node) *sitter.Node {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Kind() == "class_definition" {
			return p
		}
	}
	return nil
}

// positionalName is the name of a positional parameter, in the same form as the TS/JS detector:
// `<path>` when it is required, `[path]` when it is optional, `...` when it takes several values.
func positionalName(name string, optional, variadic bool) string {
	dots := ""
	if variadic {
		dots = "..."
	}
	if optional {
		return "[" + name + dots + "]"
	}
	return "<" + name + dots + ">"
}

// constructed is what a qualified name builds when it is called, for the objects the detector
// follows.
func constructed(q string, call int) (variable, bool) {
	h, l := head(q), last(q)
	switch {
	case h == "argparse" && l == "ArgumentParser":
		return variable{kind: varParser, cmd: rootCmd(), id: call}, true
	case h == "typer" && l == "Typer":
		return variable{kind: varTyper}, true
	case (h == "flask" || h == "quart") && (l == "Flask" || l == "Quart" || l == "Blueprint"):
		return variable{kind: varWeb, lib: "flask"}, true
	case h == "fastapi" && (l == "FastAPI" || l == "APIRouter"):
		return variable{kind: varWeb, lib: "fastapi"}, true
	case h == "starlette" && (l == "Starlette" || l == "Router"):
		return variable{kind: varWeb, lib: "starlette"}, true
	case h == "aiohttp" && (l == "Application" || l == "RouteTableDef"):
		return variable{kind: varWeb, lib: "aiohttp"}, true
	}
	return variable{}, false
}

// flagNames is the name of a flag among its spellings: the first long option, the others go in
// the detail. ok is false without a spelling.
func flagNames(spellings []string) (name string, detail *string, ok bool) {
	if len(spellings) == 0 {
		return "", nil, false
	}
	primary := spellings[0]
	for _, s := range spellings {
		if strings.HasPrefix(s, "--") {
			primary = s
			break
		}
	}
	var rest []string
	for _, s := range spellings {
		if s != primary {
			rest = append(rest, s)
		}
	}
	if len(rest) > 0 {
		d := strings.Join(rest, ", ")
		detail = &d
	}
	return primary, detail, true
}

// shown is the name of a variable key, without its scope.
func shown(k string) string { return strings.SplitN(k, "@", 2)[0] }

// clip is a short code excerpt on a single line, for a detail.
func clip(text string) string {
	flat := strings.Join(strings.Fields(text), " ")
	if r := []rune(flat); len(r) > 40 {
		return string(r[:40]) + "..."
	}
	return flat
}

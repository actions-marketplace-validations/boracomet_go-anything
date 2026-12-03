package ts

import (
	"fmt"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// The object of the arguments parsed by yargs (`argv`) when yargs is not strict: it also holds the
// flags nobody declared, so every read must match a declared option or positional. The reference
// is `ts/parsed.rs`.
//
// The object is followed like `process` in leaks.go: `yargs(...).argv`, `.parse()`,
// `.parseSync()`, `.parseAsync()`, the variables that hold one, and the first parameter of the
// handlers (`.command(..., handler)`, `.middleware(fn)`, `.check(fn)`). A read `argv.x`,
// `argv["x"]`, `"x" in argv` or `const { x } = argv` of an undeclared name is a Flag site; any
// other form (argument of a function, spread, computed access, rest, return...) is one too,
// because what is read from it is not seen. `.strict()` or `.strictOptions()` set on the parser
// the object comes from (same chain, same variable, or the command's builder) makes yargs refuse
// undeclared flags: nothing is then to report for that object.

const parsedLeak = "the parsed arguments object is passed on or taken apart while the parser accepts undeclared flags, so the flags read from it cannot be checked"

// parsedYargsKeys are the keys yargs always puts in the object (positionals, script name, after
// `--`) and the options it adds by itself.
var parsedYargsKeys = []string{"_", "$0", "--", "help", "version"}

// parsedResultMethods are the methods that return the parsed object.
var parsedResultMethods = []string{"parse", "parseSync", "parseAsync"}

// parsedCanonical is the name as yargs stores it: without dashes or brackets, in camelCase
// (`dry-run` and `dryRun` stand for the same option).
func parsedCanonical(name string) string {
	bare := strings.TrimLeft(name, "-")
	bare = strings.TrimLeft(bare, "<[")
	bare = strings.TrimRight(bare, "]>")
	bare = strings.TrimRight(bare, ".")
	var out strings.Builder
	upper := false
	for _, ch := range bare {
		switch {
		case ch == '-' && out.Len() > 0:
			upper = true
		case upper:
			out.WriteRune(unicode.ToUpper(ch))
			upper = false
		default:
			out.WriteRune(ch)
		}
	}
	return out.String()
}

// parsedHandler is the function a handler receives: `.command(cmd, desc, builder, handler)`,
// `.command({ handler })`, `.middleware(fn)`, `.check(fn)`.
func (c *collector) parsedHandler(call *sitter.Node) *sitter.Node {
	a := args(call)
	if len(a) == 0 || a[0].Kind() == "spread_element" {
		return nil
	}
	first := a[0]
	m, ok := c.method(call)
	if !ok {
		return nil
	}
	var found *sitter.Node
	switch m {
	case "command":
		if o := objectOf(first); o != nil {
			found = c.prop(o, "handler")
		} else if len(a) > 3 {
			found = a[3]
		}
	case "middleware", "check":
		found = first
	}
	if found != nil && isFunction(found) {
		return found
	}
	return nil
}

// parsedFirstParam is the first parameter of a function (its default value removed).
func parsedFirstParam(function *sitter.Node) *sitter.Node {
	fn := inner(function)
	if fn == nil {
		return nil
	}
	var p *sitter.Node
	switch fn.Kind() {
	case "arrow_function":
		if single := field(fn, "parameter"); single != nil {
			p = single
		} else if params := field(fn, "parameters"); params != nil {
			p = parsedFirstChild(params)
		}
	case "function_expression", "function", "generator_function":
		if params := field(fn, "parameters"); params != nil {
			p = parsedFirstChild(params)
		}
	}
	if p == nil {
		return nil
	}
	switch p.Kind() {
	case "required_parameter", "optional_parameter":
		p = field(p, "pattern")
	case "assignment_pattern":
		p = field(p, "left")
	}
	// A rest parameter does not receive the object by itself.
	if p != nil && p.Kind() == "rest_pattern" {
		return nil
	}
	return p
}

func parsedFirstChild(n *sitter.Node) *sitter.Node {
	if c := children(n); len(c) > 0 {
		return c[0]
	}
	return nil
}

// parsedKeyKind: the parser an object comes from.
type parsedKeyKind int

const (
	// parsedFactory: the call that created it (`yargs(...)`); pos is where the call starts.
	parsedFactory parsedKeyKind = iota
	// parsedSingleton: the imported module used as a singleton (`yargs.argv`).
	parsedSingleton
	// parsedVar: a variable of unknown origin (a parameter).
	parsedVar
	// parsedCommand: a command, for a `.strict()` set in its options builder; pos is the end of
	// the `.command(...)` call: the calls of a chain all start at the same place.
	parsedCommand
	// parsedUnknown: never strict.
	parsedUnknown
)

type parsedKey struct {
	kind parsedKeyKind
	pos  uint
	name string
}

var parsedUnknownKey = parsedKey{kind: parsedUnknown}

// parsedOrigins are the possible origins of a parsed object; each is a set of parsers of which one
// strict one is enough (the command and its program). The object is strict only if every origin is.
type parsedOrigins [][]parsedKey

func parsedSameSet(a, b []parsedKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// parsedParsers is what is known about the file's parsers: the parser of each variable, and those
// that `.strict()` is set on.
type parsedParsers struct {
	varKeys map[string]parsedKey
	strict  map[parsedKey]bool
}

// keyOf is the parser at the foot of the chain expr.
func (p *parsedParsers) keyOf(c *collector, expr *sitter.Node) parsedKey {
	cur := inner(expr)
	for i := 0; i < maxDepth && cur != nil; i++ {
		if cur.Kind() == "await_expression" {
			cur = inner(firstNamed(cur))
			continue
		}
		if name, ok := c.ident(cur); ok {
			if c.bindings.isAmbiguous(name) {
				return parsedUnknownKey
			}
			if key, ok := p.varKeys[name]; ok {
				return key
			}
			if pkg, ok := c.imports.packageFor(name); ok && pkg == "yargs" {
				return parsedKey{kind: parsedSingleton}
			}
			return parsedKey{kind: parsedVar, name: name}
		}
		if call := asCall(cur); call != nil {
			recv := receiver(call)
			if _, ok := c.method(call); recv != nil && ok {
				cur = inner(recv)
			} else {
				return parsedKey{kind: parsedFactory, pos: call.StartByte()}
			}
			continue
		}
		member := asMember(cur)
		if member == nil {
			return parsedUnknownKey
		}
		cur = inner(object(member))
	}
	return parsedUnknownKey
}

// isStrict: does the object refuse undeclared flags, whatever its origin?
func (p *parsedParsers) isStrict(origins parsedOrigins) bool {
	if len(origins) == 0 {
		return false
	}
	for _, set := range origins {
		ok := false
		for _, k := range set {
			if k != parsedUnknownKey && p.strict[k] {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// handlerOrigins are the origins of the object passed to a handler: the command and the program
// for `.command`, the program for `.middleware` and `.check`.
func (p *parsedParsers) handlerOrigins(c *collector, call *sitter.Node) parsedOrigins {
	program := parsedUnknownKey
	if r := receiver(call); r != nil {
		program = p.keyOf(c, r)
	}
	if m, _ := c.method(call); m == "command" {
		return parsedOrigins{{{kind: parsedCommand, pos: call.EndByte()}, program}}
	}
	return parsedOrigins{{program}}
}

// parsedIsResultCall: `<parser>.parse()`, `.parseSync()`, `.parseAsync()`.
func (c *collector) parsedIsResultCall(call *sitter.Node) bool {
	m, ok := c.method(call)
	if !ok || !containsStr(parsedResultMethods, m) {
		return false
	}
	r := receiver(call)
	return r != nil && c.leakParserRoot(r, 0)
}

// result are the origins of the parsed object that expr returns (ok false if it is not one): a
// variable that holds it, `<parser>.argv` or `<parser>.parse()` (through parentheses, type
// assertions and `await`).
func (p *parsedParsers) result(c *collector, vars map[string]parsedOrigins, expr *sitter.Node) (parsedOrigins, bool) {
	cur := inner(expr)
	for i := 0; i < maxDepth && cur != nil && cur.Kind() == "await_expression"; i++ {
		cur = inner(firstNamed(cur))
	}
	if cur == nil {
		return nil, false
	}
	if name, ok := c.ident(cur); ok {
		known, ok := vars[name]
		return append(parsedOrigins(nil), known...), ok
	}
	switch cur.Kind() {
	case "member_expression":
		if name, ok := c.memberName(cur); ok && name == "argv" && c.leakParserRoot(object(cur), 0) {
			return parsedOrigins{{p.keyOf(c, object(cur))}}, true
		}
	case "call_expression":
		if c.parsedIsResultCall(cur) {
			return parsedOrigins{{p.keyOf(c, receiver(cur))}}, true
		}
	}
	return nil, false
}

// findParsed reads the sites of yargs' parsed object.
func (c *collector) findParsed(root *sitter.Node) {
	if !(c.libs.yargs && !c.libs.commander) {
		return
	}
	pre := &parsedPrepass{c: c, parsers: &parsedParsers{varKeys: map[string]parsedKey{}, strict: map[parsedKey]bool{}}, vars: map[string]parsedOrigins{}}
	// An alias of an alias can be declared before it: read again until nothing changes.
	for i := 0; i < 4; i++ {
		before := pre.size()
		pre.aliases = nil
		pre.read(root)
		if pre.size() == before {
			break
		}
	}
	f := &parsedFinder{c: c, vars: pre.vars, parsers: pre.parsers, declared: c.parsedDeclared(pre.aliases), handlers: map[uintptr]parsedScope{}}
	f.walk(root, 0)
}

// parsedDeclared are the declared names (options, aliases, positionals), in their canonical form.
func (c *collector) parsedDeclared(aliases [][]string) map[string]bool {
	names := map[string]bool{}
	for _, k := range parsedYargsKeys {
		names[k] = true
	}
	for _, f := range c.out.Found {
		if f.Family != obligations.Flag {
			continue
		}
		names[parsedCanonical(f.Name)] = true
		for _, token := range strings.Split(f.Detail, " ") {
			if strings.HasPrefix(token, "-") {
				names[parsedCanonical(token)] = true
			}
		}
	}
	// `.alias("p", "port")`: a group of which one name is declared is declared as a whole.
	for _, group := range aliases {
		hit := false
		for _, n := range group {
			if names[parsedCanonical(n)] {
				hit = true
			}
		}
		if hit {
			for _, n := range group {
				names[parsedCanonical(n)] = true
			}
		}
	}
	return names
}

// parsedPrepass is the read before the visit: the variables that hold the object, the aliases, the
// strict parsers.
type parsedPrepass struct {
	c       *collector
	parsers *parsedParsers
	vars    map[string]parsedOrigins
	aliases [][]string
}

func (p *parsedPrepass) size() int {
	n := len(p.parsers.varKeys) + len(p.parsers.strict)
	for _, v := range p.vars {
		n += len(v)
	}
	return n
}

func (p *parsedPrepass) bind(pattern *sitter.Node, origins parsedOrigins) {
	if pattern != nil && pattern.Kind() == "identifier" {
		p.bindName(p.c.nodeText(pattern), origins)
	}
}

func (p *parsedPrepass) bindName(name string, origins parsedOrigins) {
	known := p.vars[name]
	for _, set := range origins {
		dup := false
		for _, k := range known {
			if parsedSameSet(k, set) {
				dup = true
			}
		}
		if !dup {
			known = append(known, set)
		}
	}
	p.vars[name] = known
}

// parsedIsStrictCall: `.strict()` or `.strictOptions()`, without `false`.
func (c *collector) parsedIsStrictCall(call *sitter.Node) bool {
	m, ok := c.method(call)
	return ok && (m == "strict" || m == "strictOptions") && !parsedLiteralFalse(call)
}

// parsedLiteralFalse: the first argument is the literal `false`.
func parsedLiteralFalse(call *sitter.Node) bool {
	a := args(call)
	return len(a) > 0 && inner(a[0]).Kind() == "false"
}

// parsedRoot is the foot of a chain of calls and accesses: `this` in `this.program.command("x")`.
func parsedRoot(expr *sitter.Node) *sitter.Node {
	cur := inner(expr)
	for i := 0; i < maxDepth && cur != nil; i++ {
		var next *sitter.Node
		if call := asCall(cur); call != nil {
			next = receiver(call)
		} else if m := asMember(cur); m != nil {
			next = object(m)
		}
		if next == nil {
			break
		}
		cur = inner(next)
	}
	return cur
}

// strictBuilder: `.command(name, desc, (y) => y.strict(), ...)`: the command is strict.
func (p *parsedPrepass) strictBuilder(call *sitter.Node) {
	c := p.c
	if m, _ := c.method(call); m != "command" {
		return
	}
	a := args(call)
	if len(a) == 0 {
		return
	}
	var builder *sitter.Node
	if o := objectOf(a[0]); o != nil {
		builder = c.prop(o, "builder")
	} else if len(a) > 2 {
		builder = a[2]
	}
	if builder == nil || !isFunction(builder) {
		return
	}
	param := parsedFirstParam(builder)
	if param == nil || param.Kind() != "identifier" {
		return
	}
	name := c.nodeText(param)
	found := false
	syntax.Walk(builder, func(n *sitter.Node) bool {
		if n.Kind() == "call_expression" && c.parsedIsStrictCall(n) {
			if r := receiver(n); r != nil {
				if id, ok := c.ident(parsedRoot(r)); ok && id == name {
					found = true
				}
			}
		}
		return !found
	})
	if found {
		p.parsers.strict[parsedKey{kind: parsedCommand, pos: call.EndByte()}] = true
	}
}

func (p *parsedPrepass) aliasCall(call *sitter.Node) {
	c := p.c
	a := args(call)
	if len(a) == 0 {
		return
	}
	if o := objectOf(a[0]); o != nil {
		keys, values := c.objectProps(o)
		for i := range keys {
			key, ok := c.keyName(keys[i])
			vals, ok2 := c.texts(values[i])
			if ok && ok2 {
				p.aliases = append(p.aliases, append([]string{key}, vals...))
			}
		}
		return
	}
	key, ok := c.text(a[0])
	if !ok || len(a) < 2 {
		return
	}
	if vals, ok := c.texts(a[1]); ok {
		p.aliases = append(p.aliases, append([]string{key}, vals...))
	}
}

func (p *parsedPrepass) read(root *sitter.Node) {
	c := p.c
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call_expression":
			// On the parser only: zod's `.strict()` is not yargs'. A `.strict()` whose parser is
			// unknown makes nothing strict.
			if c.parsedIsStrictCall(n) {
				if r := receiver(n); r != nil && c.leakParserRoot(r, 0) {
					if key := p.parsers.keyOf(c, r); key != parsedUnknownKey {
						p.parsers.strict[key] = true
					}
				}
			}
			if m, _ := c.method(n); m == "alias" {
				p.aliasCall(n)
			}
			p.strictBuilder(n)
			if h := c.parsedHandler(n); h != nil {
				if param := parsedFirstParam(h); param != nil {
					p.bind(param, p.parsers.handlerOrigins(c, n))
				}
			}
		case "variable_declarator":
			id, init := field(n, "name"), field(n, "value")
			if id != nil && id.Kind() == "identifier" && init != nil && c.leakParserRoot(init, 0) {
				p.parsers.varKeys[c.nodeText(id)] = p.parsers.keyOf(c, init)
			}
			if init != nil {
				if origins, ok := p.parsers.result(c, p.vars, init); ok {
					p.bind(id, origins)
				}
			}
		case "assignment_expression":
			left, right := field(n, "left"), field(n, "right")
			if left != nil && left.Kind() == "identifier" && right != nil {
				if origins, ok := p.parsers.result(c, p.vars, right); ok {
					p.bindName(c.nodeText(left), origins)
				}
			}
		}
		return true
	})
}

// parsedScope: an open handler: its parameter stands for its command's object, more precisely than
// the union of all parameters of the same name.
type parsedScope struct {
	id      uintptr
	name    string
	origins parsedOrigins
}

type parsedFinder struct {
	c        *collector
	vars     map[string]parsedOrigins
	parsers  *parsedParsers
	declared map[string]bool
	// handlers are the handlers seen in a call, not yet opened: the function → name of its
	// parameter and origins of the object it receives.
	handlers map[uintptr]parsedScope
	scopes   []parsedScope
}

func (f *parsedFinder) walk(n *sitter.Node, depth int) {
	if n == nil || depth > maxDepth*4 || n.Kind() == "type_annotation" {
		return
	}
	f.check(n)
	for _, ch := range syntax.Children(n) {
		f.walk(ch, depth+1)
	}
	if parsedIsFunctionNode(n) && len(f.scopes) > 0 && f.scopes[len(f.scopes)-1].id == n.Id() {
		f.scopes = f.scopes[:len(f.scopes)-1]
	}
}

func parsedIsFunctionNode(n *sitter.Node) bool {
	switch n.Kind() {
	case "arrow_function", "function_expression", "function", "generator_function", "function_declaration", "generator_function_declaration":
		return true
	}
	return false
}

// originsOf are the origins of the object a name holds: the parameter of the nearest open handler,
// otherwise all the bindings of the name.
func (f *parsedFinder) originsOf(name string) (parsedOrigins, bool) {
	for i := len(f.scopes) - 1; i >= 0; i-- {
		if f.scopes[i].name == name {
			return f.scopes[i].origins, true
		}
	}
	o, ok := f.vars[name]
	return o, ok
}

func (f *parsedFinder) check(n *sitter.Node) {
	c := f.c
	switch n.Kind() {
	case "identifier", "shorthand_property_identifier":
		if !leakIsValueRef(n) {
			return
		}
		origins, ok := f.originsOf(c.nodeText(n))
		if ok && !f.parsers.isStrict(origins) {
			f.resultUse(n)
		}
	case "member_expression":
		if name, ok := c.memberName(n); ok && name == "argv" && c.leakParserRoot(object(n), 0) {
			origins := parsedOrigins{{f.parsers.keyOf(c, object(n))}}
			if !f.parsers.isStrict(origins) {
				f.resultUse(n)
			}
		}
	case "call_expression":
		if r := receiver(n); r != nil && c.parsedIsResultCall(n) {
			origins := parsedOrigins{{f.parsers.keyOf(c, r)}}
			if !f.parsers.isStrict(origins) {
				f.resultUse(n)
			}
		}
		function := c.parsedHandler(n)
		if function == nil {
			return
		}
		origins := f.parsers.handlerOrigins(c, n)
		strict := f.parsers.isStrict(origins)
		param := parsedFirstParam(function)
		switch {
		case param == nil:
			// Without a parameter, the handler does not receive the object; when strict, every
			// name it reads is declared.
		case param.Kind() == "object_pattern" && !strict:
			f.pattern(param)
		case param.Kind() == "identifier":
			f.handlers[inner(function).Id()] = parsedScope{id: inner(function).Id(), name: c.nodeText(param), origins: origins}
		case strict:
		default:
			// `([a]) =>`: a form that is not read.
			f.leak(param)
		}
	default:
		if parsedIsFunctionNode(n) {
			if h, ok := f.handlers[n.Id()]; ok {
				delete(f.handlers, n.Id())
				f.scopes = append(f.scopes, h)
			}
		}
	}
}

// read: a read of the name `name` on the parsed object.
func (f *parsedFinder) read(name string, n *sitter.Node) {
	if !f.declared[parsedCanonical(name)] {
		f.c.unresolved(obligations.Flag, n, fmt.Sprintf("argv.%s is read but not declared", name))
	}
}

func (f *parsedFinder) leak(n *sitter.Node) {
	f.c.unresolved(obligations.Flag, n, parsedLeak)
}

// pattern: `const { a, b: c, ...rest } = argv`.
func (f *parsedFinder) pattern(object *sitter.Node) {
	c := f.c
	for _, p := range children(object) {
		switch p.Kind() {
		case "shorthand_property_identifier_pattern":
			f.read(c.nodeText(p), p)
		case "object_assignment_pattern":
			if left := field(p, "left"); left != nil {
				f.read(c.nodeText(left), p)
			} else {
				f.leak(p)
			}
		case "pair_pattern":
			if name, ok := c.keyName(field(p, "key")); ok {
				f.read(name, p)
			} else {
				f.leak(p)
			}
		default:
			// The rest, and whatever is not a key written out.
			f.leak(p)
		}
	}
}

// resultUse: the object is at n: go up to the parent that decides what is done with it.
func (f *parsedFinder) resultUse(n *sitter.Node) {
	c := f.c
	child := n
	for i := 0; i < maxDepth; i++ {
		p := child.Parent()
		if p == nil {
			return
		}
		switch p.Kind() {
		case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression", "type_assertion", "await_expression":
			child = p
		case "member_expression":
			prop := field(p, "property")
			if sameNode(object(p), child) && prop != nil && prop.Kind() != "private_property_identifier" {
				f.read(c.nodeText(prop), p)
			} else {
				f.leak(p)
			}
			return
		case "subscript_expression":
			idx := field(p, "index")
			name, ok := "", false
			if idx != nil {
				name, ok = c.text(idx)
			}
			if ok && sameNode(object(p), child) {
				f.read(name, p)
			} else {
				f.leak(p)
			}
			return
		case "variable_declarator":
			if sameNode(field(p, "value"), child) {
				name := field(p, "name")
				switch {
				case name == nil:
				case name.Kind() == "identifier":
				case name.Kind() == "object_pattern":
					f.pattern(name)
				default:
					f.leak(name)
				}
			}
			return
		case "assignment_expression":
			left := field(p, "left")
			alias := left != nil && left.Kind() == "identifier"
			if sameNode(field(p, "right"), child) && !alias {
				f.leak(p)
			}
			return
		case "binary_expression":
			op := field(p, "operator")
			switch {
			case op == nil:
			case op.Kind() == "in":
				if sameNode(field(p, "right"), child) {
					if name, ok := c.text(field(p, "left")); ok {
						f.read(name, p)
					} else {
						f.leak(p)
					}
				}
			case op.Kind() == "&&":
				if !sameNode(field(p, "left"), child) {
					f.leak(p)
				}
			case op.Kind() == "||" || op.Kind() == "??":
				f.leak(p)
			}
			return
		case "arguments":
			// An argument of a call (or of a `new`): it leaves.
			if call := p.Parent(); call != nil {
				f.leak(call)
			}
			return
		case "call_expression":
			if !sameNode(callee(p), child) {
				f.leak(p)
			}
			return
		case "unary_expression", "if_statement", "while_statement", "do_statement", "expression_statement":
			return
		case "ternary_expression":
			if !sameNode(field(p, "condition"), child) {
				f.leak(p)
			}
			return
		case "sequence_expression":
			if elems := children(p); len(elems) > 0 && sameNode(elems[len(elems)-1], child) {
				f.leak(p)
			}
			return
		default:
			f.leak(p)
			return
		}
	}
}

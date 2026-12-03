package python

// F3's TEMPORARY stand-ins for what F1 (python.rs: the dispatcher and the shared ctx helpers),
// F2 (scope.rs) and F4 (routes.rs: moduleAssignment) own, so that the commands-and-flags files
// compile and their tests run in this worktree. The parent deletes this file at the merge: every
// name below is the one the owner's file defines (Rust name in camelCase).
//
// The driver (`surface`) is a reduced version of python.rs's: it follows variables without
// scopes (one key per name) and does not read environments, routes or settings.

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

func sp(s string) *string { return &s }

// ---- cmd (python.rs) ----

func cmdRoot() cmd      { return cmd{certain: true} }
func cmdElsewhere() cmd { return cmd{} }
func (m cmd) scope() *string {
	if m.path == nil {
		return nil
	}
	p := *m.path
	return &p
}
func (m cmd) child(name string) string {
	if m.path != nil {
		return *m.path + " " + name
	}
	return name
}
func (m cmd) named(name string) cmd { return cmd{path: sp(m.child(name)), certain: m.certain} }
func (m cmd) unnamed() cmd          { return cmd{path: m.path, certain: false} }

// ---- helpers of python.rs ----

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

func flagNames(spellings []string) (string, *string, bool) {
	primary := ""
	found := false
	for _, s := range spellings {
		if strings.HasPrefix(s, "--") {
			primary, found = s, true
			break
		}
	}
	if !found {
		if len(spellings) == 0 {
			return "", nil, false
		}
		primary = spellings[0]
	}
	var rest []string
	for _, s := range spellings {
		if s != primary {
			rest = append(rest, s)
		}
	}
	if len(rest) == 0 {
		return primary, nil, true
	}
	return primary, sp(strings.Join(rest, ", ")), true
}

func shown(key string) string { return strings.SplitN(key, "@", 2)[0] }

// ---- scope.rs ----

type pos struct {
	scope  int
	byte   int
	branch bool
	line   int
}

type order int

const (
	orderBefore order = iota
	orderAfter
	orderUnknown
)

func (*scopes) position(n *sitter.Node) pos {
	return pos{byte: int(n.StartByte()), line: syntax.Line(n)}
}

// order: without scopes, two places in the same file are ordered by their bytes.
func (*scopes) order(added, created pos) order {
	if added.byte < created.byte {
		return orderBefore
	}
	return orderAfter
}

// ---- ctx helpers of python.rs ----

func (c *ctx) found(f obligations.Family, name string, line int, scope, detail *string) {
	fd := obligations.Found{Family: f, Name: name, Line: line}
	if scope != nil {
		fd.Scope = *scope
	}
	if detail != nil {
		fd.Detail = *detail
	}
	c.out.Found = append(c.out.Found, fd)
}

func (c *ctx) unresolved(f obligations.Family, line int, reason string) {
	c.out.Unresolved = append(c.out.Unresolved, obligations.UnresolvedInFile{Family: f, Line: line, Reason: reason})
}

func (c *ctx) recognise(f obligations.Family, lib string) {
	if c.recognised == nil {
		c.recognised = map[obligations.Recognised]bool{}
	}
	c.recognised[obligations.Recognised{Family: f, Name: lib}] = true
}

func (c *ctx) qualify(n *sitter.Node) string { return c.imp.qualify(n, c.src) }

func (c *ctx) varKey(n *sitter.Node) string { return key(n, c.src) }

func (c *ctx) trackedKey(n *sitter.Node) string {
	k := key(n, c.src)
	if k == "" || !c.varNames[k] {
		return ""
	}
	return k
}

func (c *ctx) setVar(k string, v variable) {
	c.varNames[shown(k)] = true
	c.vars[k] = v
}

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

func (c *ctx) isReceived(n *sitter.Node) bool {
	switch n.Kind() {
	case "identifier", "attribute":
		if q := c.qualify(n); q != "" && head(q) != "argparse" {
			return true
		}
		return c.received[key(n, c.src)]
	case "call":
		if f := n.ChildByFieldName("function"); f != nil {
			if q := c.qualify(f); q != "" && head(q) != "argparse" {
				return true
			}
		}
	}
	return false
}

func (c *ctx) onceUnderFunction(n *sitter.Node) bool {
	id := uintptr(0)
	if fs := enclosingFunctions(n); len(fs) > 0 {
		id = fs[0].Id() + 1
	}
	if c.reported[id] {
		return false
	}
	c.reported[id] = true
	return true
}

func (c *ctx) runsAtLoad(call *sitter.Node) bool {
	owner, seen := c.callOwner[call.Id()]
	if !seen {
		return false
	}
	return owner == "" || c.moduleCalls[owner]
}

// moduleAssignment is the value assigned once at module level to `name` (F4's routes.rs has the
// real one: it also refuses names assigned twice or in a branch).
func (c *ctx) moduleAssignment(name string) *sitter.Node {
	var found *sitter.Node
	n := 0
	for _, st := range syntax.NamedChildren(c.root) {
		for _, a := range syntax.NamedChildren(st) {
			if a.Kind() != "assignment" {
				continue
			}
			l, r := a.ChildByFieldName("left"), a.ChildByFieldName("right")
			if l != nil && r != nil && l.Kind() == "identifier" && c.text(l) == name {
				found = r
				n++
			}
		}
	}
	if n == 1 {
		return found
	}
	return nil
}

func constructed(q string, call int) (variable, bool) {
	switch [2]string{head(q), last(q)} {
	case [2]string{"argparse", "ArgumentParser"}:
		return variable{kind: varParser, cmd: cmdRoot(), id: call}, true
	case [2]string{"typer", "Typer"}:
		return variable{kind: varTyper}, true
	}
	return variable{}, false
}

func (c *ctx) valueOf(n *sitter.Node) value {
	if c.depth >= maxChain {
		return value{}
	}
	c.depth++
	defer func() { c.depth-- }()
	switch n.Kind() {
	case "identifier":
		if c.isParameter(n) {
			return value{kind: valueParam}
		}
		fallthrough
	case "attribute":
		if k := c.trackedKey(n); k != "" {
			if v, ok := c.vars[k]; ok {
				return value{kind: valueKnown, v: v}
			}
		}
	case "call":
		return c.callValue(n)
	case "parenthesized_expression":
		if cs := syntax.NamedChildren(n); len(cs) > 0 {
			return c.valueOf(cs[0])
		}
	}
	return value{}
}

func (c *ctx) callValue(call *sitter.Node) value {
	f := call.ChildByFieldName("function")
	if f == nil {
		return value{}
	}
	if q := c.qualify(f); q != "" {
		if v, ok := constructed(q, int(call.Id())); ok {
			return value{kind: valueKnown, v: v}
		}
	}
	if v, ok := c.methodValue(call); ok {
		return v
	}
	if f.Kind() == "identifier" {
		for _, r := range c.returns[c.text(f)] {
			if r.Kind() == "identifier" || r.Kind() == "attribute" {
				if k := c.trackedKey(r); k != "" {
					if v, ok := c.vars[k]; ok {
						return value{kind: valueKnown, v: v}
					}
				}
			}
		}
	}
	return value{}
}

// ---- the reduced driver ----

func newCtx(root *sitter.Node, src []byte) *ctx {
	return &ctx{
		root: root, src: src, imp: readImports(root, src),
		vars: map[string]variable{}, varNames: map[string]bool{}, envAliases: map[string]bool{},
		nonParsers: map[string]bool{}, scopes: &scopes{}, functions: map[string]*sitter.Node{},
		parameters: map[string]bool{}, returns: map[string][]*sitter.Node{}, reported: map[uintptr]bool{},
		classes: map[string]*sitter.Node{}, callOwner: map[uintptr]string{}, moduleCalls: map[string]bool{},
		received: map[string]bool{},
	}
}

func (c *ctx) readDefinitions() {
	var walk func(n *sitter.Node, owner string, in bool)
	walk = func(n *sitter.Node, owner string, in bool) {
		switch n.Kind() {
		case "function_definition":
			if name := n.ChildByFieldName("name"); name != nil {
				c.functions[c.text(name)] = n
				for _, p := range parameterNames(n, c.src) {
					c.parameters[p] = true
				}
				owner, in = c.text(name), true
			}
		case "lambda":
			owner, in = "<lambda>", true
		case "class_definition":
			if name := n.ChildByFieldName("name"); name != nil {
				c.classes[c.text(name)] = n
			}
		case "return_statement":
			if cs := syntax.NamedChildren(n); in && len(cs) > 0 {
				c.returns[owner] = append(c.returns[owner], cs[0])
			}
		case "call":
			if f := n.ChildByFieldName("function"); !in && f != nil && f.Kind() == "identifier" {
				c.moduleCalls[c.text(f)] = true
			}
			if in {
				c.callOwner[n.Id()] = owner
			} else {
				c.callOwner[n.Id()] = ""
			}
		}
		for _, ch := range syntax.Children(n) {
			walk(ch, owner, in)
		}
	}
	walk(c.root, "", false)
}

func (c *ctx) assignment(n *sitter.Node) {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if left == nil || right == nil {
		return
	}
	plain := key(left, c.src)
	if plain == "" {
		return
	}
	v := c.valueOf(right)
	switch {
	case v.kind == valueKnown && v.v.kind == varTyper && v.v.key == "":
		c.typerApp(plain, right)
		c.setVar(plain, variable{kind: varTyper, key: plain})
	case v.kind == valueKnown:
		c.setVar(plain, v.v)
	default:
		delete(c.vars, plain)
	}
}

func (c *ctx) visit(n *sitter.Node) {
	switch n.Kind() {
	case "call":
		c.argparseCall(n)
		c.clickCall(n)
		c.typerCall(n)
		c.argvParseCall(n)
	case "assignment":
		c.assignment(n)
	case "decorated_definition":
		def := n.ChildByFieldName("definition")
		if def == nil {
			return
		}
		var decorators []*sitter.Node
		for _, ch := range syntax.NamedChildren(n) {
			if ch.Kind() == "decorator" {
				decorators = append(decorators, ch)
			}
		}
		c.clickDecorated(def, decorators)
		c.typerDecorated(def, decorators)
	case "class_definition":
		c.clickClass(n)
	case "identifier", "attribute":
		if q := c.qualify(n); q == "sys.argv" && (n.Kind() != "identifier" || (isReference(n) && !c.isParameter(n))) {
			c.argvReference(n)
		}
	}
}

// surface is the reduced reading of one file (F1's real one replaces it).
func surface(path, source string) obligations.Surface {
	src := []byte(source)
	tree, err := syntax.Parse(syntax.Python, src)
	if err != nil {
		return obligations.Surface{}
	}
	defer tree.Close()
	c := newCtx(tree.Root(), src)
	c.readDefinitions()
	syntax.Walk(c.root, func(n *sitter.Node) bool { c.visit(n); return true })
	c.argparseFinish()
	c.clickFinish()
	c.typerFinish()
	c.argvFinish()
	for r := range c.recognised {
		c.out.Recognised = append(c.out.Recognised, r)
	}
	return c.out
}

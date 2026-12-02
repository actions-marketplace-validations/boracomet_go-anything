// Package ts holds the surface detectors of TypeScript/JavaScript: one file per detector, each
// registering itself with obligations.RegisterDetector from init.
//
// env.go is the worked example of a detector: the environment variables a file reads through
// `process.env`, `Bun.env`, `import.meta.env` and `Deno.env.get`. An access by literal name is an
// obligation. An access by computed name, or the whole object (spread, iterated, passed as an
// argument), is an unenumerated site. Two uses read nothing and stay out of the count: a write
// (`process.env.X = ...`) and handing it as is to a launched process (`spawn(cmd, { env:
// process.env })`). rust-anything's `ts/env.rs` also follows `require("process")`, dynamic
// imports of it and `hono/adapter`'s `env(c)`; those wait for the session that ports the rest
// of the TS detectors.
package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const (
	wholeEnv     = "the whole environment object is used (spread, iterated, copied or passed on), so the variable names cannot be listed"
	computedName = "environment variable name is not a string literal"
)

// objectMethods are the methods of `Object.prototype`: `process.env.hasOwnProperty(...)` is not the
// variable `hasOwnProperty` but a use of the whole object.
var objectMethods = map[string]bool{"hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true, "toLocaleString": true, "toString": true, "valueOf": true, "constructor": true}

// viteConstants are the constants Vite defines in `import.meta.env`: they are not environment
// variables.
var viteConstants = map[string]bool{"DEV": true, "PROD": true, "MODE": true, "BASE_URL": true, "SSR": true}

// launchers are the functions that start a program with an environment: handing `process.env` to
// them reads nothing here.
var launchers = map[string]bool{"spawn": true, "spawnSync": true, "exec": true, "execSync": true, "execFile": true, "execFileSync": true, "fork": true, "execa": true, "execaSync": true, "Worker": true}

type env struct{}

func (env) Name() string                   { return "ts-env" }
func (env) Lang() core.Lang                { return core.LangTS }
func (env) Families() []obligations.Family { return []obligations.Family{obligations.Env} }

func init() { obligations.RegisterDetector(env{}) }

type envRead struct {
	src     []byte
	process map[string]bool // names that stand for `process`
	aliases map[string]bool // names that stand for the environment object
	vite    map[string]bool // aliases of `import.meta.env`
	surface obligations.Surface
	seen    bool
}

func (e *envRead) text(n *sitter.Node) string { return syntax.Text(n, e.src) }

func (env) Detect(f *obligations.File) obligations.Surface {
	tree, err := f.Tree()
	if err != nil {
		return obligations.Surface{}
	}
	e := &envRead{src: f.Source, process: map[string]bool{}, aliases: map[string]bool{}, vite: map[string]bool{}}
	root := tree.Root()
	e.readAliases(root)
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call_expression":
			e.denoCall(n)
		case "member_expression", "identifier", "meta_property":
			if e.isEnv(n) {
				e.use(n)
				return false
			}
		}
		return true
	})
	return e.surface
}

// isProcess: `process`, `globalThis.process`, `global.process`, or a name bound to it.
func (e *envRead) isProcess(n *sitter.Node) bool {
	switch n.Kind() {
	case "identifier":
		t := e.text(n)
		return t == "process" || e.process[t]
	case "member_expression":
		o, p := n.ChildByFieldName("object"), n.ChildByFieldName("property")
		return o != nil && p != nil && e.text(p) == "process" && (e.text(o) == "globalThis" || e.text(o) == "global")
	case "parenthesized_expression":
		if c := firstNamed(n); c != nil {
			return e.isProcess(c)
		}
	}
	return false
}

func firstNamed(n *sitter.Node) *sitter.Node {
	if n.NamedChildCount() == 0 {
		return nil
	}
	return n.NamedChild(0)
}

// hasEnvProperty: what `.env` is read from: `process`, `Bun` or `import.meta`.
func (e *envRead) hasEnvProperty(n *sitter.Node) bool {
	return e.isProcess(n) || (n.Kind() == "identifier" && e.text(n) == "Bun") || e.isImportMeta(n)
}

func (e *envRead) isImportMeta(n *sitter.Node) bool {
	return n.Kind() == "meta_property" || e.text(n) == "import.meta"
}

// isEnv: the node is the environment object itself.
func (e *envRead) isEnv(n *sitter.Node) bool {
	switch n.Kind() {
	case "identifier":
		return e.aliases[e.text(n)]
	case "member_expression":
		o, p := n.ChildByFieldName("object"), n.ChildByFieldName("property")
		return o != nil && p != nil && e.text(p) == "env" && e.hasEnvProperty(o)
	case "parenthesized_expression":
		if c := firstNamed(n); c != nil {
			return e.isEnv(c)
		}
	}
	return false
}

func (e *envRead) isViteEnv(n *sitter.Node) bool {
	if n.Kind() == "identifier" {
		return e.vite[e.text(n)]
	}
	if n.Kind() == "member_expression" {
		o, p := n.ChildByFieldName("object"), n.ChildByFieldName("property")
		return o != nil && p != nil && e.text(p) == "env" && e.isImportMeta(o)
	}
	return false
}

// readAliases reads the file's environment aliases before the visit: a function written above
// `const env = process.env` uses it too.
func (e *envRead) readAliases(root *sitter.Node) {
	bind := func(name string, value *sitter.Node) {
		if e.isProcess(value) {
			e.process[name] = true
		}
		if e.isEnv(value) {
			e.aliases[name] = true
			if e.isViteEnv(value) {
				e.vite[name] = true
			}
		}
	}
	// Two passes: an alias of an alias is bound whatever the order it is written in.
	for pass := 0; pass < 2; pass++ {
		syntax.Walk(root, func(n *sitter.Node) bool {
			switch n.Kind() {
			case "variable_declarator":
				name, value := n.ChildByFieldName("name"), n.ChildByFieldName("value")
				if name == nil || value == nil {
					return true
				}
				switch name.Kind() {
				case "identifier":
					bind(e.text(name), value)
				case "object_pattern":
					if e.hasEnvProperty(value) {
						for _, c := range syntax.NamedChildren(name) {
							if c.Kind() == "pair_pattern" {
								if k, v := c.ChildByFieldName("key"), c.ChildByFieldName("value"); k != nil && v != nil && e.text(k) == "env" && v.Kind() == "identifier" {
									e.aliases[e.text(v)] = true
								}
							} else if c.Kind() == "shorthand_property_identifier_pattern" && e.text(c) == "env" {
								e.aliases["env"] = true
							}
						}
					}
				}
			case "assignment_expression":
				left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
				if left != nil && right != nil && left.Kind() == "identifier" {
					bind(e.text(left), right)
				}
			}
			return true
		})
	}
}

func (e *envRead) recognise() {
	if !e.seen {
		e.seen = true
		e.surface.Recognised = append(e.surface.Recognised, obligations.Recognised{Family: obligations.Env, Name: "process.env"})
	}
}

func (e *envRead) unresolved(line int, reason string) {
	e.surface.Unresolved = append(e.surface.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: line, Reason: reason})
}

func (e *envRead) found(name string, line int, vite bool) {
	e.recognise()
	if vite && viteConstants[name] {
		return
	}
	e.surface.Found = append(e.surface.Found, obligations.Found{Family: obligations.Env, Name: name, Line: line})
}

func stringContent(lit string) string {
	if len(lit) >= 2 {
		return lit[1 : len(lit)-1]
	}
	return lit
}

// literal is the name a string literal gives (a template without a hole too); ok is false for any
// other expression.
func (e *envRead) literal(n *sitter.Node) (string, bool) {
	switch n.Kind() {
	case "string":
		return stringContent(e.text(n)), true
	case "template_string":
		t := e.text(n)
		if strings.Contains(t, "${") {
			return "", false
		}
		return stringContent(t), true
	}
	return "", false
}

func isField(parent *sitter.Node, field string, n *sitter.Node) bool {
	f := parent.ChildByFieldName(field)
	return f != nil && f.Id() == n.Id()
}

// isWrite: the node is the target of an assignment, an update or a `delete`.
func isWrite(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	switch p.Kind() {
	case "assignment_expression", "augmented_assignment_expression":
		return isField(p, "left", n)
	case "update_expression":
		return true
	case "unary_expression":
		if op := p.ChildByFieldName("operator"); op != nil {
			return op.Kind() == "delete"
		}
	}
	return false
}

// use: n is the environment object; what the surrounding code does decides what it is.
func (e *envRead) use(n *sitter.Node) {
	p := n.Parent()
	if p == nil {
		return
	}
	at := syntax.Line(n)
	vite := e.isViteEnv(n)
	// The name an alias is declared or assigned under is not a use of it.
	if n.Kind() == "identifier" && ((p.Kind() == "variable_declarator" && isField(p, "name", n)) || (p.Kind() == "assignment_expression" && isField(p, "left", n))) {
		return
	}
	switch p.Kind() {
	case "member_expression":
		if isField(p, "object", n) {
			prop := p.ChildByFieldName("property")
			if prop == nil {
				return
			}
			name := e.text(prop)
			switch {
			case objectMethods[name]:
				e.whole(n, at)
			case isWrite(p):
				e.recognise()
			default:
				e.found(name, at, vite)
			}
			return
		}
	case "subscript_expression":
		if isField(p, "object", n) {
			if isWrite(p) {
				e.recognise()
				return
			}
			idx := p.ChildByFieldName("index")
			if idx != nil {
				if name, ok := e.literal(idx); ok {
					e.found(name, at, vite)
					return
				}
			}
			e.recognise()
			e.unresolved(at, computedName)
			return
		}
	case "variable_declarator":
		if isField(p, "value", n) {
			name := p.ChildByFieldName("name")
			switch name.Kind() {
			case "identifier":
				e.recognise() // an alias: its reads are named
				return
			case "object_pattern":
				e.destructure(name, vite)
				return
			}
		}
	case "assignment_expression":
		if isField(p, "right", n) {
			if l := p.ChildByFieldName("left"); l != nil && l.Kind() == "identifier" {
				e.recognise()
				return
			}
		}
	}
	e.whole(n, at)
}

// destructure: `const { A, B: b, ...rest } = process.env`.
func (e *envRead) destructure(pattern *sitter.Node, vite bool) {
	for _, c := range syntax.NamedChildren(pattern) {
		line := syntax.Line(c)
		switch c.Kind() {
		case "shorthand_property_identifier_pattern":
			e.found(e.text(c), line, vite)
		case "object_assignment_pattern":
			if l := c.ChildByFieldName("left"); l != nil {
				e.found(e.text(l), line, vite)
			}
		case "pair_pattern":
			k := c.ChildByFieldName("key")
			if k == nil {
				continue
			}
			if name, ok := e.literal(k); ok {
				e.found(name, line, vite)
			} else if k.Kind() == "property_identifier" {
				e.found(e.text(k), line, vite)
			} else {
				e.recognise()
				e.unresolved(line, computedName)
			}
		case "rest_pattern":
			e.recognise()
			e.unresolved(line, wholeEnv)
		}
	}
}

func (e *envRead) whole(n *sitter.Node, at int) {
	e.recognise()
	if !e.forwarded(n) {
		e.unresolved(at, wholeEnv)
	}
}

// forwarded: `{ env: process.env }` handed to a function that launches a program.
func (e *envRead) forwarded(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil || p.Kind() != "pair" {
		return false
	}
	if k := p.ChildByFieldName("key"); k == nil || e.text(k) != "env" {
		return false
	}
	obj := p.Parent()
	if obj == nil || obj.Kind() != "object" {
		return false
	}
	args := obj.Parent()
	if args == nil || args.Kind() != "arguments" {
		return false
	}
	call := args.Parent()
	if call == nil {
		return false
	}
	var f *sitter.Node
	switch call.Kind() {
	case "call_expression":
		f = call.ChildByFieldName("function")
	case "new_expression":
		f = call.ChildByFieldName("constructor")
	}
	if f == nil {
		return false
	}
	name := e.text(f)
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	return launchers[name]
}

// denoCall: `Deno.env.get("NAME")`.
func (e *envRead) denoCall(call *sitter.Node) {
	f := call.ChildByFieldName("function")
	if f == nil || f.Kind() != "member_expression" {
		return
	}
	o, p := f.ChildByFieldName("object"), f.ChildByFieldName("property")
	if o == nil || p == nil || e.text(o) != "Deno.env" || e.text(p) != "get" {
		return
	}
	var first *sitter.Node
	if a := call.ChildByFieldName("arguments"); a != nil {
		first = firstNamed(a)
	}
	at := syntax.Line(call)
	e.recognise()
	if first != nil {
		if name, ok := e.literal(first); ok {
			e.surface.Found = append(e.surface.Found, obligations.Found{Family: obligations.Env, Name: name, Line: at})
			return
		}
	}
	e.unresolved(at, computedName)
}

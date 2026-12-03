package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// The leaks of the tracked objects, read after the main visit (once all the aliases and all the
// variables that hold a parser are known). The reference is `ts/leaks.rs`.
//
// The rule is inverted: the bad forms are not searched for, the forms that consume a tracked object
// are enumerated (member access, declared alias, test, `addCommand`...). Any other reference is a
// leak: the value is exported, passed to a function, returned, stored in a property, spread... and
// what is read from it elsewhere is not seen here.
//
//   - `process` (and its aliases): an Env, Command and Flag site (the environment and `argv` leave
//     with it).
//   - the parser object of commander or yargs: a Command and Flag site, because where its commands
//     and flags attach is decided elsewhere.
//   - an exported alias of the environment (`export const env = process.env`, `export { e }`): an
//     Env site. Its other uses are already read by the main visit.
//   - `env` or `argv` re-exported from the `process` module.

const (
	leakParserReason  = "the parser object leaves this file (exported, passed on, stored or returned), so where its commands and flags attach is decided elsewhere"
	leakEnvExported   = "the environment object is exported, so the variables read through it elsewhere cannot be listed"
	leakArgvExported  = "process.argv is exported"
	leakProcessModule = "process"
)

// leakTracked is what is tracked: the forms that consume it are not the same.
type leakTracked int

const (
	leakProcess leakTracked = iota
	leakParser
)

// leakSkipKinds hold no value: type positions.
var leakSkipKinds = map[string]bool{
	"type_annotation": true, "type_query": true, "type_alias_declaration": true,
	"interface_declaration": true, "type_arguments": true,
}

type leakFinder struct {
	c            *collector
	processNames map[string]bool
	envAliases   map[string]bool
	argvNames    map[string]bool
}

// findLeaks reads the file's leaks and adds them to the collector's sites.
func (c *collector) findLeaks(root *sitter.Node) {
	f := &leakFinder{c: c, processNames: c.leakProcessNames(), envAliases: c.leakEnvAliases(), argvNames: map[string]bool{}}
	// The names imported from `process` as `argv`.
	for _, l := range c.imports.localsOf(leakProcessModule) {
		if l.named && l.imported == "argv" {
			f.argvNames[l.name] = true
		}
	}
	syntax.Walk(root, func(n *sitter.Node) bool {
		if leakSkipKinds[n.Kind()] {
			return false
		}
		f.check(n)
		return true
	})
}

// leakIsValueRef reports whether an identifier node is a use of a name (oxc's IdentifierReference):
// not a place that declares one, and not the target of an assignment.
func leakIsValueRef(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return true
	}
	switch p.Kind() {
	case "assignment_expression", "augmented_assignment_expression", "for_in_statement":
		if sameNode(field(p, "left"), n) {
			return false
		}
	case "update_expression":
		return false
	case "required_parameter", "optional_parameter":
		return sameNode(field(p, "value"), n)
	case "export_specifier":
		// `export { a as b }` reads `a`; `export { a } from "x"` reads nothing here.
		if !sameNode(field(p, "name"), n) {
			return false
		}
		if clause := p.Parent(); clause != nil {
			if stmt := clause.Parent(); stmt != nil && field(stmt, "source") != nil {
				return false
			}
		}
		return true
	}
	return isReference(n)
}

// leakIsGlobalProcess: `globalThis.process`, `global.process` (also through `["process"]`).
func (f *leakFinder) isGlobalProcess(obj *sitter.Node, property string, ok bool) bool {
	if !ok || property != "process" {
		return false
	}
	name, isIdent := f.c.ident(obj)
	return isIdent && (name == "globalThis" || name == "global")
}

// isProcessSpecifier: the specifier `"process"` or `"node:process"`.
func (f *leakFinder) isProcessSpecifier(n *sitter.Node) bool {
	spec, ok := f.c.text(n)
	return ok && packageOf(spec) == leakProcessModule
}

func (f *leakFinder) check(n *sitter.Node) {
	c := f.c
	switch n.Kind() {
	case "identifier", "shorthand_property_identifier":
		if leakIsValueRef(n) {
			f.identifier(n)
		}
	case "member_expression":
		if p := field(n, "property"); p != nil {
			f.global(n, c.nodeText(p), true)
		}
	case "subscript_expression":
		key, ok := "", false
		if idx := field(n, "index"); idx != nil {
			key, ok = c.text(idx)
		}
		f.global(n, key, ok)
	case "call_expression":
		if spec, ok := c.requireCall(n); ok && packageOf(spec) == leakProcessModule {
			f.processUse(n)
		} else if fn := callee(n); fn != nil && fn.Kind() == "import" {
			// `await import("process")` reads as `process`; the promise itself
			// (`import("process").then(...)`) leaves without seeing what is read from it.
			if a := args(n); len(a) > 0 && f.isProcessSpecifier(a[0]) {
				if f.awaited(n) {
					f.processUse(n)
				} else {
					c.leakProcessLeak(n)
				}
			}
		} else if c.leakParserCall(n, 0) {
			f.parserUse(n)
		}
	case "new_expression":
		if c.leakParserNew(n) {
			f.parserUse(n)
		}
	case "variable_declarator":
		f.declarator(n)
	case "export_statement":
		if src := field(n, "source"); src != nil && f.isProcessSpecifier(src) {
			f.reexport(n)
		}
	}
}

// global: `globalThis.process`, `global.process`.
func (f *leakFinder) global(member *sitter.Node, property string, ok bool) {
	if f.isGlobalProcess(object(member), property, ok) {
		f.processUse(member)
	}
}

func (f *leakFinder) identifier(id *sitter.Node) {
	c := f.c
	name := c.nodeText(id)
	// A `process` bound in the file without coming from the module (`const process =
	// spawn(...)`) is not the global object.
	process := f.processNames[name] || (name == "process" && !c.bindings.isBound(name))
	if process {
		f.processUse(id)
	} else if c.leakParserIdent(name) {
		f.parserUse(id)
	}
	if p := id.Parent(); p != nil && p.Kind() == "export_specifier" {
		if f.envAliases[name] {
			c.unresolved(obligations.Env, id, leakEnvExported)
		}
		if f.argvNames[name] {
			c.leakArgvSite(id, leakArgvExported)
		}
	}
}

// awaited: is the node awaited (`await x`, through parentheses)?
func (f *leakFinder) awaited(n *sitter.Node) bool {
	p := n.Parent()
	for p != nil && p.Kind() == "parenthesized_expression" {
		p = p.Parent()
	}
	return p != nil && p.Kind() == "await_expression"
}

func (f *leakFinder) processUse(n *sitter.Node) {
	if !f.consumed(n, leakProcess) {
		f.c.leakProcessLeak(n)
	}
}

func (f *leakFinder) parserUse(n *sitter.Node) {
	if !f.consumed(n, leakParser) {
		ln := line(n)
		f.c.unresolvedAt(obligations.Command, ln, leakParserReason)
		f.c.unresolvedAt(obligations.Flag, ln, leakParserReason)
	}
}

// declarator: `export const env = process.env`: the alias leaves the file.
func (f *leakFinder) declarator(d *sitter.Node) {
	name, init := field(d, "name"), field(d, "value")
	if name != nil && name.Kind() == "identifier" && init != nil && leakExported(d) && f.c.leakIsEnvObject(init) {
		f.c.unresolved(obligations.Env, d, leakEnvExported)
	}
}

// reexport: `export { env, argv } from "process"`, `export * from "process"`.
func (f *leakFinder) reexport(stmt *sitter.Node) {
	clause := findChild(stmt, "export_clause")
	if clause == nil {
		f.c.leakProcessLeak(stmt)
		return
	}
	for _, spec := range children(clause) {
		if spec.Kind() != "export_specifier" {
			continue
		}
		name := field(spec, "name")
		if name == nil {
			continue
		}
		local := f.c.moduleName(name)
		switch local {
		case "env":
			f.c.unresolved(obligations.Env, spec, leakEnvExported)
		case "argv":
			f.c.leakArgvSite(spec, leakArgvExported)
		case "default":
			f.c.leakProcessLeak(spec)
		}
		// The other members of `process` (`cwd`, `platform`...) do not carry the surface.
	}
}

// leakExported: is the declarator part of an `export const ...`?
func leakExported(d *sitter.Node) bool {
	decl := d.Parent()
	if decl == nil || (decl.Kind() != "lexical_declaration" && decl.Kind() != "variable_declaration") {
		return false
	}
	stmt := decl.Parent()
	return stmt != nil && stmt.Kind() == "export_statement"
}

// consumed: is the value at n consumed by a recognized form? Go up the parents through
// parentheses, type assertions and `await`, up to the first that decides.
func (f *leakFinder) consumed(n *sitter.Node, tracked leakTracked) bool {
	c := f.c
	child := n
	for i := 0; i < maxDepth; i++ {
		p := child.Parent()
		if p == nil {
			return false
		}
		switch p.Kind() {
		case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression", "type_assertion", "instantiation_expression", "await_expression":
			child = p
		case "member_expression":
			return sameNode(object(p), child)
		case "subscript_expression":
			// `process[name]` can read `env` or `argv`.
			if !sameNode(object(p), child) {
				return false
			}
			if tracked == leakParser {
				return true
			}
			idx := field(p, "index")
			if idx == nil {
				return false
			}
			if _, ok := c.text(idx); ok {
				return true
			}
			return inner(idx).Kind() == "number"
		case "arguments":
			call := p.Parent()
			if tracked != leakParser || call == nil || call.Kind() != "call_expression" {
				return false
			}
			m, ok := c.method(call)
			return ok && m == "addCommand"
		case "call_expression":
			return sameNode(callee(p), child)
		case "variable_declarator":
			isInit := sameNode(field(p, "value"), child)
			if !isInit {
				return true
			}
			name := field(p, "name")
			return name != nil && (name.Kind() == "identifier" || name.Kind() == "object_pattern") && !leakExported(p)
		case "assignment_expression", "augmented_assignment_expression":
			left := field(p, "left")
			return !sameNode(field(p, "right"), child) || (left != nil && left.Kind() == "identifier")
		// Tests and comparisons: `typeof process`, `!process`, `process === undefined`.
		case "unary_expression", "if_statement", "while_statement", "do_statement":
			return true
		case "binary_expression":
			// The logical operators are not comparisons.
			op := field(p, "operator")
			if op != nil {
				switch op.Kind() {
				case "&&":
					return sameNode(field(p, "left"), child)
				case "||", "??":
					return false
				}
			}
			return true
		case "ternary_expression":
			return sameNode(field(p, "condition"), child)
		case "sequence_expression":
			// Only the last expression is the value of the sequence.
			elems := children(p)
			return len(elems) > 0 && !sameNode(elems[len(elems)-1], child)
		// A discarded value. The brace-less body of an arrow function (`() => value`) has the
		// function itself as its parent: it returns the value.
		case "expression_statement":
			return true
		default:
			return false
		}
	}
	return false
}

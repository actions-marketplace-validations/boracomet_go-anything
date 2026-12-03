package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// The imports of a file (`import`, `require`, `import()`), with the local names bound; and the
// value specifiers (imports and re-exports `export … from`) from which the unknown packages are
// taken. rust-anything's `ts/imports.rs`.

// local is a name bound by an import: imported is the exported name, "" for a default value or a
// namespace (`import x from`, `import * as x`, `const x = require()`).
type local struct {
	name     string
	imported string
	// named: imported holds a name (it may be empty for the default).
	named bool
}

type importRec struct {
	// pkg is the package, without `node:` prefix or subpath: `yargs` for `yargs/helpers`.
	pkg    string
	line   int
	locals []local
}

// specifier is a value that comes into the file (not a type-only import).
type specifier struct {
	pkg  string
	line int
	// builtinPrefix: written with a built-in module prefix (`node:fs`, `bun:test`).
	builtinPrefix bool
	// bare: loaded for its effect, binding no name (`import "x"`, `require("x");`, `import("x")`).
	bare bool
}

type importSet struct {
	list   []importRec
	values []specifier
}

// packageOf is the package a specifier stands for: `node:util` → `util`, `@koa/router/x` →
// `@koa/router`.
func packageOf(spec string) string {
	bare := strings.TrimPrefix(spec, "node:")
	segs := strings.Split(bare, "/")
	if strings.HasPrefix(segs[0], "@") && len(segs) > 1 {
		return segs[0] + "/" + segs[1]
	}
	return segs[0]
}

// isRelativePackage: a package (as returned by packageOf) that is a module of the project, not a
// dependency.
func isRelativePackage(p string) bool {
	return p == "" || strings.HasPrefix(p, ".") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "#")
}

func (s *importSet) has(pkgs ...string) bool {
	for _, i := range s.list {
		for _, p := range pkgs {
			if i.pkg == p {
				return true
			}
		}
	}
	return false
}

// packageFor is the package that name is an imported local name of.
func (s *importSet) packageFor(name string) (string, bool) {
	for _, i := range s.list {
		for _, l := range i.locals {
			if l.name == name {
				return i.pkg, true
			}
		}
	}
	return "", false
}

// isRelative: name is imported from a module of the project (`./x`, `../x`, `/x`, `#x`).
func (s *importSet) isRelative(name string) bool {
	p, ok := s.packageFor(name)
	return ok && isRelativePackage(p)
}

// localOf is the local import `name` and the exported name it stands for (imported "" for a
// default or a namespace).
func (s *importSet) localOf(name string) (pkg, imported string, ok bool) {
	for _, i := range s.list {
		for _, l := range i.locals {
			if l.name == name {
				return i.pkg, l.imported, true
			}
		}
	}
	return "", "", false
}

// localsOf are the local names bound by the imports of these packages.
func (s *importSet) localsOf(pkgs ...string) []local {
	var out []local
	for _, i := range s.list {
		for _, p := range pkgs {
			if i.pkg == p {
				out = append(out, i.locals...)
			}
		}
	}
	return out
}

func (c *collector) readImports(root *sitter.Node) *importSet {
	s := &importSet{}
	handled := map[uintptr]bool{}
	push := func(spec string, n *sitter.Node, locals []local) {
		s.list = append(s.list, importRec{pkg: packageOf(spec), line: line(n), locals: locals})
	}
	value := func(spec string, n *sitter.Node, bare bool) {
		s.values = append(s.values, specifier{pkg: packageOf(spec), line: line(n), builtinPrefix: strings.HasPrefix(spec, "node:") || strings.HasPrefix(spec, "bun:"), bare: bare})
	}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_statement":
			c.importStatement(n, push, value)
		case "export_statement":
			// A re-export loads the package like an import, binding no local name: it goes only
			// in `values`. `export type { A } from "x"` and `export { type A } from "x"` load
			// nothing.
			src := field(n, "source")
			if src == nil || hasToken(n, "type") {
				break
			}
			if clause := findChild(n, "export_clause"); clause != nil {
				specs := children(clause)
				allTypes := len(specs) > 0
				for _, sp := range specs {
					if !hasToken(sp, "type") {
						allTypes = false
					}
				}
				if allTypes {
					break
				}
			}
			value(stringValue(c.src, src), n, false)
		case "variable_declarator":
			// `const x = require(...)`, `const { a } = require(...)`, `require(...).member`.
			if init := field(n, "value"); init != nil {
				call, member := c.requiredCall(init)
				if call != nil {
					if spec, ok := c.requireCall(call); ok {
						handled[call.Id()] = true
						locals := c.patternLocals(field(n, "name"), member)
						value(spec, call, false)
						push(spec, call, locals)
					}
				}
			}
		case "call_expression":
			if spec, ok := c.requireCall(n); ok && !handled[n.Id()] {
				handled[n.Id()] = true
				value(spec, n, true)
				push(spec, n, nil)
			} else if f := callee(n); f != nil && f.Kind() == "import" {
				if a := args(n); len(a) > 0 {
					if spec, ok := c.text(a[0]); ok {
						value(spec, n, true)
						push(spec, n, nil)
					}
				}
			}
		}
		return true
	})
	return s
}

func findChild(n *sitter.Node, kind string) *sitter.Node {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == kind {
			return c
		}
	}
	return nil
}

func (c *collector) importStatement(n *sitter.Node, push func(string, *sitter.Node, []local), value func(string, *sitter.Node, bool)) {
	// `import x = require("y")`.
	if req := findChild(n, "import_require_clause"); req != nil {
		src := field(req, "source")
		id := firstNamed(req)
		if src != nil && id != nil {
			spec := stringValue(c.src, src)
			l := local{name: c.nodeText(id)}
			if !hasToken(n, "type") {
				value(spec, n, false)
			}
			push(spec, n, []local{l})
		}
		return
	}
	src := field(n, "source")
	if src == nil {
		return
	}
	spec := stringValue(c.src, src)
	clause := findChild(n, "import_clause")
	typeImport := hasToken(n, "type")
	// `import { type A, type B } from "x"`: every name is a type, the package is not loaded.
	// `import {} from "x"` and `import "x"` load it.
	allTypes := false
	if clause != nil {
		if named := findChild(clause, "named_imports"); named != nil && len(children(clause)) == 1 {
			specs := children(named)
			allTypes = len(specs) > 0
			for _, sp := range specs {
				if !hasToken(sp, "type") {
					allTypes = false
				}
			}
		}
	}
	if !typeImport && !allTypes {
		value(spec, n, clause == nil)
	}
	if typeImport {
		return
	}
	var locals []local
	if clause != nil {
		for _, part := range children(clause) {
			switch part.Kind() {
			case "identifier":
				locals = append(locals, local{name: c.nodeText(part)})
			case "namespace_import":
				if id := firstNamed(part); id != nil {
					locals = append(locals, local{name: c.nodeText(id)})
				}
			case "named_imports":
				for _, sp := range children(part) {
					name := field(sp, "name")
					alias := field(sp, "alias")
					if name == nil {
						continue
					}
					imported := c.moduleName(name)
					l := local{name: imported, imported: imported, named: true}
					if alias != nil {
						l.name = c.nodeText(alias)
					}
					locals = append(locals, l)
				}
			}
		}
	}
	push(spec, n, locals)
}

func (c *collector) moduleName(n *sitter.Node) string {
	if n.Kind() == "string" {
		return stringValue(c.src, n)
	}
	return c.nodeText(n)
}

// requiredCall is the `require("x")` call an expression is, with the member read on it (`.foo`)
// if any.
func (c *collector) requiredCall(expr *sitter.Node) (call *sitter.Node, member string) {
	if x := asCall(expr); x != nil {
		if _, ok := c.requireCall(x); ok {
			return x, ""
		}
		return nil, ""
	}
	m := asMember(expr)
	if m == nil {
		return nil, ""
	}
	x := asCall(object(m))
	if x == nil {
		return nil, ""
	}
	if _, ok := c.requireCall(x); !ok {
		return nil, ""
	}
	name, _ := c.memberName(m)
	return x, name
}

// patternLocals are the names bound by `const x = require(...)` or `const { a, b: c } =
// require(...)`.
func (c *collector) patternLocals(p *sitter.Node, whole string) []local {
	if p == nil {
		return nil
	}
	switch p.Kind() {
	case "identifier":
		return []local{{name: c.nodeText(p), imported: whole, named: whole != ""}}
	case "object_pattern":
		var out []local
		for _, x := range children(p) {
			switch x.Kind() {
			case "shorthand_property_identifier_pattern":
				n := c.nodeText(x)
				out = append(out, local{name: n, imported: n, named: true})
			case "pair_pattern":
				key, _ := c.keyName(field(x, "key"))
				v := field(x, "value")
				var names []string
				c.bindingNames(v, &names, 0)
				if len(names) > 0 {
					out = append(out, local{name: names[0], imported: key, named: key != ""})
				}
			case "object_assignment_pattern":
				n := c.nodeText(field(x, "left"))
				out = append(out, local{name: n, imported: n, named: true})
			}
		}
		return out
	}
	return nil
}

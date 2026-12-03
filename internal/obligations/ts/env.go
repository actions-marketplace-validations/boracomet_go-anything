package ts

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Environment variables: `process.env`, `Bun.env`, `import.meta.env`, `Deno.env.get`.
//
// An access by literal name is an obligation. An access by computed name, or the whole object
// (spread, iterated, passed as an argument), is an unenumerated site. Two uses read nothing and
// stay out of the count: a write (`process.env.X = ...`) and passing it as is to a launched
// process (`spawn(cmd, { env: process.env })` of `child_process`, `execa`, `cross-spawn`, `new
// Worker(f, { env })`). Any other function that receives `{ env: process.env }`, and any property
// it is assigned to (`this.env = process.env`), can read it: that is a site. The reference is
// `ts/env.rs`.

// objectMethods are the methods of `Object.prototype`: `process.env.hasOwnProperty(...)` is not the
// variable `hasOwnProperty` but a use of the whole object.
var objectMethods = []string{"hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable", "toLocaleString", "toString", "valueOf", "constructor"}

// viteConstants are the constants Vite defines in `import.meta.env`: they are not environment
// variables.
var viteConstants = []string{"DEV", "PROD", "MODE", "BASE_URL", "SSR"}

const (
	ambiguousAlias = "environment alias is bound more than once in the file, so what it reads cannot be told"
	wholeEnv       = "the whole environment object is used (spread, iterated, copied or passed on), so the variable names cannot be listed"
	computedName   = "environment variable name is not a string literal"
	processLeak    = "the process object is passed on, exported or taken apart, so the environment variables and arguments read through it cannot be listed"
)

// childProcessLaunchers are the functions of `child_process` that launch a process with the `env`
// option.
var childProcessLaunchers = []string{"spawn", "spawnSync", "exec", "execSync", "execFile", "execFileSync", "fork"}

// launcherPackages are the packages whose every function launches a process (`execa`,
// `execaSync`, `$`, `execaNode`, `execaCommand`...; `spawn` and `spawn.sync` of `cross-spawn`).
var launcherPackages = []string{"execa", "cross-spawn"}

type envState struct {
	// envAliases are the variables that stand for the whole environment (`const env =
	// process.env`).
	envAliases map[string]bool
	// forwarded are the `process.env` expressions passed as they are to a child process.
	forwarded map[uintptr]bool
	// processNames are the names that stand for the `process` module (`import proc from
	// 'process'`).
	processNames map[string]bool
	// viteAliases are the environment aliases that come from `import.meta.env`.
	viteAliases map[string]bool
	// honoEnv are the local names of `env` imported from `hono/adapter`.
	honoEnv map[string]bool
	// honoBindingsSeen: the site of the bindings read through `c.env` (hono) is already reported.
	honoBindingsSeen bool
}

func (c *collector) initEnv() {
	c.envAliases = map[string]bool{}
	c.forwarded = map[uintptr]bool{}
	c.processNames = map[string]bool{}
	c.viteAliases = map[string]bool{}
	c.honoEnv = map[string]bool{}
	for _, l := range c.imports.localsOf("process") {
		if !l.named {
			c.processNames[l.name] = true
		}
	}
}

// seedEnvAliases reads the environment aliases ahead of the visit (declarations, imports of
// `process`).
func (c *collector) seedEnvAliases(root *sitter.Node) {
	for _, l := range c.imports.localsOf("process") {
		if l.named && l.imported == "env" {
			c.envAliases[l.name] = true
		}
	}
	// `import { env } from "hono/adapter"` (the package is normalized to `hono`); a name bound
	// more than once can stand for something else.
	for _, l := range c.imports.localsOf("hono") {
		if l.named && l.imported == "env" && !c.bindings.isAmbiguous(l.name) {
			c.honoEnv[l.name] = true
		}
	}
	// An alias of an alias can be declared before it: read again until nothing changes.
	for i := 0; i < 4; i++ {
		before := len(c.envAliases) + len(c.viteAliases) + len(c.processNames)
		c.readAliases(root)
		if len(c.envAliases)+len(c.viteAliases)+len(c.processNames) == before {
			break
		}
	}
}

func (c *collector) bindAlias(name string, value *sitter.Node) {
	if c.isProcess(value) {
		c.processNames[name] = true
	}
	if c.isEnvObject(value) {
		c.envAliases[name] = true
		if c.isViteEnv(value) {
			c.viteAliases[name] = true
		}
	}
}

func (c *collector) readAliases(root *sitter.Node) {
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "variable_declarator":
			init, name := field(n, "value"), field(n, "name")
			if init == nil || name == nil {
				return true
			}
			switch name.Kind() {
			case "identifier":
				c.bindAlias(c.nodeText(name), init)
			case "object_pattern":
				if !c.hasEnvProperty(init) {
					return true
				}
				for _, p := range children(name) {
					switch p.Kind() {
					case "shorthand_property_identifier_pattern":
						if c.nodeText(p) == "env" {
							c.envAliases["env"] = true
							if c.isImportMeta(init) {
								c.viteAliases["env"] = true
							}
						}
					case "pair_pattern":
						key, _ := c.keyName(field(p, "key"))
						// Only a plain name stands for the object: `{ env: { A } }` names its
						// variables one by one.
						val := field(p, "value")
						if val != nil && val.Kind() == "assignment_pattern" {
							val = field(val, "left")
						}
						if val == nil || val.Kind() != "identifier" {
							continue
						}
						names := []string{c.nodeText(val)}
						switch key {
						case "env":
							c.envAliases[names[0]] = true
							if c.isImportMeta(init) {
								c.viteAliases[names[0]] = true
							}
						case "default":
							// `const { default: proc } = await import("process")`.
							if c.isProcess(init) {
								c.processNames[names[0]] = true
							}
						}
					case "object_assignment_pattern":
						if left := field(p, "left"); left != nil && c.nodeText(left) == "env" {
							c.envAliases["env"] = true
						}
					}
				}
			}
		case "assignment_expression":
			left, right := field(n, "left"), field(n, "right")
			if left != nil && right != nil && left.Kind() == "identifier" {
				c.bindAlias(c.nodeText(left), right)
			}
		}
		return true
	})
}

func (c *collector) isImportMeta(n *sitter.Node) bool {
	n = inner(n)
	return n != nil && (n.Kind() == "meta_property" || c.nodeText(n) == "import.meta")
}

// isHonoEnvCall: `env(c)` of `hono/adapter`: the call returns the runtime's environment
// (variables of Node, Bun or Deno, or Cloudflare bindings), read like `process.env`.
func (c *collector) isHonoEnvCall(n *sitter.Node) bool {
	call := asCall(n)
	if call == nil {
		return false
	}
	name, ok := c.ident(callee(call))
	return ok && c.honoEnv[name]
}

// isProcess: `process`, `globalThis.process`, `global.process`, `require("process")`, `await
// import("process")` (and its `.default`), or a name bound to the `process` module.
func (c *collector) isProcess(n *sitter.Node) bool { return c.isProcessAt(n, 0) }

func (c *collector) isProcessAt(n *sitter.Node, depth int) bool {
	if n == nil || depth > maxDepth {
		return false
	}
	if name, ok := c.ident(n); ok && (name == "process" || c.processNames[name]) {
		return true
	}
	if spec, ok := c.requireCall(n); ok && packageOf(spec) == "process" {
		return true
	}
	in := inner(n)
	if in != nil && in.Kind() == "await_expression" {
		return c.isProcessImport(firstNamed(in))
	}
	if m := asMember(n); m != nil {
		switch name, _ := c.memberName(m); name {
		case "process":
			o, ok := c.ident(object(m))
			return ok && (o == "globalThis" || o == "global")
		case "default":
			return c.isProcessAt(object(m), depth+1)
		}
	}
	return false
}

// isProcessImport: `import("process")` or `import("node:process")`.
func (c *collector) isProcessImport(n *sitter.Node) bool {
	call := asCall(n)
	if call == nil {
		return false
	}
	if f := callee(call); f == nil || f.Kind() != "import" {
		return false
	}
	a := args(call)
	if len(a) == 0 {
		return false
	}
	spec, ok := c.text(a[0])
	return ok && packageOf(spec) == "process"
}

// hasEnvProperty: what `.env` is read from: `process`, `Bun` or `import.meta`.
func (c *collector) hasEnvProperty(n *sitter.Node) bool {
	if c.isProcess(n) || c.isImportMeta(n) {
		return true
	}
	name, ok := c.ident(n)
	return ok && name == "Bun"
}

func (c *collector) isEnvMember(m *sitter.Node) bool {
	name, ok := c.memberName(m)
	return ok && name == "env" && c.hasEnvProperty(object(m))
}

// isViteEnv: `import.meta.env`, or an alias that comes from it.
func (c *collector) isViteEnv(n *sitter.Node) bool {
	if name, ok := c.ident(n); ok {
		return c.viteAliases[name]
	}
	if m := asMember(n); m != nil {
		name, ok := c.memberName(m)
		return ok && name == "env" && c.isImportMeta(object(m))
	}
	return false
}

// isEnvObject: the expression stands for the whole environment (or an alias of it).
func (c *collector) isEnvObject(n *sitter.Node) bool {
	if name, ok := c.ident(n); ok {
		return c.envAliases[name]
	}
	if m := asMember(n); m != nil && c.isEnvMember(m) {
		return true
	}
	return c.isHonoEnvCall(n)
}

// honoEnvCall: `env(c)` of hono that nothing read by name (`env(c).X`, `const { X } = env(c)` and
// `const e = env(c)` are read before the call is reached): the object leaves whole.
func (c *collector) honoEnvCall(n *sitter.Node) bool {
	name, ok := c.ident(callee(n))
	if !ok || !c.honoEnv[name] {
		return false
	}
	c.envWhole(n)
	for _, a := range args(n) {
		c.visit(a, 0)
	}
	return true
}

// honoBindings: `c.env` in a hono file: the runtime's bindings (Cloudflare Workers), which are not
// listed; one site per file.
func (c *collector) honoBindings(obj, at *sitter.Node) {
	if c.honoBindingsSeen || !c.libs.hasFramework("hono") {
		return
	}
	name, ok := c.ident(obj)
	if !ok || !c.bindings.isParam(name) {
		return
	}
	c.honoBindingsSeen = true
	c.unresolved(obligations.Env, at, fmt.Sprintf("the handler reads runtime bindings through %s.env; they are not listed", name))
}

// envRead is a name read on `obj` (the environment), except a Vite constant.
func (c *collector) envRead(obj *sitter.Node, name string, at *sitter.Node, detail string) {
	// An alias bound more than once can stand for something else depending on the place.
	if id, ok := c.ident(obj); ok && c.bindings.isAmbiguous(id) {
		c.unresolved(obligations.Env, at, ambiguousAlias)
		return
	}
	if !(c.isViteEnv(obj) && containsStr(viteConstants, name)) {
		c.envFound(name, at, detail)
	}
}

func (c *collector) envFound(name string, at *sitter.Node, detail string) {
	if containsStr(objectMethods, name) {
		c.envWhole(at)
		return
	}
	c.add(obligations.Env, name, at, "", detail)
}

// envWhole: the whole object is used at `at`, unless it is passed to a child process.
func (c *collector) envWhole(at *sitter.Node) {
	if !c.isForwarded(at) {
		c.unresolved(obligations.Env, at, wholeEnv)
	}
}

func (c *collector) isForwarded(n *sitter.Node) bool {
	return c.forwarded[inner(n).Id()] || c.forwarded[n.Id()]
}

// staticMember: `process.env.NAME`.
func (c *collector) staticMember(n *sitter.Node) bool {
	property, ok := c.memberName(n)
	if !ok {
		return false
	}
	obj := object(n)
	c.requireChainUse(obj, n)
	if c.isEnvObject(obj) {
		c.envRead(obj, property, n, "")
		return true
	}
	// `Deno.env` anywhere but before `.get(...)`, `.has(...)`, `.toObject()` (read by
	// denoEnvCall): the object leaves without seeing what is read from it.
	if property == "env" {
		if name, isIdent := c.ident(obj); c.hasEnvProperty(obj) || (isIdent && name == "Deno") {
			c.envWhole(n)
			return true
		}
		c.honoBindings(obj, n)
	}
	c.parserArgsRead(obj, property, n)
	c.argvMember(obj, property, n)
	return false
}

// computedMember: `process.env["NAME"]` and `process.env[name]`; the latter cannot be enumerated.
func (c *collector) computedMember(n *sitter.Node) bool {
	obj := object(n)
	key, hasKey := c.memberName(n)
	if c.isEnvObject(obj) {
		if hasKey {
			c.envRead(obj, key, n, "")
		} else {
			c.unresolved(obligations.Env, n, computedName)
		}
		c.visit(field(n, "index"), 0)
		return true
	}
	if hasKey && key == "env" && c.hasEnvProperty(obj) {
		c.envWhole(n)
		return true
	}
	if hasKey && key == "env" {
		c.honoBindings(obj, n)
	}
	c.allowArgvIndex(obj, field(n, "index"))
	if hasKey {
		c.argvMember(obj, key, n)
	}
	return false
}

// envAliasUse: an environment alias read anywhere but as the object of an access.
func (c *collector) envAliasUse(n *sitter.Node) {
	if c.envAliases[c.nodeText(n)] {
		c.envWhole(n)
	}
}

// envInOperator: `"NAME" in process.env`.
func (c *collector) envInOperator(n *sitter.Node) bool {
	op := field(n, "operator")
	if op == nil || op.Kind() != "in" || !c.isEnvObject(field(n, "right")) {
		return false
	}
	right := field(n, "right")
	if name, ok := c.text(field(n, "left")); ok {
		c.envRead(right, name, n, "")
	} else {
		c.unresolved(obligations.Env, n, computedName)
	}
	c.visit(field(n, "left"), 0)
	return true
}

// envDelete: `delete process.env.NAME` is a write.
func (c *collector) envDelete(n *sitter.Node) bool {
	op := field(n, "operator")
	if op == nil || op.Kind() != "delete" {
		return false
	}
	m := asMember(field(n, "argument"))
	if m == nil || !c.isEnvObject(object(m)) {
		return false
	}
	if m.Kind() == "subscript_expression" {
		c.visit(field(m, "index"), 0)
	}
	return true
}

// denoEnvCall: `Deno.env.get("NAME")`, `.has("NAME")` and `.toObject()`.
func (c *collector) denoEnvCall(n *sitter.Node) bool {
	member := asMember(callee(n))
	if member == nil {
		return false
	}
	om := asMember(object(member))
	if om == nil {
		return false
	}
	if name, _ := c.memberName(om); name != "env" {
		return false
	}
	if d, ok := c.ident(object(om)); !ok || d != "Deno" {
		return false
	}
	at := object(member)
	a := args(n)
	switch m, _ := c.method(n); m {
	case "get", "has":
		var name string
		var ok bool
		if len(a) > 0 {
			name, ok = c.text(a[0])
		}
		if ok {
			c.envFound(name, at, "")
		} else {
			c.unresolved(obligations.Env, at, computedName)
		}
	case "set", "delete":
		// `set` and `delete` write.
	default:
		// `toObject()`, and any other method a future Deno adds.
		c.unresolved(obligations.Env, at, wholeEnv)
	}
	for _, x := range a {
		c.visit(x, 0)
	}
	return true
}

// defaultOf is the literal default value of a destructured name: `C = "x"`.
func (c *collector) defaultOf(p *sitter.Node) string {
	if p == nil {
		return ""
	}
	var right *sitter.Node
	switch p.Kind() {
	case "assignment_pattern", "object_assignment_pattern":
		right = field(p, "right")
	}
	if right == nil {
		return ""
	}
	if v, ok := c.text(right); ok {
		return fmt.Sprintf("default %q", v)
	}
	return ""
}

// patternProps are the (key, value-pattern, node) triples of an object pattern; key "" when it is
// computed.
type patternProp struct {
	key      string
	hasKey   bool
	value    *sitter.Node
	node     *sitter.Node
	isRest   bool
	restNode *sitter.Node
}

func (c *collector) patternProps(pattern *sitter.Node) []patternProp {
	var out []patternProp
	for _, p := range children(pattern) {
		switch p.Kind() {
		case "shorthand_property_identifier_pattern":
			out = append(out, patternProp{key: c.nodeText(p), hasKey: true, value: p, node: p})
		case "object_assignment_pattern":
			left := field(p, "left")
			out = append(out, patternProp{key: c.nodeText(left), hasKey: true, value: p, node: p})
		case "pair_pattern":
			key, ok := c.keyName(field(p, "key"))
			out = append(out, patternProp{key: key, hasKey: ok, value: field(p, "value"), node: p})
		case "rest_pattern":
			out = append(out, patternProp{isRest: true, node: p})
		}
	}
	return out
}

// envDeclarator: `const { A, B: b, C = "x" } = process.env` and `const env = process.env`.
func (c *collector) envDeclarator(n *sitter.Node) bool {
	init, name := field(n, "value"), field(n, "name")
	if init == nil || name == nil || !c.isEnvObject(init) {
		return false
	}
	switch name.Kind() {
	case "identifier":
		c.envAliases[c.nodeText(name)] = true
	case "object_pattern":
		for _, p := range c.patternProps(name) {
			switch {
			case p.isRest:
				c.envWhole(p.node)
			case p.hasKey:
				c.envRead(init, p.key, p.node, c.defaultOf(p.value))
			default:
				c.unresolved(obligations.Env, p.node, computedName)
			}
		}
	default:
		c.envWhole(name)
	}
	return true
}

// processDeclarator: `const { env: { A, B = "x" }, ...rest } = process`: the names read under
// `env` are obligations; a rest or a computed key takes the whole object (environment and
// arguments). `env` bound to a name is an alias, read ahead; `argv` is read by argvDeclarator.
func (c *collector) processDeclarator(n *sitter.Node) {
	init, name := field(n, "value"), field(n, "name")
	if init == nil || name == nil || name.Kind() != "object_pattern" || !c.isProcess(init) {
		return
	}
	for _, p := range c.patternProps(name) {
		switch {
		case p.isRest:
			c.processLeakAt(p.node)
		case p.hasKey && p.key == "env":
			c.envPattern(p.value)
		case p.hasKey:
			// `argv` is read by argvDeclarator; `platform`, `cwd`... are not the surface.
		default:
			c.processLeakAt(p.node)
		}
	}
}

// envPattern is the pattern bound to `env` in a destructuring of `process` (one level of default
// value at most: `env: { A } = {}`).
func (c *collector) envPattern(p *sitter.Node) {
	if p == nil {
		return
	}
	if p.Kind() == "assignment_pattern" {
		p = field(p, "left")
	}
	switch p.Kind() {
	case "identifier", "shorthand_property_identifier_pattern", "object_assignment_pattern":
	case "object_pattern":
		for _, q := range c.patternProps(p) {
			switch {
			case q.isRest:
				c.envWhole(q.node)
			case q.hasKey:
				c.envFound(q.key, q.node, c.defaultOf(q.value))
			default:
				c.unresolved(obligations.Env, q.node, computedName)
			}
		}
	default:
		c.envWhole(p)
	}
}

// processLeakAt: the `process` object leaves whole: the environment and arguments read from it
// elsewhere are not seen.
func (c *collector) processLeakAt(n *sitter.Node) {
	c.unresolved(obligations.Env, n, processLeak)
	c.cliArgvSite(line(n), processLeak)
}

// envAssignment: write, destructuring or alias by assignment; also marks `x.env = process.env`.
func (c *collector) envAssignment(n *sitter.Node) bool {
	left, right := field(n, "left"), field(n, "right")
	// `options.env = process.env` passes nothing on yet: the property can be read elsewhere
	// (`this.env.PORT`), so the object is a site there, read like any other use.
	if member := asMember(left); member != nil && left.Kind() != "parenthesized_expression" {
		if !c.isEnvObject(object(member)) {
			return false
		}
		if member.Kind() == "subscript_expression" {
			c.visit(field(member, "index"), 0)
		}
		c.visit(right, 0)
		return true
	}
	if !c.isEnvObject(right) {
		return false
	}
	switch left.Kind() {
	case "object_pattern":
		c.envTarget(right, left)
	case "identifier":
		c.envAliases[c.nodeText(left)] = true
	default:
		c.envWhole(left)
	}
	return true
}

// envTarget: `({ A, B: b } = process.env)`.
func (c *collector) envTarget(obj, target *sitter.Node) {
	for _, p := range c.patternProps(target) {
		switch {
		case p.isRest:
			c.envWhole(p.node)
		case p.hasKey:
			c.envRead(obj, p.key, p.node, "")
			if p.node.Kind() == "pair_pattern" && p.value != nil && p.value.Kind() == "assignment_pattern" {
				c.visit(field(p.value, "right"), 0)
			}
		default:
			c.unresolved(obligations.Env, p.node, computedName)
		}
	}
}

// markChildProcessEnv marks the environment passed to a launched process: `spawn(cmd, { env:
// process.env })` and the other launchers (isLauncher); the object leaves there without the app
// reading it.
func (c *collector) markChildProcessEnv(n *sitter.Node) {
	if !c.isLauncher(callee(n)) {
		return
	}
	c.markEnvOptions(args(n))
}

// markWorkerEnv: `new Worker(file, { env: process.env })` of `worker_threads` (or the global
// `Worker`).
func (c *collector) markWorkerEnv(n *sitter.Node) {
	f := field(n, "constructor")
	worker := false
	if name, ok := c.ident(f); ok {
		if pkg, imported, ok := c.imports.localOf(name); ok {
			worker = pkg == "worker_threads" && imported == "Worker"
		} else {
			worker = name == "Worker" && !c.bindings.isAmbiguous(name)
		}
	} else if m := asMember(f); m != nil {
		name, _ := c.memberName(m)
		worker = name == "Worker" && c.isModule(object(m), "worker_threads")
	}
	if worker {
		c.markEnvOptions(args(n))
	}
}

// isLauncher: a function that launches a process: imported from `child_process` under a name of
// childProcessLaunchers (`spawn`, `cp.spawn`, `require("child_process").spawn`), or imported from
// a package of launcherPackages (`execa`, `execa.sync`).
func (c *collector) isLauncher(f *sitter.Node) bool {
	f = inner(f)
	if f == nil {
		return false
	}
	if name, ok := c.ident(f); ok {
		pkg, imported, found := c.imports.localOf(name)
		switch {
		case !found:
			return false
		case pkg == "child_process":
			return imported != "" && containsStr(childProcessLaunchers, imported)
		}
		return containsStr(launcherPackages, pkg)
	}
	m := asMember(f)
	if m == nil {
		return false
	}
	obj := object(m)
	name, _ := c.memberName(m)
	if containsStr(childProcessLaunchers, name) && c.isModule(obj, "child_process") {
		return true
	}
	for _, p := range launcherPackages {
		if c.isModule(obj, p) {
			return true
		}
	}
	return false
}

// isModule: `expr` is the whole `pkg` module: a default or namespace import, or `require(pkg)`
// written in place.
func (c *collector) isModule(n *sitter.Node, pkg string) bool {
	if name, ok := c.ident(n); ok {
		p, imported, found := c.imports.localOf(name)
		return !c.bindings.isAmbiguous(name) && found && p == pkg && imported == ""
	}
	spec, ok := c.requireCall(n)
	return ok && packageOf(spec) == pkg
}

// markEnvOptions: `{ env: process.env }` or `{ env: { ...process.env, X } }` among the arguments.
func (c *collector) markEnvOptions(arguments []*sitter.Node) {
	for _, a := range arguments {
		if env := c.prop(objectOf(a), "env"); env != nil {
			c.markForwarded(env, 0)
		}
	}
}

// markForwarded marks `expr` if it is the environment, or an object that spreads it: `{
// ...process.env, X }`.
func (c *collector) markForwarded(n *sitter.Node, depth int) {
	if depth > maxDepth {
		return
	}
	in := inner(n)
	if in == nil {
		return
	}
	if c.isEnvObject(in) {
		c.forwarded[in.Id()] = true
	}
	if in.Kind() == "object" {
		for _, p := range children(in) {
			if p.Kind() == "spread_element" {
				c.markForwarded(firstNamed(p), depth+1)
			}
		}
	}
}

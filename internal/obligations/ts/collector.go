package ts

import (
	"fmt"
	"sort"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Surface detector for TypeScript/JavaScript: commands, flags, routes and environment variables,
// read from the syntax tree (never from the text: strings and comments do not count). The reference
// is `src/obligations/ts.rs` and the files under `ts/`.
//
// The detector fails on the safe side: a site that is seen but cannot be enumerated (computed
// name, options object passed as a variable, `process.argv` read by hand, raw HTTP server...) is
// listed in Surface.Unresolved with its reason, never ignored.
//
// It is one registered detector, `ts-surface`, over one visit with shared state (the reference's
// Collector): the argument parsers, the routes and the environment read each other's bindings. The
// concerns are split by file, each holding its own state struct embedded in the collector:
//
//	env.go       process.env, Bun.env, import.meta.env, Deno.env      (envState)
//	cli.go       commander, yargs, util.parseArgs, process.argv       (cliState)
//	routes.go    express, fastify, koa, hono... route registration    (routeState)
//	mounts.go    mounted routers and their prefixes, emitted at the end (mountState)
//	manual.go    file-based routes, a request path compared by hand   (manualState)
//	leaks.go     process or the parser handed on, exported or taken apart
//	parsed.go    what the parsed arguments are read for
//	strings.go   shell commands and evaluated strings that hold surface
//	packages.go  packages no detector knows

type surfaceDetector struct{}

func (surfaceDetector) Name() string    { return "ts-surface" }
func (surfaceDetector) Lang() core.Lang { return core.LangTS }
func (surfaceDetector) Families() []obligations.Family {
	return []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env}
}

func init() { obligations.RegisterDetector(surfaceDetector{}) }

func (surfaceDetector) Detect(f *obligations.File) obligations.Surface {
	tree, err := f.Tree()
	if err != nil {
		return obligations.Surface{}
	}
	return detect(f.Path, f.Source, tree)
}

// The argument-parsing packages that no detector reads.
var unsupportedParsers = []string{"minimist", "meow", "cac", "arg", "command-line-args", "oclif", "@oclif/core", "clipanion", "citty", "sade", "mri", "caporal", "@caporal/core", "yargs-parser", "optionator", "nopt", "getopts"}

// The server frameworks whose routes are read (package names).
var frameworks = []string{"express", "koa-router", "@koa/router", "fastify", "hono", "@tinyhttp/app", "restify", "polka", "itty-router", "@hapi/hapi"}

// The HTTP modules of Node: their `createServer` calls are raw servers.
var httpModules = []string{"http", "https", "http2"}

// The environment configuration libraries that no detector reads: the names they read are not
// visible. `dotenv` is not one of them: its reads go through `process.env`.
var envLibraries = []string{"env-var", "envalid", "convict", "config", "nconf", "@nestjs/config", "@t3-oss/env-core", "@t3-oss/env-nextjs", "znv", "dotenv-safe", "dotenv-flow"}

// The server frameworks whose routes no detector reads (exact packages). Next, Remix, SvelteKit and
// Nuxt are not here: their routes are files, read by fileConvention.
var otherServers = []string{"@nestjs/common", "@nestjs/core", "h3", "nitropack", "@trpc/server", "@apollo/server", "graphql-yoga", "type-graphql", "socket.io", "ws", "elysia", "moleculer"}

// The package prefixes of the same family (`@remix-run/node`, `apollo-server-express`...).
var otherServerPrefixes = []string{"apollo-server", "@elysiajs/", "@adonisjs/"}

// The commander packages.
var commanderPackages = []string{"commander", "@commander-js/extra-typings"}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func hasPrefixIn(prefixes []string, s string) bool {
	for _, p := range prefixes {
		if len(s) >= len(p) && s[:len(p)] == p {
			return true
		}
	}
	return false
}

// libs says what the imports of the file say about the libraries in play.
type libs struct {
	commander, yargs, util bool
	// frameworks are the packages of the server frameworks that are imported.
	frameworks []string
}

func (l libs) hasFramework(name string) bool { return containsStr(l.frameworks, name) }

// collector is the visitor: a single pass, with the state of aliases and scopes in the fields.
type collector struct {
	src     []byte
	path    string
	imports *importSet
	libs    libs
	out     obligations.Surface
	// bindings: the number of bindings of each name: beyond one, its origin is not proven.
	bindings *bindings
	// constants: the text constants, the functions and the routing methods detached from the file.
	constants *constantSet
	// reportedLibs: the libraries without a detector already reported (once each).
	reportedLibs map[string]bool
	recognised   map[obligations.Recognised]bool

	cliState
	routeState
	mountState
	envState
	manualState
}

func detect(path string, src []byte, tree *syntax.Tree) obligations.Surface {
	c := &collector{src: src, path: path, reportedLibs: map[string]bool{}, recognised: map[obligations.Recognised]bool{}}
	root := tree.Root()
	c.imports = c.readImports(root)
	for _, p := range frameworks {
		if c.imports.has(p) {
			c.libs.frameworks = append(c.libs.frameworks, p)
		}
	}
	c.libs.commander = c.imports.has(commanderPackages...)
	c.libs.yargs = c.imports.has("yargs")
	c.libs.util = c.imports.has("util")
	c.initCli(root)
	c.initRoutes()
	c.initMounts()
	c.initEnv()
	c.initManual()
	c.bindings = c.readBindings(root)
	c.constants = c.readConstants(root)
	c.seedEnvAliases(root)
	if convention := c.fileConvention(); convention != "" {
		c.unresolvedAt(obligations.Route, 1, fmt.Sprintf("file-based route (%s)", convention))
	}
	c.visit(root, 0)
	c.findLeaks(root)
	c.findParsed(root)
	c.findStrings(root)
	return c.finish()
}

// add records a found item.
func (c *collector) add(family obligations.Family, name string, n *sitter.Node, scope, detail string) {
	if family == obligations.Env {
		c.recognise(obligations.Env, "process.env")
	}
	c.out.Found = append(c.out.Found, obligations.Found{Family: family, Name: name, Line: line(n), Scope: scope, Detail: detail})
}

func (c *collector) unresolved(family obligations.Family, n *sitter.Node, reason string) {
	c.unresolvedAt(family, line(n), reason)
}

func (c *collector) unresolvedAt(family obligations.Family, ln int, reason string) {
	c.out.Unresolved = append(c.out.Unresolved, obligations.UnresolvedInFile{Family: family, Line: ln, Reason: reason})
}

func (c *collector) recognise(family obligations.Family, library string) {
	c.recognised[obligations.Recognised{Family: family, Name: library}] = true
}

// noteUse: an imported name is used (not only imported): the parser is in use, even without
// declaring anything, and a library without a detector is an unenumerated site.
func (c *collector) noteUse(name string, n *sitter.Node) {
	pkg, ok := c.imports.packageFor(name)
	if !ok {
		return
	}
	c.libraryUsed(pkg, line(n))
}

// libraryUsed is the effect of using a library, whatever way it is reached.
func (c *collector) libraryUsed(pkg string, ln int) {
	switch {
	case containsStr(commanderPackages, pkg):
		c.recogniseCli("commander")
	case pkg == "yargs":
		c.recogniseCli("yargs")
	case containsStr(envLibraries, pkg):
		if !c.reportedLibs[pkg] {
			c.reportedLibs[pkg] = true
			c.unresolvedAt(obligations.Env, ln, fmt.Sprintf("environment is read through %s, which has no detector", pkg))
		}
	case containsStr(otherServers, pkg) || hasPrefixIn(otherServerPrefixes, pkg):
		if !c.reportedLibs[pkg] {
			c.reportedLibs[pkg] = true
			c.unresolvedAt(obligations.Route, ln, fmt.Sprintf("routes are declared by %s, which has no detector", pkg))
		}
	}
}

// recogniseCli: an argument parser is used: commands and flags are both covered.
func (c *collector) recogniseCli(library string) {
	c.recognise(obligations.Command, library)
	c.recognise(obligations.Flag, library)
}

// finish reports the sites that can only be judged once the whole file is read.
func (c *collector) finish() obligations.Surface {
	c.emitRoutes()
	c.attachAliases()
	c.reportUnsupportedParsers()
	c.reportRawArguments()
	c.reportUnknownPackages()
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

// skipKinds are the nodes the visit does not enter: type positions and export lists do not "use"
// a parser (an import that only serves to type proves nothing).
var skipKinds = map[string]bool{
	"type_annotation": true, "interface_declaration": true, "type_alias_declaration": true,
	"export_specifier": true, "implements_clause": true, "type_query": true,
}

// isReference reports whether an identifier node is a use of a name (oxc's IdentifierReference), not
// a place that declares one.
func isReference(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return true
	}
	switch p.Kind() {
	case "variable_declarator":
		return !sameNode(field(p, "name"), n)
	case "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "class_declaration", "abstract_class_declaration", "class":
		return !sameNode(field(p, "name"), n)
	case "formal_parameters", "required_parameter", "optional_parameter", "rest_pattern", "array_pattern", "object_pattern", "import_clause", "namespace_import", "import_require_clause", "catch_clause", "labeled_statement":
		return false
	case "arrow_function":
		return !sameNode(field(p, "parameter"), n)
	case "assignment_pattern", "object_assignment_pattern":
		return !sameNode(field(p, "left"), n)
	case "pair_pattern":
		return !sameNode(field(p, "value"), n)
	case "import_specifier":
		return false
	}
	return true
}

// visit is the single pass. Each handler answers whether it dealt with the node's children.
func (c *collector) visit(n *sitter.Node, depth int) {
	if n == nil || depth > maxDepth*4 {
		return
	}
	kind := n.Kind()
	if skipKinds[kind] {
		return
	}
	switch kind {
	case "call_expression":
		if c.denoEnvCall(n) || c.honoEnvCall(n) {
			return
		}
		c.markChildProcessEnv(n)
		c.markParserArgs(n)
		c.requireUse(n)
		c.manualCall(n)
		if c.yargsCommand(n) {
			return
		}
		c.visitChildren(n, depth)
		c.inspectCall(n)
		c.mountNodeCall(n)
		return
	case "new_expression":
		c.markWorkerEnv(n)
		c.visitChildren(n, depth)
		c.inspectNew(n)
		c.mountNodeNew(n)
		return
	case "member_expression":
		if c.staticMember(n) {
			return
		}
	case "subscript_expression":
		if c.computedMember(n) {
			return
		}
	case "identifier":
		if isReference(n) {
			c.envAliasUse(n)
			c.noteUse(c.nodeText(n), n)
			c.argvNameUse(n)
		}
	case "type_identifier", "generic_type":
		// An environment or server library without a detector: a type (`ConfigService`) is
		// enough to prove use.
		if kind == "type_identifier" {
			name := c.nodeText(n)
			if pkg, ok := c.imports.packageFor(name); ok && (containsStr(envLibraries, pkg) || containsStr(otherServers, pkg)) {
				c.noteUse(name, n)
			}
		}
	case "variable_declarator":
		if c.envDeclarator(n) {
			return
		}
		c.argvDeclarator(n)
		c.processDeclarator(n)
		c.visitChildren(n, depth)
		c.trackDeclarator(n)
		c.mountVar(n)
		c.manualDeclarator(n)
		return
	case "assignment_expression":
		c.trackOriginAssignment(n)
		c.mountAssignment(n)
		c.trackParserAssignment(n)
		if c.envAssignment(n) {
			return
		}
	case "switch_statement":
		c.manualSwitch(n)
	case "binary_expression":
		c.manualBinary(n)
		if c.envInOperator(n) {
			return
		}
	case "unary_expression":
		if c.envDelete(n) {
			return
		}
	}
	c.visitChildren(n, depth)
}

func (c *collector) visitChildren(n *sitter.Node, depth int) {
	for _, ch := range syntax.NamedChildren(n) {
		c.visit(ch, depth+1)
	}
}

// inspectCall: the handlers of a call that run after its children.
func (c *collector) inspectCall(n *sitter.Node) {
	c.cliCall(n)
	c.routeCall(n)
	c.serverCall(n)
}

// inspectNew: the handlers of a `new` that run after its children.
func (c *collector) inspectNew(n *sitter.Node) {
	c.routerOptionsNew(n)
	c.detachedCommand(n)
}

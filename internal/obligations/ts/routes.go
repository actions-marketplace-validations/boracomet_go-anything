package ts

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Routes: express, fastify, koa, hono, tinyhttp, restify, polka, itty-router, hapi, and raw
// servers (`http.createServer`, `Bun.serve`, `Deno.serve`), which cannot be enumerated. The
// reference is `ts/routes.rs`.
//
// Routes are read only in a file that imports one of these frameworks, except an HTTP verb on an
// object of unknown origin. A call `x.get("/path", handler)` is a route: a literal first argument
// starting with `/` or `*` and at least one more argument, which rules out `map.get("/x")` and an
// HTTP client. A route is not listed when it is read: it is queued with the object it was called
// on, and listed by emitRoutes (mounts.go) once the mounts of the file are known.

const (
	rtNotLiteralPath = "route path is not a string literal"
	rtRawServer      = "requests are handled by a raw http server; routes cannot be enumerated"
)

// rtOriginKind is where an object comes from, on which `x.get("/path", h)` is called.
type rtOriginKind int

const (
	// rtFramework: an object of a server framework (`express()`, `new Hono()`, `Router()`...).
	rtFramework rtOriginKind = iota
	// rtExternal: an object of an external package that is not a known server framework (HTTP
	// client, cache...): never a route, but a call shaped like a route on it is a site.
	rtExternal
	// rtOther: an object known not to be from the framework (`new Map()`, a literal...).
	rtOther
	// rtUnknown: parameter, import of a local file, property `this.x`...
	rtUnknown
)

type rtOrigin struct {
	kind rtOriginKind
	pkg  string // the package of an rtExternal
}

var (
	rtFrameworkOrigin = rtOrigin{kind: rtFramework}
	rtOtherOrigin     = rtOrigin{kind: rtOther}
	rtUnknownOrigin   = rtOrigin{kind: rtUnknown}
)

// rtReceiverKind is what a call `x.verb(path, ...)` is, given the origin of `x`.
type rtReceiverKind int

const (
	rtRecvRoute rtReceiverKind = iota
	rtRecvNotRoute
	// rtRecvSite: not an obligation: a site if the call is shaped like a route. external: the
	// object comes from a named package, which the registry classifies elsewhere; otherwise its
	// origin is unknown.
	rtRecvSite
)

type rtReceiver struct {
	kind     rtReceiverKind
	reason   string
	external bool
}

// rtGlobalClasses are the native classes: constructing one proves the object is not a framework
// object.
var rtGlobalClasses = map[string]bool{
	"Map": true, "Set": true, "WeakMap": true, "WeakSet": true, "Array": true, "Object": true,
	"Headers": true, "URLSearchParams": true, "FormData": true, "Request": true, "Response": true,
	"Promise": true, "Date": true, "URL": true, "Error": true,
}

// rtCommonVerbs are the methods that every framework the detector reads declares (express,
// koa-router, fastify, hono, tinyhttp, restify, polka, itty-router): on an object of unknown
// origin, they are routes.
var rtCommonVerbs = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT", "patch": "PATCH", "delete": "DELETE", "del": "DELETE",
	"head": "HEAD", "options": "OPTIONS", "all": "ALL",
}

// rtOtherVerbs are the other routing methods. Express, koa-router and tinyhttp define one per entry
// of Node's `http.METHODS`, in lowercase; tinyhttp adds `pri`, hono `query`, polka `connect` and
// `trace`, restify writes `opts` for OPTIONS. These names are used elsewhere too (`fs.copy`,
// `lock`, `search`): they make a route only on a framework object, and a site on an object of
// unknown origin.
var rtOtherVerbs = map[string]string{
	"opts": "OPTIONS", "acl": "ACL", "bind": "BIND", "checkout": "CHECKOUT", "connect": "CONNECT",
	"copy": "COPY", "link": "LINK", "lock": "LOCK", "m-search": "M-SEARCH", "merge": "MERGE",
	"mkactivity": "MKACTIVITY", "mkcalendar": "MKCALENDAR", "mkcol": "MKCOL", "move": "MOVE",
	"notify": "NOTIFY", "pri": "PRI", "propfind": "PROPFIND", "proppatch": "PROPPATCH",
	"purge": "PURGE", "query": "QUERY", "rebind": "REBIND", "report": "REPORT", "search": "SEARCH",
	"source": "SOURCE", "subscribe": "SUBSCRIBE", "trace": "TRACE", "unbind": "UNBIND",
	"unlink": "UNLINK", "unlock": "UNLOCK", "unsubscribe": "UNSUBSCRIBE",
}

// rtNotRouteMethods are the methods of a framework object that take a path without declaring a
// route (`app.listen("/tmp/app.sock", f)`, hono's `app.request("/x", init)`, fastify's `inject`).
var rtNotRouteMethods = map[string]bool{
	"listen": true, "set": true, "engine": true, "render": true, "request": true, "inject": true,
	"fetch": true, "url": true,
}

// rtHTTPVerb is the HTTP method for a call's method name (`get` → `GET`, `del` → `DELETE`), and
// whether it is common to all the frameworks the detector reads.
func rtHTTPVerb(name string) (verb string, common, ok bool) {
	if v, found := rtCommonVerbs[name]; found {
		return v, true, true
	}
	if v, found := rtOtherVerbs[name]; found {
		return v, false, true
	}
	return "", false, false
}

func rtIsRoutePath(path string) bool {
	return strings.HasPrefix(path, "/") || strings.HasPrefix(path, "*")
}

// prefixReason is the reason of the site a mount prefix leaves; prefix nil when it is not a
// literal.
func prefixReason(prefix *string) string {
	if prefix != nil {
		return fmt.Sprintf("routes are mounted under a prefix \"%s\"; listed paths under it are relative", *prefix)
	}
	return "routes are mounted under a prefix that is not a string literal; listed paths under it are relative"
}

// rtPrefixKind is what the first argument of `use(x, ...)` is.
type rtPrefixKind int

const (
	// rtPrefixNone: not a prefix: a function, a router, a middleware from a package, `"/"`.
	rtPrefixNone rtPrefixKind = iota
	// rtPrefixPaths: literal paths (an array gives several).
	rtPrefixPaths
	// rtPrefixComputed: may be a path that is not read.
	rtPrefixComputed
)

type rtPrefix struct {
	kind  rtPrefixKind
	paths []string
}

func rtPrefixOfText(text string) rtPrefix {
	// `use("/", r)` prefixes nothing; `use("name", r)` is not a path.
	if strings.HasPrefix(text, "/") && text != "/" {
		return rtPrefix{kind: rtPrefixPaths, paths: []string{text}}
	}
	return rtPrefix{kind: rtPrefixNone}
}

// rtChainable are the methods that return the object they are called on (or, for koa-router's
// `routes()`, what mounts it): the foot of a chain for mounts.
var rtChainable = map[string]bool{"route": true, "use": true, "register": true, "on": true, "routes": true, "middleware": true, "prefix": true}

// rtArg is the argument as an expression; nil for a spread.
func rtArg(a *sitter.Node) *sitter.Node {
	if a == nil || a.Kind() == "spread_element" {
		return nil
	}
	return a
}

func (c *collector) argText(a *sitter.Node) (string, bool) {
	e := rtArg(a)
	if e == nil {
		return "", false
	}
	return c.text(e)
}

// rtProp is the value of the property `name` of an object literal: a pair, a shorthand, or a
// method (`{ handler() {} }`, `{ get handler() {} }`), under a name written out in full.
func (c *collector) rtProp(obj *sitter.Node, name string) *sitter.Node {
	if obj == nil || obj.Kind() != "object" {
		return nil
	}
	for _, p := range children(obj) {
		switch p.Kind() {
		case "pair":
			if k, ok := c.rtPropKey(field(p, "key")); ok && k == name {
				return field(p, "value")
			}
		case "method_definition":
			if k, ok := c.rtPropKey(field(p, "name")); ok && k == name {
				return p
			}
		case "shorthand_property_identifier":
			if syntax.Text(p, c.src) == name {
				return p
			}
		}
	}
	return nil
}

// rtPropKey is a property key with its name known: also `["x"]`.
func (c *collector) rtPropKey(key *sitter.Node) (string, bool) {
	if key == nil {
		return "", false
	}
	if key.Kind() == "computed_property_name" {
		if in := firstNamed(key); in != nil {
			return c.text(in)
		}
		return "", false
	}
	return c.keyName(key)
}

func rtHasSpread(obj *sitter.Node) bool {
	for _, p := range children(obj) {
		if p.Kind() == "spread_element" {
			return true
		}
	}
	return false
}

// rtRoot is the foot of a chain of calls and accesses: `this` in
// `this.program.command("x")` (`root_expr` of cli.rs).
func rtRoot(n *sitter.Node) *sitter.Node {
	current := inner(n)
	for i := 0; i < maxDepth && current != nil; i++ {
		var next *sitter.Node
		if call := asCall(current); call != nil {
			next = receiver(call)
		} else if m := asMember(current); m != nil {
			next = object(m)
		}
		if next == nil {
			break
		}
		current = inner(next)
	}
	return current
}

// routeState is the state of the routes concern: what each variable is.
type routeState struct {
	routeOrigins map[string]rtOrigin
}

func (c *collector) initRoutes() { c.routeOrigins = map[string]rtOrigin{} }

// chainRouteArg is the path argument of `app.route(path)` when init is such a call (possibly a
// chain of verbs after it); nil otherwise.
func (c *collector) chainRouteArg(init *sitter.Node) *sitter.Node {
	current := init
	for i := 0; i < maxDepth; i++ {
		call := asCall(current)
		if call == nil {
			return nil
		}
		name, ok := c.method(call)
		if !ok {
			return nil
		}
		if name == "route" && len(args(call)) == 1 {
			return args(call)[0]
		}
		if _, _, isVerb := rtHTTPVerb(name); isVerb {
			current = receiver(call)
			if current == nil {
				return nil
			}
			continue
		}
		return nil
	}
	return nil
}

// chainFootName is the foot of a chain of verbs: `doc` in `doc.get(h).post(h)`.
func (c *collector) chainFootName(recv *sitter.Node) (string, bool) {
	current := recv
	for i := 0; i < maxDepth; i++ {
		if name, ok := c.ident(current); ok {
			return name, true
		}
		call := asCall(current)
		if call == nil {
			return "", false
		}
		m, ok := c.method(call)
		if !ok {
			return "", false
		}
		if _, _, isVerb := rtHTTPVerb(m); !isVerb {
			return "", false
		}
		current = receiver(call)
		if current == nil {
			return "", false
		}
	}
	return "", false
}

// foundRoute is a route that was read; it is listed only at the end (emitRoutes), once the mounts
// of the file are known.
func (c *collector) foundRoute(verb, path string, at *sitter.Node, handler string) {
	cur := c.mountCurrent
	if !cur.set {
		cur = rtCurrent{foot: rtFoot{kind: rtFootUnknown}}
	}
	c.pendingRoutes = append(c.pendingRoutes, rtPending{verb: verb, path: path, line: line(at), handler: handler, foot: cur.foot, unknown: cur.unknown})
	for _, name := range c.libs.frameworks {
		c.recognise(obligations.Route, name)
	}
}

// origin is the origin of the object an expression stands for.
func (c *collector) origin(expr *sitter.Node, depth int) rtOrigin {
	if depth > maxDepth || expr == nil {
		return rtUnknownOrigin
	}
	in := inner(expr)
	switch in.Kind() {
	case "identifier":
		return c.nameOrigin(c.nodeText(in))
	case "new_expression":
		return c.calleeOrigin(field(in, "constructor"), depth+1)
	case "string", "number", "true", "false", "null", "regex", "template_string", "array", "object",
		"arrow_function", "function_expression", "function", "generator_function":
		return rtOtherOrigin
	}
	call := asCall(in)
	if call == nil {
		return rtUnknownOrigin
	}
	if spec, ok := c.requireCall(call); ok {
		return rtPackageOrigin(spec)
	}
	// A method called on an object returns an object of the same origin.
	if recv := receiver(call); recv != nil {
		return c.origin(recv, depth+1)
	}
	return c.calleeOrigin(callee(call), depth+1)
}

// calleeOrigin is the origin of what `callee(...)` or `new callee(...)` returns.
func (c *collector) calleeOrigin(callee *sitter.Node, depth int) rtOrigin {
	if callee == nil {
		return rtUnknownOrigin
	}
	if name, ok := c.ident(callee); ok {
		o := c.nameOrigin(name)
		if o == rtUnknownOrigin && rtGlobalClasses[name] {
			return rtOtherOrigin
		}
		return o
	}
	if m := asMember(callee); m != nil {
		return c.origin(object(m), depth+1)
	}
	return c.origin(callee, depth+1)
}

// nameOrigin: a variable declared here, otherwise an import, otherwise nothing known.
func (c *collector) nameOrigin(name string) rtOrigin {
	// Bound several times (two declarations, a parameter of the same name...): without scopes, it
	// is not known which one is at play.
	if c.bindings.isAmbiguous(name) {
		return rtUnknownOrigin
	}
	if o, ok := c.routeOrigins[name]; ok {
		return o
	}
	if pkg, ok := c.imports.packageFor(name); ok {
		return rtPackageOrigin(pkg)
	}
	return rtUnknownOrigin
}

// externalImport is the first external package (neither a module of the project nor a Node
// module) that the file imports.
func (c *collector) externalImport() (string, bool) {
	for _, i := range c.imports.list {
		if !isRelativePackage(i.pkg) && !routesNodeBuiltins[i.pkg] {
			return i.pkg, true
		}
	}
	return "", false
}

// trackOrigin: `const app = express()` remembers where the variable comes from. It is the
// reference's `track_origin`, called from cli.rs `track_declarator`; mountVar calls it too (it
// does the same each time), so the routes do not wait on the cli concern.
func (c *collector) trackOrigin(n *sitter.Node) {
	name := field(n, "name")
	init := field(n, "value")
	if name == nil || name.Kind() != "identifier" || init == nil {
		return
	}
	if call := asCall(init); call != nil {
		if _, ok := c.requireCall(call); ok {
			return
		}
	}
	c.routeOrigins[c.nodeText(name)] = c.origin(init, 0)
}

// trackOriginAssignment: `app = express()`.
func (c *collector) trackOriginAssignment(n *sitter.Node) {
	left := field(n, "left")
	if left == nil || left.Kind() != "identifier" {
		return
	}
	o := c.origin(field(n, "right"), 0)
	name := c.nodeText(left)
	// A reassignment to another origin makes the origin unknown.
	if old, ok := c.routeOrigins[name]; ok && old != o {
		o = rtUnknownOrigin
	}
	c.routeOrigins[name] = o
}

// routeReceiver: is a call `x.verb(path, ...)` a route, given the origin of `x`? A framework
// object, yes. An object of another origin, no: `other` is proven (`new Map()`, a literal, a
// function), never assumed. An object of another package is not one but a site; of unknown
// origin, a route or a site (unknownReceiver), unless nothing after the path is anything but an
// object literal (`client.post("/x", { a })`).
func (c *collector) routeReceiver(call *sitter.Node) rtReceiver {
	o := rtUnknownOrigin
	if r := receiver(call); r != nil {
		o = c.origin(r, 0)
	}
	switch o.kind {
	case rtFramework:
		return rtReceiver{kind: rtRecvRoute}
	case rtOther:
		return rtReceiver{kind: rtRecvNotRoute}
	case rtExternal:
		return rtReceiver{kind: rtRecvSite, reason: fmt.Sprintf("route-shaped call on an object from %s, which is not a known server framework", o.pkg), external: true}
	}
	if c.onlyObjectsAfterPath(call) || c.onlyLiteralsAfterPath(call) {
		return rtReceiver{kind: rtRecvNotRoute}
	}
	return c.unknownReceiver(call)
}

// unknownReceiver: an object of unknown origin stays a route, except in a file that imports no
// framework but another package, and whose object does not come from a module of the project:
// the object (a parameter) may come from that package, so the call is a site.
func (c *collector) unknownReceiver(call *sitter.Node) rtReceiver {
	if len(c.libs.frameworks) > 0 {
		return rtReceiver{kind: rtRecvRoute}
	}
	fromProject := false
	if r := receiver(call); r != nil {
		if name, ok := c.ident(rtRoot(r)); ok {
			fromProject = c.imports.isRelative(name)
		}
	}
	if pkg, ok := c.externalImport(); ok && !fromProject {
		return rtReceiver{kind: rtRecvSite, reason: fmt.Sprintf("route-shaped call on an object of unknown origin, in a file that imports %s and no server framework", pkg)}
	}
	return rtReceiver{kind: rtRecvRoute}
}

func (c *collector) routeCall(n *sitter.Node) {
	recv := receiver(n)
	if recv != nil {
		c.mountCurrent = rtCurrent{set: true, foot: c.foot(recv), unknown: c.origin(recv, 0) == rtUnknownOrigin}
	} else {
		c.mountCurrent = rtCurrent{set: true, foot: rtFoot{kind: rtFootUnknown}}
	}
	// Before the verbs: `bind` is also the HTTP method BIND, but `app.get.bind(app)` is the
	// indirect call of a routing method, not a BIND route.
	if c.indirectCall(n) {
		return
	}
	name, hasName := c.method(n)
	// An HTTP verb is read everywhere: a router imported from another file does not need this
	// one to import a framework.
	if hasName {
		if verb, common, ok := rtHTTPVerb(name); ok {
			c.verbCall(n, verb, common)
			return
		}
	}
	if c.detachedCall(n) || c.staticFiles(n) {
		return
	}
	c.computedVerbCall(n)
	if len(c.libs.frameworks) == 0 {
		// `router.use("/api", sub)` on a router received from elsewhere: the prefix counts
		// outside a framework file too. The other forms (`route`, `register`, `on`, `basePath`)
		// are read only under their framework: outside it, they are not routes (`i18n.use(x)`,
		// `emitter.on("e", f)`).
		var o *rtOrigin
		if recv != nil {
			v := c.origin(recv, 0)
			o = &v
		}
		isUnknown := o != nil && (o.kind == rtUnknown || o.kind == rtFramework)
		if isUnknown && hasName && name == "use" {
			c.mountUse(n, o.kind == rtFramework)
		} else if o != nil && o.kind == rtFramework && hasName {
			c.otherFrameworkMethod(n, name)
		}
		return
	}
	if !hasName {
		if fn, ok := c.ident(callee(n)); ok && (fn == "Router" || fn == "AutoRouter") {
			k, r := c.createdBy(callee(n))
			koa := k == rtKitKoa && r == rtRoleRouter
			c.routerOptions(rtFirstArg(n), n, koa)
		}
		return
	}
	switch name {
	case "route":
		c.routeRegistration(n)
	case "use":
		// A prefix that is not a literal is looked for only on an object that may be from the
		// framework (`passport.use(name, strategy)` has none).
		loose := true
		if recv != nil {
			k := c.origin(recv, 0).kind
			loose = k == rtUnknown || k == rtFramework
		}
		c.mountUse(n, loose)
	case "register":
		c.fastifyRegister(n)
	case "basePath":
		if c.libs.hasFramework("hono") {
			c.basePath(n)
		} else {
			var p *string
			if t, ok := c.argText(rtFirstArg(n)); ok {
				p = &t
			}
			c.unresolved(obligations.Route, methodNode(n), prefixReason(p))
		}
	case "prefix":
		if c.isKoaRouter() {
			c.koaPrefix(n)
		} else {
			c.otherFrameworkMethod(n, name)
		}
	case "on":
		if c.libs.hasFramework("hono") {
			c.honoOn(n)
		} else {
			c.otherFrameworkMethod(n, name)
		}
	case "redirect":
		if c.isKoaRouter() {
			c.koaRedirect(n)
		} else {
			c.otherFrameworkMethod(n, name)
		}
	case "mount":
		if c.libs.hasFramework("hono") {
			c.honoMount(n)
		} else {
			c.otherFrameworkMethod(n, name)
		}
	default:
		c.otherFrameworkMethod(n, name)
	}
}

func rtFirstArg(call *sitter.Node) *sitter.Node {
	if a := args(call); len(a) > 0 {
		return a[0]
	}
	return nil
}

func (c *collector) isKoaRouter() bool {
	return c.libs.hasFramework("@koa/router") || c.libs.hasFramework("koa-router")
}

// frameworkReceiver: does the object the method is called on come from a framework (or, in a
// framework file, from an unknown origin)?
func (c *collector) frameworkReceiver(call *sitter.Node) bool {
	o := rtUnknownOrigin
	if r := receiver(call); r != nil {
		o = c.origin(r, 0)
	}
	switch o.kind {
	case rtFramework:
		return true
	case rtUnknown:
		return len(c.libs.frameworks) > 0
	}
	return false
}

func (c *collector) receiverIsFramework(call *sitter.Node) bool {
	r := receiver(call)
	return r != nil && c.origin(r, 0) == rtFrameworkOrigin
}

// otherFrameworkMethod: another method of a framework object, called with a path and a handler:
// the detector does not know what it declares (itty-router makes a route of any method name, a
// plugin can add some).
func (c *collector) otherFrameworkMethod(call *sitter.Node, name string) {
	a := args(call)
	if rtNotRouteMethods[name] || len(a) < 2 || c.onlyObjectsAfterPath(call) || !c.receiverIsFramework(call) {
		return
	}
	if p, ok := c.argText(a[0]); ok && rtIsRoutePath(p) {
		c.unresolved(obligations.Route, methodNode(call), fmt.Sprintf("route-shaped call to .%s() on a server framework object, a method the detector does not read", name))
	}
}

// koaRedirect: koa-router `router.redirect("/old", "/new")` declares `ALL /old` (`this.all(source,
// ...)` in `@koa/router`); a source that does not start with `/` is a route name.
func (c *collector) koaRedirect(call *sitter.Node) {
	a := args(call)
	isFramework := c.receiverIsFramework(call)
	secondIsText := false
	var second string
	if len(a) > 1 {
		second, secondIsText = c.argText(a[1])
	}
	// koa's `ctx.redirect("/login")` has only one argument.
	if !isFramework && !(secondIsText && len(a) >= 2) {
		return
	}
	var source string
	var ok bool
	if len(a) > 0 {
		source, ok = c.argText(a[0])
	}
	switch {
	case ok && rtIsRoutePath(source):
		detail := ""
		if secondIsText {
			detail = "redirect to " + second
		}
		c.foundRoute("ALL", source, methodNode(call), detail)
	case ok:
		c.unresolved(obligations.Route, methodNode(call), "redirect source is a route name, so its path cannot be listed")
	default:
		c.unresolved(obligations.Route, methodNode(call), rtNotLiteralPath)
	}
}

// honoMount: hono `app.mount("/legacy", handler)`: another application serves everything under
// the path.
func (c *collector) honoMount(call *sitter.Node) {
	a := args(call)
	if !c.frameworkReceiver(call) || len(a) < 2 {
		return
	}
	var reason string
	if path, ok := c.argText(a[0]); ok {
		reason = fmt.Sprintf("requests under \"%s\" are handled by a mounted application, whose routes cannot be enumerated", path)
	} else {
		reason = "requests under a path that is not a string literal are handled by a mounted application, whose routes cannot be enumerated"
	}
	c.unresolved(obligations.Route, methodNode(call), reason)
}

// staticFiles: `express.static("public")`: the files served are paths that cannot be listed.
func (c *collector) staticFiles(call *sitter.Node) bool {
	isStatic := false
	if name, ok := c.method(call); ok {
		if name == "static" {
			r := receiver(call)
			isStatic = r != nil && c.isExpressModule(r)
		}
	} else if name, ok := c.ident(callee(call)); ok {
		if !c.bindings.isAmbiguous(name) {
			pkg, imported, found := c.imports.localOf(name)
			isStatic = found && pkg == "express" && imported == "static"
		}
	}
	if isStatic {
		var reason string
		if d, ok := c.argText(rtFirstArg(call)); ok {
			reason = fmt.Sprintf("files under \"%s\" are served by express.static; their paths cannot be enumerated", d)
		} else {
			reason = "files are served by express.static from a directory that is not a string literal; their paths cannot be enumerated"
		}
		c.unresolved(obligations.Route, methodNode(call), reason)
	}
	return isStatic
}

// isExpressModule: the express module itself (`import express from "express"`,
// `require("express")`).
func (c *collector) isExpressModule(expr *sitter.Node) bool {
	if name, ok := c.ident(expr); ok {
		if c.bindings.isAmbiguous(name) {
			return false
		}
		pkg, imported, found := c.imports.localOf(name)
		return found && pkg == "express" && imported == ""
	}
	if spec, ok := c.requireCall(expr); ok {
		return packageOf(spec) == "express"
	}
	return false
}

// detachedCall: `get("/x", h)` where `get` is a routing method detached from its object (`const
// get = app.get.bind(app)`, `const { get } = app`).
func (c *collector) detachedCall(call *sitter.Node) bool {
	name, ok := c.ident(callee(call))
	if !ok || c.bindings.isAmbiguous(name) {
		return false
	}
	d, ok := c.constants.detachedOf(name)
	if !ok {
		return false
	}
	o := rtUnknownOrigin
	if d.object != "" {
		o = c.nameOrigin(d.object)
	}
	isFramework := false
	switch o.kind {
	case rtFramework:
		isFramework = true
	case rtUnknown:
		isFramework = len(c.libs.frameworks) > 0
	}
	if !isFramework {
		return false
	}
	f := rtFoot{kind: rtFootUnknown}
	if d.object != "" {
		f = rtFoot{kind: rtFootName, name: d.object, at: uint32(call.StartByte())}
	}
	c.mountCurrent = rtCurrent{set: true, foot: f, unknown: o == rtUnknownOrigin}
	verb, common, isVerb := rtHTTPVerb(d.method)
	if !isVerb {
		switch d.method {
		case "use", "route", "register", "on":
			c.unresolved(obligations.Route, call, "a routing method is called detached from its object, so what it declares cannot be read")
		}
		return true
	}
	a := args(call)
	var path string
	var literal bool
	var handlers int
	if d.hasBound {
		path, literal, handlers = d.boundPath, d.boundLiteral, len(a)
	} else {
		if len(a) > 0 {
			path, literal = c.argText(a[0])
		}
		handlers = len(a) - 1
		if handlers < 0 {
			handlers = 0
		}
	}
	if handlers == 0 {
		return true
	}
	switch {
	case literal && rtIsRoutePath(path) && (common || o == rtFrameworkOrigin):
		c.foundRoute(verb, path, call, c.handlerName(call))
	case literal && !rtIsRoutePath(path):
	default:
		c.unresolved(obligations.Route, call, rtNotLiteralPath)
	}
	return true
}

// indirectCall: `app.post.call(app, "/x", h)`, `app.post.apply(app, ["/x", h])` and
// `app.get.bind(app)` passed anywhere other than to a variable read here.
func (c *collector) indirectCall(call *sitter.Node) bool {
	kind, ok := c.method(call)
	if !ok || (kind != "call" && kind != "apply" && kind != "bind") {
		return false
	}
	recv := receiver(call)
	if recv == nil {
		return false
	}
	target := asMember(recv)
	if target == nil {
		return false
	}
	name, ok := c.memberName(target)
	if !ok {
		return false
	}
	verb, common, isVerb := rtHTTPVerb(name)
	routing := isVerb || name == "use" || name == "route" || name == "register"
	o := c.origin(object(target), 0)
	isFramework := false
	switch o.kind {
	case rtFramework:
		isFramework = true
	case rtUnknown:
		isFramework = len(c.libs.frameworks) > 0
	}
	if !routing || !isFramework {
		return false
	}
	at := methodNode(call)
	c.mountCurrent = rtCurrent{set: true, foot: c.foot(object(target)), unknown: o == rtUnknownOrigin}
	const indirect = "a routing method is called through .call, .apply or .bind, so what it declares cannot be read"
	if !isVerb || kind == "bind" {
		if !(kind == "bind" && c.constants.isTrackedBind(call)) {
			c.unresolved(obligations.Route, at, indirect)
		}
		return true
	}
	// The arguments of the method, without `this`.
	var list []*sitter.Node
	a := args(call)
	if kind == "call" {
		if len(a) > 1 {
			for _, x := range a[1:] {
				list = append(list, rtArg(x))
			}
		}
	} else {
		var arr *sitter.Node
		if len(a) > 1 {
			if e := rtArg(a[1]); e != nil {
				if x := inner(e); x.Kind() == "array" {
					arr = x
				}
			}
		}
		if arr == nil {
			c.unresolved(obligations.Route, at, indirect)
			return true
		}
		for _, el := range children(arr) {
			list = append(list, rtArg(el))
		}
	}
	if len(list) < 2 {
		return true
	}
	var path string
	var literal bool
	if list[0] != nil {
		path, literal = c.text(list[0])
	}
	switch {
	case literal && rtIsRoutePath(path) && (common || o == rtFrameworkOrigin):
		handler := ""
		if last := list[len(list)-1]; last != nil {
			handler, _ = c.lastName(last)
		}
		c.foundRoute(verb, path, at, handler)
	case literal && !rtIsRoutePath(path):
	default:
		c.unresolved(obligations.Route, at, indirect)
	}
	return true
}

// routerOptionsNew: `new Router({ prefix: "/api" })`.
func (c *collector) routerOptionsNew(n *sitter.Node) {
	if len(c.libs.frameworks) == 0 {
		return
	}
	ctor := field(n, "constructor")
	if ctor == nil {
		return
	}
	if name, ok := c.lastName(ctor); ok && name == "Router" {
		k, r := c.createdBy(ctor)
		koa := k == rtKitKoa && r == rtRoleRouter
		c.routerOptions(rtFirstArg(n), n, koa)
	}
}

// routerOptions: koa: a koa-router router created here, whose literal prefix is composed with its
// paths (rtKoaOwn) instead of leaving a site.
func (c *collector) routerOptions(options, at *sitter.Node, koa bool) {
	if options == nil {
		return
	}
	object := objectOf(rtArg(options))
	if object == nil {
		c.unresolved(obligations.Route, at, "router options are not an object literal, so a path prefix cannot be ruled out")
		return
	}
	if p := c.rtProp(object, "prefix"); koa && p != nil && c.rtHasText(p) {
		// Composed with the router's paths.
	} else if p != nil || c.rtProp(object, "base") != nil {
		if p == nil {
			p = c.rtProp(object, "base")
		}
		c.unresolved(obligations.Route, at, prefixReason(c.textPtr(p)))
	} else if rtHasSpread(object) {
		c.unresolved(obligations.Route, at, "router options are spread from another object, so a path prefix cannot be ruled out")
	}
}

func (c *collector) rtHasText(n *sitter.Node) bool {
	_, ok := c.text(n)
	return ok
}

func (c *collector) textPtr(n *sitter.Node) *string {
	if t, ok := c.text(n); ok {
		return &t
	}
	return nil
}

// --- `app.get("/path", handler)` ---

// chainPath is the path of `app.route(path)` that the verb chain recv starts from, directly or
// through a variable (`const doc = app.route("/doc"); doc.get(h)`); literal false if it is
// computed; ok false if it is not a chain.
func (c *collector) chainPath(recv *sitter.Node) (path string, literal, ok bool) {
	if arg := c.chainRouteArg(recv); arg != nil {
		p, l := c.argText(arg)
		return p, l, true
	}
	name, found := c.chainFootName(recv)
	if !found || c.bindings.isAmbiguous(name) {
		return "", false, false
	}
	return c.constants.routeVar(name)
}

func (c *collector) verbCall(call *sitter.Node, verb string, common bool) {
	handler := c.handlerName(call)
	at := methodNode(call)
	recv := receiver(call)
	if recv != nil {
		if path, literal, ok := c.chainPath(recv); ok {
			if literal {
				c.foundRoute(verb, path, at, handler)
			} else {
				c.unresolved(obligations.Route, at, rtNotLiteralPath)
			}
			return
		}
	}
	a := args(call)
	// `app.get(...args)`: the path is computed, and may be followed by a handler. Only an object
	// proven not to be from a framework (`new Map()`) rules it out.
	if len(a) > 0 && rtArg(a[0]) == nil {
		if !(recv != nil && c.origin(recv, 0) == rtOtherOrigin) {
			c.unresolved(obligations.Route, at, rtNotLiteralPath)
		}
		return
	}
	rk := c.routeReceiver(call)
	// A method that only some frameworks declare (`copy`, `search`...) is a route only on a
	// framework object; elsewhere, at most a site.
	if rk.kind == rtRecvRoute && !common && !c.receiverIsFramework(call) {
		if !c.rtMayBeHandler(call) {
			return
		}
		name, _ := c.method(call)
		rk = rtReceiver{kind: rtRecvSite, reason: fmt.Sprintf("route-shaped call to .%s() on an object of unknown origin; only some frameworks declare %s routes this way", name, verb)}
	}
	// Without an argument after the path, `x.get("/p")` reads a value (a `Map`, an express
	// setting, a client): no route is declared without a handler.
	if len(a) < 2 {
		return
	}
	expr := a[0]
	switch rk.kind {
	case rtRecvNotRoute:
		// Proven not to be from a framework (see routeReceiver), or only object literals after
		// the path of an unknown object.
		return
	case rtRecvSite:
		// The shape of a route: a literal path `/...` followed by something other than object
		// literals (`client.post("/x", { a })` is not one), or a computed path followed by a
		// handler: handlerShaped on an object of a named package, mayBeHandler on an object of
		// unknown origin, which nothing else flags. A literal that does not start with `/` or
		// `*` (`cache.get("key", fallback)`) is not a path.
		var shaped bool
		if path, ok := c.text(expr); ok {
			shaped = rtIsRoutePath(path) && !c.onlyObjectsAfterPath(call)
		} else if rk.external {
			shaped = c.handlerShaped(call)
		} else {
			shaped = c.rtMayBeHandler(call)
		}
		if shaped {
			c.unresolved(obligations.Route, at, rk.reason)
		}
		return
	}
	if path, ok := c.text(expr); ok {
		c.literalPath(call, verb, path, handler)
	} else if in := inner(expr); in.Kind() == "array" {
		c.arrayPaths(in, verb, at, handler)
	} else if c.reportsComputedPath(call) {
		c.unresolved(obligations.Route, at, rtNotLiteralPath)
	}
}

// reportsComputedPath: a computed path is an unenumerated site in a framework file or on a
// framework object; elsewhere, the object is of unknown origin (a router received as a parameter,
// imported from another file) and the call is a site as soon as its last argument may be a
// handler. `map.get(key, fallback)` makes one too many; `app.get(PATH, handler)` no longer passes
// in silence.
func (c *collector) reportsComputedPath(call *sitter.Node) bool {
	if len(c.libs.frameworks) > 0 {
		return true
	}
	if c.receiverIsFramework(call) {
		return true
	}
	return c.rtMayBeHandler(call)
}

// computedVerbCall: `app[m]("/p", h)`: a call whose method is computed and that has the shape of
// a route (literal path `/...`, or computed path in a framework file or on a framework object,
// followed by something other than object literals). An object proven not to be from a framework
// does not make it one.
func (c *collector) computedVerbCall(call *sitter.Node) {
	member := asMember(callee(call))
	if member == nil {
		return
	}
	if _, static := c.memberName(member); static || c.onlyObjectsAfterPath(call) {
		return
	}
	o := c.origin(object(member), 0)
	var path *sitter.Node
	if a := args(call); len(a) > 0 {
		path = rtArg(a[0])
	}
	var shaped bool
	if path != nil {
		if t, ok := c.text(path); ok {
			shaped = rtIsRoutePath(t)
		} else {
			shaped = len(c.libs.frameworks) > 0 || o == rtFrameworkOrigin
		}
	}
	if shaped && o != rtOtherOrigin {
		c.unresolved(obligations.Route, call, "route method is computed")
	}
}

// literalPath: a literal path; koa-router accepts a route name before the path.
func (c *collector) literalPath(call *sitter.Node, verb, path, handler string) {
	at := methodNode(call)
	if rtIsRoutePath(path) {
		c.foundRoute(verb, path, at, handler)
		return
	}
	a := args(call)
	if len(a) >= 3 {
		if named, ok := c.argText(a[1]); ok && rtIsRoutePath(named) {
			c.foundRoute(verb, named, at, handler)
		}
	}
}

// arrayPaths: `app.get(["/a", "/b"], h)`; a computed element is flagged only if the array is a
// list of paths.
func (c *collector) arrayPaths(paths *sitter.Node, verb string, at *sitter.Node, handler string) {
	type item struct {
		path string
		ok   bool
	}
	var items []item
	anyPath, anyNone := false, false
	for _, e := range children(paths) {
		var it item
		if e.Kind() != "spread_element" {
			it.path, it.ok = c.text(e)
		}
		items = append(items, it)
		if it.ok && rtIsRoutePath(it.path) {
			anyPath = true
		}
		if !it.ok {
			anyNone = true
		}
	}
	if !anyPath {
		if anyNone {
			c.unresolved(obligations.Route, at, rtNotLiteralPath)
		}
		return
	}
	for _, it := range items {
		switch {
		case it.ok && rtIsRoutePath(it.path):
			c.foundRoute(verb, it.path, at, handler)
		case it.ok:
			// A literal that is not a path (koa-router: a route name).
		default:
			c.unresolved(obligations.Route, at, rtNotLiteralPath)
		}
	}
}

// --- `app.route(...)`, `use`, `register`, `on` ---

// routeRegistration: `route({ method, url })`, `route([{...}])`, `route("/prefix", sub)`;
// `route("/x")` alone opens a verb chain read at each verb.
func (c *collector) routeRegistration(call *sitter.Node) {
	a := args(call)
	exprs := make([]*sitter.Node, len(a))
	for i, x := range a {
		exprs[i] = rtArg(x)
	}
	switch {
	case len(a) == 1 && exprs[0] != nil:
		in := inner(exprs[0])
		switch {
		case in.Kind() == "object":
			c.routeObject(in, call)
		case in.Kind() == "array":
			c.routeArray(in, call)
		case !c.rtHasText(in) && c.hasObjectRoutes():
			c.unresolved(obligations.Route, methodNode(call), "route definition is not an object literal")
		}
		// `route("/x")` opens a chain read at each verb (chainRouteArg), and `route(path)`
		// without a verb declares nothing.
	case len(a) == 2 && exprs[0] != nil && exprs[1] != nil && c.libs.hasFramework("hono"):
		// hono `app.route("/books", books)`: the routes of `books` go under the path
		// (`mergePath`).
		p := c.textPtr(exprs[0])
		var prefixes []string
		if p != nil {
			prefixes = []string{*p}
		}
		parent := rtFoot{kind: rtFootUnknown}
		if r := receiver(call); r != nil {
			parent = c.foot(r)
		}
		kit := rtKitHono
		c.mountList = append(c.mountList, &rtMount{
			children: []rtFoot{c.mountChild(exprs[1])},
			parent:   parent,
			site:     &rtSite{line: line(methodNode(call)), reason: prefixReason(p)},
			prefixes: prefixes, hasPrefixes: p != nil,
			join: &kit,
		})
	case len(a) == 0:
		// A spread or several definitions: the objects are not seen.
	case c.hasObjectRoutes():
		c.unresolved(obligations.Route, methodNode(call), "route definition is not an object literal")
	}
}

// hasObjectRoutes: fastify and hapi describe a route with an object.
func (c *collector) hasObjectRoutes() bool {
	return c.libs.hasFramework("fastify") || c.libs.hasFramework("@hapi/hapi")
}

func (c *collector) routeArray(array, call *sitter.Node) {
	for _, element := range children(array) {
		if o := objectOf(rtArg(element)); o != nil {
			c.routeObject(o, call)
		} else {
			c.unresolved(obligations.Route, methodNode(call), "route definition is not an object literal")
		}
	}
}

// routeObject: `{ method: "GET" | ["GET", "POST"], url | path: "/x" }`.
func (c *collector) routeObject(object, call *sitter.Node) {
	var methods []string
	var okMethods bool
	if m := c.rtProp(object, "method"); m != nil {
		methods, okMethods = c.texts(m)
	}
	p := c.rtProp(object, "url")
	if p == nil {
		p = c.rtProp(object, "path")
	}
	var path string
	var okPath bool
	if p != nil {
		path, okPath = c.text(p)
	}
	if !okMethods || !okPath {
		c.unresolved(obligations.Route, methodNode(call), "route method or path is not a string literal")
		return
	}
	handler := ""
	if h := c.rtProp(object, "handler"); h != nil {
		handler, _ = c.lastName(h)
	}
	for _, method := range methods {
		verb := strings.ToUpper(method)
		if method == "*" {
			verb = "ALL"
		}
		c.foundRoute(verb, path, methodNode(call), handler)
	}
}

// mountUse: `app.use("/prefix", router)`: the router's paths are relative to the prefix. loose:
// the object may be from the framework, so a first argument that is not a literal (imported
// constant, parameter, call) may be a prefix; otherwise only texts are.
func (c *collector) mountUse(call *sitter.Node, loose bool) {
	a := args(call)
	if len(a) == 0 {
		return
	}
	var pre rtPrefix
	switch {
	case len(a) < 2:
		// `use(router)`: a mount without a prefix.
		pre = rtPrefix{kind: rtPrefixNone}
	case rtArg(a[0]) != nil:
		pre = c.mountPrefix(a[0], loose, 0)
	case loose:
		// `use(...args, r)`: the prefix may be in the spread.
		pre = rtPrefix{kind: rtPrefixComputed}
	default:
		pre = rtPrefix{kind: rtPrefixNone}
	}
	skip := 0
	if pre.kind != rtPrefixNone {
		skip = 1
	}
	var kids []rtFoot
	for _, x := range a[skip:] {
		if e := rtArg(x); e != nil {
			kids = append(kids, c.mountChild(e))
		} else {
			kids = append(kids, rtFoot{kind: rtFootUnknown})
		}
	}
	parent := rtFoot{kind: rtFootUnknown}
	if r := receiver(call); r != nil {
		parent = c.foot(r)
	}
	ln := line(methodNode(call))
	m := &rtMount{children: kids, parent: parent}
	switch pre.kind {
	case rtPrefixNone:
		m.prefixes, m.hasPrefixes = []string{""}, true
	case rtPrefixPaths:
		var reason string
		if len(pre.paths) == 1 {
			reason = prefixReason(&pre.paths[0])
		} else {
			quoted := make([]string, len(pre.paths))
			for i, p := range pre.paths {
				quoted[i] = "\"" + p + "\""
			}
			reason = fmt.Sprintf("routes are mounted under the prefixes %s; listed paths under them are relative", strings.Join(quoted, ", "))
		}
		m.prefixes, m.hasPrefixes = pre.paths, true
		m.site = &rtSite{line: ln, reason: reason}
	case rtPrefixComputed:
		m.site = &rtSite{line: ln, reason: prefixReason(nil)}
	}
	c.mountList = append(c.mountList, m)
}

// mountPrefix: what the first argument of `use` is: a path, maybe a path, or surely not one
// (function, router, middleware from a package).
func (c *collector) mountPrefix(arg *sitter.Node, loose bool, depth int) rtPrefix {
	if depth > maxDepth {
		return rtPrefix{kind: rtPrefixComputed}
	}
	if t, ok := c.text(arg); ok {
		return rtPrefixOfText(t)
	}
	in := inner(arg)
	kind := in.Kind()
	if kind == "binary_expression" {
		op := ""
		if o := field(in, "operator"); o != nil {
			op = c.nodeText(o)
		}
		// oxc reads `a || b`, `a && b` and `a ?? b` as logical expressions, not binary ones: they
		// go the way of any other expression.
		if op == "||" || op == "&&" || op == "??" {
			kind = "logical_expression"
		}
	}
	switch kind {
	case "template_string", "regex":
		return rtPrefix{kind: rtPrefixComputed}
	case "binary_expression":
		op := c.nodeText(field(in, "operator"))
		if t, ok := c.text(field(in, "left")); op == "+" || (ok && rtIsRoutePath(t)) {
			return rtPrefix{kind: rtPrefixComputed}
		}
		return rtPrefix{kind: rtPrefixNone}
	case "array":
		var paths []string
		computed := false
		for _, e := range children(in) {
			if e.Kind() == "spread_element" {
				computed = true
				continue
			}
			switch p := c.mountPrefix(e, loose, depth+1); p.kind {
			case rtPrefixPaths:
				paths = append(paths, p.paths...)
			case rtPrefixComputed:
				computed = true
			}
		}
		switch {
		case computed:
			return rtPrefix{kind: rtPrefixComputed}
		case len(paths) == 0:
			return rtPrefix{kind: rtPrefixNone}
		}
		return rtPrefix{kind: rtPrefixPaths, paths: paths}
	case "identifier":
		return c.prefixName(c.nodeText(in), loose)
	case "arrow_function", "function_expression", "function", "generator_function", "class", "object", "number", "true", "false", "null":
		return rtPrefix{kind: rtPrefixNone}
	}
	if !loose {
		return rtPrefix{kind: rtPrefixNone}
	}
	var o rtOrigin
	if m := asMember(in); m != nil && asCall(in) == nil {
		o = c.origin(object(m), 0)
	} else {
		o = c.origin(in, 0)
	}
	if rtMiddlewareOrigin(o) {
		return rtPrefix{kind: rtPrefixNone}
	}
	return rtPrefix{kind: rtPrefixComputed}
}

// prefixName: a name passed as the first argument of `use`.
func (c *collector) prefixName(name string, loose bool) rtPrefix {
	if c.bindings.isAmbiguous(name) {
		if loose {
			return rtPrefix{kind: rtPrefixComputed}
		}
		return rtPrefix{kind: rtPrefixNone}
	}
	if value, literal, known := c.constants.stringOf(name); known {
		if literal {
			return rtPrefixOfText(value)
		}
		return rtPrefix{kind: rtPrefixComputed}
	}
	if c.constants.isFunction(name) {
		return rtPrefix{kind: rtPrefixNone}
	}
	if !loose {
		// Outside a framework file, a name imported from a project module may be a prefix
		// (`import { PREFIX } from './config'`): when in doubt, a site.
		if c.imports.isRelative(name) {
			return rtPrefix{kind: rtPrefixComputed}
		}
		return rtPrefix{kind: rtPrefixNone}
	}
	if rtMiddlewareOrigin(c.nameOrigin(name)) {
		return rtPrefix{kind: rtPrefixNone}
	}
	return rtPrefix{kind: rtPrefixComputed}
}

// fastifyRegister: fastify `register(plugin, { prefix: "/x" })`, hapi `register(plugin, {
// routes: { prefix } })`. Options that are not an object literal may carry a prefix.
func (c *collector) fastifyRegister(call *sitter.Node) {
	if !c.frameworkReceiver(call) {
		return
	}
	a := args(call)
	// The prefixes, and the site that the registration leaves if it is not followed.
	var prefixes []string
	hasPrefixes := false
	reason := ""
	if len(a) < 2 {
		prefixes, hasPrefixes = []string{""}, true
	} else if object := objectOf(rtArg(a[1])); object == nil {
		reason = "plugin options are not an object literal, so a path prefix cannot be ruled out"
	} else {
		hapiRoutes := c.rtProp(object, "routes")
		p := c.rtProp(object, "prefix")
		if p == nil && hapiRoutes != nil {
			if ro := objectOf(hapiRoutes); ro != nil {
				p = c.rtProp(ro, "prefix")
			}
		}
		switch {
		case p != nil:
			ptr := c.textPtr(p)
			reason = prefixReason(ptr)
			if ptr != nil {
				prefixes, hasPrefixes = []string{*ptr}, true
			}
		case rtHasSpread(object) || (hapiRoutes != nil && objectOf(hapiRoutes) == nil):
			reason = "plugin options are not all literal, so a path prefix cannot be ruled out"
		default:
			prefixes, hasPrefixes = []string{""}, true
		}
	}
	ln := line(methodNode(call))
	if key, ok := c.inlinePlugin(call); ok {
		// A plugin written inline: its routes go under the prefix (fastify ignores the prefix of
		// a plugin wrapped by `fastify-plugin`, which is not written inline).
		parent := rtFoot{kind: rtFootUnknown}
		if r := receiver(call); r != nil {
			parent = c.foot(r)
		}
		kit := rtKitFastify
		m := &rtMount{children: []rtFoot{{kind: rtFootExpr, key: key}}, parent: parent, prefixes: prefixes, hasPrefixes: hasPrefixes, join: &kit}
		if reason != "" {
			m.site = &rtSite{line: ln, reason: reason}
		}
		c.mountList = append(c.mountList, m)
		return
	}
	if reason != "" {
		c.unresolvedAt(obligations.Route, ln, reason)
	}
}

// inlinePlugin: fastify `register(async (instance) => { ... })`: the plugin becomes a routing
// object, and its parameter names it in its body.
func (c *collector) inlinePlugin(call *sitter.Node) (uint64, bool) {
	if !c.libs.hasFramework("fastify") {
		return 0, false
	}
	a := args(call)
	if len(a) == 0 {
		return 0, false
	}
	e := rtArg(a[0])
	if e == nil {
		return 0, false
	}
	fn := inner(e)
	if fn.Kind() != "arrow_function" && fn.Kind() != "function_expression" && fn.Kind() != "function" && fn.Kind() != "generator_function" {
		return 0, false
	}
	k := rtKey(fn)
	c.mountNodes[k] = &rtNode{kit: rtKitFastify, role: rtRoleRouter, own: rtOwn{kind: rtOwnNone}}
	if id := c.firstParamIdent(fn); id != nil {
		c.mountPlugins = append(c.mountPlugins, rtPlugin{param: c.nodeText(id), node: k, start: uint32(fn.StartByte()), end: uint32(fn.EndByte())})
	}
	return k, true
}

// firstParamIdent is the first parameter of a function when it is a plain name.
func (c *collector) firstParamIdent(fn *sitter.Node) *sitter.Node {
	if p := field(fn, "parameter"); p != nil {
		if p.Kind() == "identifier" {
			return p
		}
		return nil
	}
	params := field(fn, "parameters")
	if params == nil {
		return nil
	}
	list := children(params)
	if len(list) == 0 {
		return nil
	}
	p := list[0]
	for i := 0; i < 3 && p != nil; i++ {
		switch p.Kind() {
		case "identifier":
			return p
		case "required_parameter", "optional_parameter":
			p = field(p, "pattern")
		case "assignment_pattern":
			p = field(p, "left")
		default:
			return nil
		}
	}
	return nil
}

// basePath: hono `app.basePath("/api")`: a new object that shares the application's routes and
// prefixes its own.
func (c *collector) basePath(call *sitter.Node) {
	p := c.textPtr(rtArg(rtFirstArg(call)))
	o := rtOwn{kind: rtOwnUnread}
	if p != nil {
		o = rtOwn{kind: rtOwnPrefix, prefix: *p}
	}
	k := rtKey(call)
	c.mountNodes[k] = &rtNode{kit: rtKitHono, role: rtRoleRouter, own: o}
	parent := rtFoot{kind: rtFootUnknown}
	if r := receiver(call); r != nil {
		parent = c.foot(r)
	}
	kit := rtKitHono
	c.mountList = append(c.mountList, &rtMount{
		children: []rtFoot{{kind: rtFootExpr, key: k}},
		parent:   parent,
		prefixes: []string{""}, hasPrefixes: true,
		join:   &kit,
		site:   &rtSite{line: line(methodNode(call)), reason: prefixReason(p)},
		forced: p == nil,
	})
}

// koaPrefix: koa-router `router.prefix("/api")`: the router's own prefix, judged at the end.
func (c *collector) koaPrefix(call *sitter.Node) {
	if !c.frameworkReceiver(call) {
		return
	}
	p := c.textPtr(rtArg(rtFirstArg(call)))
	f := rtFoot{kind: rtFootUnknown}
	if r := receiver(call); r != nil {
		f = c.foot(r)
	}
	c.mountPrefixCalls = append(c.mountPrefixCalls, rtPrefixCall{foot: f, prefix: p, line: line(methodNode(call))})
}

// foot is the foot of an expression for mounts: the name or object at the end of the calls that
// return the same object (`app.use(...).get(...)`, `router.routes()`).
func (c *collector) foot(expr *sitter.Node) rtFoot {
	current := expr
	for i := 0; i < maxDepth; i++ {
		in := inner(current)
		if in == nil {
			return rtFoot{kind: rtFootUnknown}
		}
		if in.Kind() == "identifier" {
			return rtFoot{kind: rtFootName, name: c.nodeText(in), at: uint32(in.StartByte())}
		}
		if in.Kind() == "new_expression" {
			return rtFoot{kind: rtFootExpr, key: rtKey(in)}
		}
		call := asCall(in)
		if call == nil {
			return rtFoot{kind: rtFootUnknown}
		}
		chained := false
		if m, ok := c.method(call); ok {
			_, _, isVerb := rtHTTPVerb(m)
			chained = rtChainable[m] || isVerb
		}
		if r := receiver(call); r != nil && chained {
			current = r
			continue
		}
		return rtFoot{kind: rtFootExpr, key: rtKey(call)}
	}
	return rtFoot{kind: rtFootUnknown}
}

// mountChild: what a mounted argument is: a routing object (judged at the end) or, proven,
// something else (a function, `express.json()`, a middleware from a package).
func (c *collector) mountChild(expr *sitter.Node) rtFoot {
	in := inner(expr)
	if isFunction(in) || in.Kind() == "class" {
		return rtFoot{kind: rtFootNotRouter}
	}
	// An array may mix routers and middlewares.
	if in.Kind() == "array" {
		return rtFoot{kind: rtFootUnknown}
	}
	if name, ok := c.ident(in); ok && !c.bindings.isAmbiguous(name) && c.constants.isFunction(name) {
		return rtFoot{kind: rtFootNotRouter}
	}
	if call := asCall(in); call != nil {
		if m, ok := c.method(call); ok && m != "Router" {
			if r := receiver(call); r != nil && c.isExpressModule(r) {
				return rtFoot{kind: rtFootNotRouter}
			}
		}
	}
	if k := c.origin(in, 0).kind; k == rtExternal || k == rtOther {
		return rtFoot{kind: rtFootNotRouter}
	}
	return c.foot(in)
}

// createdBy is the routing object that a call `callee(...)` or `new callee(...)` creates.
func (c *collector) createdBy(callee *sitter.Node) (rtKit, rtRole) {
	if callee == nil {
		return rtKitNone, rtRoleApp
	}
	callee = inner(callee)
	var pkg, imported string
	if name, ok := c.ident(callee); ok {
		if c.bindings.isAmbiguous(name) {
			return rtKitNone, rtRoleApp
		}
		p, i, found := c.imports.localOf(name)
		if !found {
			return rtKitNone, rtRoleApp
		}
		pkg, imported = p, i
	} else {
		spec, ok := c.requireCall(callee)
		if !ok {
			return rtKitNone, rtRoleApp
		}
		pkg = packageOf(spec)
	}
	switch pkg {
	case "express":
		switch imported {
		case "":
			return rtKitExpress, rtRoleApp
		case "Router":
			return rtKitExpress, rtRoleRouter
		}
	case "fastify":
		if imported == "" || imported == "fastify" || imported == "default" {
			return rtKitFastify, rtRoleApp
		}
	case "@koa/router", "koa-router":
		if imported == "" || imported == "Router" || imported == "default" {
			return rtKitKoa, rtRoleRouter
		}
	case "koa":
		if imported == "" {
			return rtKitKoa, rtRoleApp
		}
	case "hono":
		if imported == "Hono" {
			return rtKitHono, rtRoleApp
		}
	}
	return rtKitNone, rtRoleApp
}

// mountNodeCall: `express()`, `express.Router()`, `Fastify()`, koa-router's `Router({ prefix })`.
func (c *collector) mountNodeCall(n *sitter.Node) {
	c.noteRoot(n)
	k, r := rtKitNone, rtRoleApp
	if name, ok := c.method(n); !ok {
		k, r = c.createdBy(callee(n))
	} else if name == "Router" {
		if recv := receiver(n); recv != nil && c.isExpressModule(recv) {
			k, r = rtKitExpress, rtRoleRouter
		}
	}
	if k != rtKitNone {
		c.mountNodes[rtKey(n)] = &rtNode{kit: k, role: r, own: rtKoaOwn(c, k, r, rtFirstArg(n))}
	}
}

// mountNodeNew: `new Hono()`, `new Router({ prefix })`, `new Koa()`, `new express.Router()`.
func (c *collector) mountNodeNew(n *sitter.Node) {
	c.noteRoot(n)
	ctor := field(n, "constructor")
	if ctor == nil {
		return
	}
	k, r := rtKitNone, rtRoleApp
	if m := asMember(ctor); m != nil {
		if name, ok := c.memberName(m); ok && name == "Router" && c.isExpressModule(object(m)) {
			k, r = rtKitExpress, rtRoleRouter
		}
	} else {
		k, r = c.createdBy(ctor)
	}
	if k != rtKitNone {
		c.mountNodes[rtKey(n)] = &rtNode{kit: k, role: r, own: rtKoaOwn(c, k, r, rtFirstArg(n))}
	}
}

// mountVar: `const api = express.Router()`: what the name refers to, judged at the end.
func (c *collector) mountVar(n *sitter.Node) {
	c.noteRoot(n)
	name := field(n, "name")
	init := field(n, "value")
	if name == nil || name.Kind() != "identifier" || init == nil {
		return
	}
	// The origin of the variable, as the reference's cli.rs `track_declarator` does just before.
	c.trackOrigin(n)
	c.mountVars = append(c.mountVars, rtVar{name: c.nodeText(name), foot: c.foot(init)})
}

// mountAssignment: `app = express()`; any other assignment of the name makes it unknown.
func (c *collector) mountAssignment(n *sitter.Node) {
	c.noteRoot(n)
	left := field(n, "left")
	if left == nil || left.Kind() != "identifier" {
		return
	}
	c.mountVars = append(c.mountVars, rtVar{name: c.nodeText(left), foot: c.foot(field(n, "right"))})
}

// honoOn: hono `app.on("GET", "/x", handler)` and `app.on(["GET", "POST"], "/x", handler)`.
func (c *collector) honoOn(call *sitter.Node) {
	a := args(call)
	// `app.on("evt", f)` with two arguments is not a route.
	if len(a) < 3 {
		return
	}
	path, okPath := c.argText(a[1])
	var methods []string
	okMethods := false
	if e := rtArg(a[0]); e != nil {
		methods, okMethods = c.texts(e)
	}
	if !okPath || !okMethods {
		c.unresolved(obligations.Route, methodNode(call), "route method or path is not a string literal")
		return
	}
	if rtIsRoutePath(path) {
		for _, m := range methods {
			c.foundRoute(strings.ToUpper(m), path, methodNode(call), c.handlerName(call))
		}
	}
}

// --- raw servers ---

// serverCall: an HTTP server without a framework: `http.createServer(handler)`, `Bun.serve`,
// `Deno.serve`.
func (c *collector) serverCall(n *sitter.Node) {
	if len(c.libs.frameworks) > 0 || !c.isRawServer(n) {
		return
	}
	c.unresolved(obligations.Route, methodNode(n), rtRawServer)
}

func (c *collector) isRawServer(call *sitter.Node) bool {
	if name, ok := c.method(call); ok {
		switch name {
		case "createServer", "createSecureServer":
			r := receiver(call)
			return r != nil && c.isHTTPModule(r)
		case "serve":
			if r := receiver(call); r != nil {
				if o, ok := c.ident(r); ok {
					return o == "Bun" || o == "Deno"
				}
			}
		}
		return false
	}
	fn, ok := c.ident(callee(call))
	if !ok {
		return false
	}
	for _, l := range c.imports.localsOf(httpModules...) {
		if l.name == fn && (l.imported == "createServer" || l.imported == "createSecureServer") {
			return true
		}
	}
	return false
}

// isHTTPModule: a value that refers to the `http`, `https` or `http2` module.
func (c *collector) isHTTPModule(expr *sitter.Node) bool {
	if name, ok := c.ident(expr); ok {
		for _, l := range c.imports.localsOf(httpModules...) {
			if l.name == name && l.imported == "" {
				return true
			}
		}
		return false
	}
	if spec, ok := c.requireCall(expr); ok {
		return containsStr(httpModules, packageOf(spec))
	}
	return false
}

// rtKoaOwn is the own prefix of a koa-router router: `new Router({ prefix: "/api" })`. Options that
// are not an object literal, or that are spread, may carry one that is not read.
func rtKoaOwn(c *collector, k rtKit, r rtRole, options *sitter.Node) rtOwn {
	if k != rtKitKoa || r != rtRoleRouter || options == nil {
		return rtOwn{kind: rtOwnNone}
	}
	object := objectOf(rtArg(options))
	if object == nil {
		return rtOwn{kind: rtOwnUnread}
	}
	if p := c.rtProp(object, "prefix"); p != nil {
		if t, ok := c.text(p); ok {
			return rtOwn{kind: rtOwnPrefix, prefix: t}
		}
		return rtOwn{kind: rtOwnUnread}
	}
	if rtHasSpread(object) {
		return rtOwn{kind: rtOwnUnread}
	}
	return rtOwn{kind: rtOwnNone}
}

// rtPackageOrigin is the origin of an imported package.
func rtPackageOrigin(specifier string) rtOrigin {
	pkg := packageOf(specifier)
	switch {
	case containsStr(frameworks, pkg):
		return rtFrameworkOrigin
	case isRelativePackage(pkg):
		return rtUnknownOrigin
	case routesKnownInert[pkg]:
		// A package on the list declares no route by definition (`axios`, `lru-cache`).
		return rtOtherOrigin
	}
	return rtOrigin{kind: rtExternal, pkg: pkg}
}

// onlyObjectsAfterPath: nothing after the first argument is anything but an object literal (or
// there is nothing). An object that carries a `handler` property is not data: fastify declares a
// route this way (`fastify.get("/x", { schema, handler })`).
func (c *collector) onlyObjectsAfterPath(call *sitter.Node) bool {
	a := args(call)
	if len(a) == 0 {
		return true
	}
	for _, x := range a[1:] {
		o := objectOf(rtArg(x))
		if o == nil || c.rtProp(o, "handler") != nil {
			return false
		}
	}
	return true
}

// onlyLiteralsAfterPath: nothing after the path is anything but literal data: text, number,
// boolean, `null`, template, array of such data, object without a `handler` property
// (`sftp.get("/remote", "/local")`). On an object of unknown origin, this is not a route.
func (c *collector) onlyLiteralsAfterPath(call *sitter.Node) bool {
	a := args(call)
	if len(a) == 0 {
		return true
	}
	for _, x := range a[1:] {
		e := rtArg(x)
		if e == nil || !c.isLiteralValue(e, 0) {
			return false
		}
	}
	return true
}

func (c *collector) isLiteralValue(expr *sitter.Node, depth int) bool {
	if depth > maxDepth {
		return false
	}
	in := inner(expr)
	switch in.Kind() {
	case "string", "number", "true", "false", "null", "template_string":
		return true
	case "array":
		for _, e := range children(in) {
			if x := rtArg(e); x == nil || !c.isLiteralValue(x, depth+1) {
				return false
			}
		}
		return true
	case "object":
		return c.rtProp(in, "handler") == nil
	}
	return false
}

// rtMayBeHandler: after a computed path on an object of unknown origin, the last argument may be
// a handler: a function, a name, a member, a call, an array of handlers, spread arguments. Only a
// literal that is never a function rules it out (`cache.get(key, 0)`, `client.post(url, { a })`).
func (c *collector) rtMayBeHandler(call *sitter.Node) bool {
	a := args(call)
	if len(a) <= 1 {
		return false
	}
	last := rtArg(a[len(a)-1])
	if last == nil {
		return true
	}
	in := inner(last)
	switch in.Kind() {
	case "string", "number", "true", "false", "null", "regex", "template_string":
		return false
	case "object":
		return c.rtProp(in, "handler") != nil
	}
	return true
}

// handlerShaped: after a computed path, the last argument looks like a handler: a function
// written inline, a member (`ctrl.list`) or a call (`wrap(fn)`). A plain name or a literal is not
// one (`map.get(key, fallback)`, `cache.get(key, 0)`).
func (c *collector) handlerShaped(call *sitter.Node) bool {
	a := args(call)
	if len(a) <= 1 {
		return false
	}
	last := rtArg(a[len(a)-1])
	if last == nil {
		return false
	}
	in := inner(last)
	return isFunction(in) || asMember(in) != nil || asCall(in) != nil
}

// handlerName is the handler of a route: the last argument if it is a named reference.
func (c *collector) handlerName(call *sitter.Node) string {
	a := args(call)
	if len(a) == 0 {
		return ""
	}
	last := rtArg(a[len(a)-1])
	if last == nil {
		return ""
	}
	if m := asMember(last); m != nil {
		name, _ := c.memberName(m)
		return name
	}
	name, _ := c.ident(last)
	return name
}

// rtMiddlewareOrigin: an object that never carries a path: a framework object (a router,
// `express.json()`), a proven object (a function, `new Map()`), or an object of a package that is
// neither a Node module nor a configuration library (`cors()`, `helmet()`,
// `passport.authenticate()`).
func rtMiddlewareOrigin(o rtOrigin) bool {
	switch o.kind {
	case rtFramework, rtOther:
		return true
	case rtExternal:
		return !routesNodeBuiltins[o.pkg] && !containsStr(envLibraries, o.pkg)
	}
	return false
}

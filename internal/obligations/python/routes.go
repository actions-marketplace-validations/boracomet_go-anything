package python

// The routes: Flask, FastAPI, Starlette, Django, aiohttp, and hand-written servers. The port of
// rust-anything's `python/routes.rs`.

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// registrations are the methods of a web application that register routes without being
// decorators.
var registrations = []string{
	"add_url_rule", "add_api_route", "add_api_websocket_route", "add_websocket_route", "add_route",
	"register_blueprint", "include_router", "mount",
}

// routeAlias is a name that holds a route method: `route = app.route`.
type routeAlias struct {
	// library is the application's library, "" when the receiver comes from elsewhere.
	library string
	method  string
	// place is the receiver's container, for its mount prefixes (empty: at the root).
	place []string
}

type viewKind int

const (
	// viewPlain: a view: a function, `X.as_view()`, a lambda, a view decorated by Django.
	viewPlain viewKind = iota
	// viewInclude: an include, with the expression that holds the included patterns when it is
	// visible.
	viewInclude
	// viewUnknown: neither a recognised view nor a recognised include.
	viewUnknown
)

// view is what the second argument of a Django `path()` is.
type view struct {
	kind    viewKind
	content *sitter.Node
}

// looksLikePatterns: a name that denotes a list of patterns rather than a view: `urls`,
// `api_urls`, `urlpatterns`, `admin.site.urls`.
func looksLikePatterns(name string) bool {
	name = strings.ToLower(name)
	return strings.HasSuffix(name, "urls") || strings.HasSuffix(name, "patterns")
}

var verbs = []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"}

// methodNames is what aiohttp's `add_route("METHOD", "/path", handler)` accepts as a first
// argument.
var methodNames = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE", "*"}

const (
	notLiteralPath    = "route path is not a string literal"
	notLiteralMethods = "route methods are not string literals"
	rawServer         = "requests are handled by a raw http server; routes cannot be enumerated"
	unknownOrigin     = "a route may be declared on an object whose origin is not known in this file"
	computedMethod    = "route method is computed (getattr); the routes it declares are not enumerated"
)

func in(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type kindTag int

const (
	// kindVerb: `@app.get(...)`: the method is the name.
	kindVerb kindTag = iota
	// kindMethods: `@app.route(..., methods=[...])`: the methods are an argument.
	kindMethods
	kindWebsocket
	// kindAny: a view class: all the methods it defines.
	kindAny
)

// routeKind is what a decorator or a method adds as a route.
type routeKind struct {
	tag  kindTag
	verb string
}

func kindOf(method string) (routeKind, bool) {
	switch method {
	case "route", "api_route", "add_url_rule", "add_api_route":
		return routeKind{tag: kindMethods}, true
	case "websocket", "websocket_route", "add_websocket_route", "add_api_websocket_route":
		return routeKind{tag: kindWebsocket}, true
	case "view", "add_view":
		return routeKind{tag: kindAny}, true
	}
	if in(verbs, method) {
		return routeKind{tag: kindVerb, verb: method}, true
	}
	return routeKind{}, false
}

// defaultMethods: `route` with no method given: `GET` for a function, `ANY` for a class.
func defaultMethods(class bool) []string {
	if class {
		return []string{"ANY"}
	}
	return []string{"GET"}
}

func isNamed(parent *sitter.Node, field string, n *sitter.Node) bool {
	f := parent.ChildByFieldName(field)
	return f != nil && f.Id() == n.Id()
}

// routeDecorated reads the decorators `@app.route(...)`, `@router.get(...)`, `@routes.get(...)`
// of a function or a class.
func (c *ctx) routeDecorated(definition *sitter.Node, decorators []*sitter.Node) {
	handler := ""
	if n := definition.ChildByFieldName("name"); n != nil {
		handler = c.text(n)
	}
	class := definition.Kind() == "class_definition"
	for _, d := range decorators {
		var call *sitter.Node
		for _, n := range syntax.NamedChildren(d) {
			if n.Kind() == "call" {
				call = n
				break
			}
		}
		if call == nil {
			continue
		}
		detail := ""
		if handler != "" {
			detail = "handler " + handler
		}
		receiver, method, ok := methodCall(call, c.src)
		if !ok {
			// `route = app.route` then `@route("/x")`.
			c.aliasedRoute(call, detail, class)
			continue
		}
		kind, ok := kindOf(method)
		if !ok {
			continue
		}
		// `@app.add_url_rule` is not a Flask decorator: the call is read by `routesCall`, which
		// also visits the decorator's call.
		if strings.HasPrefix(method, "add_") {
			continue
		}
		c.routeOrSite(call, receiver, kind, detail, class)
	}
}

// aliasedRoute: `call` calls an alias of a route method (`get = app.get`): its routes.
func (c *ctx) aliasedRoute(call *sitter.Node, detail string, class bool) bool {
	f := call.ChildByFieldName("function")
	if f == nil || f.Kind() != "identifier" {
		return false
	}
	k := c.trackedKey(f)
	if k == "" {
		return false
	}
	alias, ok := c.routeAliases[k]
	if !ok {
		return false
	}
	kind, ok := kindOf(alias.method)
	if !ok {
		return false
	}
	library := alias.library
	if library == "" {
		library = c.guessLibrary(kind)
	}
	c.emitRoutesIn(call, kind, library, detail, class, alias.place)
	return true
}

// routeAliasAssign: `name = app.route` (or `name = other_alias`): the alias is followed; any
// other assignment of `name` erases it.
func (c *ctx) routeAliasAssign(left, right *sitter.Node, plain, target string) {
	var alias *routeAlias
	if left.Kind() == "identifier" {
		alias = c.routeAliasOf(right)
	}
	if alias != nil {
		c.varNames[plain] = true
		c.routeAliases[target] = *alias
	} else {
		delete(c.routeAliases, target)
	}
}

func (c *ctx) routeAliasOf(n *sitter.Node) *routeAlias {
	switch n.Kind() {
	case "attribute":
		a := n.ChildByFieldName("attribute")
		if a == nil {
			return nil
		}
		method := c.text(a)
		if _, ok := kindOf(method); !ok {
			return nil
		}
		if strings.HasPrefix(method, "add_") {
			return nil
		}
		receiver := n.ChildByFieldName("object")
		if receiver == nil {
			return nil
		}
		library := ""
		switch o := c.routeOrigin(receiver); {
		case o.kind == originFramework:
			library = o.library
		case o.kind == originUnknown && c.routeFrameworkImported():
		default:
			return nil
		}
		return &routeAlias{library: library, method: method, place: c.receiverPlace(receiver)}
	case "identifier":
		if k := c.trackedKey(n); k != "" {
			if a, ok := c.routeAliases[k]; ok {
				return &a
			}
		}
	}
	return nil
}

// routeMethodReference: a route method of a web application (`app.get`) or a method alias,
// taken as a value rather than called or assigned to a name: the routes it declares elsewhere
// are not visible.
func (c *ctx) routeMethodReference(n *sitter.Node) {
	alias := false
	if n.Kind() == "identifier" {
		if k := c.trackedKey(n); k != "" {
			_, alias = c.routeAliases[k]
		}
	}
	if !alias {
		if n.Kind() != "attribute" {
			return
		}
		m := n.ChildByFieldName("attribute")
		if m == nil {
			return
		}
		method := c.text(m)
		if _, ok := kindOf(method); !ok && !in(registrations, method) {
			return
		}
		receiver := n.ChildByFieldName("object")
		if receiver == nil {
			return
		}
		if c.routeOrigin(receiver).kind != originFramework {
			return
		}
	}
	parent := n.Parent()
	if parent == nil {
		return
	}
	is := func(field string) bool { return isNamed(parent, field, n) }
	// An identifier that does not denote the variable: `x.get`, `f(get=1)`, `def get()`.
	switch parent.Kind() {
	case "attribute":
		if is("attribute") {
			return
		}
	case "keyword_argument", "function_definition", "class_definition":
		if is("name") {
			return
		}
	}
	consumed := false
	switch parent.Kind() {
	case "call":
		consumed = is("function")
	case "assignment":
		l := parent.ChildByFieldName("left")
		consumed = is("left") || (l != nil && l.Kind() == "identifier" && c.routeAliasOf(n) != nil)
	case "attribute":
		consumed = is("object")
	}
	if !consumed {
		reason := fmt.Sprintf("route method %s is used as a value; the routes it declares are not enumerated", clip(c.text(n)))
		c.unresolved(obligations.Route, syntax.Line(n), reason)
	}
}

// routeConstructorReference: a framework's route constructor or function (`Route`, `path`,
// `web.get`) taken as a value: `partial(Route, methods=[...])`, `p = path`, a subclass. What is
// done with it afterwards cannot be read.
func (c *ctx) routeConstructorReference(n *sitter.Node, qualified string) {
	constructor := false
	switch h, l := head(qualified), last(qualified); h {
	case "django":
		switch l {
		case "path", "re_path", "url", "include":
			constructor = strings.Contains(qualified, ".urls")
		}
	case "starlette", "fastapi":
		switch l {
		case "Route", "WebSocketRoute", "APIRoute", "APIWebSocketRoute", "Mount", "Host":
			constructor = true
		}
	case "aiohttp":
		_, isKind := kindOf(l)
		constructor = strings.Contains(qualified, ".web") && (isKind || l == "static")
	}
	if !constructor {
		return
	}
	parent := n.Parent()
	if parent == nil {
		return
	}
	is := func(field string) bool { return isNamed(parent, field, n) }
	if (parent.Kind() == "call" && is("function")) || (parent.Kind() == "attribute" && is("object")) {
		return
	}
	// A type annotation, or `isinstance(x, Route)`, declares nothing.
	cur := n
	for i := 0; i < 6; i++ {
		p := cur.Parent()
		if p == nil {
			break
		}
		if p.Kind() == "type" || p.Kind() == "generic_type" {
			return
		}
		if p.Kind() == "call" {
			if f := p.ChildByFieldName("function"); f != nil {
				if t := c.text(f); t == "isinstance" || t == "issubclass" {
					return
				}
			}
		}
		cur = p
	}
	reason := fmt.Sprintf("route constructor %s is used as a value; the routes it builds are not enumerated", clip(c.text(n)))
	c.unresolved(obligations.Route, syntax.Line(n), reason)
}

// routeOrSite: the routes of a `receiver.route(...)` applied to a handler; a receiver of
// unknown origin that nothing says is a web application gives a site, not silence.
func (c *ctx) routeOrSite(call, receiver *sitter.Node, kind routeKind, detail string, class bool) {
	if library, ok := c.routeLibrary(call, receiver, kind); ok {
		c.emitRoutes(call, kind, library, detail, class)
	} else if c.routeOrigin(receiver).kind == originUnknown {
		c.unresolved(obligations.Route, syntax.Line(call), unknownOrigin)
	}
}

func (c *ctx) handlerOf(call *sitter.Node) string {
	a := readArgs(call, c.src)
	if len(a.positional) > 0 {
		return "handler " + clip(c.text(a.positional[0]))
	}
	return ""
}

// routeCallForm: `app.get("/g")(secret)`, `app.route("/x", methods=[...])(view)`: the decorator
// called by hand. `getattr(app, method)("/x")(view)`: a computed method, a site.
func (c *ctx) routeCallForm(call, function *sitter.Node) {
	if function.Kind() != "call" {
		return
	}
	if _, _, ok := methodCall(function, c.src); !ok {
		if c.aliasedRoute(function, c.handlerOf(call), false) {
			return
		}
	}
	if receiver, method, ok := methodCall(function, c.src); ok {
		if kind, ok := kindOf(method); ok && !strings.HasPrefix(method, "add_") {
			c.routeOrSite(function, receiver, kind, c.handlerOf(call), false)
			return
		}
	}
	inner := function.ChildByFieldName("function")
	if inner == nil || inner.Kind() != "identifier" || c.text(inner) != "getattr" || c.qualify(inner) != "" {
		return
	}
	a := readArgs(function, c.src)
	if len(a.positional) == 0 {
		return
	}
	receiver := a.positional[0]
	origin := c.routeOrigin(receiver)
	web := origin.kind == originFramework || (origin.kind == originUnknown && (c.rootedPath(call) || c.routeFrameworkImported()))
	if web {
		c.unresolved(obligations.Route, syntax.Line(call), computedMethod)
	}
}

// rootedPath: the call's first argument is a string literal that starts with `/`.
func (c *ctx) rootedPath(call *sitter.Node) bool {
	if p := readArgs(call, c.src).get(0, "path"); p != nil {
		if s, ok := literalString(p, c.src); ok && strings.HasPrefix(s, "/") {
			return true
		}
	}
	return false
}

// routeLibrary is the library of a route receiver; ok is false when it is not a web
// application.
func (c *ctx) routeLibrary(call, receiver *sitter.Node, kind routeKind) (string, bool) {
	o := c.routeOrigin(receiver)
	switch o.kind {
	case originFramework:
		return o.library, true
	case originOther:
		return "", false
	}
	if c.rootedPath(call) || c.routeFrameworkImported() {
		return c.guessLibrary(kind), true
	}
	return "", false
}

// guessLibrary is the library that an unknown receiver is most likely to be.
func (c *ctx) guessLibrary(kind routeKind) string {
	for _, m := range []string{"fastapi", "flask", "quart", "starlette", "aiohttp"} {
		if c.imp.has(m) {
			if m == "quart" {
				return "flask"
			}
			return m
		}
	}
	if kind.tag == kindMethods {
		return "flask"
	}
	return "fastapi"
}

// emitRoutes: the routes of a decorator call or an `add_*` call: one per method and per mount
// prefix of the receiver.
func (c *ctx) emitRoutes(call *sitter.Node, kind routeKind, library, detail string, class bool) {
	c.emitRoutesIn(call, kind, library, detail, class, c.routePlace(call))
}

// emitRoutesIn: the routes of a call declared in the containers `place` (empty: at the root).
func (c *ctx) emitRoutesIn(call *sitter.Node, kind routeKind, library, detail string, class bool, place []string) {
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	c.recognise(obligations.Route, library)
	path, methods, ok := c.pathAndMethods(a, kind, class)
	if !ok {
		c.unresolved(obligations.Route, at, notLiteralMethods)
		return
	}
	literal, ok := "", false
	if path != nil {
		literal, ok = literalString(path, c.src)
	}
	if !ok {
		c.unresolved(obligations.Route, at, notLiteralPath)
		return
	}
	paths := c.mountedPaths(place, literal)
	for _, method := range methods {
		for _, p := range paths {
			d := detail
			if p.relative {
				d = relativeDetail(detail)
			}
			c.found(obligations.Route, method+" "+p.path, at, "", d)
		}
	}
}

// pathAndMethods are the path and the methods; ok is false when `methods=` is not a literal.
func (c *ctx) pathAndMethods(a args, kind routeKind, class bool) (path *sitter.Node, methods []string, ok bool) {
	path = a.get(0, "path")
	if path == nil {
		path = a.keyword("rule")
	}
	switch kind.tag {
	case kindVerb:
		return path, []string{strings.ToUpper(kind.verb)}, true
	case kindWebsocket:
		return path, []string{"WEBSOCKET"}, true
	case kindAny:
		return path, []string{"ANY"}, true
	}
	return c.routeMethods(a, path, class)
}

// routeMethods: `route("/p", methods=[...])`, or aiohttp's form `route("GET", "/p")`.
func (c *ctx) routeMethods(a args, path *sitter.Node, class bool) (*sitter.Node, []string, bool) {
	if len(a.positional) >= 2 {
		if method, ok := literalString(a.positional[0], c.src); ok && in(methodNames, strings.ToUpper(method)) {
			m := strings.ToUpper(method)
			if method == "*" {
				m = "ANY"
			}
			return a.positional[1], []string{m}, true
		}
	}
	node := a.keyword("methods")
	if node == nil {
		return path, defaultMethods(class), true
	}
	ms, ok := literalStrings(node, c.src)
	if !ok {
		return path, nil, false
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = strings.ToUpper(m)
	}
	return path, out, true
}

func (c *ctx) routesCall(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	if q := c.qualify(function); q != "" {
		c.qualifiedRouteCall(call, q)
	}
	c.routeCallForm(call, function)
	if receiver, method, ok := methodCall(call, c.src); ok {
		c.urlpatternsCall(call, receiver, method)
		c.serverMethodCall(call, method)
		c.routeMethodCall(call, receiver, method)
	}
}

// qualifiedRouteCall reads the calls to functions that the imports name: `path(...)`,
// `Route(...)`, `web.get(...)` and server constructors.
func (c *ctx) qualifiedRouteCall(call *sitter.Node, qualified string) {
	at := syntax.Line(call)
	h, l := head(qualified), last(qualified)
	star := h == "starlette" || h == "fastapi"
	switch {
	case h == "django" && l == "path":
		c.djangoPath(call)
	case h == "django" && (l == "re_path" || l == "url"):
		c.djangoRegex(call)
	case h == "django" && l == "include":
		c.unresolved(obligations.Route, at, prefixNote("include()"))
	case star && (l == "Route" || l == "APIRoute"):
		c.starletteRoute(call, false)
	case star && (l == "WebSocketRoute" || l == "APIWebSocketRoute"):
		c.starletteRoute(call, true)
	// `Mount` is read by `readMounts`; `Host` serves its routes under a host name.
	case star && l == "Mount":
	case star && l == "Host":
		c.unresolved(obligations.Route, at, prefixNote("Host"))
	case h == "aiohttp" && l == "static":
		c.unresolved(obligations.Route, at, prefixNote("web.static"))
	case h == "aiohttp":
		if kind, ok := kindOf(l); ok {
			c.emitRoutes(call, kind, "aiohttp", c.handlerDetail(call, 1), false)
		}
	case stdlibServer(qualified):
		c.stdlibServerSite(call, qualified)
	default:
		c.prefixConstructor(call, qualified, l)
	}
}

// stdlibServerSite: a standard-library server started by the program: what it serves cannot be
// enumerated (XML-RPC methods, a socket server's protocol, a WSGI application).
func (c *ctx) stdlibServerSite(call *sitter.Node, qualified string) {
	at := syntax.Line(call)
	h := head(qualified)
	http := h == "http" || h == "socketserver" || h == "SocketServer" ||
		qualified == "wsgiref.simple_server.make_server" || last(qualified) == "make_server"
	if http {
		c.unresolved(obligations.Route, at, rawServer)
	} else {
		c.unresolved(obligations.Route, at, fmt.Sprintf("a server is started with %s; what it serves is not enumerated", qualified))
	}
}

// serverMethodCall: `loop.create_server(...)`, `sock.listen()` in a file that imports `socket`:
// a service opened without a framework.
func (c *ctx) serverMethodCall(call *sitter.Node, method string) {
	socket := c.imp.has("socket") || c.imp.has("_socket") || c.imp.has("ssl")
	serves := false
	switch method {
	case "create_server", "create_unix_server":
		serves = true
	case "create_datagram_endpoint":
		serves = readArgs(call, c.src).keyword("local_addr") != nil
	case "listen", "accept":
		serves = socket
	}
	if serves {
		c.unresolved(obligations.Route, syntax.Line(call), fmt.Sprintf("a server is opened with %s(); what it serves is not enumerated", method))
	}
}

// prefixConstructor: `FastAPI(root_path=...)`, `Api(prefix=...)` and Flask-RESTful/RESTX's
// `Namespace(...)`. `Blueprint(url_prefix=...)` and `APIRouter(prefix=...)` are composed by
// `readMounts`.
func (c *ctx) prefixConstructor(call *sitter.Node, qualified, constructor string) {
	var kw string
	h := head(qualified)
	switch {
	case h == "fastapi" && constructor == "FastAPI":
		kw = "root_path"
	case (h == "flask_restful" || h == "flask_restx" || h == "flask_restplus") && constructor == "Api":
		kw = "prefix"
	// A namespace is mounted under `/<name>` unless `path=` is given: always a prefix.
	case (h == "flask_restx" || h == "flask_restplus") && constructor == "Namespace":
		c.unresolved(obligations.Route, syntax.Line(call), prefixNote("Namespace"))
		return
	default:
		return
	}
	if c.hasPrefix(readArgs(call, c.src), kw) {
		c.unresolved(obligations.Route, syntax.Line(call), prefixNote(kw))
	}
}

// hasPrefix: the keyword is given and is not the empty string.
func (c *ctx) hasPrefix(a args, kw string) bool {
	n := a.keyword(kw)
	if n == nil {
		return false
	}
	s, ok := literalString(n, c.src)
	return !ok || s != ""
}

// djangoPath: `path("route/", view)`: the route. A view that is an include (`include(...)`, a
// tuple or a list of patterns, `admin.site.urls`, a call not known to be a view) mounts other
// patterns under this prefix: a site, and the file's included patterns are named under the
// prefix, never at the root.
func (c *ctx) djangoPath(call *sitter.Node) {
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	c.recognise(obligations.Route, "django")
	v := a.get(1, "view")
	if v != nil {
		vw := c.djangoView(v, 0)
		switch vw.kind {
		case viewPlain:
		case viewInclude:
			// `include(...)` already reports its prefix.
			if c.isInclude(v) {
				return
			}
			// A list in the file made of `path()` calls: its routes carry the prefix.
			if vw.content != nil && c.followedPatterns(vw.content) {
				return
			}
			c.unresolved(obligations.Route, at, prefixNote("path() view "+clip(c.text(v))))
			return
		default:
			c.unresolved(obligations.Route, at, prefixNote("path() view "+clip(c.text(v))))
			return
		}
	}
	literal, ok := "", false
	if r := a.get(0, "route"); r != nil {
		literal, ok = literalString(r, c.src)
	}
	if !ok {
		c.unresolved(obligations.Route, at, notLiteralPath)
		return
	}
	for _, prefix := range c.djangoPrefixes(call, 0) {
		full := prefix + literal
		name := full
		if !strings.HasPrefix(full, "/") {
			name = "/" + full
		}
		under := ""
		if prefix != "" {
			under = fmt.Sprintf(" under \"%s\"", prefix)
		}
		viewText := ""
		if v != nil {
			viewText = "; view " + clip(c.text(v))
		}
		detail := fmt.Sprintf("path literal \"%s\"%s%s", literal, under, viewText)
		c.found(obligations.Route, "ANY "+name, at, "", detail)
	}
}

// djangoRegex: `re_path(...)`, `url(...)`: a regular expression, a site; with a view that is an
// include, a prefix as well.
func (c *ctx) djangoRegex(call *sitter.Node) {
	at := syntax.Line(call)
	c.unresolved(obligations.Route, at, "route is a regular expression")
	v := readArgs(call, c.src).get(1, "view")
	if v != nil && !c.isInclude(v) && c.djangoView(v, 0).kind != viewPlain {
		c.unresolved(obligations.Route, at, prefixNote("re_path() view "+clip(c.text(v))))
	}
}

// followedPatterns: the mounted patterns are a list in the file whose every element is a Django
// `path()`, `re_path()` or `url()`: each one receives the prefix or leaves its own site.
func (c *ctx) followedPatterns(content *sitter.Node) bool {
	var list *sitter.Node
	switch content.Kind() {
	case "list":
		list = content
	case "identifier":
		list = c.patternList(c.text(content))
	}
	if list == nil {
		return false
	}
	for _, n := range syntax.NamedChildren(list) {
		if n.Kind() != "comment" && !c.isDjangoPattern(n) {
			return false
		}
	}
	return true
}

func (c *ctx) callQualified(call *sitter.Node) string {
	if call.Kind() != "call" {
		return ""
	}
	f := call.ChildByFieldName("function")
	if f == nil {
		return ""
	}
	return c.qualify(f)
}

func (c *ctx) isInclude(n *sitter.Node) bool {
	q := c.callQualified(n)
	return q != "" && head(q) == "django" && last(q) == "include"
}

// isDjangoPattern: Django's `path()`, `re_path()` or `url()`.
func (c *ctx) isDjangoPattern(call *sitter.Node) bool {
	q := c.callQualified(call)
	if q == "" || head(q) != "django" {
		return false
	}
	switch last(q) {
	case "path", "re_path", "url":
		return true
	}
	return false
}

func firstNonComment(n *sitter.Node) *sitter.Node {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() != "comment" {
			return c
		}
	}
	return nil
}

// djangoView: what the second argument of a `path()` is: a view, an include (with the patterns
// it mounts when they are in the file), or unknown.
func (c *ctx) djangoView(v *sitter.Node, depth int) view {
	if depth > 4 {
		return view{kind: viewUnknown}
	}
	switch v.Kind() {
	case "lambda":
		return view{kind: viewPlain}
	case "parenthesized_expression":
		cs := syntax.NamedChildren(v)
		if len(cs) == 0 {
			return view{kind: viewUnknown}
		}
		return c.djangoView(cs[0], depth+1)
	// A list is itself the mounted patterns.
	case "list":
		return view{kind: viewInclude, content: v}
	// `(patterns, app_name, namespace)`, the form that `include()` returns.
	case "tuple":
		return view{kind: viewInclude, content: firstNonComment(v)}
	case "attribute":
		if looksLikePatterns(last(c.text(v))) {
			return view{kind: viewInclude}
		}
		return view{kind: viewPlain}
	case "identifier":
		name := c.text(v)
		// A list assigned at module level: followed by its name, with what is added to it
		// afterwards.
		if c.patternList(name) != nil {
			return view{kind: viewInclude, content: v}
		}
		if right := c.moduleAssignment(name); right != nil && c.djangoView(right, depth+1).kind != viewPlain {
			return c.djangoView(right, depth+1)
		}
		if looksLikePatterns(name) {
			return view{kind: viewInclude, content: v}
		}
		return view{kind: viewPlain}
	case "call":
		if c.isInclude(v) {
			a := readArgs(v, c.src)
			content := a.get(0, "arg")
			if content != nil && content.Kind() == "tuple" {
				if first := firstNonComment(content); first != nil {
					content = first
				}
			}
			return view{kind: viewInclude, content: content}
		}
		if _, m, ok := methodCall(v, c.src); ok && m == "as_view" {
			return view{kind: viewPlain}
		}
		// `login_required(v)`, `cache_page(60)(v)`: a Django view decorator.
		function := v.ChildByFieldName("function")
		for i := 0; i < 2; i++ {
			if function == nil {
				break
			}
			if q := c.qualify(function); q != "" && head(q) == "django" && strings.Contains(q, ".decorators.") {
				return view{kind: viewPlain}
			}
			if function.Kind() == "call" {
				function = function.ChildByFieldName("function")
			} else {
				function = nil
			}
		}
		return view{kind: viewUnknown}
	}
	return view{kind: viewUnknown}
}

// moduleAssignmentNodes are the statements at module level that hold one of the kinds, in order.
func (c *ctx) moduleAssignmentNodes(kinds ...string) []*sitter.Node {
	var out []*sitter.Node
	for _, s := range syntax.NamedChildren(c.root) {
		if s.Kind() != "expression_statement" {
			continue
		}
		for _, n := range syntax.NamedChildren(s) {
			if in(kinds, n.Kind()) {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

func (c *ctx) assignedTo(a *sitter.Node, name string) bool {
	l := a.ChildByFieldName("left")
	return l != nil && l.Kind() == "identifier" && c.text(l) == name
}

// patternList is the first list assigned to `name` at module level (`api = [path(...)]`); what
// is done to it afterwards is read by `urlpatterns` and `djangoListReference`.
func (c *ctx) patternList(name string) *sitter.Node {
	for _, a := range c.moduleAssignmentNodes("assignment") {
		if !c.assignedTo(a, name) {
			continue
		}
		if r := a.ChildByFieldName("right"); r != nil && r.Kind() == "list" {
			return r
		}
	}
	return nil
}

// moduleAssignment is the value of the last assignment `name = value` at module level.
func (c *ctx) moduleAssignment(name string) *sitter.Node {
	var out *sitter.Node
	for _, a := range c.moduleAssignmentNodes("assignment") {
		if !c.assignedTo(a, name) {
			continue
		}
		if r := a.ChildByFieldName("right"); r != nil {
			out = r
		}
	}
	return out
}

// readDjangoMounts reads the patterns that each include in the file mounts: for each included
// `path()`, the `path()`/`re_path()` calls that include it. Read once, before the walk.
func (c *ctx) readDjangoMounts() {
	if !c.imp.has("django") {
		return
	}
	var patterns []*sitter.Node
	type named struct {
		name string
		node *sitter.Node
	}
	var assignments, appended []named
	syntax.Walk(c.root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call":
			if c.isDjangoPattern(n) {
				patterns = append(patterns, n)
			}
			if receiver, method, ok := methodCall(n, c.src); ok &&
				(method == "append" || method == "extend" || method == "insert") && receiver.Kind() == "identifier" {
				if args := n.ChildByFieldName("arguments"); args != nil {
					appended = append(appended, named{c.text(receiver), args})
				}
			}
		case "assignment", "augmented_assignment":
			l, r := n.ChildByFieldName("left"), n.ChildByFieldName("right")
			if l != nil && r != nil && l.Kind() == "identifier" {
				assignments = append(assignments, named{c.text(l), r})
			}
		}
		return true
	})
	ids := map[uintptr]bool{}
	for _, p := range patterns {
		ids[p.Id()] = true
	}
	mounts := map[uintptr][]*sitter.Node{}
	lists := map[string]bool{}
	for _, mount := range patterns {
		v := readArgs(mount, c.src).get(1, "view")
		if v == nil {
			continue
		}
		vw := c.djangoView(v, 0)
		if vw.kind != viewInclude || vw.content == nil {
			continue
		}
		content := vw.content
		var roots []*sitter.Node
		if content.Kind() == "identifier" {
			name := c.text(content)
			lists[name] = true
			for _, x := range append(append([]named(nil), assignments...), appended...) {
				if x.name == name {
					roots = append(roots, x.node)
				}
			}
		} else {
			roots = append(roots, content)
		}
		for _, root := range roots {
			seen := 0
			syntax.Walk(root, func(n *sitter.Node) bool {
				seen++
				if seen < 20000 && n.Id() != mount.Id() && ids[n.Id()] {
					mounts[n.Id()] = append(mounts[n.Id()], mount)
				}
				return true
			})
		}
	}
	c.djangoMounts = mounts
	c.djangoLists = lists
}

// djangoPrefixes are the prefixes under which a `path()` is mounted in the file: `[""]` at the
// root, nothing when all its includes are under a regular expression or a computed prefix (the
// site is at the include).
func (c *ctx) djangoPrefixes(call *sitter.Node, depth int) []string {
	mounts, ok := c.djangoMounts[call.Id()]
	if !ok {
		return []string{""}
	}
	if depth >= 8 {
		return nil
	}
	var out []string
	for _, mount := range mounts {
		q := c.callQualified(mount)
		isPath := q != "" && last(q) == "path"
		literal, lok := "", false
		if r := readArgs(mount, c.src).get(0, "route"); r != nil {
			literal, lok = literalString(r, c.src)
		}
		if !isPath || !lok {
			continue
		}
		for _, prefix := range c.djangoPrefixes(mount, depth+1) {
			if len(out) < 64 {
				out = append(out, prefix+literal)
			}
		}
	}
	sort.Strings(out)
	uniq := out[:0]
	for i, s := range out {
		if i == 0 || s != out[i-1] {
			uniq = append(uniq, s)
		}
	}
	return uniq
}

// starletteRoute: Starlette's `Route("/path", endpoint, methods=[...])`.
func (c *ctx) starletteRoute(call *sitter.Node, websocket bool) {
	kind := routeKind{tag: kindMethods}
	if websocket {
		kind = routeKind{tag: kindWebsocket}
	}
	a := readArgs(call, c.src)
	detail := ""
	if n := a.get(1, "endpoint"); n != nil {
		detail = "handler " + clip(c.text(n))
	}
	c.emitRoutes(call, kind, "starlette", detail, false)
}

// routeMethodCall reads the registration methods: `add_url_rule`, `add_api_route`, `add_get`,
// `mount`...
func (c *ctx) routeMethodCall(call, receiver *sitter.Node, method string) {
	origin := c.routeOrigin(receiver)
	if origin.kind == originOther {
		return
	}
	known := origin.kind == originFramework
	router := false
	if k := key(receiver, c.src); k != "" {
		router = strings.Contains(strings.ToLower(k), "router")
	}
	aiohttp := c.imp.has("aiohttp") || router
	web := known || c.routeFrameworkImported()
	at := syntax.Line(call)
	addVerbs := []string{"add_get", "add_post", "add_put", "add_patch", "add_delete", "add_head", "add_options"}
	switch {
	case method == "add_url_rule":
		c.emitFlaskRule(call)
	case (method == "add_api_route" || method == "add_api_websocket_route" || method == "add_websocket_route") && web:
		library := "fastapi"
		if method == "add_websocket_route" {
			library = "starlette"
		}
		c.emitRegistered(call, method, library, 1)
	case method == "add_route":
		c.addRoute(call, web)
	case method == "add_view" && (aiohttp || known):
		c.emitRegistered(call, method, "aiohttp", 1)
	case in(addVerbs, method) && (aiohttp || known):
		verb := strings.TrimPrefix(method, "add_")
		c.emitRoutes(call, routeKind{tag: kindVerb, verb: verb}, "aiohttp", c.handlerDetail(call, 1), false)
	case method == "add_resource":
		c.addResource(call, aiohttp || known)
	case method == "add_static" && (aiohttp || known):
		c.unresolved(obligations.Route, at, prefixNote("add_static"))
	// The mounts are composed by `readMounts`.
	case (method == "register_blueprint" || method == "include_router") && web:
	// Flask-RESTX: `api.namespace("users")` and `api.add_namespace(ns, path=...)` mount the
	// resources under a prefix.
	case (method == "namespace" || method == "add_namespace") && (c.imp.has("flask_restx") || c.imp.has("flask_restplus")):
		c.unresolved(obligations.Route, at, prefixNote(method))
	// The `mount` of a tracked container is composed by `readMounts`.
	case method == "mount" && known && len(c.receiverPlace(receiver)) == 0:
		c.unresolved(obligations.Route, at, prefixNote("mount"))
	case method == "register" && (router || c.isDrfRouter(receiver)) && c.imp.has("rest_framework"):
		c.unresolved(obligations.Route, at, "routes are generated by a DRF router")
	// A registration method on an object of unknown origin, in a file that imports no
	// framework: possibly a route, a site.
	case origin.kind == originUnknown && unknownRegistration(method):
		c.unresolved(obligations.Route, at, unknownOrigin)
	}
	// Any other method registers no route (`get`, `route` called without a handler are read by
	// `routeCallForm` on the enclosing call).
}

func unknownRegistration(m string) bool {
	if strings.HasPrefix(m, "add_") {
		if _, ok := kindOf(m); ok {
			return true
		}
	}
	return m == "add_static" || m == "register_blueprint" || m == "include_router"
}

// handlerDetail is the handler passed as argument `index`, as a detail.
func (c *ctx) handlerDetail(call *sitter.Node, index int) string {
	a := readArgs(call, c.src)
	n := a.get(index, "handler")
	if n == nil {
		n = a.keyword("endpoint")
	}
	if n == nil {
		return ""
	}
	return "handler " + clip(c.text(n))
}

func (c *ctx) emitRegistered(call *sitter.Node, method, library string, handler int) {
	kind, ok := kindOf(method)
	if !ok {
		kind = routeKind{tag: kindMethods}
	}
	c.emitRoutes(call, kind, library, c.handlerDetail(call, handler), false)
}

// emitFlaskRule: Flask's `app.add_url_rule("/p", "endpoint", view, methods=[...])`.
func (c *ctx) emitFlaskRule(call *sitter.Node) {
	a := readArgs(call, c.src)
	v := a.get(2, "view_func")
	classView := false
	if v != nil {
		_, m, ok := methodCall(v, c.src)
		classView = ok && m == "as_view"
	}
	detail := ""
	if v != nil {
		detail = "handler " + clip(c.text(v))
	}
	c.emitRoutes(call, routeKind{tag: kindMethods}, "flask", detail, classView && a.keyword("methods") == nil)
}

// addRoute: aiohttp's `add_route("GET", "/p", handler)` or Starlette's `add_route("/p",
// endpoint)`.
func (c *ctx) addRoute(call *sitter.Node, web bool) {
	a := readArgs(call, c.src)
	aiohttp := false
	if len(a.positional) > 0 {
		if m, ok := literalString(a.positional[0], c.src); ok && in(methodNames, strings.ToUpper(m)) {
			aiohttp = true
		}
	}
	switch {
	case aiohttp:
		c.emitRoutes(call, routeKind{tag: kindMethods}, "aiohttp", c.handlerDetail(call, 2), false)
	case web:
		c.emitRoutes(call, routeKind{tag: kindMethods}, "starlette", c.handlerDetail(call, 1), false)
	default:
		// `routeMethodCall` only gets here for an unknown origin.
		c.unresolved(obligations.Route, syntax.Line(call), unknownOrigin)
	}
}

// addResource: aiohttp's `add_resource("/p")`, or Flask-RESTful's `api.add_resource(Resource,
// "/a", "/b")`.
func (c *ctx) addResource(call *sitter.Node, aiohttp bool) {
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	firstIsPath := len(a.positional) > 0 && a.positional[0].Kind() == "string"
	switch {
	case firstIsPath && aiohttp:
		c.unresolved(obligations.Route, at, "route is added through a resource object")
	case !firstIsPath && (c.imp.has("flask_restful") || c.imp.has("flask_restx") || c.imp.has("flask_restplus")):
		c.restfulResource(call, a)
	default:
		c.unresolved(obligations.Route, at, unknownOrigin)
	}
}

func (c *ctx) restfulResource(call *sitter.Node, a args) {
	at := syntax.Line(call)
	c.recognise(obligations.Route, "flask")
	detail := ""
	if len(a.positional) > 0 {
		detail = "handler " + clip(c.text(a.positional[0]))
	}
	for i, n := range a.positional {
		if i == 0 {
			continue
		}
		if p, ok := literalString(n, c.src); ok {
			c.found(obligations.Route, "ANY "+p, at, "", detail)
		} else {
			c.unresolved(obligations.Route, at, notLiteralPath)
		}
	}
}

// isRawHandler: the class answers requests by hand: `BaseHTTPRequestHandler`, `socketserver`.
func (c *ctx) isRawHandler(class *sitter.Node) bool {
	bases := class.ChildByFieldName("superclasses")
	if bases == nil {
		return false
	}
	for _, base := range syntax.NamedChildren(bases) {
		q := c.qualify(base)
		if q == "" {
			continue
		}
		name := last(q)
		switch head(q) {
		case "http":
			if strings.HasSuffix(name, "HTTPRequestHandler") {
				return true
			}
		case "socketserver", "SocketServer":
			if strings.HasSuffix(name, "RequestHandler") {
				return true
			}
		// An extended XML-RPC or WSGI handler or server: its methods serve.
		case "xmlrpc", "wsgiref":
			if strings.HasSuffix(name, "Handler") || strings.HasSuffix(name, "Server") {
				return true
			}
		}
	}
	return false
}

// rawServerClass: a class that answers requests by hand.
func (c *ctx) rawServerClass(class *sitter.Node) {
	if c.isRawHandler(class) {
		c.unresolved(obligations.Route, syntax.Line(class), rawServer)
	}
}

// rawCallable: a WSGI function (`environ, start_response`) or ASGI function (`scope, receive,
// send`) in a file with no framework whose routes can be read.
func (c *ctx) rawCallable(function *sitter.Node) {
	if c.routeFrameworkImported() {
		return
	}
	names := parameterNames(function, c.src)
	has := func(n string) bool { return in(names, n) }
	if has("start_response") || (has("scope") && has("receive") && has("send")) {
		c.unresolved(obligations.Route, syntax.Line(function),
			"requests are handled by a raw WSGI or ASGI callable; routes cannot be enumerated")
	}
}

// stdlibServer: a standard-library constructor or function (Python 3.13) that opens a service:
// servers of `http.server`, `socketserver`, `xmlrpc.server` (and its CGI handlers), `wsgiref`,
// `asyncio.start_server`, `socket.create_server`, `multiprocessing.connection.Listener` and the
// managers of `multiprocessing.managers`.
func stdlibServer(qualified string) bool {
	name := last(qualified)
	switch head(qualified) {
	case "http":
		return strings.HasPrefix(qualified, "http.server.") && (strings.HasSuffix(name, "Server") || name == "test")
	case "socketserver", "SocketServer":
		return strings.HasSuffix(name, "Server")
	case "xmlrpc":
		return strings.HasPrefix(qualified, "xmlrpc.server.") &&
			(strings.HasSuffix(name, "Server") || strings.HasSuffix(name, "CGIXMLRPCRequestHandler"))
	case "wsgiref":
		return name == "make_server" || strings.HasSuffix(name, "Server") ||
			(strings.HasPrefix(qualified, "wsgiref.handlers.") && strings.HasSuffix(name, "Handler"))
	case "asyncio":
		return name == "start_server" || name == "start_unix_server"
	case "socket":
		return name == "create_server"
	case "multiprocessing":
		return name == "Listener" || (strings.Contains(qualified, ".managers.") && strings.HasSuffix(name, "Manager"))
	}
	return false
}

func prefixNote(what string) string {
	return fmt.Sprintf("routes are mounted under a prefix (%s); listed paths under it are relative", what)
}

type originKind int

const (
	// originFramework: an object that the file built with a web framework.
	originFramework originKind = iota
	// originOther: an origin proven foreign: a literal, a container, an HTTP client, a module that
	// is not a framework. `requests.get("/x")` is not a route.
	originOther
	// originUnknown: a parameter, an import of a local module, the result of a factory.
	originUnknown
)

type origin struct {
	kind    originKind
	library string
}

// nonWebModules are the modules, from the standard library or from known clients and caches,
// whose objects are never a web application.
var nonWebModules = []string{
	"requests", "httpx", "urllib", "urllib3", "http", "socket", "json", "collections", "functools",
	"itertools", "asyncio", "os", "sys", "re", "typing", "cachetools", "redis", "diskcache",
	"responses", "respx", "httpretty", "requests_mock", "pytest", "unittest", "logging", "pathlib",
	"subprocess", "shutil", "time", "datetime", "threading", "queue", "sqlite3",
}

// containers are the standard library's container constructors.
var containers = []string{"dict", "list", "set", "tuple", "frozenset", "str", "bytes"}

// isDrfRouter: the variable was built by a `rest_framework` class (`DefaultRouter()`).
func (c *ctx) isDrfRouter(receiver *sitter.Node) bool {
	k := key(receiver, c.src)
	return k != "" && c.drf[k]
}

func (c *ctx) routeOrigin(receiver *sitter.Node) origin {
	v := c.valueOf(receiver)
	switch {
	case v.kind == valueKnown && v.v.kind == varWeb:
		return origin{originFramework, v.v.lib}
	case v.kind == valueKnown:
		return origin{kind: originOther}
	case v.kind == valueParam:
		return origin{kind: originUnknown}
	case c.provenOther(receiver):
		return origin{kind: originOther}
	}
	return origin{kind: originUnknown}
}

// provenOther: the expression is proven foreign to a web framework: a literal, a container, an
// object of a module in the list, or a variable already classed that way.
func (c *ctx) provenOther(n *sitter.Node) bool {
	switch n.Kind() {
	case "dictionary", "list", "set", "tuple", "string", "concatenated_string", "integer", "float",
		"true", "false", "none", "list_comprehension", "dictionary_comprehension", "set_comprehension":
		return true
	case "call":
		f := n.ChildByFieldName("function")
		if f == nil {
			return false
		}
		return (f.Kind() == "identifier" && in(containers, c.text(f))) || c.foreign(f)
	case "identifier", "attribute":
		if c.foreign(n) {
			return true
		}
		k := key(n, c.src)
		return k != "" && c.others[k]
	}
	return false
}

// foreign: the name comes from an import of a module in nonWebModules.
func (c *ctx) foreign(n *sitter.Node) bool {
	q := c.qualify(n)
	return q != "" && in(nonWebModules, head(q))
}

// isPatternList: `urlpatterns`, or a list of patterns that the file mounts by name
// (`path('api/', (api_patterns, 'api', 'api'))`): what each addition puts in it must be read.
func (c *ctx) isPatternList(name string) bool {
	return name == "urlpatterns" || c.djangoLists[name]
}

// urlpatterns reads `urlpatterns = [...]` or `urlpatterns += [...]` (and likewise for a mounted
// list): each entry must be a Django `path`, `re_path` or `include` call, otherwise the list
// cannot be enumerated.
func (c *ctx) urlpatterns(n *sitter.Node) {
	if !c.imp.has("django") {
		return
	}
	l := n.ChildByFieldName("left")
	if l == nil {
		return
	}
	name := key(l, c.src)
	if name == "" || !c.isPatternList(name) {
		return
	}
	if r := n.ChildByFieldName("right"); r != nil {
		c.urlpatternItemsAt(r, name, 0)
	}
}

func (c *ctx) urlpatternItemsAt(n *sitter.Node, name string, depth int) {
	switch {
	case n.Kind() == "list" && depth < maxChain:
		for _, item := range syntax.NamedChildren(n) {
			if item.Kind() != "comment" {
				c.urlpatternItemsAt(item, name, depth+1)
			}
		}
	case n.Kind() == "call" && c.isDjangoRoute(n):
	default:
		c.unresolved(obligations.Route, syntax.Line(n), fmt.Sprintf("%s is not built from a literal list of path() calls", name))
	}
}

func (c *ctx) isDjangoRoute(call *sitter.Node) bool {
	f := call.ChildByFieldName("function")
	if f == nil {
		return false
	}
	q := c.qualify(f)
	if q == "" || head(q) != "django" {
		return false
	}
	switch last(q) {
	case "path", "re_path", "url", "include":
		return true
	}
	return false
}

// urlpatternsCall: `urlpatterns.append(path(...))`, `urlpatterns.extend([...])`; any other
// method that changes the list (`remove`, `pop`, `clear`, `sort`...) is a site: the listed
// routes may no longer be served.
func (c *ctx) urlpatternsCall(call, receiver *sitter.Node, method string) {
	if receiver.Kind() != "identifier" {
		return
	}
	name := key(receiver, c.src)
	if name == "" || !c.isPatternList(name) {
		return
	}
	if !c.imp.has("django") {
		return
	}
	switch method {
	case "append", "extend", "insert":
		a := readArgs(call, c.src)
		if len(a.positional) > 0 && !a.splat {
			c.urlpatternItemsAt(a.positional[len(a.positional)-1], name, 0)
		} else {
			c.unresolved(obligations.Route, syntax.Line(call), fmt.Sprintf("%s is not built from a literal list of path() calls", name))
		}
	// Reads.
	case "copy", "index", "count":
	default:
		c.unresolved(obligations.Route, syntax.Line(call),
			fmt.Sprintf("%s.%s() changes the patterns; the routes it serves are not enumerated", name, method))
	}
}

// djangoListReference: a list of patterns named anywhere other than in a form that is read
// (assignment, addition, method, include by Django, read): passed to a function, returned,
// copied to another name, it may gain or lose patterns that cannot be seen.
func (c *ctx) djangoListReference(n *sitter.Node) {
	if n.Kind() != "identifier" || !c.imp.has("django") || !c.isPatternList(c.text(n)) {
		return
	}
	name := c.text(n)
	// An identifier that does not denote the list: `x.urlpatterns`, `f(urlpatterns=...)`, a
	// parameter, an import, `global urlpatterns`.
	if p := n.Parent(); p != nil {
		named := func(field string) bool { return isNamed(p, field, n) }
		elsewhere := false
		switch p.Kind() {
		case "attribute":
			elsewhere = named("attribute")
		case "keyword_argument", "function_definition", "class_definition":
			elsewhere = named("name")
		case "parameters", "default_parameter", "typed_parameter", "dotted_name", "aliased_import",
			"global_statement", "nonlocal_statement":
			elsewhere = true
		}
		if elsewhere {
			return
		}
	}
	child := n
	parent := n.Parent()
	// Walks up the expressions that compose a value (`a + b`, `[*a]`, `(a)`).
	for parent != nil {
		k := parent.Kind()
		if k != "binary_operator" && k != "list" && k != "list_splat" && k != "parenthesized_expression" {
			break
		}
		child = parent
		parent = parent.Parent()
	}
	if parent == nil {
		return
	}
	is := func(field string) bool { return isNamed(parent, field, child) }
	direct := child.Id() == n.Id()
	consumed := false
	switch parent.Kind() {
	case "assignment", "augmented_assignment":
		switch {
		// The target: `urlpatterns = ...`, `urlpatterns += ...`.
		case is("left"):
			consumed = direct
		// The value of an assignment to a list of patterns: the assignment has its site.
		case is("right"):
			if l := parent.ChildByFieldName("left"); l != nil {
				k := key(l, c.src)
				consumed = k != "" && c.isPatternList(k)
			}
		}
	case "attribute":
		// `urlpatterns.append(...)`: the method is read by `urlpatternsCall`.
		if direct && is("object") {
			if g := parent.Parent(); g != nil && g.Kind() == "call" {
				if f := g.ChildByFieldName("function"); f != nil && f.Id() == parent.Id() {
					consumed = true
				}
			}
		}
	case "subscript":
		// `urlpatterns[i]` is a read; `urlpatterns[i] = x` changes the list.
		if direct {
			consumed = true
			if a := parent.Parent(); a != nil {
				switch a.Kind() {
				case "assignment", "augmented_assignment", "delete_statement":
					l := a.ChildByFieldName("left")
					if l == nil || l.Id() == parent.Id() {
						consumed = false
					}
				}
			}
		}
	case "for_statement", "for_in_clause":
		if is("right") {
			consumed = direct
		}
	case "comparison_operator":
		consumed = direct
	// An argument of a Django call (`path('api/', (api, 'a', 'a'))`) or of a read.
	case "argument_list", "tuple", "keyword_argument":
		var call *sitter.Node
		cur := parent
		for i := 0; i < 3 && cur != nil; i++ {
			if cur.Kind() == "call" {
				call = cur
				break
			}
			cur = cur.Parent()
		}
		if call != nil {
			if c.isDjangoRoute(call) {
				consumed = true
			} else if f := call.ChildByFieldName("function"); f != nil && f.Kind() == "identifier" {
				switch c.text(f) {
				case "len", "print", "repr", "str", "bool", "enumerate", "iter":
					consumed = true
				}
			}
		}
	}
	if !consumed {
		c.unresolved(obligations.Route, syntax.Line(n), fmt.Sprintf(
			"%s is used where its patterns may change; the routes added or removed there are not enumerated", name))
	}
}

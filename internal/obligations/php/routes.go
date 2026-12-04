package php

// Laravel's routes: every `Route::` chain (get, post, put, patch, delete, options, any, match,
// view, redirect, resource, apiResource, resources, apiResources, singleton, apiSingleton,
// fallback), the groups around them (prefix, name, middleware, controller, the array form of
// Route::group) and the files they mount. routes/api.php is under /api, Laravel's default
// apiPrefix. A form the detector cannot read is an unenumerated route site.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

type routes struct{}

func (routes) Name() string                   { return "php-laravel-routes" }
func (routes) Lang() core.Lang                { return core.LangPHP }
func (routes) Families() []obligations.Family { return []obligations.Family{obligations.Route} }

func init() { obligations.RegisterDetector(routes{}) }

// group is what the groups around a route add to it.
type group struct {
	prefix     string
	name       string
	middleware []string
	controller string
}

var (
	verbs = map[string]string{"get": "GET", "post": "POST", "put": "PUT", "patch": "PATCH", "delete": "DELETE", "options": "OPTIONS", "any": "ANY"}
	// modifiers change the routes of the chain or of its group and register nothing.
	modifiers = map[string]bool{
		"prefix": true, "name": true, "as": true, "middleware": true, "controller": true, "domain": true,
		"withoutMiddleware": true, "scopeBindings": true, "withoutScopedBindings": true, "can": true,
		"where": true, "whereNumber": true, "whereAlpha": true, "whereAlphaNumeric": true, "whereUuid": true,
		"whereUlid": true, "whereIn": true, "missing": true, "withTrashed": true, "block": true,
		"lock": true, "only": true, "except": true, "names": true, "parameters": true, "shallow": true,
		"creatable": true, "destroyable": true, "defaults": true, "excludedMiddleware": true,
	}
	// notRoutes are the Route:: calls that configure the router without adding a route.
	notRoutes = map[string]bool{
		"pattern": true, "patterns": true, "bind": true, "model": true, "macro": true, "mixin": true,
		"middlewareGroup": true, "aliasMiddleware": true, "pushMiddlewareToGroup": true,
		"prependMiddlewareToGroup": true, "has": true, "current": true, "currentRouteName": true,
		"currentRouteAction": true, "is": true, "getRoutes": true, "resourceVerbs": true,
		"resourceParameters": true, "singularResourceParameters": true, "getCurrentRoute": true,
	}
	numeric = regexp.MustCompile(`^\[0-9\]\+$|^\\d\+$|^[0-9]\+$`)
)

// routeFileDefault is the prefix Laravel mounts a route file under when it loads it itself.
func routeFileDefault(path string) string {
	if path == "routes/api.php" {
		return "/api"
	}
	return ""
}

func (routes) Detect(f *obligations.File) obligations.Surface {
	var s obligations.Surface
	text := string(f.Source)
	if !strings.Contains(text, "Route::") && !strings.Contains(text, "Route ::") && !routerVariable.MatchString(text) && !strings.Contains(text, "loadRoutesFrom") && !strings.Contains(text, "withRouting") {
		return s
	}
	tree, why := parsed(f)
	if tree == nil {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Route, Line: 1, Reason: why})
		return s
	}
	if tree.HasError() {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Route, Line: 1, Reason: "the file has syntax errors: routes in it may be missing"})
	}
	d := &routeReader{src: f.Source, file: f.Path, s: &s}
	d.visit(tree.Root(), group{prefix: routeFileDefault(f.Path)})
	return s
}

var routerVariable = regexp.MustCompile(`\$(?:router|route|routes)\s*->\s*(?:get|post|put|patch|delete|options|any|match|resource|apiResource|group)\s*\(`)

type routeReader struct {
	src  []byte
	file string
	s    *obligations.Surface
	seen bool
}

func (d *routeReader) site(n *sitter.Node, format string, a ...any) {
	d.s.Unresolved = append(d.s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Route, Line: syntax.Line(n), Reason: fmt.Sprintf(format, a...)})
}

func (d *routeReader) recognise() {
	if !d.seen {
		d.seen = true
		d.s.Recognised = append(d.s.Recognised, obligations.Recognised{Family: obligations.Route, Name: "laravel"})
	}
}

// call is one call of a chain: `prefix('x')` in `Route::prefix('x')->group(...)`.
type call struct {
	name string
	node *sitter.Node
	args []*sitter.Node
}

// chain flattens `Route::a(..)->b(..)->c(..)` into a, b, c; ok is false when the chain does not
// start with a static call on Route.
func (d *routeReader) chain(n *sitter.Node) ([]call, bool) {
	var calls []call
	for n != nil {
		switch n.Kind() {
		case "member_call_expression", "nullsafe_member_call_expression":
			name := n.ChildByFieldName("name")
			if name == nil || name.Kind() != "name" {
				return nil, false
			}
			calls = append(calls, call{syntax.Text(name, d.src), n, args(n)})
			n = n.ChildByFieldName("object")
		case "scoped_call_expression":
			class, method, ok := staticCall(n, d.src)
			if !ok || class != "Route" {
				return nil, false
			}
			if name := n.ChildByFieldName("name"); name == nil || name.Kind() != "name" {
				return nil, false
			}
			calls = append(calls, call{method, n, args(n)})
			for i, j := 0, len(calls)-1; i < j; i, j = i+1, j-1 {
				calls[i], calls[j] = calls[j], calls[i]
			}
			return calls, true
		default:
			return nil, false
		}
	}
	return nil, false
}

// isChainTop: n is a call whose result is not the object of a further call.
func isChainTop(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return true
	}
	if p.Kind() == "member_call_expression" || p.Kind() == "nullsafe_member_call_expression" {
		obj := p.ChildByFieldName("object")
		return obj == nil || obj.Id() != n.Id()
	}
	return true
}

func (d *routeReader) visit(n *sitter.Node, g group) {
	switch n.Kind() {
	case "member_call_expression", "nullsafe_member_call_expression", "scoped_call_expression":
		if isChainTop(n) {
			if calls, ok := d.chain(n); ok {
				d.recognise()
				d.routeChain(calls, g)
				return
			}
			if n.Kind() == "scoped_call_expression" {
				if class, method, ok := staticCall(n, d.src); ok && class == "Route" {
					d.site(n, "`Route::%s` is called in a form the detector does not read", method)
					return
				}
			}
			if n.Kind() == "member_call_expression" {
				obj, name := n.ChildByFieldName("object"), n.ChildByFieldName("name")
				if obj != nil && name != nil && obj.Kind() == "variable_name" {
					v, m := syntax.Text(obj, d.src), syntax.Text(name, d.src)
					if (v == "$router" || v == "$route" || v == "$routes") && (verbs[m] != "" || m == "match" || m == "resource" || m == "apiResource" || m == "group") {
						d.site(n, "`%s->%s(...)` registers routes on a router object, which the detector does not follow", v, m)
					}
					if m == "loadRoutesFrom" {
						d.site(n, "`loadRoutesFrom` loads a route file from a provider: its prefix and middleware are not read")
					}
				}
			}
		}
		if n.Kind() == "member_call_expression" {
			if name := n.ChildByFieldName("name"); name != nil && syntax.Text(name, d.src) == "withRouting" {
				d.withRouting(n)
			}
		}
	}
	for _, k := range syntax.NamedChildren(n) {
		d.visit(k, g)
	}
}

// withRouting reads bootstrap/app.php's `->withRouting(web: ..., api: ..., apiPrefix: ...)`: a
// prefix other than /api for routes/api.php is a site, since the routes of that file are read
// under /api.
func (d *routeReader) withRouting(n *sitter.Node) {
	for _, a := range args(n) {
		switch argName(a, d.src) {
		case "apiPrefix":
			if p, ok := literal(value(a), d.src); !ok || "/"+strings.Trim(p, "/") != "/api" {
				d.site(a, "`apiPrefix` mounts routes/api.php under a prefix other than /api: its routes are read under /api")
			}
		case "health":
			if p, ok := literal(value(a), d.src); ok {
				d.s.Found = append(d.s.Found, obligations.Found{Family: obligations.Route, Name: "GET " + slash(join("", p)), Line: syntax.Line(a), Detail: "Laravel's health route (withRouting health:)"})
			} else {
				d.site(a, "the health route is not a string literal")
			}
		case "", "web", "api", "commands", "channels", "pages":
		case "then", "using":
			// Routes registered in the closure are read where the closure is.
		default:
			d.site(a, "`withRouting(%s: ...)` is not read", argName(a, d.src))
		}
	}
}

func (d *routeReader) routeChain(calls []call, g group) {
	// The modifiers before the call that registers, then that call, then what applies to it.
	local := g
	for i, c := range calls {
		switch {
		case c.name == "group":
			d.group(c, local)
			return
		case verbs[c.name] != "" || c.name == "match" || c.name == "view" || c.name == "redirect" || c.name == "permanentRedirect" || c.name == "fallback":
			d.single(c, calls[i+1:], local)
			return
		case c.name == "resource" || c.name == "apiResource" || c.name == "singleton" || c.name == "apiSingleton":
			d.resource(c, calls[i+1:], local)
			return
		case c.name == "resources" || c.name == "apiResources":
			d.resources(c, calls[i+1:], local)
			return
		case modifiers[c.name]:
			if !d.modify(c, &local) {
				return
			}
		case notRoutes[c.name] && i == 0:
			return
		default:
			d.site(c.node, "`%s` in a Route:: chain is not read", c.name)
			return
		}
	}
	// Modifiers alone register nothing.
}

// modify applies a modifier to the group; false when its value cannot be read (a site).
func (d *routeReader) modify(c call, g *group) bool {
	switch c.name {
	case "prefix":
		if len(c.args) != 1 {
			d.site(c.node, "`prefix` with %d arguments", len(c.args))
			return false
		}
		p, ok := literal(c.args[0], d.src)
		if !ok {
			d.site(c.node, "the prefix is not a string literal")
			return false
		}
		g.prefix = join(g.prefix, p)
	case "name", "as":
		if len(c.args) == 1 {
			if p, ok := literal(c.args[0], d.src); ok {
				g.name += p
			}
		}
	case "middleware":
		var all []string
		for _, a := range c.args {
			list, ok := stringList(a, d.src)
			if !ok {
				all = append(all, "?")
				continue
			}
			all = append(all, list...)
		}
		g.middleware = append(append([]string{}, g.middleware...), all...)
	case "controller":
		if len(c.args) == 1 {
			if list, ok := stringList(c.args[0], d.src); ok && len(list) == 1 {
				g.controller = list[0]
			}
		}
	}
	return true
}

// group reads `->group(function () { ... })`, `Route::group([options], function () { ... })`
// and a group that loads a file.
func (d *routeReader) group(c call, g group) {
	body := c.args
	if len(body) == 2 {
		pairs, keys, ok := arrayPairs(body[0], d.src)
		if !ok {
			d.site(c.node, "the options of Route::group are not a literal array")
			return
		}
		for _, k := range keys {
			v := pairs[k]
			switch k {
			case "prefix":
				p, ok := literal(v, d.src)
				if !ok {
					d.site(c.node, "the group's prefix is not a string literal")
					return
				}
				g.prefix = join(g.prefix, p)
			case "as":
				if p, ok := literal(v, d.src); ok {
					g.name += p
				}
			case "middleware":
				if list, ok := stringList(v, d.src); ok {
					g.middleware = append(append([]string{}, g.middleware...), list...)
				}
			case "namespace", "where", "domain", "excluded_middleware", "without_middleware", "scope_bindings":
			default:
				d.site(c.node, "the group option `%s` is not read", k)
			}
		}
		body = body[1:]
	}
	if len(body) != 1 {
		d.site(c.node, "`group` with %d arguments", len(c.args))
		return
	}
	v := value(body[0])
	switch {
	case v == nil:
		d.site(c.node, "an empty group")
	case v.Kind() == "anonymous_function" || v.Kind() == "arrow_function":
		if b := v.ChildByFieldName("body"); b != nil {
			d.visit(b, g)
		}
	default:
		if file, ok := routeFileArg(v, d.src); ok {
			if g.prefix != routeFileDefault(file) {
				d.site(c.node, "%s is mounted under `%s`: its routes are read under `%s`", file, slash(g.prefix), slash(routeFileDefault(file)))
			}
			return
		}
		d.site(c.node, "the group's routes are not in a closure the detector can read")
	}
}

var routeFile = regexp.MustCompile(`^routes/[\w./-]+\.php$`)

// routeFileArg reads `base_path('routes/x.php')` and `'routes/x.php'`.
func routeFileArg(n *sitter.Node, src []byte) (string, bool) {
	if s, ok := literal(n, src); ok {
		s = strings.TrimPrefix(s, "/")
		return s, routeFile.MatchString(s)
	}
	if n.Kind() == "function_call_expression" {
		fn := n.ChildByFieldName("function")
		if fn != nil && syntax.Text(fn, src) == "base_path" {
			if a := args(n); len(a) == 1 {
				if s, ok := literal(a[0], src); ok {
					s = strings.TrimPrefix(s, "/")
					return s, routeFile.MatchString(s)
				}
			}
		}
	}
	return "", false
}

func slash(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

// join adds a URI to a prefix as Laravel does: slashes trimmed, one between.
func join(prefix, uri string) string {
	parts := []string{}
	for _, p := range []string{prefix, uri} {
		if t := strings.Trim(p, "/"); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "/" + strings.Join(parts, "/")
}

// route is one route before its name is written.
type route struct {
	methods []string
	path    string
	handler string
	name    string
	mw      []string
	where   map[string]string
	node    *sitter.Node
}

// after applies what follows the registering call: name, middleware, where.
func (d *routeReader) after(r *route, rest []call) {
	for _, c := range rest {
		switch c.name {
		case "name", "as":
			if len(c.args) == 1 {
				if p, ok := literal(c.args[0], d.src); ok {
					r.name += p
				}
			}
		case "middleware":
			for _, a := range c.args {
				if list, ok := stringList(a, d.src); ok {
					r.mw = append(r.mw, list...)
				} else {
					r.mw = append(r.mw, "?")
				}
			}
		case "whereNumber", "whereUuid":
			conv := "int"
			if c.name == "whereUuid" {
				conv = "uuid"
			}
			for _, a := range c.args {
				if list, ok := stringList(a, d.src); ok {
					for _, p := range list {
						r.where[p] = conv
					}
				}
			}
		case "where":
			if len(c.args) == 2 {
				p, ok1 := literal(c.args[0], d.src)
				re, ok2 := literal(c.args[1], d.src)
				if ok1 && ok2 && numeric.MatchString(re) {
					r.where[p] = "int"
				}
			}
		}
	}
}

func (d *routeReader) handler(n *sitter.Node, g group) string {
	v := value(n)
	if v == nil {
		return ""
	}
	switch v.Kind() {
	case "anonymous_function", "arrow_function":
		return "closure"
	case "array_creation_expression":
		if list, ok := stringList(v, d.src); ok && len(list) == 2 {
			return list[0] + "@" + list[1]
		}
	case "class_constant_access_expression":
		return className(v, d.src) + " (invokable)"
	}
	if s, ok := literal(v, d.src); ok {
		if g.controller != "" && !strings.Contains(s, "@") {
			return g.controller + "@" + s
		}
		return s
	}
	return strings.Join(strings.Fields(syntax.Text(v, d.src)), " ")
}

// single reads a call that registers one route.
func (d *routeReader) single(c call, rest []call, g group) {
	r := route{node: c.node, where: map[string]string{}, name: g.name, mw: append([]string{}, g.middleware...)}
	uriAt := 0
	switch c.name {
	case "match":
		if len(c.args) < 2 {
			d.site(c.node, "`match` with %d arguments", len(c.args))
			return
		}
		methods, ok := stringList(c.args[0], d.src)
		if !ok {
			d.site(c.node, "the methods of `match` are not literal strings")
			return
		}
		for _, m := range methods {
			r.methods = append(r.methods, strings.ToUpper(m))
		}
		uriAt = 1
	case "view":
		r.methods = []string{"GET"}
	case "redirect", "permanentRedirect":
		r.methods = []string{"ANY"}
	case "fallback":
		if len(c.args) < 1 {
			d.site(c.node, "`fallback` with no handler")
			return
		}
		r.methods, r.path, r.handler = []string{"ANY"}, join(g.prefix, "*"), d.handler(c.args[0], g)
		d.after(&r, rest)
		d.emit(r, "fallback: answers what no route matches")
		return
	default:
		r.methods = []string{verbs[c.name]}
	}
	if len(c.args) <= uriAt {
		d.site(c.node, "`%s` with no URI", c.name)
		return
	}
	uri, ok := literal(c.args[uriAt], d.src)
	if !ok {
		d.site(c.node, "the URI of `%s` is not a string literal", c.name)
		return
	}
	r.path = join(g.prefix, uri)
	switch c.name {
	case "view":
		if len(c.args) > 1 {
			if v, ok := literal(c.args[1], d.src); ok {
				r.handler = "view " + v
			}
		}
	case "redirect", "permanentRedirect":
		if len(c.args) > 1 {
			if v, ok := literal(c.args[1], d.src); ok {
				r.handler = "redirect to " + v
			}
		}
	default:
		if len(c.args) > uriAt+1 {
			r.handler = d.handler(c.args[uriAt+1], g)
		} else if g.controller != "" {
			r.handler = g.controller + " (invokable)"
		}
	}
	d.after(&r, rest)
	d.emit(r, "")
}

type action struct {
	name, method, suffix string
	member               bool
}

var (
	resourceActions = []action{
		{"index", "GET", "", false}, {"create", "GET", "/create", false}, {"store", "POST", "", false},
		{"show", "GET", "", true}, {"edit", "GET", "/edit", true}, {"update", "PUT", "", true},
		{"update", "PATCH", "", true}, {"destroy", "DELETE", "", true},
	}
	singletonActions = []action{
		{"show", "GET", "", false}, {"edit", "GET", "/edit", false}, {"update", "PUT", "", false}, {"update", "PATCH", "", false},
	}
)

// resource expands Route::resource, apiResource, singleton and apiSingleton.
func (d *routeReader) resource(c call, rest []call, g group) {
	if len(c.args) < 2 {
		d.site(c.node, "`%s` with %d arguments", c.name, len(c.args))
		return
	}
	name, ok := literal(c.args[0], d.src)
	if !ok {
		d.site(c.node, "the resource name of `%s` is not a string literal", c.name)
		return
	}
	ctrl, ok := stringList(c.args[1], d.src)
	if !ok || len(ctrl) != 1 {
		d.site(c.node, "the controller of `%s` is not `Class::class` or a string", c.name)
		return
	}
	d.expand(c, rest, g, name, ctrl[0])
}

// resources reads Route::resources(['photos' => PhotoController::class, ...]).
func (d *routeReader) resources(c call, rest []call, g group) {
	if len(c.args) < 1 {
		d.site(c.node, "`%s` with no resources", c.name)
		return
	}
	pairs, keys, ok := arrayPairs(c.args[0], d.src)
	if !ok {
		d.site(c.node, "the resources of `%s` are not a literal array", c.name)
		return
	}
	single := call{name: "resource", node: c.node}
	if c.name == "apiResources" {
		single.name = "apiResource"
	}
	for _, k := range keys {
		ctrl, ok := stringList(pairs[k], d.src)
		if !ok || len(ctrl) != 1 {
			d.site(c.node, "the controller of resource `%s` is not `Class::class` or a string", k)
			continue
		}
		d.expand(single, rest, g, k, ctrl[0])
	}
}

func (d *routeReader) expand(c call, rest []call, g group, name, ctrl string) {
	actions := resourceActions
	singleton := c.name == "singleton" || c.name == "apiSingleton"
	if singleton {
		actions = singletonActions
	}
	keep := map[string]bool{}
	for _, a := range actions {
		keep[a.name] = !(c.name == "apiResource" || c.name == "apiSingleton") || (a.name != "create" && a.name != "edit")
	}
	params := map[string]string{}
	for _, r := range rest {
		switch r.name {
		case "only", "except":
			var list []string
			for _, a := range r.args {
				l, ok := stringList(a, d.src)
				if !ok {
					d.site(r.node, "the actions of `%s` are not literal strings", r.name)
					return
				}
				list = append(list, l...)
			}
			named := map[string]bool{}
			for _, a := range list {
				named[a] = true
			}
			for k := range keep {
				if r.name == "only" {
					keep[k] = keep[k] && named[k]
				} else {
					keep[k] = keep[k] && !named[k]
				}
			}
		case "parameters":
			pairs, keys, ok := arrayPairs(r.args[0], d.src)
			if !ok {
				d.site(r.node, "the parameters of the resource are not a literal array")
				return
			}
			for _, k := range keys {
				if v, ok := literal(pairs[k], d.src); ok {
					params[k] = v
				}
			}
		case "creatable":
			keep["create"], keep["store"], keep["destroy"] = c.name == "singleton", true, true
		case "destroyable":
			keep["destroy"] = true
		case "shallow":
			d.site(r.node, "a shallow nested resource is not expanded")
			return
		}
	}
	// `photos.comments` nests: /photos/{photo}/comments/{comment}.
	parts := strings.Split(name, ".")
	base := g.prefix
	for _, p := range parts[:len(parts)-1] {
		base = join(base, p+"/{"+param(p, params)+"}")
	}
	last := parts[len(parts)-1]
	collection := join(base, last)
	member := collection + "/{" + param(last, params) + "}"
	if singleton {
		member = collection
	}
	routeName := g.name + name + "."
	extra := []action{}
	if singleton && keep["create"] {
		extra = append(extra, action{"create", "GET", "/create", false}, action{"store", "POST", "", false})
	}
	if singleton && keep["destroy"] {
		extra = append(extra, action{"destroy", "DELETE", "", false})
	}
	for _, a := range append(append([]action{}, actions...), extra...) {
		if !keep[a.name] {
			continue
		}
		path := collection
		if a.member {
			path = member
		}
		r := route{methods: []string{a.method}, path: path + a.suffix, handler: ctrl + "@" + a.name, name: routeName + a.name,
			mw: append([]string{}, g.middleware...), where: map[string]string{}, node: c.node}
		d.after(&r, rest)
		d.emit(r, "")
	}
}

// param is a resource's route parameter: the singular of its name, as Laravel's Str::singular
// gives it for regular plurals, or the name `parameters` gives it.
func param(resource string, given map[string]string) string {
	if p, ok := given[resource]; ok {
		return p
	}
	s := strings.ReplaceAll(resource, "-", "_")
	switch {
	case strings.HasSuffix(s, "ies"):
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "sses"), strings.HasSuffix(s, "xes"), strings.HasSuffix(s, "ches"), strings.HasSuffix(s, "shes"):
		return s[:len(s)-2]
	case strings.HasSuffix(s, "ss"):
		return s
	case strings.HasSuffix(s, "s"):
		return s[:len(s)-1]
	}
	return s
}

var paramRe = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(?::([A-Za-z_][A-Za-z0-9_]*))?(\?)?\}`)

// emit writes one obligation per method and per optional-parameter variant.
func (d *routeReader) emit(r route, note string) {
	var details []string
	if note != "" {
		details = append(details, note)
	}
	if r.handler != "" {
		details = append(details, "handler "+r.handler)
	}
	if r.name != "" {
		details = append(details, "name "+r.name)
	}
	if len(r.mw) > 0 {
		details = append(details, "middleware "+strings.Join(r.mw, ", "))
	}
	var bound []string
	// `{post:slug}` binds by a column; `{id?}` is optional; a where makes `{id:int}`.
	segs := strings.Split(strings.TrimPrefix(slash(r.path), "/"), "/")
	firstOptional := -1
	for i, s := range segs {
		segs[i] = paramRe.ReplaceAllStringFunc(s, func(m string) string {
			g := paramRe.FindStringSubmatch(m)
			if g[2] != "" {
				bound = append(bound, g[1]+" by "+g[2])
			}
			if g[3] != "" && firstOptional < 0 {
				firstOptional = i
			}
			if conv, ok := r.where[g[1]]; ok {
				return "{" + g[1] + ":" + conv + "}"
			}
			return "{" + g[1] + "}"
		})
	}
	if len(bound) > 0 {
		sort.Strings(bound)
		details = append(details, "binds "+strings.Join(bound, ", "))
	}
	paths := []string{"/" + strings.Join(segs, "/")}
	if firstOptional >= 0 {
		paths = nil
		for n := firstOptional; n <= len(segs); n++ {
			paths = append(paths, "/"+strings.Join(segs[:n], "/"))
		}
		details = append(details, "optional parameters: one route per length")
	}
	for _, m := range r.methods {
		for _, p := range paths {
			d.s.Found = append(d.s.Found, obligations.Found{Family: obligations.Route, Name: m + " " + p, Line: syntax.Line(r.node), Detail: strings.Join(details, "; ")})
		}
	}
}

package python

// The mount prefixes of routes: Flask's `Blueprint(url_prefix=...)` and `register_blueprint`,
// FastAPI's `APIRouter(prefix=...)` and `include_router`, Starlette's `Mount` and `mount`,
// aiohttp's `add_subapp` and `add_routes`. The port of rust-anything's `python/mounts.rs`.
//
// The mounts are read once, before the walk and without depending on statement order: each
// object that carries routes (a "container") gets the list of prefixes under which it is
// served, composed by the framework's join rule. What does not compose (a computed prefix, a
// mount in another file, an unknown parent, a name assigned twice) leaves the path relative,
// marked in the detail, and a site that says so.

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// relativeMark is the detail of a route whose path is relative to a prefix that was not read
// (the same text as the TS/JS detector).
const relativeMark = "relative to a mount prefix that was not read"

// mountTail is the end of the reason of each mount site.
const mountTail = "listed paths under it are relative"

const (
	// maxNesting is how many nested mounts are followed at most.
	maxNesting = 16
	// maxPrefixes is how many composed prefixes are kept at most per container, and mounts per
	// child.
	maxPrefixes = 64
	// maxItems is how many items of route lists are read at most.
	maxItems = 20000
)

// piece is a prefix value: a literal, or the text of a computed expression.
type piece struct {
	literal bool
	text    string
}

// ownPrefix is a prefix with its keyword.
type ownPrefix struct {
	keyword string
	piece   piece
}

type joinKind int

const (
	// joinFlask: `register_blueprint(bp, url_prefix=...)`: the mount's prefix replaces the
	// constructor's, then is joined to the parent's by a single slash.
	joinFlask joinKind = iota
	// joinInclude: `include_router(r, prefix=...)`: parent + mount prefix + router prefix.
	joinInclude
	// joinMount: `Mount("/m", ...)`, `app.mount("/m", sub)`: parent + path without a trailing
	// slash.
	joinMount
	// joinSubapp: `add_subapp("/p", sub)`: parent + prefix without a trailing slash.
	joinSubapp
	// joinSame: `add_routes(table)`, `Mount(app=sub)`: the routes pass through unchanged.
	joinSame
)

// container is an object that carries routes.
type container struct {
	library string
	// needsMount: a Blueprint, an APIRouter or a `Mount` serves nothing until it is mounted.
	needsMount bool
	// own is the constructor's prefix, with its keyword.
	own  *ownPrefix
	name string
	line int
	// assignments is how many times the name is assigned in the file.
	assignments int
	// constructors is how many constructor calls are filed under this name.
	constructors int
	// pseudo: an object that the file does not build (parameter, import): its prefix is unknown.
	pseudo bool
}

type edge struct {
	parent string
	at     *ownPrefix
	join   joinKind
	line   int
}

// optStr is an optional string: a prefix (`None`: no prefix, Flask's form).
type optStr struct {
	ok bool
	s  string
}

func (o optStr) less(p optStr) bool {
	if o.ok != p.ok {
		return !o.ok
	}
	return o.s < p.s
}

func sortOpt(list []optStr) []optStr {
	sort.SliceStable(list, func(i, j int) bool { return list[i].less(list[j]) })
	out := list[:0]
	for i, x := range list {
		if i == 0 || x != list[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// siteAt is a place and a reason.
type siteAt struct {
	line   int
	reason string
}

func sortSites(list []siteAt) []siteAt {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].line != list[j].line {
			return list[i].line < list[j].line
		}
		return list[i].reason < list[j].reason
	})
	out := list[:0]
	for i, x := range list {
		if i == 0 || x != list[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// resolution: the prefixes of a container, those that are relative to a prefix that was not
// read, and the reasons of the branches that are not composed.
type resolution struct {
	prefixes []optStr
	relative []optStr
	open     []siteAt
}

type mountsState struct {
	containers map[string]*container
	// edges are the mounts of each container, by key of the child.
	edges map[string][]edge
	// members are the routes attached by syntax (`Route` in a `Mount`, `web.get` in
	// `add_routes`): their containers, by identity of the call.
	members map[uintptr][]string
	// constructors is the container of each constructor call.
	constructors map[uintptr]string
	resolved     map[string]resolution
	// used are the containers with a route listed here while a branch does not compose.
	used map[string]bool
	// sites are reported no matter what.
	sites []siteAt
}

func (s *mountsState) ensure() {
	if s.containers == nil {
		s.containers = map[string]*container{}
		s.edges = map[string][]edge{}
		s.members = map[uintptr][]string{}
		s.constructors = map[uintptr]string{}
		s.resolved = map[string]resolution{}
		s.used = map[string]bool{}
	}
}

func (s *mountsState) addEdge(child string, e edge) {
	if len(s.edges[child]) < maxPrefixes {
		s.edges[child] = append(s.edges[child], e)
	}
}

// pseudoContainer files a container that the file does not build, named by its text.
func (s *mountsState) pseudoContainer(name string, at int) string {
	k := "?" + name
	if _, ok := s.containers[k]; !ok {
		s.containers[k] = &container{needsMount: true, name: name, line: at, assignments: 1, pseudo: true}
	}
	return k
}

func (s *mountsState) resolve(key string) resolution {
	var stack []string
	return s.resolveAt(key, &stack)
}

func (s *mountsState) resolveAt(key string, stack *[]string) resolution {
	if done, ok := s.resolved[key]; ok {
		return done
	}
	c, ok := s.containers[key]
	if !ok {
		return resolution{prefixes: []optStr{{}}}
	}
	name := c.name
	library, needsMount, at, pseudo := c.library, c.needsMount, c.line, c.pseudo
	own := c.own
	reassigned := c.assignments > 1
	rebuilt := c.constructors > 1
	for _, k := range *stack {
		if k == key {
			return resolution{relative: []optStr{{}}, open: []siteAt{{at, fmt.Sprintf("the mounts of %s form a cycle or nest too deeply; %s", name, mountTail)}}}
		}
	}
	if len(*stack) >= maxNesting {
		return resolution{relative: []optStr{{}}, open: []siteAt{{at, fmt.Sprintf("the mounts of %s form a cycle or nest too deeply; %s", name, mountTail)}}}
	}
	edges := s.edges[key]
	var ownLiteral optStr
	if own != nil && own.piece.literal {
		ownLiteral = optStr{true, own.piece.text}
	}
	var out resolution
	switch {
	case pseudo:
		out.relative = append(out.relative, optStr{})
		out.open = append(out.open, siteAt{at, fmt.Sprintf("%s is not built in this file and may be mounted under a prefix; %s", name, mountTail)})
	case own != nil && !own.piece.literal:
		out.relative = append(out.relative, optStr{})
		out.open = append(out.open, siteAt{at, fmt.Sprintf("%s has a prefix that is not a literal (%s=%s); %s", name, own.keyword, own.piece.text, mountTail)})
	case reassigned && (needsMount || own != nil || rebuilt || len(edges) > 0):
		// The name denotes several objects: which one is mounted where cannot be read.
		out.relative = append(out.relative, ownLiteral)
		out.open = append(out.open, siteAt{at, fmt.Sprintf("%s is assigned more than once; which object is mounted where is not known; %s", name, mountTail)})
	default:
		if len(edges) == 0 {
			if needsMount {
				out.relative = append(out.relative, ownLiteral)
				described := name
				if ownLiteral.ok && ownLiteral.s != "" {
					described = fmt.Sprintf("%s (prefix \"%s\")", name, ownLiteral.s)
				}
				out.open = append(out.open, siteAt{at, fmt.Sprintf("%s is not mounted in this file; %s", described, mountTail)})
			} else {
				out.prefixes = append(out.prefixes, optStr{})
			}
		}
		*stack = append(*stack, key)
		for _, e := range edges {
			var mountedAt optStr
			if e.at != nil {
				if !e.at.piece.literal {
					out.open = append(out.open, siteAt{e.line, fmt.Sprintf("%s is mounted under a prefix that is not a literal (%s=%s); %s", name, e.at.keyword, e.at.piece.text, mountTail)})
					// FastAPI keeps the router's prefix behind the mount's.
					if e.join == joinInclude {
						out.relative = append(out.relative, ownLiteral)
					} else {
						out.relative = append(out.relative, optStr{})
					}
					continue
				}
				mountedAt = optStr{true, e.at.piece.text}
			}
			parent := s.resolveAt(e.parent, stack)
			out.open = append(out.open, parent.open...)
			type branch struct {
				p        optStr
				relative bool
			}
			var branches []branch
			for _, p := range parent.prefixes {
				branches = append(branches, branch{p, false})
			}
			for _, p := range parent.relative {
				branches = append(branches, branch{p, true})
			}
			for _, b := range branches {
				prefix, why, failed := joinPrefix(e.join, library, b.p, mountedAt, ownLiteral)
				if failed {
					out.open = append(out.open, siteAt{e.line, fmt.Sprintf("%s is mounted under prefix %s; %s", name, why, mountTail)})
					continue
				}
				if b.relative {
					if len(out.relative) < maxPrefixes {
						out.relative = append(out.relative, prefix)
					}
				} else if len(out.prefixes) < maxPrefixes {
					out.prefixes = append(out.prefixes, prefix)
				}
			}
		}
		*stack = (*stack)[:len(*stack)-1]
	}
	out.prefixes = sortOpt(out.prefixes)
	out.relative = sortOpt(out.relative)
	out.open = sortSites(out.open)
	s.resolved[key] = out
	return out
}

// hasPrefixWritten: the container has a prefix written somewhere: if it does not compose, a
// site says so even with no route listed here (its routes may be declared in another file).
func (s *mountsState) hasPrefixWritten(key string) bool {
	given := func(p *ownPrefix) bool {
		if p == nil {
			return false
		}
		return !p.piece.literal || p.piece.text != ""
	}
	if c, ok := s.containers[key]; ok && given(c.own) {
		return true
	}
	for _, e := range s.edges[key] {
		if given(e.at) {
			return true
		}
	}
	return false
}

// joinPrefix composes the parent's prefix with the mount, per framework; failed is set when the
// framework refuses the prefix (the application does not start).
func joinPrefix(j joinKind, library string, parent, at, own optStr) (prefix optStr, why string, failed bool) {
	base := parent.s
	switch j {
	case joinFlask:
		// `BlueprintSetupState`: the mount's prefix, otherwise the constructor's, joined to the
		// parent's by a single slash when both are given.
		bp := own
		if at.ok {
			bp = at
		}
		if bp.ok && bp.s == "" {
			bp = optStr{}
		}
		par := parent
		if par.ok && par.s == "" {
			par = optStr{}
		}
		switch {
		case par.ok && bp.ok:
			return optStr{true, strings.TrimRight(par.s, "/") + "/" + strings.TrimLeft(bp.s, "/")}, "", false
		case !par.ok:
			return bp, "", false
		}
		return par, "", false
	case joinInclude:
		// FastAPI refuses a prefix that does not start with `/` or that ends with `/`.
		for _, p := range []optStr{at, own} {
			if p.ok && p.s != "" && (!strings.HasPrefix(p.s, "/") || strings.HasSuffix(p.s, "/")) {
				return optStr{}, fmt.Sprintf("\"%s\", which %s refuses", p.s, library), true
			}
		}
		return optStr{true, base + at.s + own.s}, "", false
	case joinMount:
		path := at.s
		if path != "" && !strings.HasPrefix(path, "/") {
			return optStr{}, fmt.Sprintf("\"%s\", which starlette refuses", path), true
		}
		return optStr{true, base + strings.TrimRight(path, "/") + own.s}, "", false
	case joinSubapp:
		given := at.s
		prefix := strings.TrimRight(given, "/")
		if prefix == "" || !strings.HasPrefix(prefix, "/") {
			return optStr{}, fmt.Sprintf("\"%s\", which aiohttp refuses", given), true
		}
		return optStr{true, base + prefix}, "", false
	}
	return parent, "", false
}

// compose is the path of a route under a prefix: the join of `BlueprintSetupState.add_url_rule`
// for Flask, concatenation for the others.
func compose(library string, prefix optStr, path string) string {
	if !prefix.ok {
		return path
	}
	if library == "flask" {
		if path == "" {
			return prefix.s
		}
		return strings.TrimRight(prefix.s, "/") + "/" + strings.TrimLeft(path, "/")
	}
	return prefix.s + path
}

// relativeDetail is the detail of a relative route: the handler, then the mark.
func relativeDetail(detail string) string {
	if detail != "" {
		return detail + "; " + relativeMark
	}
	return relativeMark
}

// slot is where a constructor takes its prefix or its routes: keyword, and position when the
// argument can be positional (-1 otherwise).
type slot struct {
	keyword string
	index   int
}

// shape is what a framework constructor builds: whether it must be mounted, its prefix, its
// routes.
func shape(library, name string) (needsMount bool, prefix, routes *slot) {
	switch {
	// `Blueprint(name, import_name, static_folder, static_url_path, template_folder, url_prefix,
	// ...)`.
	case library == "flask" && name == "Blueprint":
		return true, &slot{"url_prefix", 5}, nil
	// `APIRouter(*, prefix=..., routes=...)`: everything is named.
	case library == "fastapi" && name == "APIRouter":
		return true, &slot{"prefix", -1}, &slot{"routes", -1}
	case library == "fastapi":
		return false, nil, &slot{"routes", -1}
	// `Starlette(debug=False, routes=None, ...)`, `Router(routes=None, ...)`.
	case library == "starlette" && name == "Starlette":
		return false, nil, &slot{"routes", 1}
	case library == "starlette":
		return false, nil, &slot{"routes", 0}
	}
	return false, nil, nil
}

// slotArg is the argument a slot names.
func slotArg(a args, s slot) *sitter.Node {
	if s.index >= 0 {
		return a.get(s.index, s.keyword)
	}
	return a.keyword(s.keyword)
}

// pieceOf is a prefix given as an argument: a literal, a computed expression, nothing for `None`.
func (c *ctx) pieceOf(n *sitter.Node) (piece, bool) {
	if n == nil || n.Kind() == "none" {
		return piece{}, false
	}
	if s, ok := literalString(n, c.src); ok {
		return piece{true, s}, true
	}
	return piece{false, clip(c.text(n))}, true
}

// webConstructor is the framework constructor that a call denotes, with its name.
func (c *ctx) webConstructor(call *sitter.Node) (library, name string, ok bool) {
	f := call.ChildByFieldName("function")
	if f == nil {
		return "", "", false
	}
	q := c.qualify(f)
	if q == "" {
		return "", "", false
	}
	v, ok := constructed(q, int(call.Id()))
	if !ok || v.kind != varWeb {
		return "", "", false
	}
	return v.lib, last(q), true
}

func (c *ctx) qualifiedLast(call *sitter.Node) (string, string, bool) {
	q := c.callQualified(call)
	if q == "" {
		return "", "", false
	}
	return head(q), last(q), true
}

// isMount: `Mount(...)` of Starlette or FastAPI.
func (c *ctx) isMount(call *sitter.Node) bool {
	h, name, ok := c.qualifiedLast(call)
	return ok && (h == "starlette" || h == "fastapi") && name == "Mount"
}

// isMemberRoute: `Route`, `WebSocketRoute`, `APIRoute`, `APIWebSocketRoute` of Starlette or
// FastAPI, or aiohttp's `web.get(...)`.
func (c *ctx) isMemberRoute(call *sitter.Node) bool {
	h, name, ok := c.qualifiedLast(call)
	if !ok {
		return false
	}
	switch h {
	case "starlette", "fastapi":
		return in([]string{"Route", "WebSocketRoute", "APIRoute", "APIWebSocketRoute"}, name)
	case "aiohttp":
		return in([]string{"get", "post", "put", "patch", "delete", "head", "options", "view", "route"}, name)
	}
	return false
}

// mountKey is the key of the container that a receiver denotes: `app.router` is the
// application.
func (c *ctx) mountKey(receiver *sitter.Node) string {
	if receiver.Kind() == "attribute" {
		if a := receiver.ChildByFieldName("attribute"); a != nil && c.text(a) == "router" {
			if o := receiver.ChildByFieldName("object"); o != nil {
				if found := c.mountKey(o); found != "" {
					return found
				}
			}
		}
	}
	if receiver.Kind() == "call" {
		return c.mounts.constructors[receiver.Id()]
	}
	k := c.varKey(receiver)
	if k == "" {
		return ""
	}
	if _, ok := c.mounts.containers[k]; ok {
		return k
	}
	return ""
}

// routePlace are the containers of a route declared by `call`: those that receive it in a list,
// or the method's receiver when it is a container. Empty: the route is at the root.
func (c *ctx) routePlace(call *sitter.Node) []string {
	if m, ok := c.mounts.members[call.Id()]; ok {
		return m
	}
	if receiver, _, ok := methodCall(call, c.src); ok {
		if k := c.mountKey(receiver); k != "" {
			return []string{k}
		}
	}
	return nil
}

// receiverPlace is the container of a route method's receiver taken as a value (`get =
// app.get`).
func (c *ctx) receiverPlace(receiver *sitter.Node) []string {
	if k := c.mountKey(receiver); k != "" {
		return []string{k}
	}
	return nil
}

type mountedPath struct {
	path     string
	relative bool
}

// mountedPaths are the paths of a route declared in `place`: one per composed prefix, and the
// relative paths (marked) of the branches that do not compose.
func (c *ctx) mountedPaths(place []string, path string) []mountedPath {
	if len(place) == 0 {
		return []mountedPath{{path, false}}
	}
	c.mounts.ensure()
	var out []mountedPath
	for _, key := range place {
		r := c.mounts.resolve(key)
		library := ""
		if ct, ok := c.mounts.containers[key]; ok {
			library = ct.library
		}
		for _, p := range r.prefixes {
			out = append(out, mountedPath{compose(library, p, path), false})
		}
		for _, p := range r.relative {
			out = append(out, mountedPath{compose(library, p, path), true})
		}
		if len(r.open) > 0 {
			c.mounts.used[key] = true
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].path != out[j].path {
			return out[i].path < out[j].path
		}
		return !out[i].relative && out[j].relative
	})
	uniq := out[:0]
	for i, x := range out {
		if i == 0 || x != out[i-1] {
			uniq = append(uniq, x)
		}
	}
	return uniq
}

// mountsFinish reports the sites of the mounts: those of the containers with a route listed as
// relative, those of written prefixes that do not compose, and those reported while reading.
func (c *ctx) mountsFinish() {
	c.mounts.ensure()
	keys := c.sortedContainerKeys()
	sites := c.mounts.sites
	c.mounts.sites = nil
	for _, key := range keys {
		if c.mounts.used[key] || c.mounts.hasPrefixWritten(key) {
			sites = append(sites, c.mounts.resolve(key).open...)
		}
	}
	for _, s := range sortSites(sites) {
		c.unresolved(obligations.Route, s.line, s.reason)
	}
}

func (c *ctx) sortedContainerKeys() []string {
	keys := make([]string, 0, len(c.mounts.containers))
	for k := range c.mounts.containers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// readMounts reads the containers and the mounts of the file, before the walk.
func (c *ctx) readMounts() {
	framework := false
	for _, m := range []string{"flask", "quart", "fastapi", "starlette", "aiohttp"} {
		framework = framework || c.imp.has(m)
	}
	if !framework {
		return
	}
	c.mounts.ensure()
	var calls, assignments []*sitter.Node
	syntax.Walk(c.root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call":
			calls = append(calls, n)
		case "assignment", "augmented_assignment":
			assignments = append(assignments, n)
		}
		return true
	})
	// The containers: each constructor call, under the name that receives it or its identity.
	counts := map[string]int{}
	assigned := map[uintptr]string{}
	for _, a := range assignments {
		left := a.ChildByFieldName("left")
		if left == nil {
			continue
		}
		k := c.varKey(left)
		if k == "" {
			continue
		}
		counts[k]++
		if a.Kind() == "assignment" {
			if right := a.ChildByFieldName("right"); right != nil && right.Kind() == "call" {
				assigned[right.Id()] = k
			}
		}
	}
	for _, call := range calls {
		at := syntax.Line(call)
		if library, name, ok := c.webConstructor(call); ok {
			needsMount, prefix, _ := shape(library, name)
			a := readArgs(call, c.src)
			var own *ownPrefix
			if prefix != nil {
				if p, ok := c.pieceOf(slotArg(a, *prefix)); ok {
					own = &ownPrefix{prefix.keyword, p}
				}
			}
			k, display := assigned[call.Id()], ""
			if k != "" {
				display = shown(k)
			} else {
				k = fmt.Sprintf("#%d", call.Id())
				display = name + "(...)"
			}
			assignmentCount := counts[k]
			if assignmentCount == 0 {
				assignmentCount = 1
			}
			constructors := 1
			if prev, ok := c.mounts.containers[k]; ok {
				constructors = prev.constructors + 1
			}
			c.mounts.constructors[call.Id()] = k
			c.mounts.containers[k] = &container{
				library: library, needsMount: needsMount, own: own, name: display, line: at,
				assignments: assignmentCount, constructors: constructors,
			}
		} else if c.isMount(call) {
			path := readArgs(call, c.src).get(0, "path")
			shownPath := ""
			if path != nil {
				shownPath = clip(c.text(path))
			}
			k := fmt.Sprintf("#%d", call.Id())
			c.mounts.constructors[call.Id()] = k
			c.mounts.containers[k] = &container{
				library: "starlette", needsMount: true, name: fmt.Sprintf("Mount(%s)", shownPath), line: at,
				assignments: 1, constructors: 1,
			}
		}
	}
	// The mounts and the routes attached by syntax.
	for _, call := range calls {
		if k, ok := c.mounts.constructors[call.Id()]; ok {
			if c.isMount(call) {
				c.readMountCall(call, k)
			} else if library, name, ok := c.webConstructor(call); ok {
				c.readConstructorRoutes(call, k, library, name)
			}
		}
		if receiver, method, ok := methodCall(call, c.src); ok {
			c.readMountMethod(call, receiver, method)
		}
	}
	for _, k := range c.sortedContainerKeys() {
		c.mounts.resolve(k)
	}
}

// readConstructorRoutes: `Starlette(routes=[...])`, `Router(routes=[...])`,
// `FastAPI(routes=[...])`.
func (c *ctx) readConstructorRoutes(call *sitter.Node, k, library, name string) {
	_, _, routes := shape(library, name)
	if routes == nil {
		return
	}
	node := slotArg(readArgs(call, c.src), *routes)
	if node == nil {
		return
	}
	if name == "APIRouter" {
		// The routes passed to the constructor do not have the router's prefix, but take that of
		// `include_router`: their place cannot be read.
		place := c.mounts.pseudoContainer(name+"(routes=...)", syntax.Line(call))
		c.readRouteList(node, place, false)
		return
	}
	c.readRouteList(node, k, false)
}

// readMountCall: `Mount("/m", routes=[...])` or `Mount("/m", app=sub)`.
func (c *ctx) readMountCall(call *sitter.Node, k string) {
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	if routes := a.get(2, "routes"); routes != nil {
		c.readRouteList(routes, k, true)
	}
	app := a.get(1, "app")
	if app == nil {
		return
	}
	if child := c.mountKey(app); child != "" {
		c.mounts.addEdge(child, edge{parent: k, join: joinSame, line: at})
		return
	}
	name := ""
	if ct, ok := c.mounts.containers[k]; ok {
		name = ct.name
	}
	c.mounts.sites = append(c.mounts.sites, siteAt{at, fmt.Sprintf(
		"routes of %s, which are not read here, are mounted under a prefix (%s); %s", clip(c.text(app)), name, mountTail)})
}

// readRouteList reads the items of a route list attached to the container `k`: `Route` and
// `web.get` become members of it, a `Mount` is mounted in it. A list that is not read whole
// leaves a site when it is under a prefix.
func (c *ctx) readRouteList(node *sitter.Node, k string, prefixed bool) {
	items, whole := c.listItems(node)
	if !whole && prefixed {
		c.mounts.sites = append(c.mounts.sites, siteAt{syntax.Line(node), fmt.Sprintf(
			"routes mounted under a prefix are given by %s, which is not a literal list; %s", clip(c.text(node)), mountTail)})
	}
	for _, item := range items {
		item = c.throughName(item)
		if item.Kind() != "call" {
			continue
		}
		switch {
		case c.isMemberRoute(item):
			members := c.mounts.members[item.Id()]
			if !in(members, k) && len(members) < maxPrefixes {
				c.mounts.members[item.Id()] = append(members, k)
			}
		case c.isMount(item):
			p, ok := c.pieceOf(readArgs(item, c.src).get(0, "path"))
			if !ok {
				p = piece{false, "None"}
			}
			c.mounts.addEdge(fmt.Sprintf("#%d", item.Id()), edge{
				parent: k, at: &ownPrefix{"path", p}, join: joinMount, line: syntax.Line(item),
			})
		}
	}
}

// throughName: a name assigned once at module level to a call: that call (`m = Mount(...)` then
// `routes=[m]`).
func (c *ctx) throughName(n *sitter.Node) *sitter.Node {
	if n.Kind() != "identifier" {
		return n
	}
	as := c.moduleAssignments(c.text(n))
	if len(as) == 1 && as[0].simple && as[0].node.Kind() == "call" {
		return as[0].node
	}
	return n
}

type assignedValue struct {
	node *sitter.Node
	// simple is an assignment (`=`, not `+=`).
	simple bool
}

// moduleAssignments are the assignments of a name at module level: the value, and whether it is
// a simple assignment.
func (c *ctx) moduleAssignments(name string) []assignedValue {
	var out []assignedValue
	for _, a := range c.moduleAssignmentNodes("assignment", "augmented_assignment") {
		if !c.assignedTo(a, name) {
			continue
		}
		if r := a.ChildByFieldName("right"); r != nil {
			out = append(out, assignedValue{r, a.Kind() == "assignment"})
		}
	}
	return out
}

// listItems are the items of a literal list, or of lists assigned to a name at module level;
// whole is false when part of it cannot be read.
func (c *ctx) listItems(node *sitter.Node) (items []*sitter.Node, whole bool) {
	literal := func(list *sitter.Node) []*sitter.Node {
		var out []*sitter.Node
		for _, n := range syntax.NamedChildren(list) {
			if n.Kind() != "comment" && len(out) < maxItems {
				out = append(out, n)
			}
		}
		return out
	}
	switch node.Kind() {
	case "list", "tuple":
		return literal(node), true
	case "identifier":
		assigned := c.moduleAssignments(c.text(node))
		whole = len(assigned) > 0
		for _, a := range assigned {
			if a.node.Kind() == "list" || a.node.Kind() == "tuple" {
				items = append(items, literal(a.node)...)
			} else {
				whole = false
			}
		}
		return items, whole
	}
	return nil, false
}

// readMountMethod reads `register_blueprint`, `include_router`, `mount`, `add_subapp`,
// `add_routes`.
func (c *ctx) readMountMethod(call, receiver *sitter.Node, method string) {
	parent := c.mountKey(receiver)
	library, known := "", false
	if parent != "" {
		if ct, ok := c.mounts.containers[parent]; ok {
			library, known = ct.library, true
		}
	}
	// A receiver that the file does not build counts for the imported framework.
	fits := func(l string, modules ...string) bool {
		if known {
			return library == l
		}
		for _, m := range modules {
			if c.imp.has(m) {
				return true
			}
		}
		return false
	}
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	var child, prefix *sitter.Node
	var kw string
	var j joinKind
	switch {
	case method == "register_blueprint" && fits("flask", "flask", "quart"):
		child, prefix, kw, j = a.get(0, "blueprint"), a.keyword("url_prefix"), "url_prefix", joinFlask
	case method == "include_router" && fits("fastapi", "fastapi"):
		child, prefix, kw, j = a.get(0, "router"), a.keyword("prefix"), "prefix", joinInclude
	case method == "mount" && known && (library == "starlette" || library == "fastapi"):
		child, prefix, kw, j = a.get(1, "app"), a.get(0, "path"), "path", joinMount
	case method == "add_subapp" && fits("aiohttp", "aiohttp"):
		child, prefix, kw, j = a.get(1, "subapp"), a.get(0, "prefix"), "prefix", joinSubapp
	case method == "add_routes" && fits("aiohttp", "aiohttp"):
		routes := a.get(0, "routes")
		if routes == nil {
			return
		}
		p := c.parentKey(parent, receiver, at)
		if table := c.mountKey(routes); table != "" {
			c.mounts.addEdge(table, edge{parent: p, join: joinSame, line: at})
		} else {
			c.readRouteList(routes, p, false)
		}
		return
	default:
		return
	}
	if child == nil {
		return
	}
	pc, hasPiece := c.pieceOf(prefix)
	if ck := c.mountKey(child); ck != "" {
		p := c.parentKey(parent, receiver, at)
		var e edge
		e = edge{parent: p, join: j, line: at}
		if hasPiece {
			e.at = &ownPrefix{kw, pc}
		}
		c.mounts.addEdge(ck, e)
		return
	}
	// A child that is not read here (imported, `StaticFiles(...)`): its routes are read
	// elsewhere, without the prefix written here.
	var shownPrefix string
	switch {
	case !hasPiece:
		return
	case pc.literal && pc.text == "":
		return
	case pc.literal:
		shownPrefix = fmt.Sprintf("%s \"%s\"", kw, pc.text)
	default:
		shownPrefix = fmt.Sprintf("%s=%s", kw, pc.text)
	}
	c.mounts.sites = append(c.mounts.sites, siteAt{at, fmt.Sprintf(
		"routes of %s, which are not read here, are mounted under a prefix (%s); %s", clip(c.text(child)), shownPrefix, mountTail)})
}

// parentKey is the key of a mount's parent: the container, or a receiver that the file does not
// build.
func (c *ctx) parentKey(parent string, receiver *sitter.Node, at int) string {
	if parent != "" {
		return parent
	}
	name := key(receiver, c.src)
	if name == "" {
		name = clip(c.text(receiver))
	}
	return c.mounts.pseudoContainer(name, at)
}

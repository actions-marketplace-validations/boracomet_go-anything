package ts

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Mounted routers and their prefixes, resolved when the file has been read. The reference is
// `ts/mounts.rs`: express's `app.use("/api", router)`, koa-router's `new Router({ prefix })` and
// `router.use("/x", r.routes())`, fastify's `register(plugin, { prefix })`, hono's `basePath` and
// `route("/x", sub)`.
//
// Routes are listed only once the whole file is read: the order of statements does not matter. A
// route set on an object created here (an application, a router, a plugin written in place)
// climbs its mounts up to an application and takes the path composed by the rule of its
// framework. A mount that cannot be followed (computed prefix, unknown parent, child that comes
// from elsewhere, path that cannot be composed) keeps its site, and the route keeps its relative
// path, marked as such.

const (
	// rtRelative is the detail of a route whose path is relative to a prefix that was not read.
	rtRelative = "relative to a mount prefix that was not read"
	// rtUnknownReceiver is the detail of a route set on an object whose origin is not known.
	rtUnknownReceiver = "receiver of unknown origin"
)

// rtMaxMounts: beyond this depth of mounts, the path stays relative.
const rtMaxMounts = 64

// rtKey is the key of an expression: its start and its end, so that `new Hono()` and `new
// Hono().basePath("/api")`, which start at the same place, stay distinct.
func rtKey(n *sitter.Node) uint64 { return uint64(n.StartByte())<<32 | uint64(n.EndByte()) }

// rtKit is the framework of an object created here, which sets how a prefix and a path are
// joined.
type rtKit int

const (
	rtKitNone rtKit = iota
	rtKitExpress
	rtKitKoa
	rtKitFastify
	rtKitHono
)

// rtRole: an application is a root: not mounted, its paths are absolute. A router not mounted here
// may be mounted elsewhere.
type rtRole int

const (
	rtRoleApp rtRole = iota
	rtRoleRouter
)

type rtOwnKind int

const (
	rtOwnNone rtOwnKind = iota
	rtOwnPrefix
	// rtOwnUnread: a prefix that is not read (computed, spread options).
	rtOwnUnread
)

// rtOwn is the own prefix of an object (`new Router({ prefix })`, `basePath("/api")`).
type rtOwn struct {
	kind   rtOwnKind
	prefix string
}

type rtNode struct {
	kit  rtKit
	role rtRole
	own  rtOwn
}

type rtFootKind int

const (
	// rtFootExpr: the expression of this key (rtKey): an object created here if there is one.
	rtFootExpr rtFootKind = iota
	// rtFootName: a name, read at this position.
	rtFootName
	// rtFootNotRouter: proven not to be a router: a function, a middleware from a package.
	rtFootNotRouter
	rtFootUnknown
)

// rtFoot is what an expression stands for in the mounts, judged once the file is read.
type rtFoot struct {
	kind rtFootKind
	key  uint64
	name string
	at   uint32
}

type rtSite struct {
	line   int
	reason string
}

type rtMount struct {
	// children are what is mounted (the arguments after the prefix).
	children []rtFoot
	// parent is the object it is mounted on.
	parent rtFoot
	// prefixes are the literal prefixes (`""` without a prefix); hasPrefixes false if it is
	// computed.
	prefixes    []string
	hasPrefixes bool
	// join is the join rule; nil: the parent's.
	join *rtKit
	// site is the site the mount leaves if it is not resolved.
	site *rtSite
	// forced: the site stays whatever happens (own prefix unreadable).
	forced bool
}

// rtPending is a route that was read, listed at the end.
type rtPending struct {
	verb, path string
	line       int
	handler    string
	foot       rtFoot
	// unknown: the object of the call is of unknown origin.
	unknown bool
}

// rtPlugin is a fastify plugin written in place: its parameter stands for the plugin instance in
// the body of the function.
type rtPlugin struct {
	param string
	// node is the key of the plugin among the objects created here.
	node       uint64
	start, end uint32
}

// rtCurrent is the object of the routing call being read, and whether it is of unknown origin.
type rtCurrent struct {
	set     bool
	foot    rtFoot
	unknown bool
}

// rtPrefixCall is koa-router's `router.prefix(x)`: the router, the literal prefix (nil if not
// literal), the line.
type rtPrefixCall struct {
	foot   rtFoot
	prefix *string
	line   int
}

// rtVar is `const x = <expr>` and `x = <expr>`: the name and what it receives.
type rtVar struct {
	name string
	foot rtFoot
}

type mountState struct {
	mountNodes map[uint64]*rtNode
	mountVars  []rtVar
	mountList  []*rtMount
	// pendingRoutes are the routes read, listed by emitRoutes.
	pendingRoutes    []rtPending
	mountPlugins     []rtPlugin
	mountCurrent     rtCurrent
	mountPrefixCalls []rtPrefixCall
	// mountRoot is the root of the tree, found from the first node the hooks are given: the
	// assignments `x ||= ...` are read from it at the end.
	mountRoot *sitter.Node
}

func (c *collector) initMounts() { c.mountNodes = map[uint64]*rtNode{} }

// noteRoot remembers the root of the tree, found from any node.
func (c *collector) noteRoot(n *sitter.Node) {
	if c.mountRoot != nil || n == nil {
		return
	}
	for p := n.Parent(); p != nil; p = p.Parent() {
		n = p
	}
	c.mountRoot = n
}

// rtJoin joins a literal prefix and a path by the framework's rule; ok false if it cannot be
// composed (a `*` path under express, koa-router or fastify).
func rtJoin(k rtKit, prefix, path string) (string, bool) {
	if prefix == "" {
		return path, true
	}
	switch k {
	case rtKitExpress:
		// pillarjs's `router` strips the prefix (without its trailing slash) from the URL.
		if strings.HasPrefix(path, "*") {
			return "", false
		}
		base := strings.TrimRight(prefix, "/")
		switch {
		case base == "":
			return path, true
		case path == "/":
			return base, true
		}
		return base + path, true
	case rtKitKoa:
		// `Layer#setPrefix` of @koa/router: `/` alone becomes the prefix, otherwise
		// concatenation.
		if strings.HasPrefix(path, "*") {
			return "", false
		}
		if path == "/" {
			return prefix, true
		}
		return prefix + path, true
	case rtKitFastify:
		if strings.HasPrefix(path, "*") {
			return "", false
		}
		return rtFastifyPath([]string{prefix}, path), true
	case rtKitHono:
		return rtMergePath(prefix, path), true
	}
	return path, true
}

// rtMergePath is hono's `mergePath` (`src/utils/url.ts`).
func rtMergePath(base, sub string) string {
	lead := "/"
	if strings.HasPrefix(base, "/") {
		lead = ""
	}
	tail := ""
	if sub != "/" {
		slash := "/"
		if strings.HasSuffix(base, "/") {
			slash = ""
		}
		tail = slash + strings.TrimPrefix(sub, "/")
	}
	return lead + base + tail
}

// rtFastifyPath is the path a route `path` gets under the plugin prefixes, from the outermost to
// the innermost. fastify composes the prefixes first (`buildRoutePrefix`,
// `lib/plugin-override.js`): an empty prefix changes nothing, one slash at the join, and a prefix
// without a leading slash gets one (`prefix: 'v1'` serves `/v1/b`). The route is then joined once
// (`lib/route.js`): `/` alone becomes the prefix, one slash at the join. Joining level by level
// would lose the trailing slash of `/v1` + `/` + `/`, which fastify serves under `/v1/`.
func rtFastifyPath(prefixes []string, path string) string {
	prefix := ""
	for _, plugin := range prefixes {
		if strings.HasSuffix(prefix, "/") {
			prefix += strings.TrimPrefix(plugin, "/")
		} else {
			if plugin != "" && !strings.HasPrefix(plugin, "/") {
				prefix += "/"
			}
			prefix += plugin
		}
	}
	switch {
	case path == "/" && prefix != "":
		return prefix
	case strings.HasSuffix(prefix, "/") && strings.HasPrefix(path, "/"):
		return prefix + path[1:]
	}
	return prefix + path
}

// rtTrail is a path being composed, from the route toward the application.
type rtTrail struct {
	// path is the path, already composed for the frameworks that join level by level.
	path string
	// plugins are fastify's non-empty prefixes of the plugins crossed, from the innermost to the
	// outermost. They are joined to the path only once all are read (rtFastifyPath).
	plugins []string
}

// render is the path as it is known at this level.
func (t rtTrail) render() string {
	if len(t.plugins) == 0 {
		return t.path
	}
	outer := make([]string, len(t.plugins))
	for i, p := range t.plugins {
		outer[len(t.plugins)-1-i] = p
	}
	return rtFastifyPath(outer, t.path)
}

// under is the same path, mounted under prefix; ok false if it cannot be composed.
func (t rtTrail) under(k rtKit, prefix string) (rtTrail, bool) {
	if k != rtKitFastify {
		joined, ok := rtJoin(k, prefix, t.render())
		if !ok {
			return rtTrail{}, false
		}
		return rtTrail{path: joined}, true
	}
	if prefix == "" {
		return t, true
	}
	if strings.HasPrefix(t.path, "*") {
		return rtTrail{}, false
	}
	// A prefix that ends with `/` above a prefix without a leading slash: fastify 4 serves
	// `/v1//x`, fastify 5 `/v1/x`. The code does not choose between them: no path is composed.
	if strings.HasSuffix(prefix, "/") && len(t.plugins) > 0 && !strings.HasPrefix(t.plugins[len(t.plugins)-1], "/") {
		return rtTrail{}, false
	}
	plugins := append(append([]string(nil), t.plugins...), prefix)
	return rtTrail{path: t.path, plugins: plugins}, true
}

// mountNode is the object created here that foot stands for.
func (c *collector) mountNode(f rtFoot, depth int) (uint64, bool) {
	if depth > maxDepth {
		return 0, false
	}
	switch f.kind {
	case rtFootExpr:
		_, ok := c.mountNodes[f.key]
		return f.key, ok
	case rtFootName:
		// The parameter of a plugin written in place, the innermost one.
		var plugins []rtPlugin
		for _, p := range c.mountPlugins {
			if p.param == f.name {
				plugins = append(plugins, p)
			}
		}
		var best *rtPlugin
		for i := range plugins {
			p := &plugins[i]
			if p.start <= f.at && f.at < p.end && (best == nil || p.end-p.start < best.end-best.start) {
				best = p
			}
		}
		if best != nil {
			// Another binding of the same name may shadow it: without scopes, it is not
			// followed.
			if c.bindings.count(f.name) > len(plugins) {
				return 0, false
			}
			return best.node, true
		}
		if c.bindings.isAmbiguous(f.name) {
			return 0, false
		}
		var found []rtFoot
		for _, v := range c.mountVars {
			if v.name == f.name {
				found = append(found, v.foot)
			}
		}
		if len(found) == 1 {
			return c.mountNode(found[0], depth+1)
		}
	}
	return 0, false
}

type rtPath struct {
	path     string
	relative bool
}

// expand finds the paths under which a route set on node is served. broken: the mounts through
// which a path could not be composed. cycle: the mounts go in a circle (or go too deep), no
// composed path is safe.
func (c *collector) expand(node uint64, trail rtTrail, visited *[]uint64, out map[rtPath]bool, broken map[int]bool, cycle *bool) {
	current, ok := c.mountNodes[node]
	if !ok {
		out[rtPath{trail.render(), true}] = true
		return
	}
	for _, v := range *visited {
		if v == node {
			*cycle = true
			return
		}
	}
	if len(*visited) > rtMaxMounts {
		*cycle = true
		return
	}
	switch current.own.kind {
	case rtOwnPrefix:
		joined, ok := trail.under(current.kit, current.own.prefix)
		if !ok {
			out[rtPath{trail.render(), true}] = true
			return
		}
		trail = joined
	case rtOwnUnread:
		out[rtPath{trail.render(), true}] = true
		return
	}
	var ups []int
	for i, m := range c.mountList {
		for _, ch := range m.children {
			if n, ok := c.mountNode(ch, 0); ok && n == node {
				ups = append(ups, i)
				break
			}
		}
	}
	if len(ups) == 0 {
		out[rtPath{trail.render(), current.role == rtRoleRouter}] = true
		return
	}
	*visited = append(*visited, node)
	for _, index := range ups {
		m := c.mountList[index]
		parent, hasParent := c.mountNode(m.parent, 0)
		if hasParent {
			if pn, ok := c.mountNodes[parent]; !ok || pn.kit != current.kit {
				hasParent = false
			}
		}
		if !hasParent || !m.hasPrefixes {
			out[rtPath{trail.render(), true}] = true
			continue
		}
		for _, prefix := range m.prefixes {
			join := current.kit
			if m.join != nil {
				join = *m.join
			}
			joined, ok := trail.under(join, prefix)
			if !ok {
				broken[index] = true
				out[rtPath{trail.render(), true}] = true
				continue
			}
			c.expand(parent, joined, visited, out, broken, cycle)
		}
	}
	*visited = (*visited)[:len(*visited)-1]
}

// mountResolved: is the mount fully followed (literal prefixes, parent and children created
// here)?
func (c *collector) mountResolved(m *rtMount) bool {
	parent, ok := c.mountNode(m.parent, 0)
	if !ok {
		return false
	}
	pn, ok := c.mountNodes[parent]
	if !ok {
		return false
	}
	routers := 0
	for _, child := range m.children {
		if child.kind == rtFootNotRouter {
			continue
		}
		n, ok := c.mountNode(child, 0)
		if !ok {
			return false
		}
		if cn, ok := c.mountNodes[n]; !ok || cn.kit != pn.kit {
			return false
		}
		routers++
	}
	return !m.forced && m.hasPrefixes && routers > 0
}

// applyPrefixCalls: koa-router's `router.prefix("/api")`: a single literal call on a router
// created here without a prefix becomes its own prefix (without a trailing slash, as
// `Router#prefix`). Any other case makes the router's prefix unreadable and leaves a site.
func (c *collector) applyPrefixCalls() {
	calls := c.mountPrefixCalls
	c.mountPrefixCalls = nil
	type target struct {
		node uint64
		ok   bool
	}
	targets := make([]target, len(calls))
	for i, call := range calls {
		n, ok := c.mountNode(call.foot, 0)
		targets[i] = target{n, ok}
	}
	for i, call := range calls {
		t := targets[i]
		alone := 0
		for _, o := range targets {
			if o == t {
				alone++
			}
		}
		var node *rtNode
		if t.ok {
			node = c.mountNodes[t.node]
		}
		if node != nil && call.prefix != nil && alone == 1 && node.kit == rtKitKoa && node.role == rtRoleRouter && node.own.kind == rtOwnNone {
			node.own = rtOwn{kind: rtOwnPrefix, prefix: strings.TrimRight(*call.prefix, "/")}
			continue
		}
		if node != nil {
			node.own = rtOwn{kind: rtOwnUnread}
		}
		c.unresolvedAt(obligations.Route, call.line, prefixReason(call.prefix))
	}
}

// readAugmentedAssignments: `x ||= express()`, `x += 1`: any other assignment of a name makes it
// unknown (the visit hands only `=` to mountAssignment).
func (c *collector) readAugmentedAssignments() {
	if c.mountRoot == nil {
		return
	}
	syntax.Walk(c.mountRoot, func(n *sitter.Node) bool {
		if n.Kind() == "augmented_assignment_expression" {
			if left := field(n, "left"); left != nil && left.Kind() == "identifier" {
				c.mountVars = append(c.mountVars, rtVar{name: c.nodeText(left), foot: rtFoot{kind: rtFootUnknown}})
			}
		}
		return true
	})
}

func sortedPaths(set map[rtPath]bool) []rtPath {
	out := make([]rtPath, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].path != out[j].path {
			return out[i].path < out[j].path
		}
		return !out[i].relative && out[j].relative
	})
	return out
}

// emitRoutes lists the routes that were read, with their composed paths, and the sites of the
// mounts that were not followed.
func (c *collector) emitRoutes() {
	c.readAugmentedAssignments()
	c.applyPrefixCalls()
	routes := c.pendingRoutes
	c.pendingRoutes = nil
	broken := map[int]bool{}
	var unknown, cyclic []int
	for _, route := range routes {
		node, hasNode := c.mountNode(route.foot, 0)
		var paths []rtPath
		if hasNode {
			out := map[rtPath]bool{}
			cycle := false
			var visited []uint64
			c.expand(node, rtTrail{path: route.path}, &visited, out, broken, &cycle)
			if cycle {
				// The path as written, relative: a composed prefix would be invented.
				out = map[rtPath]bool{{route.path, true}: true}
				cyclic = append(cyclic, route.line)
			}
			// A path served both under a root and relatively: relative.
			relative := map[string]bool{}
			for p := range out {
				if p.relative {
					relative[p.path] = true
				}
			}
			for _, p := range sortedPaths(out) {
				if p.relative || !relative[p.path] {
					paths = append(paths, p)
				}
			}
		} else {
			paths = []rtPath{{route.path, false}}
		}
		unknownOrigin := !hasNode && route.unknown
		if unknownOrigin {
			unknown = append(unknown, route.line)
		}
		for _, p := range paths {
			var notes []string
			if route.handler != "" {
				notes = append(notes, route.handler)
			}
			if p.relative {
				notes = append(notes, rtRelative)
			}
			if unknownOrigin {
				notes = append(notes, rtUnknownReceiver)
			}
			c.out.Found = append(c.out.Found, obligations.Found{
				Family: obligations.Route,
				Name:   route.verb + " " + p.path,
				Line:   route.line,
				Detail: strings.Join(notes, "; "),
			})
		}
	}
	if len(unknown) > 0 {
		c.unresolvedAt(obligations.Route, minInt(unknown), fmt.Sprintf("%d route(s) declared on an object whose origin is not known; they may not be routes", len(unknown)))
	}
	// A cycle breaks no mount in particular: without this site, the family would stay enumerated
	// while some listed paths are relative.
	if len(cyclic) > 0 {
		c.unresolvedAt(obligations.Route, minInt(cyclic), fmt.Sprintf("%d route(s) sit under mounts that form a cycle or nest too deeply; listed paths under them are relative", len(cyclic)))
	}
	var sites []rtSite
	for i, m := range c.mountList {
		if (broken[i] || !c.mountResolved(m)) && m.site != nil {
			sites = append(sites, *m.site)
		}
	}
	for _, s := range sites {
		c.unresolvedAt(obligations.Route, s.line, s.reason)
	}
}

func minInt(list []int) int {
	m := list[0]
	for _, x := range list[1:] {
		if x < m {
			m = x
		}
	}
	return m
}

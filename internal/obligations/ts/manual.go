package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
)

// Routes that are not registered by a framework call: hand-written routing and routing by file
// convention (Next, Remix, SvelteKit, Nuxt), routes that exist without being nameable, so
// unenumerated sites. The reference is `ts/manual.rs`.
//
//   - A file's path can be the route (`app/api/users/route.ts`, `pages/api/x.ts`...).
//   - A file that imports a server and compares the request path (`req.url === "/ping"`, `switch
//     (ctx.path)`, `req.url.startsWith("/api")`) routes by hand.

const manualByHand = "the path is matched by hand"

// manualPathSubjects are the expressions that read a request's path.
var manualPathSubjects = [][]string{
	{"req", "url"}, {"req", "path"}, {"req", "originalUrl"}, {"request", "url"}, {"ctx", "path"},
	{"ctx", "url"}, {"ctx", "request", "path"}, {"ctx", "request", "url"},
	{"req", "nextUrl", "pathname"}, {"request", "nextUrl", "pathname"},
}

// manualMatchers are the methods that compare a text to a pattern.
var manualMatchers = map[string]bool{
	"startsWith": true, "endsWith": true, "match": true, "matchAll": true, "includes": true,
	"indexOf": true, "search": true, "test": true, "exec": true,
}

type manualState struct {
	// manualServes: the file imports a server: a comparison of the request path there is
	// routing.
	manualServes bool
	// manualPathAliases are the variables that hold the request path (`const { pathname } = new
	// URL(req.url)`).
	manualPathAliases map[string]bool
	// manualURLAliases are the variables that hold an address built on that path (`new
	// URL(req.url, base)`).
	manualURLAliases map[string]bool
}

func (c *collector) initManual() {
	c.manualPathAliases = map[string]bool{}
	c.manualURLAliases = map[string]bool{}
	c.manualServes = manualServesImports(c.imports)
}

// fileConvention is the file convention that makes the path a route, if it follows one ("" if
// not). Some conventions hold only if the file imports the framework (a `pages/` folder can have
// nothing to do with Next).
func (c *collector) fileConvention() string { return manualFileConvention(c.path, c.imports) }

func manualFileConvention(path string, imports *importSet) string {
	normalized := strings.ReplaceAll(path, "\\", "/")
	var segments []string
	for _, s := range strings.Split(normalized, "/") {
		if s != "" {
			segments = append(segments, s)
		}
	}
	if len(segments) == 0 {
		return ""
	}
	file, dirs := segments[len(segments)-1], segments[:len(segments)-1]
	stem, ext := file, ""
	if i := strings.LastIndex(file, "."); i >= 0 {
		stem, ext = file[:i], file[i+1:]
	}
	inDir := func(name string) bool { return containsStr(dirs, name) }
	nested := func(outer, inner string) bool {
		for i := 0; i+1 < len(dirs); i++ {
			if dirs[i] == outer && dirs[i+1] == inner {
				return true
			}
		}
		return false
	}
	script := containsStr([]string{"ts", "tsx", "js", "jsx", "mjs"}, ext)
	next := imports.has("next")
	react := imports.has("react")
	switch {
	case stem == "route" && inDir("app"):
		return "app/**/route"
	case stem == "page" && inDir("app") && script:
		return "app/**/page"
	case nested("pages", "api"):
		return "pages/api/**"
	case inDir("pages") && script && stem != "_app" && stem != "_document" && stem != "_error" && (next || react):
		return "pages/**"
	case stem == "middleware" && containsStr([]string{"ts", "js", "mjs"}, ext) && (len(dirs) == 0 || (len(dirs) == 1 && dirs[0] == "src")) && next:
		return "middleware"
	case nested("server", "api"):
		return "server/api/**"
	case nested("server", "routes"):
		return "server/routes/**"
	case nested("server", "middleware"):
		return "server/middleware/**"
	case stem == "+server":
		return "**/+server"
	case nested("app", "routes"):
		return "app/routes/**"
	case stem == "+page.server" && nested("src", "routes"):
		return "src/routes/**/+page.server"
	}
	return ""
}

// manualServesImports: does the file import a server (framework, `http`, koa, or a framework without a
// detector)?
func manualServesImports(imports *importSet) bool {
	for _, i := range imports.list {
		p := i.pkg
		if containsStr(frameworks, p) || containsStr(httpModules, p) || containsStr(otherServers, p) ||
			hasPrefixIn(otherServerPrefixes, p) || p == "koa" || p == "next" || p == "nuxt" || p == "@sveltejs/kit" ||
			strings.HasPrefix(p, "@remix-run/") {
			return true
		}
	}
	return false
}

// manualDotted is `a.b.c` as segments; ok false if it is not a chain of static accesses on a
// name.
func (c *collector) manualDotted(expr *sitter.Node) ([]string, bool) {
	var parts []string
	current := expr
	for i := 0; i < maxDepth; i++ {
		if name, ok := c.ident(current); ok {
			parts = append(parts, name)
			for l, r := 0, len(parts)-1; l < r; l, r = l+1, r-1 {
				parts[l], parts[r] = parts[r], parts[l]
			}
			return parts, true
		}
		m := asMember(current)
		if m == nil {
			return nil, false
		}
		name, ok := c.memberName(m)
		if !ok {
			return nil, false
		}
		parts = append(parts, name)
		current = object(m)
	}
	return nil, false
}

func manualIsSubjectPath(parts []string) bool {
	for _, s := range manualPathSubjects {
		if len(s) != len(parts) {
			continue
		}
		same := true
		for i := range s {
			if s[i] != parts[i] {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}

// isPathSubject: does the expression read the request's path?
func (c *collector) isPathSubject(expr *sitter.Node) bool {
	if expr == nil {
		return false
	}
	if parts, ok := c.manualDotted(expr); ok {
		if manualIsSubjectPath(parts) {
			return true
		}
		if len(parts) == 1 {
			return c.manualPathAliases[parts[0]]
		}
		// `url.pathname` of an address built on the request's path.
		if m := asMember(expr); m != nil && parts[len(parts)-1] == "pathname" {
			return c.isURLObject(object(m))
		}
		return false
	}
	if m := asMember(expr); m != nil {
		if name, ok := c.memberName(m); ok && name == "pathname" {
			return c.isURLObject(object(m))
		}
	}
	return false
}

// isURLObject: `new URL(req.url, base)`, `url.parse(req.url)` or a variable that holds one.
func (c *collector) isURLObject(expr *sitter.Node) bool {
	in := inner(expr)
	if in == nil {
		return false
	}
	if name, ok := c.ident(in); ok {
		return c.manualURLAliases[name]
	}
	if in.Kind() == "new_expression" {
		if name, ok := c.ident(field(in, "constructor")); !ok || name != "URL" {
			return false
		}
		a := args(in)
		return len(a) > 0 && c.isPathSubject(rtArg(a[0]))
	}
	if call := asCall(in); call != nil {
		if name, ok := c.method(call); ok && name == "parse" {
			a := args(call)
			return len(a) > 0 && c.isPathSubject(rtArg(a[0]))
		}
	}
	return false
}

func (c *collector) manualBinary(n *sitter.Node) {
	if !c.manualServes {
		return
	}
	op := field(n, "operator")
	if op == nil {
		return
	}
	switch c.nodeText(op) {
	case "==", "!=", "===", "!==":
	default:
		return
	}
	if c.isPathSubject(field(n, "left")) || c.isPathSubject(field(n, "right")) {
		c.unresolved(obligations.Route, n, manualByHand)
	}
}

func (c *collector) manualSwitch(n *sitter.Node) {
	if c.manualServes && c.isPathSubject(field(n, "value")) {
		c.unresolved(obligations.Route, n, manualByHand)
	}
}

func (c *collector) manualCall(n *sitter.Node) {
	if !c.manualServes {
		return
	}
	name, ok := c.method(n)
	if !ok || !manualMatchers[name] {
		return
	}
	onReceiver := false
	if r := receiver(n); r != nil {
		onReceiver = c.isPathSubject(r)
	}
	onArgument := false
	if a := args(n); len(a) > 0 {
		onArgument = c.isPathSubject(rtArg(a[0]))
	}
	if onReceiver || onArgument {
		c.unresolved(obligations.Route, n, manualByHand)
	}
}

// manualDeclarator: `const path = req.url`, `const u = new URL(req.url, base)`, `const {
// pathname } = u`.
func (c *collector) manualDeclarator(n *sitter.Node) {
	init := field(n, "value")
	pattern := field(n, "name")
	if init == nil || pattern == nil {
		return
	}
	switch pattern.Kind() {
	case "identifier":
		name := c.nodeText(pattern)
		if c.isPathSubject(init) {
			c.manualPathAliases[name] = true
		} else if c.isURLObject(init) {
			c.manualURLAliases[name] = true
		}
	case "object_pattern":
		url := c.isURLObject(init)
		base, hasBase := c.manualDotted(init)
		for _, p := range children(pattern) {
			var key, local string
			switch p.Kind() {
			case "shorthand_property_identifier_pattern":
				key = c.nodeText(p)
				local = key
			case "object_assignment_pattern":
				left := field(p, "left")
				if left == nil {
					continue
				}
				key = c.nodeText(left)
				local = key
			case "pair_pattern":
				k, ok := c.keyName(field(p, "key"))
				if !ok {
					continue
				}
				key = k
				v := field(p, "value")
				if v != nil && v.Kind() == "assignment_pattern" {
					v = field(v, "left")
				}
				if v == nil || v.Kind() != "identifier" {
					continue
				}
				local = c.nodeText(v)
			default:
				continue
			}
			fromRequest := false
			if hasBase {
				parts := append(append([]string(nil), base...), key)
				fromRequest = manualIsSubjectPath(parts)
			}
			if (url && key == "pathname") || fromRequest {
				c.manualPathAliases[local] = true
			}
		}
	}
}

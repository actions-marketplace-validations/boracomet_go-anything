package python

// TEMPORARY, F4 only: the parts of the dispatcher (F1's python.rs) that routes, mounts and config
// need in order to compile and be tested in this worktree. The parent deletes this file when F1's
// branch is merged; nothing here is meant to survive. `surfaceF4` is a miniature of python.rs'
// `surface`: it follows variables that hold web applications, route aliases and `others`, and
// calls the F4 methods in the order the reference does.

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

func shown(k string) string {
	for i := 0; i < len(k); i++ {
		if k[i] == '@' {
			return k[:i]
		}
	}
	return k
}

// constructed: what a qualified name builds when it is called, for the objects the detector
// follows.
func constructed(q string, call uintptr) (variable, bool) {
	switch head(q) {
	case "flask", "quart":
		switch last(q) {
		case "Flask", "Quart", "Blueprint":
			return variable{kind: varWeb, lib: "flask"}, true
		}
	case "fastapi":
		switch last(q) {
		case "FastAPI", "APIRouter":
			return variable{kind: varWeb, lib: "fastapi"}, true
		}
	case "starlette":
		switch last(q) {
		case "Starlette", "Router":
			return variable{kind: varWeb, lib: "starlette"}, true
		}
	case "aiohttp":
		switch last(q) {
		case "Application", "RouteTableDef":
			return variable{kind: varWeb, lib: "aiohttp"}, true
		}
	}
	return variable{}, false
}

func (c *ctx) qualify(n *sitter.Node) string { return c.imp.qualify(n, c.src) }

func (c *ctx) varKey(n *sitter.Node) string { return key(n, c.src) }

func (c *ctx) trackedKey(n *sitter.Node) string {
	k := key(n, c.src)
	if k == "" || !c.varNames[k] {
		return ""
	}
	return k
}

func (c *ctx) found(f obligations.Family, name string, line int, scope, detail string) {
	c.out.Found = append(c.out.Found, obligations.Found{Family: f, Name: name, Line: line, Scope: scope, Detail: detail})
}

func (c *ctx) unresolved(f obligations.Family, line int, reason string) {
	c.out.Unresolved = append(c.out.Unresolved, obligations.UnresolvedInFile{Family: f, Line: line, Reason: reason})
}

func (c *ctx) recognise(f obligations.Family, lib string) {
	c.recognised[obligations.Recognised{Family: f, Name: lib}] = true
}

func (c *ctx) routeFrameworkImported() bool {
	for _, m := range []string{"flask", "fastapi", "starlette", "aiohttp", "django", "quart"} {
		if c.imp.has(m) {
			return true
		}
	}
	return false
}

func (c *ctx) valueOf(n *sitter.Node) value {
	switch n.Kind() {
	case "identifier", "attribute":
		if k := c.trackedKey(n); k != "" {
			if v, ok := c.vars[k]; ok {
				return value{kind: valueKnown, v: v}
			}
		}
	case "call":
		if f := n.ChildByFieldName("function"); f != nil {
			if q := c.qualify(f); q != "" {
				if v, ok := constructed(q, n.Id()); ok {
					return value{kind: valueKnown, v: v}
				}
			}
		}
	case "parenthesized_expression":
		if cs := syntax.NamedChildren(n); len(cs) > 0 {
			return c.valueOf(cs[0])
		}
	}
	return value{}
}

// surfaceF4 reads a file with the F4 detectors only.
func surfaceF4(path, source string) obligations.Surface {
	tree, err := syntax.Parse(syntax.Python, []byte(source))
	if err != nil {
		return obligations.Surface{}
	}
	defer tree.Close()
	src := []byte(source)
	root := tree.Root()
	c := &ctx{
		root: root, src: src, imp: readImports(root, src), recognised: map[obligations.Recognised]bool{},
		vars: map[string]variable{}, varNames: map[string]bool{}, others: map[string]bool{}, drf: map[string]bool{},
		routeAliases: map[string]routeAlias{}, djangoLists: map[string]bool{},
	}
	c.readDjangoMounts()
	c.readMounts()
	c.readConfigs()
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call":
			c.routesCall(n)
			c.configCall(n)
		case "assignment":
			c.miniAssignment(n)
		case "augmented_assignment":
			c.urlpatterns(n)
		case "decorated_definition":
			if def := n.ChildByFieldName("definition"); def != nil {
				var decorators []*sitter.Node
				for _, d := range syntax.NamedChildren(n) {
					if d.Kind() == "decorator" {
						decorators = append(decorators, d)
					}
				}
				c.routeDecorated(def, decorators)
			}
		case "function_definition":
			c.rawCallable(n)
		case "class_definition":
			c.rawServerClass(n)
		case "identifier", "attribute":
			c.routeMethodReference(n)
			c.djangoListReference(n)
			if q := c.qualify(n); q != "" && (n.Kind() != "identifier" || isReference(n)) {
				c.routeConstructorReference(n, q)
			}
		}
		return true
	})
	c.mountsFinish()
	c.configFinish()
	for r := range c.recognised {
		c.out.Recognised = append(c.out.Recognised, r)
	}
	return c.out
}

func (c *ctx) miniAssignment(n *sitter.Node) {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if left == nil || right == nil {
		return
	}
	plain := key(left, c.src)
	if plain == "" {
		return
	}
	c.routeAliasAssign(left, right, plain, plain)
	c.urlpatterns(n)
	if right.Kind() == "call" {
		if f := right.ChildByFieldName("function"); f != nil {
			if q := c.qualify(f); q != "" && head(q) == "rest_framework" {
				c.drf[plain] = true
			}
		}
	}
	if c.provenOther(right) {
		c.others[plain] = true
	} else {
		delete(c.others, plain)
	}
	if v := c.valueOf(right); v.kind == valueKnown {
		c.varNames[plain] = true
		c.vars[plain] = v.v
	} else {
		delete(c.vars, plain)
	}
}

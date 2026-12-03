package python

// TEMPORARY, fork F5 only: what belongs to the dispatcher (F1: python.rs), the scopes (F2) and
// the routes (F4), in the smallest form my files and tests need. The parent deletes this file when
// it merges the branches and the real definitions are there. `surfaceF5` is a reduced dispatcher
// that calls only F5's detectors, in the order python.rs calls them.

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// otherServers: web frameworks without a detector (python.rs OTHER_SERVERS).
var otherServers = []string{"tornado", "bottle", "falcon", "pyramid", "cherrypy", "litestar", "hug", "responder", "connexion", "sanic", "pecan"}

// envHelpers: libraries that read the environment without a way to enumerate its variables.
var envHelpers = []string{"environs", "decouple", "dotenv", "envparse", "environ", "dynaconf"}

// clip is a short code excerpt on a single line, for a detail.
func clip(s string) string {
	flat := strings.Join(strings.Fields(s), " ")
	if r := []rune(flat); len(r) > 40 {
		return string(r[:40]) + "..."
	}
	return flat
}

func (c *ctx) qualify(n *sitter.Node) string { return c.imp.qualify(n, c.src) }

func (c *ctx) recognise(f obligations.Family, library string) {
	if c.recognised == nil {
		c.recognised = map[obligations.Recognised]bool{}
	}
	r := obligations.Recognised{Family: f, Name: library}
	if !c.recognised[r] {
		c.recognised[r] = true
		c.out.Recognised = append(c.out.Recognised, r)
	}
}

func (c *ctx) found(f obligations.Family, name string, line int, scope, detail string) {
	c.out.Found = append(c.out.Found, obligations.Found{Family: f, Name: name, Line: line, Scope: scope, Detail: detail})
}

func (c *ctx) unresolved(f obligations.Family, line int, reason string) {
	c.out.Unresolved = append(c.out.Unresolved, obligations.UnresolvedInFile{Family: f, Line: line, Reason: reason})
}

// variableAt is the followed variable that n stands for (rust's `var`).
func (c *ctx) variableAt(n *sitter.Node) (variable, bool) {
	v, ok := c.vars[key(n, c.src)]
	return v, ok
}

func (c *ctx) isParameter(n *sitter.Node) bool {
	name := c.text(n)
	if name == "self" || name == "cls" || !c.parameters[name] {
		return false
	}
	for _, f := range enclosingFunctions(n) {
		for _, p := range parameterNames(f, c.src) {
			if p == name {
				return true
			}
		}
	}
	return false
}

// factoryValue: `build_parser()`: a function of the file that returns a followed object gives it
// back.
func (c *ctx) factoryValue(function *sitter.Node) value {
	if function.Kind() != "identifier" {
		return value{}
	}
	for _, v := range c.returns[c.text(function)] {
		if v.Kind() == "identifier" || v.Kind() == "attribute" {
			if x, ok := c.variableAt(v); ok && x.kind != varWeb {
				return value{kind: valueKnown, v: x}
			}
		}
	}
	return value{}
}

// oncePerFunction: one unenumerated site per function: the later calls of the same function repeat
// it.
func (c *ctx) oncePerFunction(n *sitter.Node) bool {
	var id uintptr
	if fs := enclosingFunctions(n); len(fs) > 0 {
		id = fs[0].Id() + 1
	}
	if c.reported[id] {
		return false
	}
	c.reported[id] = true
	return true
}

func enclosingClass(n *sitter.Node) *sitter.Node {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Kind() == "class_definition" {
			return p
		}
	}
	return nil
}

// isRawHandler: the class is a hand-written HTTP handler (F4: routes.rs). Here: a class whose base
// is named like one of the standard library's.
func (c *ctx) isRawHandler(class *sitter.Node) bool {
	bases := class.ChildByFieldName("superclasses")
	if bases == nil {
		return false
	}
	for _, b := range syntax.NamedChildren(bases) {
		if strings.HasSuffix(c.text(b), "RequestHandler") {
			return true
		}
	}
	return false
}

// ---- the reduced dispatcher --------------------------------------------------------------------

func newCtxF5(root *sitter.Node, src []byte) *ctx {
	c := &ctx{
		root: root, src: src, imp: readImports(root, src),
		vars: map[string]variable{}, varNames: map[string]bool{}, envAliases: map[string]bool{},
		nonParsers: map[string]bool{}, functions: map[string]*sitter.Node{}, parameters: map[string]bool{},
		returns: map[string][]*sitter.Node{}, reported: map[uintptr]bool{}, settings: map[string]*settingsClass{},
		foreignSettings: map[string]bool{}, classes: map[string]*sitter.Node{},
	}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_definition":
			if name := n.ChildByFieldName("name"); name != nil {
				c.functions[c.text(name)] = n
				for _, p := range parameterNames(n, src) {
					c.parameters[p] = true
				}
			}
		case "class_definition":
			if name := n.ChildByFieldName("name"); name != nil {
				c.classes[c.text(name)] = n
			}
		case "return_statement":
			if fs := enclosingFunctions(n); len(fs) > 0 {
				if name := fs[0].ChildByFieldName("name"); name != nil {
					if cs := syntax.NamedChildren(n); len(cs) > 0 {
						c.returns[c.text(name)] = append(c.returns[c.text(name)], cs[0])
					}
				}
			}
		}
		return true
	})
	return c
}

// surfaceF5 reads a Python file with F5's detectors only.
func surfaceF5(path, source string) obligations.Surface {
	tree, err := syntax.Parse(syntax.Python, []byte(source))
	if err != nil {
		return obligations.Surface{}
	}
	defer tree.Close()
	c := newCtxF5(tree.Root(), []byte(source))
	syntax.Walk(c.root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call":
			c.factoryCall(n)
			c.envCall(n)
			c.expansionCall(n)
			c.settingsCall(n)
			c.handCall(n)
			c.libraryCall(n)
		case "assignment":
			c.handAssign(n)
			c.libraryAssign(n)
			c.assignmentF5(n)
		case "comparison_operator":
			c.handCompare(n)
		case "match_statement":
			c.handMatch(n)
		case "class_definition":
			c.settingsClass(n)
		case "identifier", "attribute":
			c.referenceF5(n)
		}
		return true
	})
	return c.out
}

// assignmentF5 follows `env = os.environ` and `parser = argparse.ArgumentParser()` (the only
// followed object the leak tests of this fork need).
func (c *ctx) assignmentF5(n *sitter.Node) {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if left == nil || right == nil {
		return
	}
	plain := key(left, c.src)
	if plain == "" {
		return
	}
	if q := c.qualify(right); left.Kind() == "identifier" && q != "" && isEnvironment(q) {
		c.recognise(obligations.Env, "os")
		c.envAliases[plain] = true
		return
	}
	if right.Kind() == "call" {
		if f := right.ChildByFieldName("function"); f != nil {
			switch q := c.qualify(f); q {
			case "argparse.ArgumentParser":
				c.vars[plain] = variable{kind: varParser, id: int(right.Id())}
			case "click.group", "click.command":
			}
		}
	}
}

func (c *ctx) referenceF5(n *sitter.Node) {
	c.trackedReference(n)
	if n.Kind() == "identifier" && c.envAliases[c.text(n)] && isReference(n) && !c.isParameter(n) {
		c.environUse(n)
		return
	}
	q := c.qualify(n)
	if q == "" {
		return
	}
	if n.Kind() == "identifier" && (!isReference(n) || c.isParameter(n)) {
		return
	}
	switch {
	case isEnvironment(q):
		c.environUse(n)
	case isGetenv(q):
		c.getenvValue(n)
	default:
		c.libraryReference(n, q)
	}
}

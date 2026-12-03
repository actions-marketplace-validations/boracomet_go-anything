package python

// Routes written by hand: a handler that compares the request path to literals (`if self.path ==
// "/health"`, `environ["PATH_INFO"].startswith("/api")`). The port of rust-anything's
// `python/hand.rs`.
//
// No route can be safely deduced from it (the method, the prefixes, the order of the tests), but
// the site exists: it is filed in `unresolved`, once per function.

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const byHand = "the path is matched by hand"

// pathKeys are the keys of the WSGI environment or the ASGI scope that hold the path.
var pathKeys = setOf("PATH_INFO", "REQUEST_URI", "RAW_URI", "REQUEST_PATH", "path", "raw_path")

// requestParams are the parameters that hold the WSGI environment or the ASGI scope.
var requestParams = setOf("environ", "env", "scope")

// matchers are the string and regular expression methods that compare a path to a pattern.
var matchers = setOf("startswith", "endswith", "match", "fullmatch", "search", "removeprefix")

// look is how many nodes are looked at in an expression: a path comparison is short, and a chain
// of thousands of levels must not cost quadratic time.
const look = 400

type handState struct {
	// paths are the variables that receive the request path.
	paths map[string]bool
}

// handAssign: `path = self.path` or `path = urlparse(self.path).path`: the variable holds the
// path.
func (c *ctx) handAssign(n *sitter.Node) {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if left == nil || right == nil {
		return
	}
	if left.Kind() == "identifier" && c.carriesPath(right) {
		if c.hand.paths == nil {
			c.hand.paths = map[string]bool{}
		}
		c.hand.paths[c.text(left)] = true
	}
}

// handCompare: a comparison of the path to a literal (`==`, `in`, `!=`), or a `match` on the path.
func (c *ctx) handCompare(n *sitter.Node) {
	operands := syntax.NamedChildren(n)
	path, literal := false, false
	for _, o := range operands {
		path = path || c.carriesPath(o)
		literal = literal || literalIn(o, c.src)
	}
	if path && literal {
		c.handSite(n)
	}
}

// handCall: `path.startswith("/api")`, `re.match("/x/(\\d+)", path)`.
func (c *ctx) handCall(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil || function.Kind() != "attribute" {
		return
	}
	a := function.ChildByFieldName("attribute")
	if a == nil || !matchers[c.text(a)] {
		return
	}
	path := false
	if receiver, _, ok := methodCall(call, c.src); ok && c.carriesPath(receiver) {
		path = true
	}
	if args := call.ChildByFieldName("arguments"); !path && args != nil {
		for _, n := range syntax.NamedChildren(args) {
			if c.carriesPath(n) {
				path = true
				break
			}
		}
	}
	if path {
		c.handSite(call)
	}
}

// handMatch: `match self.path:` with literal patterns.
func (c *ctx) handMatch(n *sitter.Node) {
	if s := n.ChildByFieldName("subject"); s != nil && c.carriesPath(s) {
		c.handSite(n)
	}
}

func (c *ctx) handSite(n *sitter.Node) {
	if c.oncePerFunction(n) {
		c.unresolved(obligations.Route, syntax.Line(n), byHand)
	}
}

// carriesPath: the expression contains the request path, or a variable that holds it.
func (c *ctx) carriesPath(n *sitter.Node) bool {
	stack := []*sitter.Node{n}
	seen := 0
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		seen++
		if seen > look {
			return false
		}
		if c.isPathSource(cur) {
			return true
		}
		stack = append(stack, syntax.NamedChildren(cur)...)
	}
	return false
}

func (c *ctx) isPathSource(n *sitter.Node) bool {
	switch n.Kind() {
	case "identifier":
		return c.hand.paths[c.text(n)]
	// `self.path` of a hand-written HTTP handler.
	case "attribute":
		if c.text(n) != "self.path" {
			return false
		}
		class := enclosingClass(n)
		return class != nil && c.isRawHandler(class)
	// `environ["PATH_INFO"]`, `scope["path"]`.
	case "subscript":
		receiver, index := n.ChildByFieldName("value"), n.ChildByFieldName("subscript")
		if receiver == nil || index == nil || !c.isRequestParam(receiver) {
			return false
		}
		k, ok := literalString(index, c.src)
		return ok && pathKeys[k]
	// `environ.get("PATH_INFO", "")`.
	case "call":
		receiver, method, ok := methodCall(n, c.src)
		if !ok || method != "get" || !c.isRequestParam(receiver) {
			return false
		}
		args := n.ChildByFieldName("arguments")
		if args == nil {
			return false
		}
		cs := syntax.NamedChildren(args)
		if len(cs) == 0 {
			return false
		}
		k, ok := literalString(cs[0], c.src)
		return ok && pathKeys[k]
	}
	return false
}

func (c *ctx) isRequestParam(n *sitter.Node) bool {
	return n.Kind() == "identifier" && requestParams[c.text(n)]
}

// literalIn: a string literal, or a list or tuple that contains one (`path in ("/a", "/b")`).
func literalIn(n *sitter.Node, src []byte) bool {
	switch n.Kind() {
	case "list", "tuple", "set":
		for _, x := range syntax.NamedChildren(n) {
			if literalIn(x, src) {
				return true
			}
		}
		return false
	}
	s, ok := literalString(n, src)
	return ok && strings.HasPrefix(s, "/")
}

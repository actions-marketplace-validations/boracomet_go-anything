package python

// TEMPORARY stubs (fork F1): what the dispatcher calls that sibling forks own. The parent deletes
// this file at merge; the signatures are what surface.go calls.

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// mounts.rs / routes.rs / config.rs (F4)
func (c *ctx) readDjangoMounts()                                               {}
func (c *ctx) readMounts()                                                     {}
func (c *ctx) readConfigs()                                                    {}
func (c *ctx) urlpatterns(n *sitter.Node)                                      {}
func (c *ctx) routeMethodReference(n *sitter.Node)                             {}
func (c *ctx) djangoListReference(n *sitter.Node)                              {}
func (c *ctx) routeConstructorReference(n *sitter.Node, q string)              {}
func (c *ctx) routesCall(call *sitter.Node)                                    {}
func (c *ctx) routeDecorated(def *sitter.Node, decorators []*sitter.Node)      {}
func (c *ctx) routeAliasAssign(left, right *sitter.Node, plain, target string) {}
func (c *ctx) provenOther(n *sitter.Node) bool                                 { return false }
func (c *ctx) rawCallable(n *sitter.Node)                                      {}
func (c *ctx) rawServerClass(n *sitter.Node)                                   {}
func (c *ctx) mountsFinish()                                                   {}
func (c *ctx) configCall(call *sitter.Node)                                    {}
func (c *ctx) configFinish()                                                   {}

// argparse.rs / argv.rs / click.rs / typer.rs (F3)
func (c *ctx) argparseCall(call *sitter.Node)                             {}
func (c *ctx) argparseFinish()                                            {}
func (c *ctx) methodValue(call *sitter.Node) (value, bool)                { return value{}, false }
func (c *ctx) clickClass(n *sitter.Node)                                  {}
func (c *ctx) clickCall(call *sitter.Node)                                {}
func (c *ctx) clickDecorated(def *sitter.Node, decorators []*sitter.Node) {}
func (c *ctx) clickImported() bool                                        { return false }
func (c *ctx) clickFinish()                                               {}
func (c *ctx) typerCall(call *sitter.Node)                                {}
func (c *ctx) typerDecorated(def *sitter.Node, decorators []*sitter.Node) {}
func (c *ctx) typerApp(key string, call *sitter.Node)                     {}
func (c *ctx) typerFinish()                                               {}
func (c *ctx) argvParseCall(call *sitter.Node)                            {}
func (c *ctx) argvReference(n *sitter.Node)                               {}
func (c *ctx) argvFinish()                                                {}

// routes.rs (F4): the class is a hand-written HTTP handler.
func (c *ctx) isRawHandler(class *sitter.Node) bool {
	// F5's stand-in: a class whose base is `BaseHTTPRequestHandler` (the real one is F4's).
	if bases := class.ChildByFieldName("superclasses"); bases != nil {
		return strings.Contains(c.text(bases), "RequestHandler")
	}
	return false
}

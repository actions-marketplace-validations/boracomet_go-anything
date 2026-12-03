package python

// TEMPORARY stubs (fork F1): what the dispatcher calls that sibling forks own. The parent deletes
// this file at merge; the signatures are what surface.go calls.

import sitter "github.com/tree-sitter/go-tree-sitter"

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
func (c *ctx) moduleAssignment(name string) *sitter.Node                       { return nil }
func (c *ctx) provenOther(n *sitter.Node) bool                                 { return false }
func (c *ctx) rawCallable(n *sitter.Node)                                      {}
func (c *ctx) rawServerClass(n *sitter.Node)                                   {}
func (c *ctx) mountsFinish()                                                   {}
func (c *ctx) configCall(call *sitter.Node)                                    {}
func (c *ctx) configFinish()                                                   {}

// env.rs / expand.rs / libs.rs / hand.rs / leak.rs (F5)
func (c *ctx) factoryCall(call *sitter.Node)             {}
func (c *ctx) envCall(call *sitter.Node)                 {}
func (c *ctx) expansionCall(call *sitter.Node)           {}
func (c *ctx) settingsCall(call *sitter.Node)            {}
func (c *ctx) settingsClass(n *sitter.Node)              {}
func (c *ctx) environUse(n *sitter.Node)                 {}
func (c *ctx) getenvValue(n *sitter.Node)                {}
func (c *ctx) handAssign(n *sitter.Node)                 {}
func (c *ctx) handCompare(n *sitter.Node)                {}
func (c *ctx) handMatch(n *sitter.Node)                  {}
func (c *ctx) handCall(call *sitter.Node)                {}
func (c *ctx) libraryAssign(n *sitter.Node)              {}
func (c *ctx) libraryCall(call *sitter.Node)             {}
func (c *ctx) libraryReference(n *sitter.Node, q string) {}
func (c *ctx) trackedReference(n *sitter.Node)           {}

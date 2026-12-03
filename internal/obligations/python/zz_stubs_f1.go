package python

// TEMPORARY stubs (fork F1): what the dispatcher calls that sibling forks own. The parent deletes
// this file at merge; the signatures are what surface.go calls.

import sitter "github.com/tree-sitter/go-tree-sitter"

// scope.rs (F2): readScopes, baseIdentifier, (*scopes).shadowsImport, (*scopes).binding and the
// `dynamic` line (0 = none) of the scopes type.
func readScopes(root *sitter.Node, src []byte) *scopes           { return &scopes{} }
func baseIdentifier(n *sitter.Node) *sitter.Node                 { return nil }
func (s *scopes) shadowsImport(n *sitter.Node, src []byte) bool  { return false }
func (s *scopes) binding(n *sitter.Node, src []byte) (int, bool) { return 0, false }

// packages.rs (F2)
func isStdlib(head string) bool                     { return false }
func isUnknown(head string, others [][]string) bool { return false }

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

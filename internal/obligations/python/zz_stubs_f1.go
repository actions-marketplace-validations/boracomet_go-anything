package python

// TEMPORARY stubs (fork F1): what the dispatcher calls that sibling forks own. The parent deletes
// this file at merge; the signatures are what surface.go calls.

import sitter "github.com/tree-sitter/go-tree-sitter"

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

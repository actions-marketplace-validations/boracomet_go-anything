package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Routes that are not registered by a framework call: file conventions (Next, Remix, SvelteKit,
// Nuxt) and a request path compared by hand. The reference is `ts/manual.rs`.

type manualState struct{}

func (c *collector) initManual()                     {}
func (c *collector) fileConvention() string          { return "" }
func (c *collector) manualCall(n *sitter.Node)       {}
func (c *collector) manualDeclarator(n *sitter.Node) {}
func (c *collector) manualBinary(n *sitter.Node)     {}
func (c *collector) manualSwitch(n *sitter.Node)     {}

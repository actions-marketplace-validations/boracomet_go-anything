package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Mounted routers and their prefixes, resolved when the file has been read. The reference is
// `ts/mounts.rs`.

type mountState struct{}

func (c *collector) initMounts()                    {}
func (c *collector) emitRoutes()                    {}
func (c *collector) mountNodeCall(n *sitter.Node)   {}
func (c *collector) mountNodeNew(n *sitter.Node)    {}
func (c *collector) mountVar(n *sitter.Node)        {}
func (c *collector) mountAssignment(n *sitter.Node) {}

package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Environment variables. The reference is `ts/env.rs`.

type envState struct{}

func (c *collector) initEnv()                           {}
func (c *collector) seedEnvAliases(root *sitter.Node)   {}
func (c *collector) denoEnvCall(n *sitter.Node) bool    { return false }
func (c *collector) honoEnvCall(n *sitter.Node) bool    { return false }
func (c *collector) markChildProcessEnv(n *sitter.Node) {}
func (c *collector) markWorkerEnv(n *sitter.Node)       {}
func (c *collector) staticMember(n *sitter.Node) bool   { return false }
func (c *collector) computedMember(n *sitter.Node) bool { return false }
func (c *collector) envAliasUse(n *sitter.Node)         {}
func (c *collector) envDeclarator(n *sitter.Node) bool  { return false }
func (c *collector) processDeclarator(n *sitter.Node)   {}
func (c *collector) envAssignment(n *sitter.Node) bool  { return false }
func (c *collector) envInOperator(n *sitter.Node) bool  { return false }
func (c *collector) envDelete(n *sitter.Node) bool      { return false }

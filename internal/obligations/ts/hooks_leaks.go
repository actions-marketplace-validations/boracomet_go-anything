package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// The accessors the passes of leaks.go, parsed.go and strings.go use to read the state of the env
// and cli concerns, built during the main visit.

// leakProcessNames are the local names that stand for the `process` module (env.go).
func (c *collector) leakProcessNames() map[string]bool { return c.processNames }

// leakProcessLeak: the `process` object leaves whole at n (an Env site, and an argv site that
// reportRawArguments turns into a Command and a Flag site).
func (c *collector) leakProcessLeak(n *sitter.Node) { c.processLeakAt(n) }

// leakArgvSite records a direct read of the arguments at n (the reference's `argv_sites.push`).
func (c *collector) leakArgvSite(n *sitter.Node, reason string) { c.cliArgvSite(line(n), reason) }

// leakEnvAliases are the variables that stand for the whole environment (env.go).
func (c *collector) leakEnvAliases() map[string]bool { return c.envAliases }

// leakIsEnvObject: does the expression stand for the whole environment (or an alias of it)?
func (c *collector) leakIsEnvObject(n *sitter.Node) bool { return c.isEnvObject(n) }

func (c *collector) leakParserIdent(name string) bool          { return c.parserIdent(name) }
func (c *collector) leakParserNew(n *sitter.Node) bool         { return c.parserNew(n) }
func (c *collector) leakParserCall(n *sitter.Node, d int) bool { return c.parserCall(n, d) }
func (c *collector) leakParserRoot(n *sitter.Node, d int) bool { return c.parserRoot(n, d) }

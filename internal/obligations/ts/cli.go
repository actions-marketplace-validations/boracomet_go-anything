package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Commands and flags: commander, yargs, util.parseArgs and `process.argv`. The reference is
// `ts/cli.rs`.

type cliState struct{}

func (c *collector) initCli(root *sitter.Node)                                     {}
func (c *collector) markParserArgs(n *sitter.Node)                                 {}
func (c *collector) requireUse(n *sitter.Node)                                     {}
func (c *collector) yargsCommand(n *sitter.Node) bool                              { return false }
func (c *collector) cliCall(n *sitter.Node)                                        {}
func (c *collector) trackDeclarator(n *sitter.Node)                                {}
func (c *collector) trackParserAssignment(n *sitter.Node)                          {}
func (c *collector) argvNameUse(n *sitter.Node)                                    {}
func (c *collector) argvDeclarator(n *sitter.Node)                                 {}
func (c *collector) attachAliases()                                                {}
func (c *collector) reportUnsupportedParsers()                                     {}
func (c *collector) reportRawArguments()                                           {}
func (c *collector) detachedCommand(n *sitter.Node)                                {}
func (c *collector) requireChainUse(start, at *sitter.Node)                        {}
func (c *collector) parserArgsRead(obj *sitter.Node, prop string, at *sitter.Node) {}
func (c *collector) argvMember(obj *sitter.Node, prop string, at *sitter.Node)     {}
func (c *collector) allowArgvIndex(obj, index *sitter.Node)                        {}

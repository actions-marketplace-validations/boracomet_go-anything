package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
)

// Accessors of the state that the passes of leaks.go, parsed.go and strings.go read and that
// other concerns build during the main visit. They are stubs: the integrator replaces each body by
// the real thing when env.go and cli.go are merged (the owner is named on each one). The
// defaults reproduce what the reference does with the state of the file when nothing else knows
// about it, so that the passes can be read and tested on their own.

// The reason of a leaked `process`: the same text as env.go's PROCESS_LEAK (ts/env.rs).
const leakProcessReason = "the process object is passed on, exported or taken apart, so the environment variables and arguments read through it cannot be listed"

// leakProcessNames are the local names that stand for the `process` module (`import proc from
// "process"`, `const p = process`, `const p = globalThis.process`): the reference's
// `process_names`. Owner: env.go (envState.process_names, which grows as aliases are read). The
// default is what the imports alone say.
func (c *collector) leakProcessNames() map[string]bool {
	names := map[string]bool{}
	for _, l := range c.imports.localsOf("process") {
		if l.imported == "" && !l.named {
			names[l.name] = true
		}
	}
	return names
}

// leakProcessLeak: the `process` object leaves whole at n, so the environment and the arguments
// read from it elsewhere are not seen: the reference's `process_leak` (an Env site, and an argv
// site, which `reportRawArguments` turns into a Command and a Flag site). Owner: env.go
// (processLeak). The default reports the three sites itself.
func (c *collector) leakProcessLeak(n *sitter.Node) {
	c.unresolved(obligations.Env, n, leakProcessReason)
	c.leakArgvSite(n, leakProcessReason)
}

// leakArgvSite records a direct read of the arguments at n (the reference's `argv_sites.push`): a
// Command and a Flag site. Owner: cli.go (argv sites, reported by reportRawArguments). The default
// reports both sites at once.
func (c *collector) leakArgvSite(n *sitter.Node, reason string) {
	c.unresolved(obligations.Flag, n, reason)
	c.unresolved(obligations.Command, n, reason)
}

// leakEnvAliases are the variables that stand for the whole environment (`const env =
// process.env`): the reference's `env_aliases`. Owner: env.go (envState). Nil: none.
func (c *collector) leakEnvAliases() map[string]bool { return nil }

// leakIsEnvObject: does the expression stand for the whole environment (or an alias of it)? The
// reference's `is_env_object`. Owner: env.go. False: never.
func (c *collector) leakIsEnvObject(n *sitter.Node) bool { return false }

// leakParserIdent: a variable that holds the parser, or the `program` imported from commander
// (`parser_ident`). Owner: cli.go. False: never.
func (c *collector) leakParserIdent(name string) bool { return false }

// leakParserNew: `new Command(...)` in a file that imports commander (`parser_new`). Owner: cli.go.
func (c *collector) leakParserNew(n *sitter.Node) bool { return false }

// leakParserCall: `createCommand(...)`, `yargs(...)`, or a method that returns the parser, called on
// it (`parser_call`). Owner: cli.go.
func (c *collector) leakParserCall(n *sitter.Node, depth int) bool { return false }

// leakParserRoot: an expression that returns a commander or yargs object at the foot of its chain
// (`parser_root`). Owner: cli.go. False: never.
func (c *collector) leakParserRoot(n *sitter.Node, depth int) bool { return false }

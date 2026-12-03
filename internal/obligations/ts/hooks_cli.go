package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Stand-ins for the methods that cli.go calls and that other concerns own. The integrator deletes
// each one when the concern that owns it lands (a duplicate is a compile error, not a silent
// choice).

// trackOrigin is routes.rs's `track_origin`: what a declared variable is (owner: routes.go).
func (c *collector) trackOrigin(n *sitter.Node) {}

// cliUnknownOrigin is `matches!(self.origins.get(name), Some(Origin::Unknown))` of routes.rs:
// the variable is declared here with a value whose origin is not known (owner: routes.go).
func (c *collector) cliUnknownOrigin(name string) bool { return false }

// isProcess is env.rs's `is_process`: `process`, `globalThis.process`, `global.process`,
// `require("process")` or a name bound to the module (owner: env.go). This stand-in knows the
// imports and the global names only, not the aliases (`const p = process`).
func (c *collector) isProcess(expr *sitter.Node) bool {
	return c.cliIsProcessAt(expr, 0)
}

func (c *collector) cliIsProcessAt(expr *sitter.Node, depth int) bool {
	if depth > maxDepth {
		return false
	}
	if name, ok := c.ident(expr); ok {
		if name == "process" {
			return true
		}
		for _, l := range c.imports.localsOf("process") {
			if l.name == name && l.imported == "" {
				return true
			}
		}
		return false
	}
	if call := asCall(expr); call != nil {
		if spec, ok := c.requireCall(call); ok {
			return packageOf(spec) == "process"
		}
		return false
	}
	if m := asMember(expr); m != nil {
		switch name, _ := c.memberName(m); name {
		case "process":
			obj, ok := c.ident(object(m))
			return ok && (obj == "globalThis" || obj == "global")
		case "default":
			return c.cliIsProcessAt(object(m), depth+1)
		}
	}
	return false
}

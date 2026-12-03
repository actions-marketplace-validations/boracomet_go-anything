package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Stand-ins for the methods that cli.go calls and that routes.go owns. The integrator deletes each
// one when routes.go lands (a duplicate is a compile error, not a silent choice).

// trackOrigin is routes.rs's `track_origin`: what a declared variable is (owner: routes.go).
func (c *collector) trackOrigin(n *sitter.Node) {}

// cliUnknownOrigin is `matches!(self.origins.get(name), Some(Origin::Unknown))` of routes.rs:
// the variable is declared here with a value whose origin is not known (owner: routes.go).
func (c *collector) cliUnknownOrigin(name string) bool { return false }

// cliArgvSite records a direct read of the arguments (cli.go's argv_sites), for env.go.
func (c *collector) cliArgvSite(ln int, reason string) {
	c.argvSites = append(c.argvSites, cliSite{line: ln, reason: reason})
}

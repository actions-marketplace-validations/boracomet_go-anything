package ts

// cliUnknownOrigin is `matches!(self.origins.get(name), Some(Origin::Unknown))` of routes.rs: the
// variable is declared with a value whose origin is not known.
func (c *collector) cliUnknownOrigin(name string) bool {
	o, ok := c.routeOrigins[name]
	return ok && o.kind == rtUnknown
}

// cliArgvSite records a direct read of the arguments (cli.go's argv_sites), for env.go.
func (c *collector) cliArgvSite(ln int, reason string) {
	c.argvSites = append(c.argvSites, cliSite{line: ln, reason: reason})
}

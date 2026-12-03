package ts

// Cross-concern calls that env.go makes and that the owner replaces. cliArgvSite records a direct
// read of the arguments (cli.go's argv_sites).

func (c *collector) cliArgvSite(ln int, reason string) {}

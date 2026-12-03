package ts

// Packages no detector knows: they may declare commands, flags or routes, or read the
// environment. The reference is `ts/packages.rs`.

func (c *collector) reportUnknownPackages() {}

//go:build !unix

package frontdoor

// lockRepo is a no-op where flock is not available.
func lockRepo(string) (func(), error) { return func() {}, nil }

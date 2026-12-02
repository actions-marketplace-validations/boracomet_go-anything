//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package rules

import "os"

// lockFile does nothing on this platform yet: two adds at the same moment may then race. Windows
// needs LockFileEx, which the standard library does not wrap; it is left for when the release
// builds need it.
func lockFile(*os.File) error { return nil }

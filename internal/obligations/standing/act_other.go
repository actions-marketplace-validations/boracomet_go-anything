//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package standing

import "os"

// tryLock does nothing on this platform yet, as in internal/rules: two commands that write
// decisions at the same moment may then race. Windows needs LockFileEx, which the standard
// library does not wrap.
func tryLock(*os.File) (busy bool, err error) { return false, nil }

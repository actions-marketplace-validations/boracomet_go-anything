//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package rules

import (
	"os"
	"syscall"
)

// lockFile takes an exclusive advisory lock on the file, held until it is closed.
func lockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

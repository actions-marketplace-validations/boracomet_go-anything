//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package standing

import (
	"errors"
	"os"
	"syscall"
)

// tryLock takes an exclusive advisory lock on the file without waiting, held until the file is
// closed; busy reports that another holder has it.
func tryLock(f *os.File) (busy bool, err error) {
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

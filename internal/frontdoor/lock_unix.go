//go:build unix

package frontdoor

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// lockRepo takes an exclusive lock on the front door for one wire at a time. It is kept outside
// the repository, where neither a clean nor a missing go/app touches it.
func lockRepo(repo string) (func(), error) {
	sum := sha256.Sum256([]byte(repo))
	path := filepath.Join(os.TempDir(), fmt.Sprintf("go-anything-wire-%x.lock", sum[:16]))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("locking %s: %w", path, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

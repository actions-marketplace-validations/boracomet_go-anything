//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package fuzz

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/boracomet/go-anything/internal/harness"
)

// tryRecordingLock takes the recording lock without waiting: locked is false when another run
// holds it (a live round is not interrupted). The lock is an advisory file lock, released when
// the process that holds it exits, so a killed run never leaves it held.
func tryRecordingLock(moduleDir string) (unlock func(), locked bool, err error) {
	work := filepath.Join(moduleDir, harness.WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(filepath.Join(work, "recording.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true, nil
}

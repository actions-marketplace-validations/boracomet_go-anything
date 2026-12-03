//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package fuzz

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// tryRecordingLock takes the recording lock without waiting: locked is false when another run
// holds it (a live round is not interrupted). The lock is an advisory file lock, released when
// the process that holds it exits, so a killed run never leaves it held.
func tryRecordingLock(moduleDir string) (unlock func(), locked bool, err error) {
	f, err := openRecordingLock(moduleDir)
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
	return releaser(f), true, nil
}

// takeRecordingLock waits for the recording lock, so two runs that write the recording (a
// `fuzz --keep`, another fuzz) do not overlap: rust-anything's `RecordingLock::take`. It stops
// waiting when ctx is done. A folder that is no port module gets no lock file, and no lock.
func takeRecordingLock(ctx context.Context, moduleDir string) (unlock func(), err error) {
	if _, err := os.Stat(filepath.Join(moduleDir, core.ManifestFile)); err != nil {
		return func() {}, nil
	}
	f, err := openRecordingLock(moduleDir)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return releaser(f), nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("cancelled while waiting for the recording lock (another run holds %s): %w", f.Name(), ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func openRecordingLock(moduleDir string) (*os.File, error) {
	work := filepath.Join(moduleDir, harness.WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(work, "recording.lock"), os.O_CREATE|os.O_RDWR, 0o644)
}

func releaser(f *os.File) func() {
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
}

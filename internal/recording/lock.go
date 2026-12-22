package recording

import (
	"context"
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
)

// LockFile is the recording lock, relative to the port module: every command that writes or reads
// the recording as a whole (`record`, `diff`, `fuzz`, `enable`, `disable`) holds it, so two runs on
// one module do not overlap (rust-anything's `fuzz::RecordingLock`). It is an advisory file lock,
// released when the process that holds it exits, so a killed run never leaves it held.
const LockFile = ".go-anything/recording.lock"

type heldKey struct{}

// held is the set of module folders whose lock a context's run holds.
type held map[string]bool

func lockKey(moduleDir string) string {
	abs, err := filepath.Abs(moduleDir)
	if err != nil {
		return moduleDir
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// HoldsLock reports whether ctx comes from a LockRecording of this module folder.
func HoldsLock(ctx context.Context, moduleDir string) bool {
	h, _ := ctx.Value(heldKey{}).(held)
	return h[lockKey(moduleDir)]
}

// LockRecording waits for the module's recording lock and returns a context that carries it, and
// the function that lets it go. Pass the returned context to what the run calls: a LockRecording
// of the same module with it returns at once (the run already holds the lock), where a second
// lock from the same process would wait for itself. It stops waiting, with an error that says
// "cancelled", when ctx is done. A folder that is no port module (no manifest) gets no lock file
// and no lock.
func LockRecording(ctx context.Context, moduleDir string) (context.Context, func(), error) {
	if HoldsLock(ctx, moduleDir) {
		return ctx, func() {}, nil
	}
	if _, err := os.Stat(filepath.Join(moduleDir, core.ManifestFile)); err != nil {
		return ctx, func() {}, nil
	}
	unlock, err := takeFileLock(ctx, filepath.Join(moduleDir, filepath.FromSlash(LockFile)))
	if err != nil {
		return ctx, nil, err
	}
	// Whoever held the lock is gone: a recording it had swapped away is put back before it is read.
	if _, err := recoverSwapped(moduleDir); err != nil {
		unlock()
		return ctx, nil, err
	}
	h, _ := ctx.Value(heldKey{}).(held)
	next := held{lockKey(moduleDir): true}
	for k := range h {
		next[k] = true
	}
	return context.WithValue(ctx, heldKey{}, next), unlock, nil
}

// TryLockRecording takes the lock without waiting: locked is false when another run holds it.
func TryLockRecording(moduleDir string) (unlock func(), locked bool, err error) {
	unlock, locked, err = tryFileLock(filepath.Join(moduleDir, filepath.FromSlash(LockFile)))
	if err != nil || !locked {
		return unlock, locked, err
	}
	if _, err := recoverSwapped(moduleDir); err != nil {
		unlock()
		return nil, false, err
	}
	return unlock, true, nil
}

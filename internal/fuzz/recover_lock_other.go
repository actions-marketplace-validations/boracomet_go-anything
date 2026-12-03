//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package fuzz

import "context"

// tryRecordingLock has no file lock on this platform: it always proceeds, so the recovery runs.
// A live `fuzz` on such a platform would then have its copy put back under it; the tool's fuzz
// never makes that copy (it appends the recording atomically at the end), so this is the copy an
// interrupted run of another build left.
func tryRecordingLock(moduleDir string) (unlock func(), locked bool, err error) {
	return func() {}, true, nil
}

// takeRecordingLock has no file lock on this platform either: two runs on one module may overlap.
func takeRecordingLock(ctx context.Context, moduleDir string) (unlock func(), err error) {
	return func() {}, nil
}

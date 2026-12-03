//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package recording

import "context"

// No file lock on this platform: runs on one module may overlap.
func tryFileLock(path string) (func(), bool, error) { return func() {}, true, nil }

func takeFileLock(ctx context.Context, path string) (func(), error) { return func() {}, nil }

//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package recording_test

import "testing"

// precRaceHoldRecording: the recording lock is a file lock on unix only.
func precRaceHoldRecording(t *testing.T, dir string) func() {
	t.Helper()
	t.Skip("the recording lock is taken on unix only")
	return func() {}
}

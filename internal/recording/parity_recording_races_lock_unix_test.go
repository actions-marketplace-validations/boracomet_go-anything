//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package recording_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/boracomet/go-anything/internal/harness"
)

// precRaceHoldRecording takes the recording lock as fuzz's recovery takes it (an advisory lock
// on .go-anything/recording.lock), and returns what lets it go.
func precRaceHoldRecording(t *testing.T, dir string) func() {
	t.Helper()
	work := filepath.Join(dir, harness.WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(work, "recording.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		t.Fatal(err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
}

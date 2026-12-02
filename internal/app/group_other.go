//go:build !unix

package app

import (
	"os"
	"os/exec"
)

func ownGroup(cmd *exec.Cmd) {}

func killGroup(pgid int) {
	if p, err := os.FindProcess(pgid); err == nil {
		p.Kill()
	}
}

// lockFile does nothing where there is no flock: two recordings of one repository must not run
// at once there.
func lockFile(f *os.File) error { return nil }

func unlockFile(f *os.File) {}

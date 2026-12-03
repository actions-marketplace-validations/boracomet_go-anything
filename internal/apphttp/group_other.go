//go:build !unix

package apphttp

import (
	"os"
	"os/exec"
	"time"
)

func ownGroup(cmd *exec.Cmd) {}

func signalGroup(pid int, kill bool) {
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
}

func waitGroupGone(pgid int, limit time.Duration) {}

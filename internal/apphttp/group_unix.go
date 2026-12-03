//go:build unix

package apphttp

import (
	"os/exec"
	"syscall"
	"time"
)

// ownGroup starts cmd as the leader of a process group of its own, so stopping it stops what
// it started too (`npm start`, `sh -c`).
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// signalGroup sends TERM (or KILL) to the process group pgid leads.
func signalGroup(pgid int, kill bool) {
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	syscall.Kill(-pgid, sig)
}

// waitGroupGone waits, up to limit, until no process of the group pgid is left: a process
// killed is not gone at once, and while it is not, its port still answers.
func waitGroupGone(pgid int, limit time.Duration) {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if syscall.Kill(-pgid, 0) != nil {
			return
		}
	}
}

//go:build unix

package original

import (
	"os"
	"os/exec"
	"syscall"
)

// ownGroup starts the original as the leader of a process group of its own, so stopping it
// stops what it started too (`npm start`, `sh -c`).
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// signalGroup sends sig to the original's process group.
func signalGroup(cmd *exec.Cmd, sig os.Signal, kill bool) {
	if cmd.Process == nil {
		return
	}
	s, ok := sig.(syscall.Signal)
	if !ok || kill {
		s = syscall.SIGKILL
	}
	_ = syscall.Kill(-cmd.Process.Pid, s)
	if kill {
		_ = cmd.Process.Kill()
	}
}

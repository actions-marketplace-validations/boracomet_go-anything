//go:build unix

package mcp

import (
	"os/exec"
	"syscall"
)

// prepare puts the command in a process group of its own, and makes a cancelled call kill the
// whole group: the command runs the original's interpreter, `go build` and the port's tests, and
// none of them may outlive the call.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

//go:build !unix

package original

import (
	"os"
	"os/exec"
	"strconv"
)

func ownGroup(*exec.Cmd) {}

// signalGroup stops the original and the processes it started.
func signalGroup(cmd *exec.Cmd, _ os.Signal, kill bool) {
	if cmd.Process == nil || !kill {
		return
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	_ = cmd.Process.Kill()
}

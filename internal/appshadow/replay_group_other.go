//go:build !unix

package appshadow

import (
	"os/exec"
	"strconv"
)

func setReplayGroup(*exec.Cmd) {}

func killReplayGroup(cmd *exec.Cmd) {
	if cmd.Process != nil && cmd.Process.Pid > 0 {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		_ = cmd.Process.Kill()
	}
}

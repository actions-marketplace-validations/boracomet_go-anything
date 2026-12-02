//go:build !unix

package process

import (
	"os/exec"
	"strconv"
)

func ownGroup(*exec.Cmd) {}

// killGroup stops the process pgid and its descendants, as the reference does on Windows.
func killGroup(pgid int) {
	if pgid > 0 {
		exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pgid)).Run()
	}
}

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// SweepTempDirs removes the TempDir(tag) folders whose process is gone (rust-anything's
// `sweep_temp_dirs`): a run that was killed leaves its folder behind.
func SweepTempDirs(tag string) {
	if runtime.GOOS == "windows" {
		return
	}
	prefix := "go-anything-app-" + tag + "-"
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok {
			continue
		}
		head, _, _ := strings.Cut(rest, "-")
		pid, err := strconv.ParseUint(head, 10, 32)
		if err != nil || int(pid) == os.Getpid() {
			continue
		}
		// `ps -p` fails for a process that is gone; one that cannot be run says nothing.
		cmd := exec.Command("ps", "-p", head, "-o", "pid=")
		if err := cmd.Run(); err != nil && cmd.ProcessState != nil && !cmd.ProcessState.Success() {
			os.RemoveAll(filepath.Join(os.TempDir(), e.Name()))
		}
	}
}

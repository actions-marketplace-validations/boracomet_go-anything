package effects

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand runs command with cmd. `/S` strips exactly the outer quotes, so the command keeps
// the quotes withRepoScripts added; passing it as an argument would escape them as `\"`, which
// cmd does not read.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + command + `"`}
	return cmd
}

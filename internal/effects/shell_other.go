//go:build !windows

package effects

import (
	"context"
	"os/exec"
)

// shellCommand runs command with sh.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", command)
}

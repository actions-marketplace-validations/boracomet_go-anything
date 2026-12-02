//go:build !unix

package mcp

import "os/exec"

// prepare is a no-op where there are no process groups: a cancelled call kills the command
// itself (exec.CommandContext does) and not the programs it started.
func prepare(*exec.Cmd) {}

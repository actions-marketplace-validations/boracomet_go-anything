package doctor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner runs the outside programs `doctor` looks at. The command uses ExecRunner; tests pass a
// fake so they do not depend on the machine they run on.
type Runner interface {
	// Run starts program with args, in dir (the current folder when empty) and with env added to
	// the environment. It returns the program's banner: its stdout, else its stderr, trimmed. The
	// error is non-nil when the program did not start or exited non-zero; its text is the first
	// line of stderr when there is one.
	Run(dir string, env []string, program string, args ...string) (string, error)
	// LookPath reports where a program is found on PATH.
	LookPath(program string) (string, error)
}

// ExecRunner runs real programs. Each one gets stdin closed and two minutes at most.
type ExecRunner struct{}

const probeTimeout = 2 * time.Minute

func (ExecRunner) Run(dir string, env []string, program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	banner := strings.TrimSpace(stdout.String())
	if banner == "" {
		banner = strings.TrimSpace(stderr.String())
	}
	if err == nil {
		return banner, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return banner, fmt.Errorf("%s did not finish in %s", program, probeTimeout)
	}
	if msg := firstLine(stderr.String()); msg != "" {
		return banner, errors.New(msg)
	}
	return banner, err
}

func (ExecRunner) LookPath(program string) (string, error) {
	return exec.LookPath(program)
}

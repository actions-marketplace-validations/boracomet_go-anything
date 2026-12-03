// Package process runs outside programs the way rust-anything's `process.rs` does: stdin closed,
// in a process group of their own, under a time limit, with what they print kept up to a cap.
// It also holds the sandbox `record --sandbox` and `fuzz --sandbox` run the original in
// (sandbox.go).
//
// The reference's `drain_io` module (reading a pipe on a thread that can be woken when a
// descendant still holds it open) has no counterpart: os/exec's WaitDelay closes the pipes a
// descendant keeps open, and the process group is killed after it.
package process

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

// EnvCommandTimeout overrides the time limit of every outside program, in seconds.
const EnvCommandTimeout = "GO_ANYTHING_COMMAND_TIMEOUT"

// Default time limits.
const (
	Tests = 30 * time.Minute // a test suite (`record --from-tests`)
	Build = 30 * time.Minute
	Quick = time.Minute
)

// keep is how much of each stream Run keeps: the last MiB.
const keep = 1 << 20

// Seconds is a duration from a number of seconds, and false when the value cannot be one (not
// positive, not finite, or too large for a time.Duration).
func Seconds(v float64) (time.Duration, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v*float64(time.Second) >= math.MaxInt64 {
		return 0, false
	}
	return time.Duration(v * float64(time.Second)), true
}

// Limit is GO_ANYTHING_COMMAND_TIMEOUT seconds when it is set to a usable value, else def.
func Limit(def time.Duration) time.Duration {
	v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv(EnvCommandTimeout)), 64)
	if err != nil {
		return def
	}
	if d, ok := Seconds(v); ok {
		return d
	}
	return def
}

// Output is what Run kept of a finished program.
type Output struct {
	State  *os.ProcessState
	Stdout []byte
	Stderr []byte
}

// Success is whether the program exited with status 0.
func (o *Output) Success() bool { return o.State != nil && o.State.Success() }

// Run runs cmd with stdin closed and its output captured (the last MiB of each stream). A
// program past its limit is stopped with its whole process group, and is an error; a program
// that exits while a descendant still holds its pipes gets half a second, then the group is
// stopped and what was read is kept.
func Run(cmd *exec.Cmd, def time.Duration) (*Output, error) {
	var stdout, stderr tail
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = outW, errW
	copied := make(chan struct{}, 2)
	drain := func(r *os.File, t *tail) {
		io.Copy(t, r)
		copied <- struct{}{}
	}
	state, err := wait(cmd, Limit(def), func() {
		outW.Close()
		errW.Close()
		go drain(outR, &stdout)
		go drain(errR, &stderr)
	})
	if state == nil && err != nil && !started(cmd) {
		outR.Close()
		errR.Close()
		return nil, err
	}
	// The program ended: a descendant that still holds the pipes gets half a second, then its
	// group is stopped and what was read is kept.
	grace := time.After(500 * time.Millisecond)
	for n := 0; n < 2; n++ {
		select {
		case <-copied:
		case <-grace:
			killGroup(cmd.Process.Pid)
			outR.Close()
			errR.Close()
			for ; n < 2; n++ {
				<-copied
			}
		}
	}
	outR.Close()
	errR.Close()
	if err != nil {
		return nil, err
	}
	return &Output{State: state, Stdout: stdout.bytes(), Stderr: stderr.bytes()}, nil
}

// StatusWithInput runs cmd with input on its stdin and the output streams it was given, under
// the limit: an agent reading its prompt.
func StatusWithInput(cmd *exec.Cmd, input []byte, def time.Duration) (*os.ProcessState, error) {
	cmd.Stdin = bytes.NewReader(input)
	return wait(cmd, Limit(def), nil)
}

func started(cmd *exec.Cmd) bool { return cmd.Process != nil }

// Status runs cmd with the output streams it was given and stdin closed, under the limit.
func Status(cmd *exec.Cmd, def time.Duration) (*os.ProcessState, error) {
	return wait(cmd, Limit(def), nil)
}

// wait starts cmd in a process group of its own and waits for it, at most limit. A non-zero
// exit is not an error here: the caller reads the state.
func wait(cmd *exec.Cmd, limit time.Duration, afterStart func()) (*os.ProcessState, error) {
	if _, given := cmd.Stdin.(*bytes.Reader); !given {
		cmd.Stdin = nil
	}
	ownGroup(cmd)
	err := cmd.Start()
	if afterStart != nil {
		afterStart()
	}
	if err != nil {
		cmd.Process = nil
		return nil, StartError(cmd, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return cmd.ProcessState, err
		}
		return cmd.ProcessState, nil
	case <-timer.C:
		killGroup(cmd.Process.Pid)
		cmd.Process.Kill()
		<-done
		return nil, fmt.Errorf("`%s` was still running after %s and was stopped (set %s to allow longer; a test runner in watch mode never ends, so run it once, e.g. `vitest run`)",
			Shown(cmd), shownLimit(limit), EnvCommandTimeout)
	}
}

func shownLimit(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%ds", int64(d/time.Second))
	}
	return d.String()
}

// Shown is the command line of cmd, for messages.
func Shown(cmd *exec.Cmd) string {
	if len(cmd.Args) == 0 {
		return filepath.Base(cmd.Path)
	}
	return strings.Join(cmd.Args, " ")
}

// MissingError is a program that could not be started because it is not there.
type MissingError struct {
	Program string
	Err     error
}

func (e *MissingError) Error() string {
	if strings.ContainsAny(e.Program, `/\`) {
		return fmt.Sprintf("`%s` not found; run `%s doctor`", e.Program, core.Name)
	}
	// The way to install it, when doctor knows the program.
	switch install := doctor.MissingCommand(e.Program); {
	case strings.Contains(install, "\n"):
		return fmt.Sprintf("`%s` not found on PATH; run `%s doctor` or install it:\n%s", e.Program, core.Name, install)
	case install != "":
		return fmt.Sprintf("`%s` not found on PATH; install it with `%s`, or run `%s doctor`", e.Program, install, core.Name)
	}
	return fmt.Sprintf("`%s` not found on PATH; run `%s doctor`", e.Program, core.Name)
}

func (e *MissingError) Unwrap() error { return e.Err }

// StartError turns a failed start into an error that says what to do: a missing program is
// named, without the operating system's wording.
func StartError(cmd *exec.Cmd, err error) error {
	if cmd.Dir != "" {
		// A folder to run in that is not there is the cause, whatever the program.
		if info, statErr := os.Stat(cmd.Dir); statErr != nil || !info.IsDir() {
			return fmt.Errorf("running `%s` in %s: %w", Shown(cmd), cmd.Dir, err)
		}
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		program := cmd.Path
		if len(cmd.Args) > 0 {
			program = cmd.Args[0]
		}
		if errors.Is(err, os.ErrNotExist) && !errors.Is(err, exec.ErrNotFound) {
			if _, statErr := os.Stat(cmd.Path); statErr == nil {
				return fmt.Errorf("running `%s` (the executable exists, but its interpreter or loader may be missing): %w", Shown(cmd), err)
			}
		}
		return &MissingError{Program: program, Err: err}
	}
	return fmt.Errorf("running `%s`: %w", Shown(cmd), err)
}

// tail keeps the last `keep` bytes written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2*keep {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-keep:]...)
	}
	return len(p), nil
}

func (t *tail) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.buf) > keep {
		return append([]byte(nil), t.buf[len(t.buf)-keep:]...)
	}
	return append([]byte(nil), t.buf...)
}

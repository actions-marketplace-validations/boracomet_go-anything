//go:build unix

package process

// Ports of rust-anything's src/process.rs tests that had no Go test yet. Every identifier starts
// with `ppr`.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

// `a_taken_drain_lets_go_of_a_stream_that_never_ends`: a program that never stops printing is
// stopped at its limit, and Run lets go of its stream instead of reading it for ever.
func TestParityProcessAStreamThatNeverEndsIsLetGoOf(t *testing.T) {
	start := time.Now()
	_, err := Run(exec.Command("yes"), 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

// `a_dropped_drain_wakes_a_reader_blocked_on_a_silent_descendants_pipe`: a descendant that left
// the program's process group (setsid) and holds its stdout open, printing nothing, does not
// keep Run waiting once the program exited.
func TestParityProcessASilentDescendantInASessionOfItsOwnDoesNotHoldRun(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	cmd := exec.Command("sh", "-c", `python3 -c 'import os, time; os.setsid(); time.sleep(30)' & echo $! > "$PPR_PID_FILE"`)
	cmd.Env = append(os.Environ(), "PPR_PID_FILE="+pidFile)
	start := time.Now()
	out, err := Run(cmd, time.Minute)
	if err != nil || !out.Success() {
		t.Fatalf("%v %+v", err, out)
	}
	if data, err := os.ReadFile(pidFile); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
			t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
		}
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("Run waited %s for a descendant that holds the pipe", time.Since(start))
	}
}

// `missing_cargo_includes_doctor_install_command`, with go: a missing program doctor knows is
// named with the way to install it.
func TestParityProcessAMissingProgramDoctorKnowsSaysHowToInstallIt(t *testing.T) {
	install := doctor.MissingCommand("go")
	if install == "" {
		t.Fatal("doctor has no fix for a missing go")
	}
	t.Setenv("PATH", t.TempDir())
	_, err := Run(exec.Command("go", "version"), 5*time.Second)
	var missing *MissingError
	if !errors.As(err, &missing) || missing.Program != "go" {
		t.Fatalf("err = %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "`go` not found on PATH") || !strings.Contains(msg, install) || !strings.Contains(msg, core.Name+" doctor") {
		t.Errorf("%s", msg)
	}
}

// `existing_executable_with_not_found_keeps_launch_context`: a program that is there but whose
// interpreter is not is not called missing, by its path or found on PATH.
func TestParityProcessAnExecutableWhoseInterpreterIsMissingIsNotCalledMissing(t *testing.T) {
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "fake-tool")
	if err := os.WriteFile(wrapper, []byte("#!/missing/interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(cmd *exec.Cmd) {
		t.Helper()
		_, err := Run(cmd, 5*time.Second)
		var missing *MissingError
		if err == nil || errors.As(err, &missing) {
			t.Fatalf("err = %v", err)
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "running ") || !strings.Contains(msg, "interpreter") || strings.Contains(msg, "not found on PATH") {
			t.Errorf("%s", msg)
		}
	}
	check(exec.Command(wrapper))
	t.Setenv("PATH", dir)
	check(exec.Command("fake-tool"))
}

// `missing_cwd_or_other_spawn_errors_keep_running_context`: a folder to run in that is not there
// is said as such, not as a missing program or interpreter.
func TestParityProcessAMissingFolderToRunInKeepsTheRunningContext(t *testing.T) {
	cmd := exec.Command("sh", "-c", "true")
	cmd.Dir = filepath.Join(t.TempDir(), "no-such-dir")
	_, err := Run(cmd, 5*time.Second)
	var missing *MissingError
	if err == nil || errors.As(err, &missing) {
		t.Fatalf("err = %v", err)
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "running ") || strings.Contains(msg, "not found on PATH") || strings.Contains(msg, "interpreter") || !strings.Contains(msg, "no-such-dir") {
		t.Errorf("%s", msg)
	}
	// Any other failure to start keeps the context too.
	denied := StartError(exec.Command("sh"), os.ErrPermission)
	if !strings.HasPrefix(denied.Error(), "running ") || errors.As(denied, &missing) {
		t.Errorf("%v", denied)
	}
}

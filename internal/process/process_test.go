//go:build unix

package process

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// process.rs `a_timeout_value_that_cannot_be_a_duration_falls_back_instead_of_panicking`.
func TestATimeoutValueThatCannotBeADurationFallsBack(t *testing.T) {
	for _, v := range []float64{1e20, math.Inf(1), math.NaN(), -1, 0} {
		if d, ok := Seconds(v); ok {
			t.Errorf("Seconds(%v) = %v", v, d)
		}
	}
	if d, ok := Seconds(2.5); !ok || d != 2500*time.Millisecond {
		t.Errorf("Seconds(2.5) = %v, %v", d, ok)
	}
	t.Setenv(EnvCommandTimeout, "1e20")
	if Limit(time.Minute) != time.Minute {
		t.Error("an over-large GO_ANYTHING_COMMAND_TIMEOUT was not ignored")
	}
	t.Setenv(EnvCommandTimeout, "0.25")
	if Limit(time.Minute) != 250*time.Millisecond {
		t.Error("GO_ANYTHING_COMMAND_TIMEOUT was not read")
	}
}

// process.rs `a_program_past_its_limit_is_stopped`.
func TestAProgramPastItsLimitIsStopped(t *testing.T) {
	start := time.Now()
	_, err := Run(exec.Command("sh", "-c", "sleep 30"), 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "still running") || !strings.Contains(err.Error(), EnvCommandTimeout) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func goneSoon(pid int) bool {
	for range 100 {
		if !alive(pid) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func descendant(t *testing.T, out *Output) int {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(string(out.Stdout)))
	if err != nil {
		t.Fatalf("no pid in %q", out.Stdout)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	return pid
}

// process.rs `a_descendant_holding_the_pipes_does_not_outlast_the_limit` and
// `..._is_stopped_soon_after_the_program_exits`.
func TestADescendantHoldingThePipesIsStoppedSoonAfterTheProgramExits(t *testing.T) {
	for _, limit := range []time.Duration{500 * time.Millisecond, time.Minute} {
		start := time.Now()
		out, err := Run(exec.Command("sh", "-c", "sleep 30 & echo $!"), limit)
		if err != nil {
			t.Fatal(err)
		}
		pid := descendant(t, out)
		if time.Since(start) > 5*time.Second {
			t.Errorf("limit %s: took %s", limit, time.Since(start))
		}
		if !out.Success() {
			t.Errorf("limit %s: the program itself succeeded", limit)
		}
		if !goneSoon(pid) {
			t.Errorf("limit %s: descendant %d is still running", limit, pid)
		}
	}
}

// process.rs `stdin_is_closed`.
func TestStdinIsClosed(t *testing.T) {
	out, err := Run(exec.Command("cat"), 5*time.Second)
	if err != nil || !out.Success() || len(out.Stdout) != 0 {
		t.Fatalf("%v %+v", err, out)
	}
}

// process.rs `output_is_kept_and_capped`.
func TestOutputIsKeptAndCapped(t *testing.T) {
	out, err := Run(exec.Command("sh", "-c", "yes | head -c 3000000; echo err >&2"), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Stdout) != keep || string(out.Stderr) != "err\n" {
		t.Errorf("kept %d bytes of stdout, stderr %q", len(out.Stdout), out.Stderr)
	}
}

// process.rs `missing_program_names_it_and_points_to_doctor`.
func TestAMissingProgramIsNamedAndPointsToDoctor(t *testing.T) {
	program := "go-anything-nonexistent-program-498"
	_, err := Run(exec.Command(program), 5*time.Second)
	var missing *MissingError
	if !errors.As(err, &missing) {
		t.Fatalf("err = %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "`"+program+"` not found on PATH") || !strings.Contains(msg, "go-anything doctor") || strings.Contains(msg, "executable file") {
		t.Errorf("%s", msg)
	}
}

// A non-zero exit is the caller's to read, not an error.
func TestANonZeroExitIsAStatus(t *testing.T) {
	state, err := Status(exec.Command("sh", "-c", "exit 3"), 5*time.Second)
	if err != nil || state.ExitCode() != 3 {
		t.Fatalf("%v %v", state, err)
	}
}

func TestStatusWithInputGivesTheProgramItsInput(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("sh", "-c", "cat > got.txt")
	cmd.Dir = dir
	state, err := StatusWithInput(cmd, []byte("the prompt\n"), 5*time.Second)
	if err != nil || !state.Success() {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dir + "/got.txt"); string(data) != "the prompt\n" {
		t.Errorf("%q", data)
	}
}

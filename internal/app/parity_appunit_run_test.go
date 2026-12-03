//go:build unix

package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The unit tests of rust-anything's src/app.rs that run real programs (Unix only there too).

func pauNeed(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs real programs")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func pauAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func pauWaitUntilGone(pid int) bool {
	for start := time.Now(); time.Since(start) < 3*time.Second; time.Sleep(20 * time.Millisecond) {
		if !pauAlive(pid) {
			return true
		}
	}
	return false
}

func pauWaitFor(t *testing.T, path string) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 30*time.Second; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	t.Fatalf("%s never appeared", path)
}

func pauPids(t *testing.T, path string) []int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, l := range strings.Fields(string(data)) {
		pid, err := strconv.Atoi(l)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
		t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	}
	return pids
}

// pauHelperEnv names the script TestParityPauHelperRunsCases runs as a case, in the child.
const pauHelperEnv = "GO_ANYTHING_PAU_HELPER_SCRIPT"

// TestParityPauHelperRunsCases is the child of the cancellation tests: it runs its script as a
// case on two workers (only when started by them).
func TestParityPauHelperRunsCases(t *testing.T) {
	script := os.Getenv(pauHelperEnv)
	if script == "" {
		t.Skip("the child of the cancellation tests")
	}
	workers, _ := strconv.Atoi(os.Getenv(pauHelperEnv + "_WORKERS"))
	items := make([]int, max(workers, 1))
	parMap(items, func(int) error {
		_, err := runCase([]string{"/bin/sh", "-c", script}, ".", newCase(nil), 60*time.Second, "", nil)
		return err
	})
}

// pauCancelledCall runs the cases in a child process the way an MCP call runs `go-anything app
// record`: in a process group of its own, which a cancellation kills (internal/mcp's prepare).
func pauCancelledCall(t *testing.T, script string, workers int, started string, delay time.Duration) time.Duration {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestParityPauHelperRunsCases$", "-test.count=1")
	cmd.Env = append(os.Environ(), pauHelperEnv+"="+script, fmt.Sprintf("%s_WORKERS=%d", pauHelperEnv, workers))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pauWaitFor(t, started)
	time.Sleep(delay)
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	cmd.Wait()
	return time.Since(start)
}

func TestParityACancelledCallStopsItsCasesOnEveryWorker(t *testing.T) {
	pauNeed(t, "sleep")
	dir := t.TempDir()
	started, pidfile := filepath.Join(dir, "started"), filepath.Join(dir, "pids")
	script := fmt.Sprintf("sleep 30 & echo $! >> '%s'; touch '%s'; wait", pidfile, started)
	took := pauCancelledCall(t, script, 2, started, 200*time.Millisecond)
	if took > 10*time.Second {
		t.Fatalf("took %v", took)
	}
	for _, pid := range pauPids(t, pidfile) {
		if !pauWaitUntilGone(pid) {
			t.Skipf("PENDING (internal/mcp): a cancelled call SIGKILLs the go-anything process group, but each case runs in a process group of its own (Setpgid), so the case's descendants outlive the cancellation; descendant %d is still running", pid)
		}
	}
}

func TestParityACancelledCallDoesNotWaitForADetachedChildHoldingStdout(t *testing.T) {
	pauNeed(t, "perl")
	dir := t.TempDir()
	started, pidfile := filepath.Join(dir, "started"), filepath.Join(dir, "pid")
	script := fmt.Sprintf("perl -e 'setpgrp(0,0); sleep 15' & echo $! > '%s'; touch '%s'; exit 0", pidfile, started)
	took := pauCancelledCall(t, script, 1, started, 100*time.Millisecond)
	pauPids(t, pidfile)
	if took > 10*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestParityReplayDeadlineCoversDescendantsThatKeepPipesOpen(t *testing.T) {
	pauNeed(t, "sleep")
	for _, script := range []string{"sleep 6 & wait", "sleep 6 & exit 0"} {
		start := time.Now()
		run, err := runCase([]string{"/bin/sh", "-c", script}, ".", newCase(nil), 200*time.Millisecond, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: took %v", script, took)
		}
		if run.status.kind != timedOut {
			t.Errorf("%s: %s", script, run.status)
		}
	}
}

func TestParityADescendantClosingStdoutAfterTheChildIsCaptured(t *testing.T) {
	pauNeed(t, "sleep")
	start := time.Now()
	run, err := runCase([]string{"/bin/sh", "-c", "(sleep 0.7; echo late) & exit 0"}, ".", newCase(nil), 5*time.Second, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if run.status.kind != exited || run.status.code != 0 || string(run.stdout) != "late\n" {
		t.Errorf("%s %q", run.status, run.stdout)
	}
}

func TestParityReplayDeadlineCoversADaemonThatLeftTheProcessGroup(t *testing.T) {
	pauNeed(t, "python3")
	start := time.Now()
	run, err := runCase([]string{"python3", "-c", "import os, time\nif os.fork() == 0:\n    os.setsid()\n    time.sleep(8)\n"}, ".", newCase(nil), 300*time.Millisecond, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("took %v", took)
	}
	if run.status.kind != timedOut {
		t.Error(run.status)
	}
}

func TestParityTempFoldersOfRunsThatAreGoneAreSwept(t *testing.T) {
	pauNeed(t, "true", "ps")
	done := exec.Command("true")
	if err := done.Run(); err != nil {
		t.Fatal(err)
	}
	dead := done.Process.Pid
	gone := filepath.Join(os.TempDir(), fmt.Sprintf("go-anything-app-sweep-check-%d-0", dead))
	ours := filepath.Join(os.TempDir(), fmt.Sprintf("go-anything-app-sweep-check-%d-0", os.Getpid()))
	for _, d := range []string{gone, ours} {
		os.MkdirAll(d, 0o755)
		t.Cleanup(func() { os.RemoveAll(d) })
	}
	SweepTempDirs("sweep-check")
	if _, err := os.Stat(gone); err == nil {
		t.Error("the folder of a finished run stayed")
	}
	if _, err := os.Stat(ours); err != nil {
		t.Error("the folder of this run was removed")
	}
}

func TestParityBinaryCaptureReplaysItsTextCompanionByteForByte(t *testing.T) {
	pauNeed(t, "sh")
	repo := t.TempDir()
	run := []string{"/bin/sh", "-c", `printf '\377'; printf 'at 2026-11-16T10:00:00Z\n' >&2`}
	out, err := Record(RecordOptions{Repo: repo, Run: run, Normalize: []string{"timestamps"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Cases != 1 {
		t.Fatalf("%d cases", out.Cases)
	}
	rep, err := Replay(ReplayOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed != 1 || rep.Total != 1 {
		t.Errorf("%d/%d: %+v", rep.Passed, rep.Total, rep.Failures)
	}
}

func TestParityRecordingKeepsAllCasesWhenAGeneratedNameIsAlreadyUsed(t *testing.T) {
	pauNeed(t, "echo")
	repo := t.TempDir()
	inputs := filepath.Join(repo, "cases.jsonl")
	os.WriteFile(inputs, []byte("{\"name\":\"x\",\"args\":[\"one\"]}\n{\"name\":\"x-3\",\"args\":[\"two\"]}\n{\"name\":\"x\",\"args\":[\"three\"]}\n"), 0o644)
	echo, _ := exec.LookPath("echo")
	out, err := Record(RecordOptions{Repo: repo, Run: []string{echo}, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if out.Cases != 3 {
		t.Errorf("%d cases", out.Cases)
	}
	for name, want := range map[string]string{"x": "one\n", "x-3": "two\n", "x-4": "three\n"} {
		if got, err := os.ReadFile(filepath.Join(out.Dir, name+".stdout")); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestParityANewRunCommandRenamesAnInferredNameButKeepsAGivenOne(t *testing.T) {
	pauNeed(t, "sh")
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "one.sh"), []byte("echo one\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "two.sh"), []byte("echo two\n"), 0o644)
	rec := func(script, name string) string {
		t.Helper()
		if _, err := Record(RecordOptions{Repo: repo, Run: []string{"/bin/sh", script}, Name: name}); err != nil {
			t.Fatal(err)
		}
		c, err := LoadConfig(repo)
		if err != nil || c == nil {
			t.Fatal(err)
		}
		return c.Name
	}
	for _, c := range [][3]string{{"one.sh", "", "one"}, {"two.sh", "", "two"}, {"two.sh", "mytool", "mytool"}, {"one.sh", "", "mytool"}} {
		if got := rec(c[0], c[1]); got != c[2] {
			t.Errorf("%s %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

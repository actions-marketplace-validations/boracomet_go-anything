package recording

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

const (
	recordedText = `{"fn":"f","args":[1],"ok":1}` + "\n"
	changedText  = `{"fn":"f","args":[1],"ok":0}` + "\n"
)

func swapModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{core.ManifestFile: "{}", core.CasesFile: recordedText} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func onDisk(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantRestored(t *testing.T, dir string) {
	t.Helper()
	if got := onDisk(t, dir); got != recordedText {
		t.Errorf("%s holds %q after the swap", core.CasesFile, got)
	}
	left, _ := os.ReadDir(filepath.Join(dir, ".go-anything"))
	for _, e := range left {
		if e.Name() != filepath.Base(LockFile) {
			t.Errorf("the swap left %s behind", e.Name())
		}
	}
}

func TestASwappedRecordingComesBackAsTheSameFile(t *testing.T) {
	dir := swapModule(t)
	before, err := os.Stat(filepath.Join(dir, core.CasesFile))
	if err != nil {
		t.Fatal(err)
	}
	ctx, unlock, err := LockRecording(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	putBack, err := Swap(ctx, dir, []byte(changedText))
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk(t, dir); got != changedText {
		t.Errorf("the replay sees %q", got)
	}
	if msg, err := RecoverSwapped(dir); msg != "" || err != nil {
		t.Errorf("a swap whose run is alive was undone: %q, %v", msg, err)
	}
	for range 2 {
		if err := putBack(); err != nil {
			t.Fatal(err)
		}
	}
	wantRestored(t, dir)
	if after, err := os.Stat(filepath.Join(dir, core.CasesFile)); err != nil || !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("another file came back: %v", err)
	}
}

func TestTheRecordingIsSwappedOnlyUnderItsLock(t *testing.T) {
	dir := swapModule(t)
	if _, err := Swap(context.Background(), dir, []byte(changedText)); err == nil || !strings.Contains(err.Error(), "lock") {
		t.Errorf("Swap without the lock: %v", err)
	}
	wantRestored(t, dir)
}

// TestSwapHelper is the process the tests below interrupt: it swaps the recording and waits.
func TestSwapHelper(t *testing.T) {
	dir := os.Getenv("SWAP_HELPER_DIR")
	if dir == "" {
		t.Skip("run by the tests below")
	}
	ctx, _, err := LockRecording(context.Background(), dir)
	if err == nil {
		_, err = Swap(ctx, dir, []byte(changedText))
	}
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("swapped\n")
	time.Sleep(time.Minute)
}

// interrupted runs a process that swaps the recording of dir and ends it with sig.
func interrupted(t *testing.T, dir string, sig syscall.Signal) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSwapHelper$")
	cmd.Env = append(os.Environ(), "SWAP_HELPER_DIR="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	lines := bufio.NewScanner(out)
	for lines.Scan() && lines.Text() != "swapped" {
	}
	if got := onDisk(t, dir); got != changedText {
		t.Fatalf("the process did not swap the recording: %q", got)
	}
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	exit, _ := err.(*exec.ExitError)
	if exit == nil {
		t.Fatalf("the process went on after %v: %v", sig, err)
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signal() != sig {
		t.Errorf("the process ended with %v, not by %v", exit, sig)
	}
}

func TestAnInterruptedSwapPutsTheRecordingBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to send")
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := swapModule(t)
			interrupted(t, dir, sig)
			wantRestored(t, dir)
		})
	}
}

// A killed process can put nothing back: whatever takes the lock next does.
func TestAKilledSwapIsUndoneByTheNextRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to send")
	}
	for name, next := range map[string]func(dir string) error{
		"gate": func(dir string) error {
			msg, err := RecoverSwapped(dir)
			if !strings.Contains(msg, "put cases.jsonl back") {
				t.Errorf("message %q", msg)
			}
			return err
		},
		"diff": func(dir string) error {
			_, unlock, err := LockRecording(context.Background(), dir)
			if err == nil {
				unlock()
			}
			return err
		},
		"cases minimize": func(dir string) error {
			unlock, _, err := TryLockRecording(dir)
			if err == nil {
				unlock()
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := swapModule(t)
			interrupted(t, dir, syscall.SIGKILL)
			if got := onDisk(t, dir); got != changedText {
				t.Fatalf("the killed process left %q", got)
			}
			if err := next(dir); err != nil {
				t.Fatal(err)
			}
			wantRestored(t, dir)
		})
	}
}

// A recording written after the kill (a checkout, `record`) is not replaced by the older one.
func TestARecordingWrittenAfterAKilledSwapStays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to send")
	}
	dir := swapModule(t)
	interrupted(t, dir, syscall.SIGKILL)
	const newer = `{"fn":"f","args":[2],"ok":2}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	msg, err := RecoverSwapped(dir)
	if err != nil || !strings.Contains(msg, besideFile) {
		t.Errorf("%q, %v", msg, err)
	}
	if got := onDisk(t, dir); got != newer {
		t.Errorf("the newer recording was replaced by %q", got)
	}
	kept, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(besideFile)))
	if err != nil || string(kept) != recordedText {
		t.Errorf("the older one is not kept: %q, %v", kept, err)
	}
}

// Only what the replay runs can write to the file while it is swapped.
func TestAPortThatWritesToTheRecordingDoesNotChangeIt(t *testing.T) {
	dir := swapModule(t)
	ctx, unlock, err := LockRecording(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	open, err := os.OpenFile(filepath.Join(dir, core.CasesFile), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	putBack, err := Swap(ctx, dir, []byte(changedText))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open.WriteString("{}\n"); err != nil {
		t.Fatal(err)
	}
	if err := putBack(); err == nil || !strings.Contains(err.Error(), "written to") {
		t.Errorf("the write went unnoticed: %v", err)
	}
	wantRestored(t, dir)
}

// A port that removes the kept recording does not get rid of it.
func TestAPortThatRemovesTheKeptRecordingDoesNotLoseIt(t *testing.T) {
	dir := swapModule(t)
	ctx, unlock, err := LockRecording(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	putBack, err := Swap(ctx, dir, []byte(changedText))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, filepath.FromSlash(SwapDir))); err != nil {
		t.Fatal(err)
	}
	if err := putBack(); err == nil {
		t.Error("the removal went unnoticed")
	}
	wantRestored(t, dir)
}

package fuzz

// Parity with rust-anything's src/fuzz.rs unit tests: the copy an interrupted round leaves, the
// recording lock, and --keep's refusal of secrets.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// pfzModule is a folder with a manifest, the way a port module has one.
func pfzModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, core.ManifestFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func pfzRestoreDir(dir string) string { return filepath.Join(dir, harness.WorkDir, restoreDir) }

func pfzWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pfzExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// The reference's `restore_puts_files_back_or_removes_new_ones`: a file the copy holds is put
// back, and one the round made (not in the list) is removed.
func TestParityRestorePutsFilesBackOrRemovesNewOnes(t *testing.T) {
	dir := pfzModule(t)
	files := RoundFiles(dir)
	kept, fresh := files[0], files[1]
	pfzWrite(t, filepath.Join(pfzRestoreDir(dir), filepath.Base(kept)), "old")
	pfzWrite(t, filepath.Join(pfzRestoreDir(dir), restoreList), filepath.Base(kept)+"\n")
	pfzWrite(t, kept, "new")
	pfzWrite(t, fresh, "new")
	msg, err := RecoverInterrupted(dir)
	if err != nil || !strings.Contains(msg, "restored") {
		t.Fatalf("%q %v", msg, err)
	}
	if got, _ := os.ReadFile(kept); string(got) != "old" {
		t.Errorf("%s: %q", kept, got)
	}
	if pfzExists(fresh) || pfzExists(pfzRestoreDir(dir)) {
		t.Error("the new file or the copy is still there")
	}
}

// The reference's `incomplete_restore_list_does_not_change_recording`: a list still being
// written (only its temporary file) is no completed copy.
func TestParityIncompleteRestoreListDoesNotChangeRecording(t *testing.T) {
	dir := pfzModule(t)
	cases := filepath.Join(dir, core.CasesFile)
	pfzWrite(t, cases, "original recording\n")
	pfzWrite(t, filepath.Join(pfzRestoreDir(dir), restoreList+".tmp"), "")
	msg, err := putBackLocked(dir, pfzRestoreDir(dir))
	if err != nil || msg != "" {
		t.Fatalf("%q %v", msg, err)
	}
	if got, _ := os.ReadFile(cases); string(got) != "original recording\n" {
		t.Errorf("%q", got)
	}
	if pfzExists(pfzRestoreDir(dir)) {
		t.Error("the incomplete copy is still there")
	}
}

// The reference's `completed_empty_restore_list_removes_files_created_by_interrupted_round`.
func TestParityCompletedEmptyRestoreListRemovesFilesCreatedByInterruptedRound(t *testing.T) {
	dir := pfzModule(t)
	cases := filepath.Join(dir, core.CasesFile)
	pfzWrite(t, cases, "created by interrupted round\n")
	pfzWrite(t, filepath.Join(pfzRestoreDir(dir), restoreList), "")
	msg, err := putBackLocked(dir, pfzRestoreDir(dir))
	if err != nil || msg == "" {
		t.Fatalf("%q %v", msg, err)
	}
	if pfzExists(cases) || pfzExists(pfzRestoreDir(dir)) {
		t.Error("the round's recording or the copy is still there")
	}
}

// The reference's `append_kept_refuses_secrets_and_leaves_existing_recording_untouched`, with
// its class scenario (in this tool's scenario form, whose steps are {"ok": ..}): the refusal
// names the class (TestAppendKeptRefusesSecretsAndLeavesTheRecordingUntouched
// has the function form).
func TestParityAppendKeptNamesTheClassOfAScenarioHoldingASecret(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, core.CasesFile)
	original := "{\"fn\":\"ok\",\"args\":[1],\"ok\":2}\n"
	pfzWrite(t, path, original)
	canary := "example-secret-canary"
	kept := "{\"fn\":\"leak\",\"args\":[],\"ok\":\"" + canary + "\"}\n" +
		"{\"class\":\"Vault\",\"ctor\":[\"" + canary + "\"],\"calls\":[],\"results\":[{\"ok\":true}]}\n"
	err := appendKept(dir, kept, []string{"MY_API_TOKEN=" + canary})
	if err == nil || !strings.Contains(err.Error(), "MY_API_TOKEN (in leak, Vault)") || strings.Contains(err.Error(), canary) {
		t.Errorf("%v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != original {
		t.Errorf("the recording changed: %q", got)
	}
}

// The reference's `two_runs_on_one_crate_do_not_overlap`.
func TestParityTwoRunsOnOneModuleDoNotOverlap(t *testing.T) {
	dir := pfzModule(t)
	first, err := takeRecordingLock(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var entered atomic.Bool
	done := make(chan error, 1)
	go func() {
		second, err := takeRecordingLock(context.Background(), dir)
		if err == nil {
			entered.Store(true)
			second()
		}
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	if entered.Load() {
		t.Fatal("the second run went on while the first held the recording")
	}
	first()
	if err := <-done; err != nil || !entered.Load() {
		t.Fatalf("the second run did not go on once the first let go: %v", err)
	}
}

// The reference's `a_cancelled_call_stops_waiting_for_the_lock_and_puts_nothing_back`.
func TestParityACancelledCallStopsWaitingForTheLock(t *testing.T) {
	dir := pfzModule(t)
	first, err := takeRecordingLock(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	done := make(chan error, 1)
	go func() {
		unlock, err := takeRecordingLock(ctx, dir)
		if err == nil {
			unlock()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "cancelled") {
			t.Errorf("a cancelled call went on with the lock: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled call still waits for the lock")
	}
}

// The reference's `a_folder_that_is_no_crate_gets_no_lock_file`.
func TestParityAFolderThatIsNoModuleGetsNoLockFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "none")
	unlock, err := takeRecordingLock(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if pfzExists(dir) {
		t.Error("taking the lock made the folder")
	}
}

// The reference's `a_thread_that_holds_the_lock_takes_it_again_and_others_still_wait`, the half
// with a Go meaning: while a run holds the lock, a try (the recovery `gate` runs) does not put a
// live run's recording back. Taking the lock twice on one call path has none: nothing a run
// holding it calls takes it again.
func TestParityATryWhileARunHoldsTheLockDoesNotRecoverALiveRun(t *testing.T) {
	dir := pfzModule(t)
	cases := filepath.Join(dir, core.CasesFile)
	pfzWrite(t, cases, "live round\n")
	pfzWrite(t, filepath.Join(pfzRestoreDir(dir), restoreList), "")
	held, err := takeRecordingLock(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if msg, err := RecoverInterrupted(dir); err != nil || msg != "" {
		t.Errorf("recovered under a live run: %q %v", msg, err)
	}
	if !pfzExists(cases) || !pfzExists(pfzRestoreDir(dir)) {
		t.Error("the live run's files were touched")
	}
	held()
	if msg, err := RecoverInterrupted(dir); err != nil || msg == "" {
		t.Errorf("once the run let go: %q %v", msg, err)
	}
}

//go:build unix

package audit

import (
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

// The reference's `an_entry_waits_for_a_writer_holding_the_log`: another process holds the log's
// lock halfway through writing its line. Append must wait for it, and so not take that half line
// for a torn one and start the next entry on a line of its own in the middle of it.
func TestAnEntryWaitsForAWriterHoldingTheLog(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, File)
	entry := Entry{Command: "gate", Change: "gate", Version: "1.0.0"}
	if err := Append(repo, entry); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if _, err := held.WriteString(`{"time":"","command":"gate",`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Append(repo, entry) }()
	select {
	case err := <-done:
		t.Fatalf("Append did not wait for the lock holder (err %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := held.WriteString(`"change":"gate","version":"1.0.0"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if log.Unreadable != 0 || !reflect.DeepEqual(log.Entries, []Entry{entry, entry, entry}) {
		t.Errorf("entries %+v, unreadable %d\n%s", log.Entries, log.Unreadable, readFile(t, file))
	}
}

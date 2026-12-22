package recording

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/boracomet/go-anything/internal/core"
)

// SwapDir holds the recording while a changed one stands in its place (Swap), relative to the
// port module. The one file in it is the recording itself, not a copy, and is named after the
// digest of the text that replaced it.
const SwapDir = ".go-anything/canary-restore"

// besideFile is where a kept recording goes when cases.jsonl was written again since.
const besideFile = ".go-anything/cases.before-canary.jsonl"

// Swap puts text in the place of the recording, for a replay that must see changed answers, and
// returns the function that puts the recording back, as the same file. The caller holds the recording lock (ctx comes from LockRecording).
//
// Whatever ends the run, the recording comes back: Ctrl-C, SIGTERM and SIGHUP put it back before
// they end the process, and a run that is killed leaves it in SwapDir, where the next command that
// takes the recording lock finds it (RecoverSwapped).
func Swap(ctx context.Context, moduleDir string, text []byte) (putBack func() error, err error) {
	if !HoldsLock(ctx, moduleDir) {
		return nil, errors.New("the recording is swapped only under its lock")
	}
	path := filepath.Join(moduleDir, core.CasesFile)
	before, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(moduleDir, filepath.FromSlash(SwapDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	next := filepath.Join(filepath.Dir(dir), "cases.canary.jsonl")
	if err := os.WriteFile(next, text, 0o644); err != nil {
		return nil, err
	}
	kept := filepath.Join(dir, swapName(text))

	var mu sync.Mutex
	var back bool
	var failed error
	done := make(chan struct{})
	restore := func() error {
		mu.Lock()
		defer mu.Unlock()
		if back {
			return failed
		}
		back = true
		close(done)
		failed = os.Rename(kept, path)
		if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, before) {
			// Only what the replay ran could write to the recording or remove the kept one.
			failed = errors.Join(failed, fmt.Errorf("%s was written to during the replay; it is put back as it was", core.CasesFile), os.WriteFile(path, before, 0o644))
		}
		failed = errors.Join(failed, os.RemoveAll(dir))
		return failed
	}

	stops := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // under nohup
		stops = append(stops, syscall.SIGHUP)
	}
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, stops...)
	// A second name for the file, so that at every moment there is a cases.jsonl to read; a file
	// system without links gets a move.
	if err = os.Link(path, kept); err != nil {
		err = os.Rename(path, kept)
	}
	if err != nil {
		signal.Stop(caught)
		return nil, errors.Join(err, os.Remove(next), os.RemoveAll(dir))
	}
	go func() {
		select {
		case <-done:
			signal.Stop(caught)
		case s := <-caught:
			_ = restore()
			// The signal again, to whoever else listens; with nobody it ends the process as it
			// would have.
			signal.Stop(caught)
			self, err := os.FindProcess(os.Getpid())
			if err != nil || self.Signal(s) != nil {
				os.Exit(1)
			}
		}
	}()
	mu.Lock()
	if back { // a signal came first
		err = errors.New("interrupted")
	} else {
		err = os.Rename(next, path)
	}
	mu.Unlock()
	if err != nil {
		return nil, errors.Join(err, restore(), os.Remove(next))
	}
	return restore, nil
}

func swapName(text []byte) string { return fmt.Sprintf("%x.jsonl", sha256.Sum256(text)) }

// RecoverSwapped puts back the recording that a killed run left in SwapDir, and returns the
// message to print when it did ("" when there was nothing). It does nothing while a run holds the
// recording lock: that run is alive and puts it back itself.
func RecoverSwapped(moduleDir string) (string, error) {
	if _, err := os.Stat(filepath.Join(moduleDir, filepath.FromSlash(SwapDir))); err != nil {
		return "", nil
	}
	unlock, locked, err := tryFileLock(filepath.Join(moduleDir, filepath.FromSlash(LockFile)))
	if err != nil || !locked {
		return "", err
	}
	defer unlock()
	return recoverSwapped(moduleDir)
}

// recoverSwapped is RecoverSwapped for a caller that holds the lock.
func recoverSwapped(moduleDir string) (string, error) {
	dir := filepath.Join(moduleDir, filepath.FromSlash(SwapDir))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil // there is no such folder: nothing was swapped
	}
	message := ""
	path := filepath.Join(moduleDir, core.CasesFile)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		kept := filepath.Join(dir, e.Name())
		now, err := os.ReadFile(path)
		if old, oldErr := os.ReadFile(kept); err == nil && oldErr == nil && bytes.Equal(now, old) {
			continue // the run ended before the changed recording was in place, or after it was gone
		}
		if err == nil && swapName(now) != e.Name() {
			// Someone wrote a recording since (a checkout, an editor): theirs stays.
			if err := os.Rename(kept, filepath.Join(moduleDir, filepath.FromSlash(besideFile))); err != nil {
				return "", err
			}
			message = fmt.Sprintf("an interrupted `gate` had put %s aside, and it was written again since: the one from before is in %s", core.CasesFile, besideFile)
			continue
		}
		if err := os.Rename(kept, path); err != nil {
			return "", err
		}
		message = fmt.Sprintf("put %s back as it was before an interrupted `gate` changed its answers", core.CasesFile)
	}
	return message, os.RemoveAll(dir)
}

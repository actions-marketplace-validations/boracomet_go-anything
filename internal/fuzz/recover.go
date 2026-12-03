// Recovery of a recording an interrupted `fuzz` left behind: rust-anything's
// `fuzz::recover_interrupted`. A killed run cannot put its files back, so the copy it kept in
// `.go-anything/fuzz-restore/` is put back by the next command that reads the recording.
//
// This tool's `fuzz` appends its kept cases with one atomic write at the end (see the package
// comment), so a round it runs has nothing to put back. The recovery is kept for the copy an
// older run or another build of this file left, and `gate` calls it before it reads the cases;
// it is a no-op when there is no copy.
package fuzz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/recording"
)

const (
	// restoreDir is the copy of the round's files, under the work folder.
	restoreDir = "fuzz-restore"
	// restoreList is the list of which files were present, written last: a copy without one was
	// still being made, so the recording was never touched.
	restoreList = "present.txt"
)

// RoundFiles are the files a fuzz round writes into and puts back: the recording and the list
// of inputs `record` left out. Their names are what `present.txt` holds.
func RoundFiles(moduleDir string) []string {
	return []string{
		filepath.Join(moduleDir, core.CasesFile),
		filepath.Join(moduleDir, filepath.FromSlash(recording.LeftOutFile)),
	}
}

// RecoverInterrupted puts back what an interrupted `fuzz` left in the recording, and returns the
// message to print when it did ("" when there was nothing to put back). It does nothing while a
// run holds the recording lock (a live run is not interrupted).
func RecoverInterrupted(moduleDir string) (string, error) {
	dir := filepath.Join(moduleDir, harness.WorkDir, restoreDir)
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	unlock, locked, err := tryRecordingLock(moduleDir)
	if err != nil {
		return "", err
	}
	if !locked {
		return "", nil
	}
	defer unlock()
	return putBackLocked(moduleDir, dir)
}

// putBackLocked puts the files of an interrupted round back from its copy. The caller holds the
// recording lock.
func putBackLocked(moduleDir, dir string) (string, error) {
	list, err := os.ReadFile(filepath.Join(dir, restoreList))
	if err != nil {
		// The copy was still being made, so the recording was not touched yet.
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			return "", removeErr
		}
		return "", nil
	}
	present := map[string]bool{}
	for _, name := range strings.Split(string(list), "\n") {
		if name != "" {
			present[name] = true
		}
	}
	for _, path := range RoundFiles(moduleDir) {
		name := filepath.Base(path)
		if present[name] {
			if err := copyFile(filepath.Join(dir, name), path); err != nil {
				return "", err
			}
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	return fmt.Sprintf("restored %s and its lists from the copy an interrupted `fuzz` left in %s", core.CasesFile, dir), nil
}

// copyFile replaces dst with the contents of src.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".restore.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// tryRecordingLock takes the recording lock without waiting (recording.TryLockRecording): locked
// is false when another run holds it, and a live round is not interrupted.
func tryRecordingLock(moduleDir string) (unlock func(), locked bool, err error) {
	return recording.TryLockRecording(moduleDir)
}

// takeRecordingLock waits for the recording lock (recording.LockRecording).
func takeRecordingLock(ctx context.Context, moduleDir string) (unlock func(), err error) {
	_, unlock, err = recording.LockRecording(ctx, moduleDir)
	return unlock, err
}

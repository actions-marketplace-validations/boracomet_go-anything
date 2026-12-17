package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Upstream 5.3.0 #1744 and 6.0.0 #2192: `app record` with no command names why, and a command that
// is not there is named as such; neither leaves the lock folder behind.
func TestGapRecordRefusesAMissingCommandWithoutLeavingTheLockFolder(t *testing.T) {
	for _, run := range [][]string{{"definitely-not-a-program-xyz"}, {"./nothing-here"}, nil} {
		repo := t.TempDir()
		_, err := Record(RecordOptions{Repo: repo, Run: run})
		if err == nil {
			t.Fatalf("%v: no error", run)
		}
		switch {
		case run == nil && (!strings.Contains(err.Error(), "no "+ConfigFile+" in "+repo) || !strings.Contains(err.Error(), "app record "+ShellQuote(repo)+" --")):
			t.Errorf("no command: %v", err)
		case run != nil && !strings.Contains(err.Error(), "check the workload command (`"+run[0]+"` not found)"):
			t.Errorf("%v: %v", run, err)
		}
		if _, statErr := os.Stat(filepath.Join(repo, "go")); !os.IsNotExist(statErr) {
			t.Errorf("%v left %s", run, filepath.Join(repo, "go"))
		}
	}
}

package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Upstream 5.3.0 #1753: a log whose lines all fail to parse says no entry could be read, not
// "No changes logged yet" above the skipped-line notice. Upstream 5.2.0 #1844: a last line cut
// inside a character is skipped, not a failure of the whole log.
func TestGapLogWithOnlyUnreadableLinesSaysSo(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(File)), []byte("{\"time\":\"caf\xc3"), 0o644); err != nil {
		t.Fatal(err)
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	text := Text(log)
	if strings.Contains(text, "No changes logged yet") || !strings.Contains(text, "No entry in ") || !strings.Contains(text, "1 line was skipped.") {
		t.Errorf("text: %q", text)
	}
}

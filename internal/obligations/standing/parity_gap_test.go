package standing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

// Upstream 5.3.0 #1321, #1758: `check`, `waive` and `attest` refuse a folder with no source of a
// supported language and nothing recorded, and write nothing there.
func TestGapAFolderWithNoSourceIsRefusedAndNothingIsWritten(t *testing.T) {
	empty := t.TempDir()
	if _, err := Check(empty); err == nil || !strings.Contains(err.Error(), "nothing to decide") {
		t.Errorf("Check: %v", err)
	}
	if _, err := Waive(empty, []string{"x"}, "because"); err == nil || !strings.Contains(err.Error(), "nothing to decide") {
		t.Errorf("Waive: %v", err)
	}
	if _, err := Attest(empty, []obligations.Family{obligations.Family("export")}, "because"); err == nil {
		t.Errorf("Attest wrote an ADR for code that does not exist")
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Errorf("wrote %v", entries)
	}
	// Something recorded counts: a binary original with cases is decided as before.
	if err := os.MkdirAll(filepath.Join(empty, "go", "app-cases"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := NoSource(empty); err != nil {
		t.Errorf("a recorded original was refused: %v", err)
	}
}

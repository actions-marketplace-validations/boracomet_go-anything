package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An old `ruby` on PATH stops the run with the fix (upstream #1730, #1855): macOS's Ruby 2.6
// recorded every call as an ArgumentError.
func TestCheckRubyRefusesRubyBefore3(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("shell stand-in")
	}
	dir := t.TempDir()
	for name, banner := range map[string]string{"old": "ruby 2.6.10p210 (2022-04-12 revision 67958) [universal.x86_64-darwin21]", "new": "ruby 3.4.1 (2024-12-25 revision 48d4efcb85) +PRISM [arm64-darwin24]"} {
		script := "#!/bin/sh\necho '" + banner + "'\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	err := checkRuby(filepath.Join(dir, "old"))
	if err == nil || !strings.Contains(err.Error(), "needs Ruby 3.0+") || !strings.Contains(err.Error(), "2.6.10") {
		t.Errorf("ruby 2.6: %v", err)
	}
	if err := checkRuby(filepath.Join(dir, "new")); err != nil {
		t.Errorf("ruby 3.4: %v", err)
	}
	if err := checkRuby(filepath.Join(dir, "missing")); err != nil {
		t.Errorf("a ruby that cannot run is the start error's to report: %v", err)
	}
}

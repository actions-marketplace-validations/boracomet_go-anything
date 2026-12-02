// Package measuretest is what the tests of `report`, `map` and `clean` share: a copy of one of the
// two demo ports (real, recorded, with their audit log) to run the commands on.
package measuretest

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Need skips the test when a tool is missing, or under -short.
func Need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// CopyDemo copies a demo's tracked files (not what a build makes) into a temporary folder and
// returns its path. It must be called from a package two folders below the repository root.
func CopyDemo(t *testing.T, name string) string {
	t.Helper()
	from := filepath.Join("..", "..", "demo", name)
	to := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "build", ".go-anything", "__pycache__":
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return to
}

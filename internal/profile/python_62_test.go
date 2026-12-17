package profile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParity62PythonProfilePropagatesNonZeroSysExit(t *testing.T) {
	py := "python3"
	if _, err := exec.LookPath(py); err != nil {
		t.Skip("python3 not installed")
	}
	dir := t.TempDir()
	work := t.TempDir()
	script := filepath.Join(dir, "fail.py")
	if err := os.WriteFile(script, []byte("import sys\nsys.exit(3)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := runPython(context.Background(), dir, []string{py, script}, work); err == nil {
		t.Fatal("expected runPython to fail on sys.exit(3), got nil")
	}
}

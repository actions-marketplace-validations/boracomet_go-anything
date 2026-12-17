package walk

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Upstream 5.3.0 #2195: a `.gitignore` below the scanned folder can re-include (`!pattern`) a path
// that a `.gitignore` above it ignores, as in git.
func TestGapAnInnerGitignoreCanReincludeWhatAnOuterOneIgnores(t *testing.T) {
	root := t.TempDir()
	put := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(".gitignore", "*.py\n")
	put("sub/.gitignore", "!keep.py\n")
	put("sub/keep.py", "x = 1\n")
	put("sub/drop.py", "x = 2\n")
	put("top.py", "x = 3\n")
	got, err := Files(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got, "sub/keep.py") || slices.Contains(got, "sub/drop.py") || slices.Contains(got, "top.py") {
		t.Errorf("%v", got)
	}
}

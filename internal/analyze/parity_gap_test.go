package analyze_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
)

// Upstream 5.3.0 #1758: source of another language that ignore rules exclude is named, not "no
// source of a supported language".
func TestGapAnalyzeNamesIgnoredSourceOfAnotherLanguage(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("tool.py\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tool.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := analyze.Run(root, analyze.Options{Lang: core.LangTS})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.Warnings, "\n")
	if !strings.Contains(joined, "1 file of Python") || !strings.Contains(joined, "excluded by ignore rules") || strings.Contains(joined, "no source files of a supported language") {
		t.Errorf("%v", r.Warnings)
	}
}

package harness_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/harness"
)

// copyDemo copies demo/<name> into a temporary folder, without built libraries and packages.
func copyDemo(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "demo", name)
	dst := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == "node_modules" || d.Name() == ".go-anything" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func wantAll(t *testing.T, cov *core.Coverage, file string, lines int) {
	t.Helper()
	if cov == nil || len(cov.Files) != 1 || cov.Files[0].File != file || cov.Lines != lines || cov.Reached != lines || cov.Files[0].Missed != "" {
		t.Errorf("coverage: %+v, want all %d lines of %s", cov, lines, file)
	}
}

// STATUS "known and not fixed yet": gate's coverage counted the lines of an `enable` block as
// lines of the original, so the enabled py-textkit read 59 of 71 lines (83%). The block is
// go-anything's; the original is the same 59 lines whether the unit is on or off.
func TestCoverageOfAnEnabledUnitLeavesOutTheEnableBlock(t *testing.T) {
	need(t, "python3", "go")
	repo := copyDemo(t, "py-textkit")
	mod := filepath.Join(repo, "go", "textkit-go")
	mustBuild(t, mod)
	if _, err := enable.Enable(mod, enable.Options{}); err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(repo, "textkit.py")
	if text := readFile(t, orig); !strings.Contains(text, block.Start) {
		t.Fatal("enable wrote no block")
	}
	cov, err := harness.Coverage(context.Background(), mod, []string{orig}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantAll(t, cov, "textkit.py", 59)
}

// The same for a TS/JS original, whose coverage is read from V8's byte ranges: a block put into
// textkit.ts by block.Insert (a harmless one, so the port need not be built with koffi) is left
// out of the lines counted.
func TestNodeCoverageLeavesOutTheEnableBlock(t *testing.T) {
	need(t, "node")
	repo := copyDemo(t, "ts-textkit")
	mod := filepath.Join(repo, "go", "textkit-go")
	orig := filepath.Join(repo, "textkit.ts")
	blk := "// " + block.Start + " textkit-go is on. `go-anything disable go/textkit-go` removes this block.\n" +
		"const goAnythingOn = process.env.GO_ANYTHING_UNIT_TEXTKIT !== 'original'\n" +
		"if (goAnythingOn && process.env.NEVER_SET) {\n  console.log('never')\n}\n" +
		"// " + block.End + " textkit-go\n"
	text := readFile(t, orig)
	if err := os.WriteFile(orig, []byte(block.Insert(text, blk, block.JS)), 0o644); err != nil {
		t.Fatal(err)
	}
	cov, err := harness.Coverage(context.Background(), mod, []string{orig}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantAll(t, cov, "textkit.ts", 53)
}

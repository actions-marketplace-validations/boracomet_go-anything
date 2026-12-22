package stage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestACopyWorksFromAnywhereAndLeavesTheWorkBehind(t *testing.T) {
	repo := t.TempDir()
	mod := filepath.Join(repo, "go", "x-go")
	write(t, mod, map[string]string{
		core.ManifestFile:       `{"schema":"go-anything/bridge@1","root":"../.."}`,
		"go.mod":                "module x_go\n\nreplace (\n\texample.com/a => ../shared/a\n\texample.com/b => ./third_party/b\n\texample.com/c v1.0.0 => example.com/d v1.2.3\n)\n",
		core.PortFile:           "package port\n",
		"third_party/b/go.mod":  "module example.com/b\n",
		".go-anything/log":      "",
		"build/libx.so":         "",
		".git/HEAD":             "",
		"node_modules/x/y.json": "{}",
	})
	if err := os.Symlink(filepath.Join(mod, core.PortFile), filepath.Join(mod, "port", "linked.go")); err != nil {
		t.Skip(err)
	}
	dst := t.TempDir()
	if err := Copy(mod, dst, repo); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{".go-anything", "build", ".git", "node_modules"} {
		if _, err := os.Lstat(filepath.Join(dst, gone)); err == nil {
			t.Errorf("%s was copied", gone)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dst, "port", "linked.go")); err != nil || string(got) != "package port\n" {
		t.Errorf("a linked source file is not in the copy: %q %v", got, err)
	}
	gomod, _ := os.ReadFile(filepath.Join(dst, "go.mod"))
	want := `example.com/a => "` + filepath.ToSlash(filepath.Join(repo, "go", "shared", "a")) + `"`
	for _, has := range []string{want, "example.com/b => ./third_party/b", "example.com/c v1.0.0 => example.com/d v1.2.3"} {
		if !strings.Contains(string(gomod), has) {
			t.Errorf("go.mod lacks %q:\n%s", has, gomod)
		}
	}
	m, err := core.ReadManifest(dst)
	if err != nil {
		t.Fatal(err)
	}
	if root, err := m.OriginalRoot(dst); err != nil || filepath.Clean(root) != filepath.Clean(repo) {
		t.Errorf("the copy's original is in %s, want %s (%v)", root, repo, err)
	}
}

// node_modules without koffi must not be linked: the build installs koffi into the copy, and
// through a link it would write into the module it was given.
func TestOnlyANodeModulesWithKoffiIsLinked(t *testing.T) {
	mod, dst := t.TempDir(), t.TempDir()
	write(t, mod, map[string]string{core.ManifestFile: `{}`, "node_modules/koffi/package.json": "{}"})
	if err := Copy(mod, dst, mod); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "node_modules", "koffi", "package.json")); err != nil {
		t.Error(err)
	}
}

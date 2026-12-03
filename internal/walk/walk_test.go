package walk

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func list(t *testing.T, root string, keep Keep) []string {
	t.Helper()
	got, err := Files(root, keep)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestGitignoreRules(t *testing.T) {
	root := tree(t, map[string]string{
		".gitignore":         "*.log\nbuild/\n/top.txt\n!keep.log\nsrc/**/gen\n",
		"a.py":               "",
		"x.log":              "",
		"keep.log":           "",
		"top.txt":            "",
		"sub/top.txt":        "",
		"build/out.py":       "",
		"src/build/b.py":     "",
		"src/a/b/gen/g.py":   "",
		"src/a/real.py":      "",
		".hidden/secret.py":  "",
		"sub/.ignore":        "skip.py\n",
		"sub/skip.py":        "",
		"sub/deeper/skip.py": "",
		"sub/ok.py":          "",
	})
	got := list(t, root, nil)
	// `build/` ignores a folder at any depth: src/build/b.py goes too.
	want := []string{"a.py", "keep.log", "src/a/real.py", "sub/ok.py", "sub/top.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestKeepPrunesFolders(t *testing.T) {
	root := tree(t, map[string]string{"node_modules/x/a.js": "", "src/a.js": "", "src/fixtures/b.js": ""})
	got := list(t, root, func(rel string, isDir bool) bool {
		return !isDir || (filepath.Base(rel) != "node_modules" && filepath.Base(rel) != "fixtures")
	})
	if want := []string{"src/a.js"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

// Ignore rules above the repository are skipped, so a `*` in a home-folder .gitignore does not
// hide every file; the ones between the repository root and the scanned folder apply.
func TestIgnoreRulesAboveTheRepositoryAreSkipped(t *testing.T) {
	outer := tree(t, map[string]string{
		".gitignore":                "*\n",
		"repo/.git/HEAD":            "",
		"repo/.gitignore":           "ignored_dir/\n",
		"repo/pkg/ignored_dir/a.py": "",
		"repo/pkg/b.py":             "",
	})
	got := list(t, filepath.Join(outer, "repo", "pkg"), nil)
	if want := []string{"b.py"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPortModulesAreNotTheOriginal(t *testing.T) {
	root := tree(t, map[string]string{"go/textkit-go/go-anything.json": "{}", "go/textkit-go/port/port.go": "", "src/a.py": ""})
	got := list(t, root, nil)
	if want := []string{"src/a.py"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestIgnoredFilesCountsWhatTheRulesHide(t *testing.T) {
	root := tree(t, map[string]string{".gitignore": "*.py\n", "a.py": "", "b.py": "", "node_modules/c.py": ""})
	if n := IgnoredFiles(root, []string{"py"}); n != 2 {
		t.Errorf("IgnoredFiles = %d, want 2", n)
	}
}

func TestResolveRootNamesAMissingFolder(t *testing.T) {
	if _, err := ResolveRoot(filepath.Join(t.TempDir(), "nope")); err == nil || !isNoFolder(err) {
		t.Errorf("got %v", err)
	}
}

func isNoFolder(err error) bool {
	return err != nil && len(err.Error()) > 9 && err.Error()[:9] == "no folder"
}

// A link is never listed, as the reference's walk does not list it: what it leads to is read
// when an import or a manifest names it.
func TestALinkIsNotListed(t *testing.T) {
	root := tree(t, map[string]string{"real.py": "", "dir/inner.py": ""})
	if err := os.Symlink(filepath.Join(root, "real.py"), filepath.Join(root, "link.py")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Symlink(filepath.Join(root, "dir"), filepath.Join(root, "dirlink")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if got, want := list(t, root, nil), []string{"dir/inner.py", "real.py"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

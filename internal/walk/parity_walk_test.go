package walk

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The reference's `a_missing_root_is_no_folder_not_an_os_error`: the exact words, and an
// existing folder comes back canonical.
func TestParityAMissingRootIsNoFolderNotAnOSError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-folder")
	if _, err := ResolveRoot(missing); err == nil || err.Error() != "no folder "+missing {
		t.Errorf("got %v", err)
	}
	here := t.TempDir()
	want, err := filepath.EvalSymlinks(here)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveRoot(here); err != nil || got != want {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
}

// The reference's `ignore_files_above_the_repository_are_not_read`: outside a repository no
// ignore file above the root is read; inside one, the repository's own rules apply to the root
// and to a folder inside it.
func TestParityIgnoreFilesAboveTheRepositoryAreNotRead(t *testing.T) {
	tmp := tree(t, map[string]string{
		"home/.gitignore":        "*\n",
		"home/proj/src/a.ts":     "",
		"home/proj/src/gen/b.ts": "",
	})
	repo := filepath.Join(tmp, "home", "proj")
	if got, want := list(t, repo, nil), []string{"src/a.ts", "src/gen/b.ts"}; !reflect.DeepEqual(got, want) {
		t.Errorf("not a repository: %v", got)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("/src/gen/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := list(t, repo, nil), []string{"src/a.ts"}; !reflect.DeepEqual(got, want) {
		t.Errorf("repository root: %v", got)
	}
	if got, want := list(t, filepath.Join(repo, "src"), nil), []string{"a.ts"}; !reflect.DeepEqual(got, want) {
		t.Errorf("folder inside the repository: %v", got)
	}
}

// The reference's `bridge_crates_inside_the_project_are_not_source`: a port module inside the
// project is not the original's source, and a walk of the module itself still sees its files.
func TestParityPortModulesInsideTheProjectAreNotSource(t *testing.T) {
	root := tree(t, map[string]string{
		"src/A.java":               "",
		"go/x-go/go-anything.json": "{}",
		"go/x-go/java/A.java":      "",
	})
	if got, want := list(t, root, nil), []string{"src/A.java"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	found := false
	for _, f := range list(t, filepath.Join(root, "go", "x-go"), nil) {
		found = found || f == "java/A.java"
	}
	if !found {
		t.Error("a walk of the module itself still sees its files")
	}
}

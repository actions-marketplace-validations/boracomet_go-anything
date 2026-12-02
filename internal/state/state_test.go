package state

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// state.rs `port_version_follows_the_port_and_its_cases_only`.
func TestPortVersionFollowsThePortAndItsCasesOnly(t *testing.T) {
	c := t.TempDir()
	write(t, filepath.Join(c, "port/port.go"), "package port\n")
	write(t, filepath.Join(c, "cases.jsonl"), `{"fn":"f"}`+"\n")
	first := PortVersion(c)
	if len(first) != 16 {
		t.Fatalf("%q", first)
	}
	write(t, filepath.Join(c, LastGate), "{}")
	write(t, filepath.Join(c, "build/libx.so"), "x")
	if PortVersion(c) != first {
		t.Error("results and build output are not the port")
	}
	write(t, filepath.Join(c, "port/port.go"), "package port \n")
	second := PortVersion(c)
	if second == first {
		t.Error("the port changed")
	}
	write(t, filepath.Join(c, "cases.jsonl"), `{"fn":"g"}`+"\n")
	if PortVersion(c) == second {
		t.Error("the cases changed")
	}
}

// state.rs `renaming_a_module_folder_a_link_points_at_is_another_version`.
func TestRenamingAFolderALinkPointsAtIsAnotherVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "port/port.go"), "package port\n")
	write(t, filepath.Join(dir, "port/z/z.go"), "package z\n")
	if err := os.Symlink("z", filepath.Join(dir, "port/a")); err != nil {
		t.Skip(err)
	}
	before := PortVersion(dir)
	os.Rename(filepath.Join(dir, "port/z"), filepath.Join(dir, "port/y"))
	os.Remove(filepath.Join(dir, "port/a"))
	os.Symlink("y", filepath.Join(dir, "port/a"))
	if PortVersion(dir) == before {
		t.Error("a renamed folder is the same version")
	}
}

// state.rs `port_version_follows_a_symlinked_source`.
func TestPortVersionFollowsASymlinkedSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "shared/port.go"), "package port\n")
	os.MkdirAll(filepath.Join(dir, "port"), 0o755)
	if err := os.Symlink(filepath.Join(dir, "shared/port.go"), filepath.Join(dir, "port/port.go")); err != nil {
		t.Skip(err)
	}
	os.Symlink(filepath.Join(dir, "port"), filepath.Join(dir, "port/again"))
	before := PortVersion(dir)
	write(t, filepath.Join(dir, "shared/port.go"), "package port\n\nfunc F() { panic(1) }\n")
	if PortVersion(dir) == before {
		t.Error("the port changed through its symlink")
	}
}

// state.rs `repository_paths_become_relative`.
func TestRepositoryPathsBecomeRelative(t *testing.T) {
	for _, c := range []struct{ text, repo, want string }{
		{"built /home/me/app/go/x-go/libx.so", "/home/me/app", "built go/x-go/libx.so"},
		{"built /tmp/other/libx.so", "/home/me/app", "built /tmp/other/libx.so"},
		{"built /private/var/f/T/app/go/libx.so", "/var/f/T/app", "built go/libx.so"},
	} {
		if got := RelativeToRepo(c.text, c.repo); got != c.want {
			t.Errorf("RelativeToRepo(%q, %q) = %q", c.text, c.repo, got)
		}
	}
}

func TestSaveAndLoadAStampedResult(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "port/port.go"), "package port\n")
	s := NewStamp(dir, "go")
	if s.Schema != "go-anything/go@1" || s.Port != PortVersion(dir) || len(s.At) != 20 {
		t.Fatalf("%+v", s)
	}
	Save(dir, LastGo, s)
	var back Stamp
	if !Load(dir, LastGo, &back) || back != s {
		t.Errorf("%+v", back)
	}
	if Load(dir, LastGate, &back) {
		t.Error("loaded a file that is not there")
	}
}

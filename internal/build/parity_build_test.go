package build

// Ports of rust-anything's src/harness.rs tests on installing a built library
// (`an_installed_library_is_dated_now_not_like_the_file_it_was_copied_from`,
// `a_library_is_dated_when_its_build_started`), its `run_reports_missing_program_clearly` for the
// build step, and src/harness_py.rs `the_native_file_sits_in_the_package_with_the_platform_suffix`.
// Every identifier starts with `pbd`.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/process"
)

// pbdModule scaffolds a one-function Python port module whose stubs build.
func pbdModule(t *testing.T) *bridge.Outcome {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil || testing.Short() {
		t.Skip("builds a port module")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "m.py"), []byte("def f(n: int) -> int:\n    return n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "m.py"}, &core.UnitExports{Exports: []core.Export{
		{Name: "f", File: "m.py", Line: 1, Returns: "int", Params: []core.Param{{Name: "n", TSType: "int"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A library go hands out unchanged (its cache, or the file already in place) is dated by this
// build, not like the file it came from: an old date would make diff refuse a current build.
func TestParityBuildAnInstalledLibraryIsDatedNowNotLikeTheFileItWasCopiedFrom(t *testing.T) {
	out := pbdModule(t)
	lib, err := Build(context.Background(), out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Unix(86_400, 0)
	if err := os.Chtimes(lib, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), out.ModuleDir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(lib)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().After(old.Add(365 * 24 * time.Hour)) {
		t.Fatalf("the rebuilt library carries the old date %s", info.ModTime())
	}
}

// The library is dated when its build started, so a source saved while go compiled is newer
// than it (and diff refuses it) instead of passing for the version it was built from.
func TestParityBuildALibraryIsDatedWhenItsBuildStarted(t *testing.T) {
	out := pbdModule(t)
	before := time.Now()
	lib, err := Build(context.Background(), out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	info, err := os.Stat(lib)
	if err != nil {
		t.Fatal(err)
	}
	// The file system may keep whole seconds only.
	if at := info.ModTime(); at.Before(before.Add(-time.Second)) || !at.Before(after) {
		t.Fatalf("the library is dated %s; the build ran from %s to %s", at, before, after)
	}
}

// A `go` that is not there is named, with how to install it, and the operating system's wording
// is left out.
func TestParityBuildAMissingGoIsNamedAndPointsToDoctor(t *testing.T) {
	out := pbdModule(t)
	t.Setenv("PATH", t.TempDir())
	_, err := Build(context.Background(), out.ModuleDir)
	var missing *process.MissingError
	if err == nil || !strings.Contains(err.Error(), "`go` not found on PATH") || !strings.Contains(err.Error(), core.Name+" doctor") || strings.Contains(err.Error(), "executable file") {
		t.Fatalf("%v", err)
	}
	if !errors.As(err, &missing) {
		t.Fatalf("not a MissingError: %T", err)
	}
}

// harness_py.rs `the_native_file_sits_in_the_package_with_the_platform_suffix`: the library the
// wrappers load sits in build/, named after the module with the platform's prefix and suffix.
func TestParityBuildTheLibraryHasThePlatformsName(t *testing.T) {
	m := &core.Manifest{ModuleName: "text-tools-go"}
	want := map[string]string{"darwin": "libtext_tools_go.dylib", "windows": "text_tools_go.dll"}[runtime.GOOS]
	if want == "" {
		want = "libtext_tools_go.so"
	}
	dir := filepath.Join("units", "text-tools-go")
	if got := Library(dir, m); got != filepath.Join(dir, Dir, want) {
		t.Fatalf("%s, want %s", got, filepath.Join(dir, Dir, want))
	}
}

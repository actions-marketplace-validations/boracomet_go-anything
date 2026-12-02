package cache_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/cache"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/measuretest"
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

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// A repository with one port module, with what a build and a few commands leave in it.
func repoWithBuilds(t *testing.T) (repo, mod string) {
	t.Helper()
	repo = t.TempDir()
	mod = filepath.Join(repo, "go", "textkit-go")
	write(t, filepath.Join(mod, core.ManifestFile), `{"schema":"go-anything/bridge@1","root":"../..","unit":"textkit.py","language":"python","kind":"cshared","module_name":"textkit-go","exports":[],"classes":[],"kept":[],"batches":[]}`)
	write(t, filepath.Join(mod, core.CasesFile), "{\"fn\":\"f\",\"args\":[],\"ok\":1}\n")
	write(t, filepath.Join(mod, core.RecordedFromFile), "{}")
	write(t, filepath.Join(mod, "port", "port.go"), "package port\n")
	write(t, filepath.Join(mod, "build", "libtextkit_go.dylib"), strings.Repeat("x", 4096))
	write(t, filepath.Join(mod, "build", "libtextkit_go.h"), "// header")
	write(t, filepath.Join(mod, "node_modules", "koffi", "package.json"), "{}")
	write(t, filepath.Join(mod, ".go-anything", "left-out.json"), "{}")
	write(t, filepath.Join(mod, ".go-anything", "bench.json"), "[]")
	write(t, filepath.Join(mod, ".go-anything", "tests.json"), `{"tests": 3}`)
	write(t, filepath.Join(mod, ".go-anything", "last-gate.json"), `{"passed": true}`)
	write(t, filepath.Join(mod, core.CasesFile+".123.tmp"), "torn")
	return repo, mod
}

func TestDryRunPrintsWhatWouldGoAndRemovesNothing(t *testing.T) {
	repo, mod := repoWithBuilds(t)
	c, err := cache.Clean(cache.Options{Path: repo, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !c.DryRun || c.Removed || c.Modules != 1 || c.Bytes < 4096 {
		t.Fatalf("%+v", c)
	}
	what := map[string]bool{}
	for _, it := range c.Items {
		what[filepath.Base(it.Path)+":"+it.What] = true
	}
	for _, want := range []string{"build:build", "node_modules:node_modules", "left-out.json:state", "bench.json:state", core.CasesFile + ".123.tmp:state"} {
		if !what[want] {
			t.Errorf("%s is not listed: %v", want, what)
		}
	}
	for _, kept := range []string{"tests.json", "last-gate.json", core.CasesFile + ":", "port.go"} {
		for k := range what {
			if strings.HasPrefix(k, kept) && !strings.HasSuffix(k, ".tmp:state") {
				t.Errorf("%s would be removed", k)
			}
		}
	}
	text := c.Text()
	if !strings.Contains(text, "would remove ") || !strings.Contains(text, "Would remove: ") || !strings.Contains(text, "in 1 port module") {
		t.Errorf("%s", text)
	}
	if !exists(filepath.Join(mod, "build")) || !exists(filepath.Join(mod, "node_modules")) || !exists(filepath.Join(mod, ".go-anything", "bench.json")) {
		t.Error("a dry run removed something")
	}
}

// clean removes the regenerable, and never the recording, the port, or gate's baseline.
func TestCleanRemovesWhatABuildMakesAndKeepsWhatGuardsTheGate(t *testing.T) {
	repo, mod := repoWithBuilds(t)
	c, err := cache.Clean(cache.Options{Path: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Removed || c.DryRun {
		t.Fatalf("%+v", c)
	}
	for _, gone := range []string{"build", "node_modules", ".go-anything/left-out.json", ".go-anything/bench.json", core.CasesFile + ".123.tmp"} {
		if exists(filepath.Join(mod, filepath.FromSlash(gone))) {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{".go-anything/tests.json", ".go-anything/last-gate.json", core.CasesFile, core.RecordedFromFile, core.ManifestFile, "port/port.go"} {
		if !exists(filepath.Join(mod, filepath.FromSlash(kept))) {
			t.Errorf("%s was removed", kept)
		}
	}
	if !strings.Contains(c.Text(), "Removed ") || !strings.Contains(c.Text(), "the next `build` makes them again") {
		t.Errorf("%s", c.Text())
	}
	again, err := cache.Clean(cache.Options{Path: repo})
	if err != nil || again.Removed || len(again.Items) != 0 || !strings.Contains(again.Text(), "nothing to remove in 1 port module") {
		t.Errorf("a second clean: %+v %v\n%s", again, err, again.Text())
	}
}

func TestACleanOfASingleModuleOnlyTouchesIt(t *testing.T) {
	repo, mod := repoWithBuilds(t)
	other := filepath.Join(repo, "go", "other-go")
	write(t, filepath.Join(other, core.ManifestFile), `{}`)
	write(t, filepath.Join(other, "build", "lib.so"), "x")
	c, err := cache.Clean(cache.Options{Path: mod})
	if err != nil || c.Modules != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	if !exists(filepath.Join(other, "build", "lib.so")) {
		t.Error("another module was cleaned")
	}
	if exists(filepath.Join(mod, "build")) {
		t.Error("the module was not cleaned")
	}
}

// A symbolic link is removed as a link: what it points at stays.
func TestCleanNeverFollowsASymbolicLink(t *testing.T) {
	repo, mod := repoWithBuilds(t)
	target := filepath.Join(t.TempDir(), "precious")
	write(t, filepath.Join(target, "file"), "keep me")
	if err := os.RemoveAll(filepath.Join(mod, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(mod, "node_modules")); err != nil {
		t.Skip("symbolic links: ", err)
	}
	if _, err := cache.Clean(cache.Options{Path: repo}); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(mod, "node_modules")) || !exists(filepath.Join(target, "file")) {
		t.Error("the link was followed, or kept")
	}
}

func TestCleanTakesAFolderNotAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x")
	write(t, file, "x")
	if _, err := cache.Clean(cache.Options{Path: file}); err == nil || !strings.Contains(err.Error(), "is a file") {
		t.Errorf("%v", err)
	}
	if _, err := cache.Clean(cache.Options{Path: filepath.Join(t.TempDir(), "nope")}); err == nil {
		t.Error("a missing folder was cleaned")
	}
	c, err := cache.Clean(cache.Options{Path: t.TempDir()})
	if err != nil || c.Modules != 0 || len(c.Items) != 0 {
		t.Errorf("a folder with no port module: %+v %v", c, err)
	}
}

// GOCACHE is shared by every Go project on the machine: removed only with --go-cache and --force,
// the way the reference asks for --force before it empties a CARGO_TARGET_DIR other projects use.
func TestTheGoBuildCacheNeedsForce(t *testing.T) {
	repo, _ := repoWithBuilds(t)
	gocache := t.TempDir()
	t.Setenv("GOCACHE", gocache)
	write(t, filepath.Join(gocache, "ab", "entry-a"), strings.Repeat("x", 2048))

	// Not asked for: not touched, not even measured.
	c, err := cache.Clean(cache.Options{Path: repo, DryRun: true})
	if err != nil || c.GoCache != nil || c.GoCacheKept != "" {
		t.Fatalf("%+v %v", c, err)
	}
	// Asked for without --force: kept, with the reason.
	c, err = cache.Clean(cache.Options{Path: repo, Cache: true})
	if err != nil || c.GoCache != nil || !strings.Contains(c.GoCacheKept, "shares; pass --force") || !strings.Contains(c.GoCacheKept, gocache) {
		t.Fatalf("%+v %v", c, err)
	}
	if !exists(filepath.Join(gocache, "ab", "entry-a")) {
		t.Fatal("the cache was removed without --force")
	}
	// A dry run with --force prints its size and removes nothing.
	c, err = cache.Clean(cache.Options{Path: repo, Cache: true, Force: true, DryRun: true})
	if err != nil || c.GoCache == nil || c.GoCache.Bytes < 2048 || !strings.Contains(c.Text(), "go-cache") {
		t.Fatalf("%+v %v", c, err)
	}
	if !exists(filepath.Join(gocache, "ab", "entry-a")) {
		t.Fatal("a dry run removed the cache")
	}
	// With --force it is emptied, by `go clean -cache` (this test's GOCACHE, not yours).
	c, err = cache.Clean(cache.Options{Path: repo, Cache: true, Force: true})
	if err != nil || !c.Removed {
		t.Fatalf("%+v %v", c, err)
	}
	if exists(filepath.Join(gocache, "ab", "entry-a")) {
		t.Error("the cache entry is still there")
	}
}

func TestHumanSizes(t *testing.T) {
	for in, want := range map[int64]string{
		0: "0 B", 1: "1 B", 1022: "1022 B", 1023: "1023 B", 1024: "1.0 KB", 1536: "1.5 KB",
		1_048_575: "1.0 MB", 1_048_576: "1.0 MB", 5 * 1024 * 1024: "5.0 MB", 1 << 30: "1.0 GB", 5000 << 30: "5000.0 GB",
	} {
		if got := cache.Human(in); got != want {
			t.Errorf("Human(%d) = %q, want %q", in, got, want)
		}
	}
}

// What clean removes, the next build makes again: a real port, built, cleaned, built, diffed.
func TestTheNextBuildMakesWhatCleanRemoved(t *testing.T) {
	measuretest.Need(t, "go", "python3", "gcc")
	repo := measuretest.CopyDemo(t, "py-textkit")
	mod := filepath.Join(repo, "go", "textkit-go")
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Diff(context.Background(), mod, core.DiffOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := cache.Clean(cache.Options{Path: repo})
	if err != nil || !c.Removed {
		t.Fatalf("%+v %v", c, err)
	}
	if exists(filepath.Join(mod, "build")) {
		t.Fatal("the library is still there")
	}
	if _, err := harness.Diff(context.Background(), mod, core.DiffOptions{}); err == nil {
		t.Error("diff ran without the library")
	}
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatal(err)
	}
	d, err := harness.Diff(context.Background(), mod, core.DiffOptions{})
	if err != nil || d.Failed != 0 || d.Total == 0 || len(d.Problems) != 0 {
		t.Fatalf("diff after a clean and a build: %+v %v", d, err)
	}
}

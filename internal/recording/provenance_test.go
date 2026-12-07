package recording

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// unitRepo is a repository whose unit is the folder src/pkg (a.py imports util.py from the
// folder above it), with a port module at go/m-go.
func unitRepo(t *testing.T) (dir string, repo string, m *core.Manifest) {
	t.Helper()
	repo = t.TempDir()
	dir = filepath.Join(repo, "go", "m-go")
	files := map[string]string{
		"src/pkg/a.py": "from util import g\n\ndef f(a):\n    return g(a)\n",
		"src/pkg/b.py": "def h(a):\n    return a\n",
		"util.py":      "def g(a):\n    return a\n",
		"go/m-go/x":    "",
	}
	for path, data := range files {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m = manifest(core.LangPython)
	m.Unit = "src/pkg"
	return dir, repo, m
}

func writeFile(t *testing.T, repo, path, data string) {
	t.Helper()
	full := filepath.Join(repo, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func recordIt(t *testing.T, dir string, m *core.Manifest) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte("{\"fn\":\"f\",\"args\":[1],\"ok\":1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, ok := TakeSnapshot(dir, m)
	if !ok {
		t.Fatal("no snapshot")
	}
	if err := SaveRecordedFrom(dir, m, snap.Hash, snap.Files, RecordedFrom{Generated: 1, FileSHA256: snap.Digests}); err != nil {
		t.Fatal(err)
	}
}

func TestAStaleRecordingNamesChangedAddedRemovedAndImportedFiles(t *testing.T) {
	dir, repo, m := unitRepo(t)
	recordIt(t, dir, m)
	saved, err := ReadRecordedFrom(dir)
	if err != nil || len(saved.FileSHA256) != 3 || saved.FileSHA256["util.py"] == "" || saved.FileSHA256["src/pkg/a.py"] == "" {
		t.Fatalf("%v %+v", err, saved)
	}
	if why := Stale(dir, m); why != "" {
		t.Fatal(why)
	}
	writeFile(t, repo, "util.py", "def g(a):\n    return a + 1\n")
	writeFile(t, repo, "src/pkg/c.py", "def k(a):\n    return a\n")
	if err := os.Remove(filepath.Join(repo, "src/pkg/b.py")); err != nil {
		t.Fatal(err)
	}
	why := Stale(dir, m)
	for _, want := range []string{
		"src/pkg changed since it was recorded (changed: util.py (imported); added: src/pkg/c.py; removed: src/pkg/b.py)",
		"re-run `go-anything record " + dir + "`",
	} {
		if !strings.Contains(why, want) {
			t.Errorf("missing %q in %q", want, why)
		}
	}
}

func TestAStaleRecordingNamesAtMostFiveFilesPerKind(t *testing.T) {
	c := FileChanges{Added: []string{"src/pkg/1", "src/pkg/2", "src/pkg/3", "src/pkg/4", "src/pkg/5", "src/pkg/6", "src/pkg/7"}}
	got := StaleMessage("src/pkg", "`x`", &c)
	if !strings.Contains(got, "added: src/pkg/1, src/pkg/2, src/pkg/3, src/pkg/4, src/pkg/5, 2 more)") {
		t.Fatal(got)
	}
}

func TestAChangeTheFingerprintMissesIsStillStale(t *testing.T) {
	dir, repo, m := unitRepo(t)
	recordIt(t, dir, m)
	// The saved digest of one file is not what is there now, as when two contents collide on the
	// 64-bit fingerprint: the fingerprint agrees, the digest does not.
	saved, _ := ReadRecordedFrom(dir)
	if saved.Fingerprint == "" {
		t.Fatal("no fingerprint")
	}
	saved.FileSHA256["src/pkg/b.py"] = strings.Repeat("0", 64)
	data, _ := os.ReadFile(filepath.Join(dir, core.RecordedFromFile))
	_ = data
	if err := SaveRecordedFromRaw(dir, saved); err != nil {
		t.Fatal(err)
	}
	if why := Stale(dir, m); !strings.Contains(why, "changed: src/pkg/b.py") {
		t.Fatalf("not stale by digest: %q", why)
	}
	_ = repo
}

func TestARecordingFromBeforeDigestsIsJudgedByItsFingerprint(t *testing.T) {
	dir, repo, m := unitRepo(t)
	recordIt(t, dir, m)
	saved, _ := ReadRecordedFrom(dir)
	saved.FileSHA256 = nil
	if err := SaveRecordedFromRaw(dir, saved); err != nil {
		t.Fatal(err)
	}
	if why := Stale(dir, m); why != "" {
		t.Fatalf("an unchanged old recording is stale: %q", why)
	}
	writeFile(t, repo, "util.py", "def g(a):\n    return a + 1\n")
	why := Stale(dir, m)
	if !strings.Contains(why, "src/pkg changed since it was recorded: re-run") || strings.Contains(why, "(changed:") {
		t.Fatalf("an old recording names no files, only that the unit changed: %q", why)
	}
}

func TestRuntimeMismatchIsANoteAndOldRecordingsHaveNone(t *testing.T) {
	dir, _, m := unitRepo(t)
	m.Language = core.LangTS
	was := probe
	t.Cleanup(func() { probe = was })
	probe = func(program string, args ...string) string { return "v22.11.0" }
	recordIt(t, dir, m)
	saved, _ := ReadRecordedFrom(dir)
	if saved.Runtime == nil || saved.Runtime.Program != "node" || saved.Runtime.Version != "v22.11.0" {
		t.Fatalf("%+v", saved.Runtime)
	}
	if n := RuntimeNote(dir, m); n != "" {
		t.Fatalf("the same runtime is noted: %q", n)
	}
	probe = func(program string, args ...string) string { return "v24.1.0" }
	want := "the recording was made under `node` (v22.11.0) and this run uses `node` (v24.1.0): a mismatch may come from the runtime rather than the port"
	if n := RuntimeNote(dir, m); !strings.Contains(n, want) {
		t.Fatalf("%q", n)
	}
	// No runtime runs now: nothing to compare.
	probe = func(program string, args ...string) string { return "" }
	if n := RuntimeNote(dir, m); n != "" {
		t.Fatal(n)
	}
	// A recording from before: no `runtime`, no note.
	saved.Runtime = nil
	if err := SaveRecordedFromRaw(dir, saved); err != nil {
		t.Fatal(err)
	}
	probe = func(program string, args ...string) string { return "v24.1.0" }
	if n := RuntimeNote(dir, m); n != "" {
		t.Fatalf("an old recording is noted: %q", n)
	}
}

func TestEveryLanguageNamesItsRuntimeProgram(t *testing.T) {
	for _, l := range core.Langs {
		if p, _ := runtimeProgram(l); p == "" {
			t.Errorf("%s has no runtime program", l)
		}
	}
}

func TestProbeSkipsTheJVMsPickedUpLine(t *testing.T) {
	sh := filepath.Join(t.TempDir(), "fakejava")
	if err := os.WriteFile(sh, []byte("#!/bin/sh\necho 'Picked up JAVA_TOOL_OPTIONS: -Dx=1' >&2\necho 'openjdk version \"21.0.2\"' >&2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := probe(sh, "-version"); got != `openjdk version "21.0.2"` {
		t.Fatal(got)
	}
}

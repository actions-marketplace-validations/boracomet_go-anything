package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// A recording of a Python unit made with digests: a stale original names its files in the
// recording check, and a recording made under another runtime adds a note, not a problem.
func TestGateNamesStaleFilesAndNotesAnotherRuntime(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, "go", "m-go")
	for path, data := range map[string]string{
		"src/pkg/a.py": "def f(a):\n    return a\n",
		"src/pkg/b.py": "def h(a):\n    return a\n",
		"go/m-go/x":    "",
	} {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := &core.Manifest{Schema: core.ManifestSchema, ModuleName: "m-go", Language: core.LangPython, Unit: "src/pkg", Root: "../.."}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte("{\"fn\":\"f\",\"args\":[1],\"ok\":1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveRecordedFrom(dir, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := recording.ReadRecordedFrom(dir)
	if err != nil || len(saved.FileSHA256) != 2 {
		t.Fatalf("%v %+v", err, saved)
	}
	if v := verifyRecording(dir, m, SourceOriginal{}, false, nil); len(v.Problems) != 0 {
		t.Fatalf("a fresh recording has problems: %v", v.Problems)
	}
	// Another runtime: a note, no problem.
	saved.Runtime = &recording.Runtime{Program: "python3", Version: "Python 0.0.1 (not this one)"}
	if err := recording.SaveRecordedFromRaw(dir, saved); err != nil {
		t.Fatal(err)
	}
	v := verifyRecording(dir, m, SourceOriginal{}, false, nil)
	if len(v.Problems) != 0 {
		t.Fatalf("a runtime mismatch fails: %v", v.Problems)
	}
	if recording.RuntimeOf(core.LangPython) != nil {
		if !strings.Contains(strings.Join(v.Notes, "\n"), "the recording was made under `python3` (Python 0.0.1 (not this one)) and this run uses") {
			t.Fatalf("no runtime note: %v", v.Notes)
		}
	}
	// Recorded before the runtime was kept: no note.
	saved.Runtime = nil
	if err := recording.SaveRecordedFromRaw(dir, saved); err != nil {
		t.Fatal(err)
	}
	if v := verifyRecording(dir, m, SourceOriginal{}, false, nil); strings.Contains(strings.Join(v.Notes, "\n"), "the recording was made under") {
		t.Fatalf("an old recording is noted: %v", v.Notes)
	}
	// Stale: files named.
	if err := os.WriteFile(filepath.Join(repo, "src/pkg/a.py"), []byte("def f(a):\n    return a + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, "src/pkg/b.py")); err != nil {
		t.Fatal(err)
	}
	v = verifyRecording(dir, m, SourceOriginal{}, false, nil)
	if got := strings.Join(v.Problems, "\n"); !strings.Contains(got, "src/pkg changed since it was recorded (changed: src/pkg/a.py; removed: src/pkg/b.py)") {
		t.Fatalf("%v", v.Problems)
	}
}

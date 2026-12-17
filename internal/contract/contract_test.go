package contract

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// fixture is a recorded module: an original source file, a manifest, cases and recorded-from.json.
func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "go", "mod")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.py"), []byte("def add(a, b):\n    return a + b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "a.py", Language: core.LangPython, Kind: "pyo3",
		ModuleName: "mod", Exports: []core.Export{{Name: "add"}}}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	cases := `{"fn":"add","args":[1,2],"ok":3}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, ok := recording.TakeSnapshot(dir, m)
	if !ok {
		t.Fatal("no snapshot of the original")
	}
	if err := recording.SaveRecordedFrom(dir, m, snap.Hash, 1, recording.RecordedFrom{FileSHA256: snap.Digests}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOriginalSideIssuesStableDigest(t *testing.T) {
	dir := fixture(t)
	r, err := Check(context.Background(), dir, "")
	if err != nil || !r.Passed || r.Side != "original" || r.Cases != 1 || len(r.SHA256) != 64 || r.Matched != nil {
		t.Fatalf("%+v %v", r, err)
	}
	again, _ := Check(context.Background(), dir, "")
	if again.SHA256 != r.SHA256 {
		t.Fatal("the digest must not change while nothing does")
	}
}

func TestDigestCoversEveryContractFile(t *testing.T) {
	dir := fixture(t)
	base, _ := Fingerprint(dir)
	for _, name := range Files {
		path := filepath.Join(dir, name)
		old, err := os.ReadFile(path)
		existed := err == nil
		if err := os.WriteFile(path, append(old, ' '), 0o644); err != nil {
			t.Fatal(err)
		}
		got, _ := Fingerprint(dir)
		if got == base {
			t.Fatalf("a change to %s must change the digest", name)
		}
		if existed {
			os.WriteFile(path, old, 0o644)
		} else {
			os.Remove(path)
		}
	}
	// An absent file and an empty one are different contracts.
	a, _ := Fingerprint(dir)
	os.WriteFile(filepath.Join(dir, core.PinnedFile), nil, 0o644)
	b, _ := Fingerprint(dir)
	if a == b {
		t.Fatal("absent and empty must differ")
	}
}

func TestGoSideRefusesAWrongDigestBeforeRunningAnything(t *testing.T) {
	dir := fixture(t)
	_, err := Check(context.Background(), dir, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("%v", err)
	}
}

func TestOriginalSideRefusesAlteredOrStaleRecording(t *testing.T) {
	dir := fixture(t)
	cases := filepath.Join(dir, core.CasesFile)
	os.WriteFile(cases, []byte(`{"fn":"add","args":[1,2],"ok":4}`+"\n"), 0o644)
	if _, err := Check(context.Background(), dir, ""); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("edited cases: %v", err)
	}
	dir = fixture(t)
	os.WriteFile(filepath.Join(dir, "..", "..", "a.py"), []byte("def add(a, b):\n    return a - b\n"), 0o644)
	if _, err := Check(context.Background(), dir, ""); err == nil {
		t.Fatal("a changed original must be refused")
	}
	dir = fixture(t)
	os.Remove(filepath.Join(dir, core.RecordedFromFile))
	if _, err := Check(context.Background(), dir, ""); err == nil {
		t.Fatal("a recording with no recorded-from.json must be refused")
	}
}

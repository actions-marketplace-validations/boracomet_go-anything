package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// pesManifest is a go-anything.json written before end states existed, with extra fields.
func pesManifest(t *testing.T, extra string) string {
	t.Helper()
	dir := t.TempDir()
	text := `{"schema":"` + core.ManifestSchema + `","root":".","unit":"a.ts","language":"ts","kind":"","module_name":"a-go","exports":[],"classes":[],"kept":[],"batches":[]` + extra + `}`
	if err := os.WriteFile(filepath.Join(dir, core.ManifestFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// a_manifest_written_before_end_states_has_none (bridge.rs).
func TestParityAManifestWrittenBeforeEndStatesHasNone(t *testing.T) {
	dir := pesManifest(t, "")
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.EndState != "" {
		t.Fatalf("end state %q", m.EndState)
	}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(filepath.Join(dir, core.ManifestFile))
	if strings.Contains(string(saved), "end_state") {
		t.Fatalf("%s", saved)
	}
}

// set_end_state_keeps_the_rest_of_the_manifest (bridge.rs).
func TestParitySetEndStateKeepsTheRestOfTheManifest(t *testing.T) {
	dir := pesManifest(t, `,"float_tolerance":0.001`)
	if err := SetEndState(dir, "scaffold"); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(filepath.Join(dir, core.ManifestFile))
	for _, want := range []string{`"end_state": "scaffold"`, `"root": "."`} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("%s not in\n%s", want, saved)
		}
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.EndState != "scaffold" || m.FloatTolerance != 0.001 {
		t.Fatalf("end state %q, tolerance %v", m.EndState, m.FloatTolerance)
	}
}

package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// A port whose signatures say more than the manifest did (the plugin missed that sort_in_place
// changes its list and that shout prints, and typed total's result as a float) does not build
// against the generated side; `refresh` reads port.go, regenerates wire.go and the wrapper, and
// the same port then builds and matches every recorded case, its changed argument and its
// output included.
func TestRefreshFollowsThePortsSignatures(t *testing.T) {
	need(t, "python3", "go")
	repo := copyFixture(t, "python")
	ux := pyExports()
	for i := range ux.Exports {
		e := &ux.Exports[i]
		switch e.Name {
		case "sort_in_place":
			e.Mutates = nil
		case "shout":
			e.Prints = false
		case "total":
			e.Returns = "number"
		}
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "src/textkit/", Lang: core.LangPython}, ux)
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	stub, _ := os.ReadFile(filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func SortInPlace(xs []int64) error {", "func Shout(s string) (string, error) {", "func Total(xs []int64) (float64, error) {"} {
		if !strings.Contains(string(stub), want) {
			t.Fatalf("the stub lacks %q", want)
		}
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(pyInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 60, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(pyKnownDiffs), 0o644); err != nil {
		t.Fatal(err)
	}
	port := pyPortWith(nil)
	writePort(t, dir, port)
	if _, err := build.Build(context.Background(), dir); err == nil {
		t.Fatal("a port whose signatures differ from wire.go built")
	}

	r, err := bridge.Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`sort_in_place` changes `xs` in place", "`shout` prints", "`total` returns int (was number)"} {
		if !slices.Contains(r.Changes, want) {
			t.Errorf("changes %q lack %q", r.Changes, want)
		}
	}
	if !slices.Contains(r.Files, "wire.go") || !slices.Contains(r.Files, "python/textkit_go/__init__.py") || slices.Contains(r.Files, core.PortFile) {
		t.Errorf("refresh wrote %v", r.Files)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, core.PortFile)); string(got) != port {
		t.Fatal("refresh changed port.go")
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Exports {
		switch {
		case e.Name == "sort_in_place" && !slices.Equal(e.Mutates, []string{"xs"}),
			e.Name == "shout" && !e.Prints,
			e.Name == "total" && e.Returns != "int":
			t.Errorf("manifest not updated: %+v", e)
		}
	}
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	// A second refresh with nothing changed changes nothing.
	again, err := bridge.Refresh(dir)
	if err != nil || len(again.Changes) != 0 {
		t.Fatalf("%v %v", err, again.Changes)
	}
}

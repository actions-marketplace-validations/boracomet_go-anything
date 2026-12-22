package mutate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/measuretest"
	"github.com/boracomet/go-anything/internal/mutate"
)

// The original writes its threshold so that `record` does not see it: the recording has no input
// near it, and a port that is off by one passes. A hunt has to find the threshold in the port, and
// the inputs it writes have to close the hole once they are recorded with the original.
func TestAHuntClosesTheHoleInARecording(t *testing.T) {
	measuretest.Need(t, "go", "python3")
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "sizes.py"), []byte("def big(n: int) -> bool:\n    return n > 10 ** 3 + 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "sizes.py"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, mod := context.Background(), out.ModuleDir
	if _, err := harness.Record(ctx, mod, harness.RecordOptions{Cases: 5}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte("package port\n\nfunc Big(n int64) (bool, error) {\n\treturn n > 1007, nil\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Build(ctx, mod); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(mod, core.CasesFile))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := mutate.Run(ctx, mutate.Options{ModuleDir: mod, Hunt: true})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, m := range rep.Mutants {
		if m.Hunt != nil && m.Hunt.Outcome == mutate.HuntFound {
			found++
		}
	}
	if rep.Survived == 0 || found != rep.Survived {
		t.Fatalf("%d of %d survivors told apart:\n%s", found, rep.Survived, mutate.Text(rep))
	}
	if after, _ := os.ReadFile(filepath.Join(mod, core.CasesFile)); string(after) != string(before) {
		t.Error("the hunt changed the recording")
	}
	inputs, _ := os.ReadFile(rep.HuntInputs)
	if !strings.Contains(string(inputs), `{"fn":"big","args":[1007]}`) {
		t.Errorf("the threshold is not among the inputs: %s", inputs)
	}

	// What the printed command does.
	kept, err := fuzz.Run(ctx, fuzz.Options{ModuleDir: mod, Cases: 100, Generator: "cat " + rep.HuntInputs, Keep: fuzz.KeepAll, Explore: &explore.Bounds{}})
	if err != nil || kept.Failed != 0 || kept.Kept == 0 {
		t.Fatalf("%+v %v", kept, err)
	}
	again, err := mutate.Run(ctx, mutate.Options{ModuleDir: mod})
	if err != nil {
		t.Fatal(err)
	}
	if again.Survived != 0 {
		t.Errorf("changes still survive:\n%s", mutate.Text(again))
	}
}

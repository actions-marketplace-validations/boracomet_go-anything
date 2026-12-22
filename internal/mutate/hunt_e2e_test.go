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

// finished is a built port module with a recording of the one-file Python original.
func finished(t *testing.T, original, port string) string {
	t.Helper()
	measuretest.Need(t, "go", "python3")
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "sizes.py"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "sizes.py"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 5}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), []byte("package port\n\n"+port), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Build(context.Background(), out.ModuleDir); err != nil {
		t.Fatal(err)
	}
	return out.ModuleDir
}

// The step of the loop changed to 0 never returns, on every text that is not empty. With a case
// limit of 10 seconds for each of them it used up any --timeout, and nothing else was tested.
func TestAChangedLoopThatNeverEndsLeavesTimeForTheOthers(t *testing.T) {
	mod := finished(t, "def size(text: str) -> int:\n    n = 0\n    while n < len(text):\n        n += 1\n    return n\n",
		"func Size(text string) (int64, error) {\n\truns := []rune(text)\n\tn := 0\n\tfor n < len(runs) {\n\t\tn += 1\n\t}\n\treturn int64(n), nil\n}\n")
	rep, err := mutate.Run(context.Background(), mutate.Options{ModuleDir: mod})
	if err != nil {
		t.Fatal(err)
	}
	stopped := 0
	for _, m := range rep.Mutants {
		if m.Status == mutate.StatusInconclusive && strings.HasPrefix(m.Detail, "timed out") {
			stopped++
		}
	}
	if stopped == 0 || rep.TimedOut || rep.Tested != rep.Candidates || rep.Killed == 0 {
		t.Errorf("%s", mutate.Text(rep))
	}
}

// The original writes its threshold so that `record` does not see it: the recording has no input
// near it, and a port that is off by one passes. A hunt has to find the threshold in the port, and
// the inputs it writes have to close the hole once they are recorded with the original. Both sides
// refuse the integers outside int64 that `record` tries.
func TestAHuntClosesTheHoleInARecording(t *testing.T) {
	ctx := context.Background()
	mod := finished(t, "def big(n: int) -> bool:\n    if not -(2**63) <= n < 2**63:\n        raise OverflowError(\"n must fit in 64 bits\")\n    return n > 10 ** 3 + 7\n",
		"func Big(n int64) (bool, error) {\n\treturn n > 1007, nil\n}\n")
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

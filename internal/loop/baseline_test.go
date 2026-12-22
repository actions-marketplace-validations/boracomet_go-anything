package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/state"
)

// An agent may delete tests it does not like, and only the tests baseline would show it. Where the
// baseline was there and is gone, the port is not handed over.
func TestAPortWhoseTestsBaselineIsGoneIsNotHandedToAnAgent(t *testing.T) {
	need(t, "python3")
	repo := app(t, "python")
	workload := []string{"python3", "app.py"}
	first, progress := run(t, Options{Root: repo, Command: workload})
	if first.Stage != WaitingForPort {
		t.Fatalf("stage %s\n%s", first.Stage, progress)
	}
	state.Save(first.ModuleDir, state.LastGate, map[string]any{"passed": true, "tests_baseline": true})
	agent, cmd := newAgent(t, "python", "right")
	out, progress := run(t, Options{Root: repo, Command: workload, Agent: cmd})
	if out.Stage != GateFailed || agent.turns() != 0 {
		t.Fatalf("stage %s after %d turns\n%s", out.Stage, agent.turns(), progress)
	}
	if len(out.FailedChecks) != 1 || !strings.Contains(out.FailedChecks[0], gate.BaselineFile) || !strings.Contains(out.Next, "--accept-missing-baseline") {
		t.Errorf("%+v", out)
	}
	// Restored, the same command goes on.
	if err := os.WriteFile(filepath.Join(first.ModuleDir, gate.BaselineFile), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if gate.BaselineLost(first.ModuleDir) {
		t.Error("still lost after it was restored")
	}
}

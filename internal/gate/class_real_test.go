package gate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
)

const tallyOriginal = `class Tally:
    def __init__(self, sep: str) -> None:
        if not sep:
            raise ValueError("empty separator")
        self._sep = sep
        self._total = 0

    def add(self, text: str) -> int:
        self._total += len(text.split(self._sep))
        if self._total > 10**9:
            return -1
        return self._total
`

const tallyPort = `// Package port is the Go port of tally.py.
package port

import (
	"errors"
	"strings"
)

// Tally is the port of class Tally.
type Tally struct {
	sep   string
	total int64
}

// NewTally is the port of its constructor.
func NewTally(sep string) (*Tally, error) {
	if sep == "" {
		return nil, errors.New("ValueError: empty separator")
	}
	return &Tally{sep: sep}, nil
}

// Add is the port of Tally.add.
func (t *Tally) Add(text string) (int64, error) {
	t.total += int64(len(strings.Split(text, t.sep)))
	if t.total > 1000000000 {
		return -1, nil
	}
	return t.total, nil
}
`

// A class taken through the loop with nothing faked: gate passes, its coverage line counts the
// lines the scenarios ran, and nothing stops the switch before a source file is edited.
func TestAClassPassesTheRealGateAndTheChecksBeforeEnable(t *testing.T) {
	need(t, "go", "python3", "gcc")
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "tally.py"), []byte(tallyOriginal), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "tally.py"})
	if err != nil {
		t.Fatal(err)
	}
	mod := out.ModuleDir
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(tallyPort), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"class": "Tally", "ctor": [""], "calls": []}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 20, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	opts := realOpts()
	opts.AcceptKnownDiffs = nil
	got, err := gate.Run(context.Background(), mod, opts, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Passed {
		t.Fatalf("a correct port of a class does not pass:\n%s", gate.Text(got))
	}
	// Only `return -1` needs a billion parts.
	if c := find(t, got, "coverage"); !strings.Contains(c.Detail, "the recorded cases ran 10 of the original's 11 lines (90%); never ran: tally.py: 11") {
		t.Errorf("coverage: %s", c.Detail)
	}
	if _, err := enable.Guard(mod, out.Manifest, false, true); err != nil {
		t.Errorf("enable refuses the unit: %v", err)
	}
}

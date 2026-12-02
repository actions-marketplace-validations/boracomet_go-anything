package gate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
)

// The coverage line, with the real harness: the original runs under a coverage tool and the line
// names what the recording never reached.
func TestCoverageNamesTheLinesTheRecordedCasesNeverRan(t *testing.T) {
	_, mod := bridged(t)
	out := gateIt(t, mod)
	c := find(t, out, "coverage")
	if c.Status == gate.Fail || !strings.Contains(c.Detail, "the recorded cases ran ") || !strings.Contains(c.Detail, " of the original's 14 lines (") {
		t.Fatalf("coverage of the recording: %+v", c)
	}
	// Take the cases that reach `return "excellent result"` and `return "passing result"` (lines
	// 15 and 17) out of the recording, and record again, as `record` would.
	p := filepath.Join(mod, core.CasesFile)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(string(data), "\n") {
		if l != "" && !strings.Contains(l, "excellent result") && !strings.Contains(l, "passing result") {
			keep = append(keep, l)
		}
	}
	if err := os.WriteFile(p, []byte(strings.Join(keep, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := gate.SaveRecordedFrom(mod, nil); err != nil {
		t.Fatal(err)
	}
	out = gateIt(t, mod)
	c = find(t, out, "coverage")
	if !strings.Contains(c.Detail, "the recorded cases ran 12 of the original's 14 lines (85%); never ran: textkit.py: 15, 17") {
		t.Errorf("coverage: %+v", c)
	}
	if out.Coverage == nil || out.Coverage.Lines != 14 || out.Coverage.Reached != 12 || out.Coverage.Files[0].Missed != "15, 17" {
		t.Errorf("coverage in the report: %+v", out.Coverage)
	}
}

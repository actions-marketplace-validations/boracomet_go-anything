package harness

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestExplainLinesSaysWhatEachRowAllows(t *testing.T) {
	rows := []core.BenchRow{
		{Fn: "fast", OriginalNs: 1000, GoNs: 100, Speedup: 10},
		{Fn: "slow", OriginalNs: 100, GoNs: 400, Speedup: 0.25},
		{Fn: "tie", OriginalNs: 100, GoNs: 100, Speedup: 1},
		{Fn: "bad", OriginalNs: 100, GoNs: 400, Speedup: 0.25, Failing: true},
	}
	got := ExplainLines(rows, core.LangPython)
	for i, want := range []string{"fast: faster through the bridge (10.0x faster)", "slow: 4.0x slower", "bridge --batch slow:<param>", "tie: a tie", "bad: left out"} {
		var found bool
		for _, l := range got {
			if strings.Contains(l, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%d: no line contains %q in %q", i, want, got)
		}
	}
	if len(got) != 4 {
		t.Fatalf("want one line per row, got %d", len(got))
	}
	if strings.Contains(got[3], "batch") {
		t.Errorf("a failing row must not get speed advice: %s", got[3])
	}
	if c := ExplainLines(rows[1:2], core.LangC); strings.Contains(c[0], "batch") || !strings.Contains(c[0], "no crossing in C") {
		t.Errorf("C has no crossing: %s", c[0])
	}
}

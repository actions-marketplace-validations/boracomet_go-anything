package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
)

func outcomeWithMismatches(n int) *harness.Outcome {
	d := &harness.Outcome{Total: n, Failed: n}
	for i := 0; i < n; i++ {
		d.Mismatches = append(d.Mismatches, harness.Shown{Index: i, Fn: "f", Args: jsonv.ArrayValue(jsonv.IntValue(int64(i))),
			Expected: jsonv.IntValue(1), Actual: jsonv.IntValue(2)})
	}
	return d
}

func TestDiffListsAllMismatchesOnlyWithAll(t *testing.T) {
	d := outcomeWithMismatches(25)
	var cut, all bytes.Buffer
	printDiff(&cut, d, false, shownMismatches)
	printDiff(&all, d, false, len(d.Mismatches))
	if got := strings.Count(cut.String(), "- f("); got != 20 || !strings.Contains(cut.String(), "5 more (--all lists them)") {
		t.Fatalf("default must cut at 20 and say how to see the rest:\n%s", cut.String())
	}
	if got := strings.Count(all.String(), "- f("); got != 25 || strings.Contains(all.String(), "more (--all") {
		t.Fatalf("--all must list every mismatch:\n%s", all.String())
	}
	var js bytes.Buffer
	if err := printDiffJSON(&js, d, false, len(d.Mismatches)); err != nil || strings.Count(js.String(), `"fn": "f"`) < 25 {
		t.Fatalf("json with --all: %v", err)
	}
}

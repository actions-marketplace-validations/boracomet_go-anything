package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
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

func TestDiffGroupNarrowsToOneDistinctDifference(t *testing.T) {
	d := &harness.Outcome{Total: 12, Failed: 10}
	var located []mismatch.Located
	for i := 0; i < 10; i++ {
		kind, fn := "value", "f"
		if i%5 == 4 { // two cases of another difference
			kind, fn = "type", "g"
		}
		at := mismatch.At{Channel: "return", Kind: kind}
		d.Mismatches = append(d.Mismatches, harness.Shown{Index: i, Fn: fn, Args: jsonv.ArrayValue(jsonv.IntValue(int64(i))),
			Expected: jsonv.IntValue(1), Actual: jsonv.IntValue(2), At: at})
		located = append(located, mismatch.Located{Fn: fn, At: at})
	}
	d.Groups = mismatch.Groups(located)
	if len(d.Groups) != 2 {
		t.Fatalf("setup: %d groups", len(d.Groups))
	}
	one, err := onlyGroup(d, d.Groups[0].ID)
	if err != nil || len(one.Mismatches) != 8 || len(one.Groups) != 1 || d.Failed != 10 {
		t.Fatalf("%v: %d mismatches, %d groups", err, len(one.Mismatches), len(one.Groups))
	}
	var out bytes.Buffer
	printDiffMore(&out, one, false, 3, "--show N lists more")
	if got := strings.Count(out.String(), "- f("); got != 3 || strings.Contains(out.String(), "- g(") || !strings.Contains(out.String(), "5 more (--show N lists more)") {
		t.Fatalf("--show 3 of group one:\n%s", out.String())
	}
	if _, err := onlyGroup(d, "deadbeef"); err == nil || !strings.Contains(err.Error(), d.Groups[1].ID) {
		t.Errorf("an unknown id must list the known ones: %v", err)
	}
	if _, _, err := pcliCLI(t, "diff", "--show", "3"); err == nil {
		t.Error("--show without --group")
	}
}

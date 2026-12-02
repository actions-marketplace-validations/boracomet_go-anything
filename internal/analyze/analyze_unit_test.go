package analyze

import (
	"reflect"
	"testing"
)

// The reference's `orders_waves_and_cycles`.
func TestOrdersWavesAndCycles(t *testing.T) {
	// 0 -> 1 -> 2, 3 <-> 4 -> 2
	edges := [][]int{{1}, {2}, {}, {4}, {3, 2}}
	wave, members := Waves(edges)
	if want := []int{2, 1, 0, 1, 1}; !reflect.DeepEqual(wave, want) {
		t.Errorf("waves %v, want %v", wave, want)
	}
	if len(members[3]) != 2 {
		t.Errorf("the cycle 3 <-> 4 has %d members", len(members[3]))
	}
}

func TestSortsPackagesTopologically(t *testing.T) {
	if got := topological([][]int{{1}, {}, {0, 1}}); !reflect.DeepEqual(got, []int{1, 0, 2}) {
		t.Errorf("got %v", got)
	}
}

// Issue #786: with readiness, density and tests at 0 the score is half the size value, and the
// value is `loc / 4` below 80 lines, 20 from 80 to 599 and 10 from 600.
func TestPriorityKeepsTheSizeBandsAndTheTestBonus(t *testing.T) {
	size := func(loc int) uint { return priority(0, 0, loc, 0, 0) }
	for _, c := range []struct {
		loc  int
		want uint
		why  string
	}{
		{0, 0, "no lines, no value"}, {40, 5, "40 lines: value 10, halved"},
		{60, 8, "60 lines: value 15, halved and rounded"},
		{79, 10, "79 lines: value 19.75, halved and rounded"},
		{80, 10, "the `20` band starts here"}, {599, 10, ""},
		{600, 5, "600 lines is the `10` band, halved"},
	} {
		if got := size(c.loc); got != c.want {
			t.Errorf("size(%d) = %d, want %d (%s)", c.loc, got, c.want, c.why)
		}
	}
}

func TestPriorityScoresTestsAndComputeDensity(t *testing.T) {
	for _, c := range []struct {
		got, want uint
		why       string
	}{
		{priority(0, 100, 0, 0, 0), 25, "compute density is capped at 50"},
		{priority(0, 12.5, 0, 0, 0), 25, "12.5 * 4 = 50, the cap"},
		{priority(0, 0, 0, 1, 0), 15, "direct tests are worth twice a package's tests"},
		{priority(0, 0, 0, 0, 1), 8, "15 / 2 rounds to 8"},
		{priority(0, 0, 0, 1, 1), 15, "a direct test wins"},
		{priority(100, 0, 0, 0, 0), 50, "readiness is the other half"},
		{priority(100, 100, 79, 1, 1), 100, "99.875 rounds to 100"},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %d, want %d", c.why, c.got, c.want)
		}
	}
}

func TestStatusLabelsMatchAnalyze(t *testing.T) {
	for s, want := range map[Status]string{Ready: "ready", Caution: "caution", Blocked: "blocked", Keep: "keep"} {
		if s.Label() != want {
			t.Errorf("%q", s)
		}
	}
}

func TestCountIsSingularForOne(t *testing.T) {
	if count(1, "line") != "1 line" || count(0, "line") != "0 lines" || count(2, "line") != "2 lines" ||
		count(7, "hot function") != "7 hot functions" {
		t.Error("count")
	}
}

func TestFloatPrintsLikeSerde(t *testing.T) {
	for f, want := range map[Float]string{0: "0.0", 3: "3.0", 12.5: "12.5", 0.1: "0.1"} {
		b, _ := f.MarshalJSON()
		if string(b) != want {
			t.Errorf("%v printed as %s, want %s", float64(f), b, want)
		}
	}
}

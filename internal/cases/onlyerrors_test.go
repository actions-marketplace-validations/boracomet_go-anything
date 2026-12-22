package cases

import "testing"

func TestAlmostOnlyErrorsMeansAtMostOneReturnInTwenty(t *testing.T) {
	for _, c := range []struct {
		cases, threw int
		said         bool
	}{{5, 4, false}, {5, 5, true}, {4, 4, false}, {19, 18, false}, {20, 19, true}, {120, 20, false}} {
		if got := len(AlmostOnlyErrors([]Summary{{Name: "f", Cases: c.cases, Threw: c.threw}})) == 1; got != c.said {
			t.Errorf("%d of %d threw: said %v", c.threw, c.cases, got)
		}
	}
}

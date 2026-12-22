package profile

import "testing"

func TestCeiling(t *testing.T) {
	pct := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		total float64
		child *float64
		want  float64 // 0 is none
	}{{44, nil, 1.79}, {50, pct(100), 0}, {50, pct(50), 1.33}, {0, nil, 0}, {100, nil, 100}} {
		got := Ceiling(c.total, c.child)
		if (got == nil) != (c.want == 0) || got != nil && *got != c.want {
			t.Errorf("%v%% with %v waiting: %v, not %v", c.total, c.child, got, c.want)
		}
	}
}

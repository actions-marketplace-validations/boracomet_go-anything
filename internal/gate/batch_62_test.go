package gate

import "testing"

// 5.3.0 (#1883): a batch that cannot hold more than a tenth of the recorded cases is not checked
// against the recording.
func TestParity62PostABatchThatLeavesOutMoreThanATenthFails(t *testing.T) {
	for _, c := range []struct {
		skipped, compared int
		want              bool
	}{{0, 100, false}, {10, 90, false}, {11, 89, true}, {80, 3267, false}, {400, 3000, true}} {
		if got := tooManyLeftOut(c.skipped, c.compared); got != c.want {
			t.Errorf("%d left out, %d compared: %v", c.skipped, c.compared, got)
		}
	}
}

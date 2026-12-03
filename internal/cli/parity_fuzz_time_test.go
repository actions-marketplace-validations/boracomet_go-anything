package cli

// Parity with rust-anything's tests/fuzz.rs `a_negative_or_nan_time_names_the_range_and_the_value`.
// Test-only: written by the parity slice of internal/fuzz.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestParityANegativeOrNaNTimeNamesTheRangeAndTheValue(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "none")
	for _, c := range []struct {
		args  []string
		value string
	}{
		{[]string{"fuzz", dir, "--time", "-1"}, "-1"},
		{[]string{"fuzz", dir, "--time=-1"}, "-1"},
		{[]string{"fuzz", dir, "--time", "NaN"}, "NaN"},
	} {
		_, err := measureRun(t, c.args...)
		var v verdict
		if err == nil || errors.As(err, &v) {
			t.Errorf("%v: an error (exit 2) expected, got %v", c.args, err)
			continue
		}
		if want := "`--time` must be 0 or more seconds (0 runs one round), not " + c.value; !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

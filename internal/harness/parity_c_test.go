package harness

import (
	"strings"
	"testing"
)

// c_units_record_only_where_the_driver_can_fork (harness_c.rs:992).
func TestParityCUnitsRecordOnlyWhereTheDriverCanFork(t *testing.T) {
	err := cForking(true)
	if err == nil || !strings.Contains(err.Error(), "Windows has no fork") || !strings.Contains(err.Error(), "WSL") {
		t.Errorf("on Windows: %v", err)
	}
	if err := cForking(false); err != nil {
		t.Errorf("elsewhere: %v", err)
	}
}

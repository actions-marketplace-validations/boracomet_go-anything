package doctor

import "testing"

// The reference's version table has `PowerShell 7.7.0`, what `pwsh -Version` prints.
func TestPowerShellVersionIsRead(t *testing.T) {
	if v, ok := ParseVersion("PowerShell 7.7.0"); !ok || v != (Version{7, 7, 0}) {
		t.Fatalf("%v %v", v, ok)
	}
}

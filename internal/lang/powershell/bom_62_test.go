package powershell

import "testing"

func TestParity62PowerShellSourceWithBOM(t *testing.T) {
	fns, _ := Read("a.ps1", []byte("\xEF\xBB\xBFfunction F { param([int]$x) return $x + 1 }\n"))
	if len(fns) != 1 || fns[0].Name != "F" {
		t.Fatalf("%+v", fns)
	}
}

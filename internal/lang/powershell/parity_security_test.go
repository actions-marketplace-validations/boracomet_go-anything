package powershell

import (
	"os"
	"path/filepath"
	"testing"
)

// Port of rust-anything's tests/security_regressions.rs powershell_output_type_keeps_array_brackets.
func TestParityPowerShellOutputTypeKeepsArrayBrackets(t *testing.T) {
	root := t.TempDir()
	src := "\nfunction Get-Names {\n    [OutputType([string[]])]\n    param([string]$Prefix)\n    return @($Prefix)\n}\n"
	if err := os.WriteFile(filepath.Join(root, "names.ps1"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	ux, err := Plugin{}.Exports(root, "names.ps1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ux.Exports) != 1 || ux.Exports[0].Returns != "string[]" {
		t.Fatalf("exports %+v, kept %+v; want one returning string[]", ux.Exports, ux.Kept)
	}
}

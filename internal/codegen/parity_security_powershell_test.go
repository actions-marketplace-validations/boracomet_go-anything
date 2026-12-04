package codegen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// Port of rust-anything's tests/security_regressions.rs
// powershell_wrapper_avoids_args_variable_collision_and_sanitizes_unit: a parameter named like the
// wrapper's argument array gets another array name, and a unit name with a line break cannot
// start a line of code in the wrapper's header comment.
func TestParityPowerShellWrapperAvoidsArgsVariableCollisionAndSanitizesUnit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.psm1"), []byte("function Get-ItemVal { param([string]$goAnythingArgs) $goAnythingArgs }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{
		Unit: "mod.psm1\nWrite-Host bad", Language: core.LangPowerShell, ModuleName: "ps-go",
		Exports: []core.Export{{Name: "Get-ItemVal", File: "mod.psm1", Line: 1, Returns: "string",
			Params: []core.Param{{Name: "goAnythingArgs", TSType: "string"}}}},
	}
	ps, err := PowerShellWrapper(m, root)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ps, "\nWrite-Host bad") {
		t.Errorf("the unit name starts a line of code:\n%s", ps)
	}
	for _, want := range []string{"$goAnythingArgs_ = [object[]]::new(1)", "$goAnythingArgs_[0] = ${goAnythingArgs}"} {
		if !strings.Contains(ps, want) {
			t.Errorf("no %q in:\n%s", want, ps)
		}
	}
}

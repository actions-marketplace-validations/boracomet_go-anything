package enable

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/lang/powershell"
)

func init() { Switches.Register(core.LangPowerShell, powerShellSwitch{}) }

// powerShellSwitch dot-sources the wrapper (ps/<name>.ps1) after the file's last function, so
// every caller, the module's own functions too, gets the Go port (rust-anything's
// `powershell_block`).
type powerShellSwitch struct{}

func (powerShellSwitch) Declared(text, name string) bool {
	return regexp.MustCompile(`(?mi)^\s*function\s+` + regexp.QuoteMeta(name) + `\s*[{(\s]`).MatchString(text)
}

func (powerShellSwitch) Block(r *resolved, dir, _, _ string, _ []string) (string, block.Lang) {
	start, end := markers("#", r, dir)
	rel := strings.ReplaceAll(relative(dir, filepath.Join(r.dir, codegen.PowerShellWrapperPath(r.m))), "'", "''")
	return fmt.Sprintf("%s\n"+
		"if ($env:%s -ne 'old' -and $env:%s -ne 'original') {\n"+
		"    try {\n"+
		"        . (Join-Path $PSScriptRoot '%s')\n"+
		"    } catch {\n"+
		"        if ($env:%s -eq 'new') { throw }\n"+
		"    }\n"+
		"}\n"+
		"%s\n", start, core.EnvMode, block.KillSwitch(r.m.ModuleName), rel, core.EnvMode, end), block.Python
}

// Place: after the line where the last top-level function ends, before the script's own code
// (an `Export-ModuleMember` among it) runs.
func (powerShellSwitch) Place(base string) int {
	if at, ok := powershell.AfterFunctions(base); ok {
		return at
	}
	return len(base)
}

// Partial: the block rebinds the whole file.
func (powerShellSwitch) Partial() string {
	return "partial enable (--only / --partial) is not supported for PowerShell units: " +
		"dot-sourcing the wrapper rebinds every function in the file"
}

// SwitchedOn: a PowerShell block switches on every export of its file.
func (powerShellSwitch) SwitchedOn(string, string, string) bool { return true }

// Probe dot-sources the wrapper, loads the built library and checks the wrapper defines names.
func (powerShellSwitch) Probe(ctx context.Context, r *resolved, names []string) (*exec.Cmd, string) {
	wrapper := filepath.Join(r.dir, codegen.PowerShellWrapperPath(r.m))
	lib := build.Library(r.dir, r.m)
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	var list []string
	for _, n := range names {
		list = append(list, quote(n))
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
try {
    . %s
    [void][System.Runtime.InteropServices.NativeLibrary]::Load(%s)
} catch {
    [Console]::Error.WriteLine("cannot load the wrapper: " + $_.Exception.Message)
    exit 4
}
$missing = @(foreach ($n in @(%s)) { if (-not (Get-Command -Name $n -CommandType Function -ErrorAction SilentlyContinue)) { $n } })
if ($missing.Count -gt 0) {
    [Console]::Error.WriteLine("the wrapper does not define " + ($missing -join ', '))
    exit 5
}
`, quote(wrapper), quote(lib), strings.Join(list, ", "))
	return exec.CommandContext(ctx, "pwsh", "-NoProfile", "-NonInteractive", "-Command", script), wrapper
}

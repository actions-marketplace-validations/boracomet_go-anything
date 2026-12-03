package harness

import (
	_ "embed"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangPowerShell, powerShellDriver{}) }

//go:embed driver.ps1
var driverPS1 string

// powerShellDriver runs driver.ps1 with `pwsh -NoProfile -NonInteractive`: on the original side it
// imports the unit's modules into the global scope and dot-sources its scripts, on the port side
// it dot-sources the wrapper alone (ps/<name>.ps1), as rust-anything's `harness_powershell.rs`
// does. The comparison moves to Go: the driver only runs calls and reports them.
type powerShellDriver struct{}

// driverHead is the driver's parameters: rust-anything's DRIVER_HEAD, before the codec.
const powerShellDriverHead = `# go-anything's PowerShell driver: runs calls on the original or on the Go port (through its
# wrapper, ps/<name>.ps1) and writes what each did, one JSON line per call, to file descriptor 3
# (docs/wire.md, "The drivers"). It is rust-anything's PowerShell driver with the comparison
# moved to Go.
#
#   pwsh -File driver.ps1 <inputs.json> original <targets.json> - 0
#   pwsh -File driver.ps1 <inputs.json> port     <targets.json> <wrapper.ps1> 0
#   pwsh -File driver.ps1 <inputs.json> bench    <targets.json> <wrapper.ps1> <min_ms>
param(
    [string]$InputsPath,
    [string]$Mode,
    [string]$TargetsPath,
    [string]$Wrapper,
    [string]$MinMs
)
`

func (powerShellDriver) Script() (string, []byte) {
	return "driver.ps1", []byte(powerShellDriverHead + "\n" + codegen.PowerShellCodec() + "\n" + driverPS1)
}

func (powerShellDriver) Command(r Run) (string, []string) {
	work := filepath.Dir(r.Script)
	targets := filepath.Join(work, "ps-targets.json")
	if data, err := json.Marshal(codegen.PowerShellParams(r.Manifest)); err == nil {
		_ = writeAtomic(targets, data)
	}
	wrapper, minMs := "-", "0"
	if r.Mode == "port" || r.Mode == "bench" {
		wrapper = filepath.Join(r.ModuleDir, codegen.PowerShellWrapperPath(r.Manifest))
	}
	if r.Mode == "bench" {
		minMs = r.MinMs
	}
	return "pwsh", []string{"-NoProfile", "-NonInteractive", "-File", r.Script, r.Inputs, r.Mode, targets, wrapper, minMs}
}

// Env: no telemetry banner or update check on each start of pwsh.
func (powerShellDriver) Env() []string {
	return []string{"POWERSHELL_TELEMETRY_OPTOUT=1", "POWERSHELL_UPDATECHECK=Off"}
}

// ErrorsAgree: the same exception type (rust-anything's driver compares `error_type` exactly),
// and with --messages the same message. The wrapper throws a Go panic as `Go panic: ...`, which
// never agrees with an error of the original.
func (powerShellDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	if strings.HasPrefix(aText.Str(), "Go panic:") {
		return false
	}
	if mismatch.ErrorClass(expected) != mismatch.ErrorClass(actual) {
		return false
	}
	return !o.Messages || eText.Str() == aText.Str()
}

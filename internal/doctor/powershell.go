package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangPowerShell, &powerShellRuntime) }

// powerShellRuntime is `pwsh`: the driver and the wrapper run in PowerShell 7, whose .NET
// declares the wrapper's P/Invoke methods with Reflection.Emit (rust-anything's `pwsh` row).
var powerShellRuntime = runtimeSpec{
	name:    "pwsh",
	program: fixed("pwsh"),
	args:    []string{"--version"}, // the reference passes `-NoProfile -NonInteractive -Version`: the same banner
	minimum: Version{7, 4, 0},
	fix: [3]string{
		"brew install powershell",
		"winget install Microsoft.PowerShell",
		"install PowerShell 7.4+ from https://aka.ms/install-powershell",
	},
}

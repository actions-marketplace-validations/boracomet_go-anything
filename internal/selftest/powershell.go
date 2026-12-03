package selftest

import "github.com/boracomet/go-anything/internal/core"

// rust-anything's selftest has built-in originals for TS/JS and Python only; go-anything gives
// every language it bridges one, PowerShell included.
func init() {
	registerOriginal(spec{
		lang: core.LangPowerShell, dir: "powershell", unit: "SelftestUnit.psm1", source: psOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "System.ArgumentException: ", wrongPrefix: "System.InvalidOperationException: ",
		wholeFloats: true, classInErrorType: true,
		project: "SelftestUnit.psd1", projectText: "@{\n    ModuleVersion = '1.0.0'\n    RootModule = 'SelftestUnit.psm1'\n}\n",
		runtime: "pwsh",
		toolchainMissing: func() string {
			if !onPath("pwsh") {
				return "pwsh missing (PowerShell)"
			}
			return ""
		},
	})
}

// psOriginal is the built-in original in PowerShell: a module of three functions with typed
// parameter blocks. `half` takes a [double], so its result is a double as Python's `x / 2` is.
const psOriginal = `function shout {
    [OutputType([string])]
    param([string]$text)
    if ($text.Length -eq 0) {
        throw [System.ArgumentException]::new('text must not be empty')
    }
    $text + '!'
}

function grade {
    [OutputType([string])]
    param([long]$score)
    if ($score -lt 0) {
        throw [System.ArgumentException]::new('score must not be negative')
    }
    if ($score -ge 90) { return 'excellent result' }
    if ($score -ge 60) { return 'passing result' }
    'failing result'
}

function half {
    [OutputType([double])]
    param([double]$x)
    $x / 2
}

Export-ModuleMember -Function shout, grade, half
`

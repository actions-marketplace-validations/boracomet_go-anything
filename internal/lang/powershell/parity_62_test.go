package powershell

import "testing"

// Upstream 5.2.0..6.2.0 PowerShell (#2188 #2159 #1926 #1856 #1685 #1577 #1341 #1342 #1204):
// environment and randomness reads, whole-name matching, and parameter types that do not bridge.
func TestParity62PowerShellEffectsAndTypes(t *testing.T) {
	src := `function A { param([int]$x) return $x + $PID }
function B { param([int]$x) return "$PSScriptRoot/$x" }
function C { param([string]$p) return (Resolve-Path $p).Path }
function D { param([int]$x) return [IO.Path]::GetTempPath() + $x }
function E { param([int]$x) return [System.IO.Path]::GetTempFileName() }
function F { param([int]$x) return (New-TemporaryFile).FullName }
function G { param([int]$x) return (Get-Culture).Name }
function H { param([int]$x) return [System.Environment]::MachineName }
function I { return [guid]::NewGuid().ToString() }
function J { return [System.Random]::new().Next() }
function K { return [System.Diagnostics.Stopwatch]::GetTimestamp() }
function L { param([int]$x) [System.Console]::WriteLine($x); return $x }
function M { param([decimal]$x) return $x }
function N { param([uint64]$x) return $x }
function O { param([char]$c) return $c }
function P { param([char[]]$c) return $c }
function Q { param([int]$x) $PidFile = 1; return $x + $PidFile }
function R { param([int]$x) return (Get-DateFormat $x) }
function S { param([int]$x) return (New-TemporaryFileName $x) }
function U { param([int]$x) return "$env:HOME/$x" }
function T { param([int]$x, [double]$y, [uint32]$z) return $x }
`
	fns, _ := Read("a.ps1", []byte(src))
	got := map[string]string{}
	for _, f := range fns {
		got[f.Name] = f.Blocker
	}
	for _, n := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N", "O", "P", "U"} {
		if got[n] == "" {
			t.Errorf("%s should stay in PowerShell", n)
		}
	}
	for _, n := range []string{"Q", "R", "S", "T"} {
		if got[n] != "" {
			t.Errorf("%s: %q", n, got[n])
		}
	}
}

// "PowerShell understands multiline export lists" (6.2.0): `@( ... )` over several lines.
func TestParity62PowerShellMultilineExportList(t *testing.T) {
	for _, list := range []string{"A,\n    B\n", "@(\n  'A',\n  'B'\n)\n"} {
		src := "function A { 1 }\nfunction B { 2 }\nfunction C { 3 }\nExport-ModuleMember -Function " + list
		fns, _ := Read("a.psm1", []byte(src))
		if len(fns) != 2 || fns[0].Name != "A" || fns[1].Name != "B" {
			t.Errorf("%q: %+v", list, fns)
		}
	}
}

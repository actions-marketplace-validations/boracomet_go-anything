package powershell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestParityManifestLimitsPublicFunctionsAndNamedModuleAndPipelineFlags(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		expr string
		want int
	}{{"@('Get-Pub*')", 1}, {"@()", 0}, {"'*'", 2}, {"$names", 2}} {
		manifest := "@{ RootModule='Demo.psm1'\nFunctionsToExport=" + tc.expr + "\n}"
		if err := os.WriteFile(filepath.Join(dir, "Demo.psd1"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		module := "function Get-Public { 1 }\nfunction Get-Other { 2 }"
		if err := os.WriteFile(filepath.Join(dir, "Demo.psm1"), []byte(module), 0o644); err != nil {
			t.Fatal(err)
		}
		fns, _ := Read("Demo.psm1", []byte(module))
		if got := filterManifest(dir, "Demo.psm1", fns); len(got) != tc.want {
			t.Errorf("%s: %d functions, want %d", tc.expr, len(got), tc.want)
		}
	}
	// A manifest whose RootModule is another file does not limit this one.
	os.WriteFile(filepath.Join(dir, "Demo.psd1"), []byte("@{ RootModule='Other.psm1'\nFunctionsToExport=@()\n}"), 0o644)
	fns, _ := Read("Demo.psm1", []byte("function Get-Public { 1 }"))
	if got := filterManifest(dir, "Demo.psm1", fns); len(got) != 1 {
		t.Errorf("other root module: %d", len(got))
	}
	// Exports goes through the manifest too.
	os.WriteFile(filepath.Join(dir, "Demo.psd1"), []byte("@{ RootModule='Demo.psm1'\nFunctionsToExport=@('Get-Pub*')\n}"), 0o644)
	os.WriteFile(filepath.Join(dir, "Demo.psm1"), []byte("function Get-Public { 1 }\nfunction Get-Other { 2 }"), 0o644)
	ex, err := (Plugin{}).Exports(dir, "Demo.psm1")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(ex.Exports) + len(ex.Kept); n != 1 {
		t.Errorf("Exports saw %d functions: %+v", n, ex)
	}

	if got := scanCommand(t, "Import-Module -RequiredVersion 5.0.0 -Name Pester"); got != "Pester" {
		t.Errorf("Import-Module -Name: %q", got)
	}
	for _, tc := range []struct {
		value   string
		blocked bool
	}{{"$false", false}, {"$true", true}} {
		fns, _ := Read("Demo.psm1", []byte("function Test-X { param([Parameter(ValueFromPipeline = "+tc.value+")][string]$x) $x }"))
		if got := strings.Contains(fns[0].Blocker, "pipeline"); got != tc.blocked {
			t.Errorf("ValueFromPipeline=%s: %q", tc.value, fns[0].Blocker)
		}
	}
	fns, _ = Read("Demo.psm1", []byte("function Test-X { param([Parameter(ValueFromPipelineByPropertyName)][string]$x) $x }"))
	if !strings.Contains(fns[0].Blocker, "pipeline") {
		t.Errorf("ByPropertyName: %q", fns[0].Blocker)
	}
}

func scanCommand(t *testing.T, src string) string {
	t.Helper()
	facts := Scan(src)
	if len(facts.Imports) != 1 {
		t.Fatalf("imports: %+v", facts.Imports)
	}
	return facts.Imports[0].Specifier
}

func TestParityTimeOnlyParseWithMeridiemOrAnyTimeField(t *testing.T) {
	for _, body := range []string{
		`[datetime]::Parse('9 AM')`,
		`[datetime]::ParseExact('12:30', 'mm:ss', $null)`,
		`[datetime]::ParseExact('12.345', 'ss.fff', $null)`,
		"[datetime]::ParseExact(\n  '12:30',\n  'mm:ss', $null)",
	} {
		fns, _ := Read("a.ps1", []byte("function F { return "+body+" }"))
		if len(fns) != 1 || fns[0].Blocker == "" {
			t.Errorf("%s should stay in PowerShell: %+v", body, fns)
		}
	}
	for _, body := range []string{`[datetime]::ParseExact('2024-01-02', 'yyyy-MM-dd', $null)`, `[datetime]::Parse('2020-01-02 9 AM')`} {
		fns, _ := Read("a.ps1", []byte("function F { return "+body+" }"))
		if len(fns) != 1 || fns[0].Blocker != "" {
			t.Errorf("%s computes from its arguments: %+v", body, fns)
		}
	}
}

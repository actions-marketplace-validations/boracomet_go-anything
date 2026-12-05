package powershell

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The tests of rust-anything's lang/powershell.rs, on the same fixture.

func fixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "fixtures", "powershell", "TextTools.psm1"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func find(t *testing.T, fns []lang.Fn, name string) lang.Fn {
	t.Helper()
	for _, f := range fns {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("%s not found", name)
	return lang.Fn{}
}

func TestModuleFunctionsAndTheirParameterTypes(t *testing.T) {
	fns, decls := Read("TextTools.psm1", fixture(t))
	slug := find(t, fns, "ConvertTo-Slug")
	type p struct {
		name, typ string
		optional  bool
		def       string
	}
	var got []p
	for _, x := range slug.Params {
		got = append(got, p{x.Name, x.TSType, x.Optional, x.Default})
	}
	want := []p{{"Text", "string", false, ""}, {"Separator", "string", false, "'-'"}, {"MaxLength", "int", false, "0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if slug.Returns != "string" || slug.Blocker != "" {
		t.Fatalf("%q %q", slug.Returns, slug.Blocker)
	}
	if !strings.HasPrefix(decls[0].Params, "[CmdletBinding()]") {
		t.Fatalf("%q", decls[0].Params)
	}
	mean := find(t, fns, "Measure-Mean")
	if mean.Params[0].TSType != "number[]" || !mean.Params[0].Optional || mean.Returns != "number" {
		t.Fatalf("%+v", mean)
	}
	initials := find(t, fns, "Get-Initials")
	if initials.Params[0].TSType != "string[]" || initials.Params[1].TSType != "boolean" {
		t.Fatalf("%+v", initials.Params)
	}
	setting := find(t, fns, "Get-Setting")
	if setting.Params[0].TSType != "Record<string, unknown>" || setting.Params[2].TSType != "unknown" || !setting.Params[2].Optional {
		t.Fatalf("%+v", setting.Params)
	}
	if find(t, fns, "Test-Equal").Returns != "boolean" {
		t.Fatal("Test-Equal returns")
	}
}

func TestWhatStaysInPowerShellSaysWhy(t *testing.T) {
	fns, _ := Read("TextTools.psm1", fixture(t))
	var got [][2]string
	for _, f := range fns {
		if f.Blocker != "" {
			got = append(got, [2]string{f.Name, f.Blocker})
		}
	}
	want := [][2]string{
		{"Get-Lines", "takes pipeline input `$Line`"},
		{"Format-Stamp", "takes a .NET object `$At` (`[datetime]`)"},
		{"Invoke-Twice", "takes a script block `$Action`"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

func names(fns []lang.Fn) []string {
	var out []string
	for _, f := range fns {
		out = append(out, f.Name)
	}
	return out
}

func TestExportModuleMemberLimitsTheExports(t *testing.T) {
	text := "function Public-One { 1 }\nfunction helper { 2 }\nfunction Public-Two { 3 }\nExport-ModuleMember -Function Public-*\n"
	if got, _ := Read("m.psm1", []byte(text)); !reflect.DeepEqual(names(got), []string{"Public-One", "Public-Two"}) {
		t.Fatal(names(got))
	}
	if got, _ := Read("m.psm1", []byte("function a { 1 }\nfunction b { 2 }\n")); !reflect.DeepEqual(names(got), []string{"a", "b"}) {
		t.Fatal(names(got))
	}
	if got, _ := Read("s.ps1", []byte(text)); len(got) != 3 {
		t.Fatal("a script has no export list", names(got))
	}
}

func TestInlineParametersAndNestedFunctions(t *testing.T) {
	text := "function Add([int]$a, [int]$b = 2) {\n    function inner { 1 }\n    $a + $b\n}\nfilter Odd { if ($_ % 2) { $_ } }\nfunction Stream {\n    param([int[]]$xs)\n    begin { $n = 0 }\n    process { $n++ }\n    end { $n }\n}\n"
	fns, decls := Read("x.ps1", []byte(text))
	if !reflect.DeepEqual(names(fns), []string{"Add", "Odd", "Stream"}) {
		t.Fatal(names(fns))
	}
	if fns[0].Params[1].Default != "2" || decls[0].Params != "param([int]$a, [int]$b = 2)" {
		t.Fatalf("%q %q", fns[0].Params[1].Default, decls[0].Params)
	}
	if !strings.HasPrefix(fns[1].Blocker, "a filter") || !strings.Contains(fns[2].Blocker, "process") {
		t.Fatalf("%q %q", fns[1].Blocker, fns[2].Blocker)
	}
}

func TestTypesMapIntoTheDialect(t *testing.T) {
	for in, want := range map[string]string{
		"string": "string", "System.Int64": "int", "double[]": "number[]",
		"hashtable[]": "(Record<string, unknown>)[]", "switch": "boolean",
	} {
		if got, ok := ToTS(in); !ok || got != want {
			t.Errorf("ToTS(%q) = %q", in, got)
		}
	}
	if _, ok := ToTS("DateTime"); ok {
		t.Error("DateTime crossed")
	}
}

func TestImportsAndRisks(t *testing.T) {
	text := "using module ./Other.psm1\n. \"$PSScriptRoot/Helpers.ps1\"\nImport-Module PSReadLine\nImport-Module Pester\nfunction F {\n    param([string]$a)\n    if ($a -eq 'x') { $null }\n    $h = @{ a = 1 }\n    $a -replace '(?<=a)b', 'c'\n    $a\n}\n"
	facts := Scan(text)
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	if !reflect.DeepEqual(specs, []string{"./Other.psm1", "./Helpers.ps1", "PSReadLine", "Pester"}) {
		t.Fatal(specs)
	}
	for _, r := range []risks.Risk{risks.CaseInsensitive, risks.NullReferences, risks.UnorderedIteration, risks.RegexSyntax, risks.PipelineOutput} {
		if _, ok := facts.Risks[r]; !ok {
			t.Errorf("%s missing: %v", r.Name(), facts.Risks)
		}
	}
}

func TestAManifestNamesItsRequiredModules(t *testing.T) {
	text := "@{\n    ModuleVersion = '1.0'\n    RequiredModules = @('PSReadLine', @{ ModuleName = 'Pester'; ModuleVersion = '5.0' })\n}\n"
	if got := requiredModules(text); !reflect.DeepEqual(got, []string{"PSReadLine", "Pester"}) {
		t.Fatal(got)
	}
}

func TestLocalPath(t *testing.T) {
	for in, want := range map[string]string{
		"$PSScriptRoot/x.ps1": "./x.ps1", `${PSScriptRoot}\x.ps1`: "./x.ps1", `.\x.ps1`: "./x.ps1",
		"./lib/x.ps1": "./lib/x.ps1", `$PSScriptRoot\lib\x.ps1`: "./lib/x.ps1",
		"$psscriptroot/x.ps1": "./x.ps1", `$PSSCRIPTROOT\x.ps1`: "./x.ps1", `'.\x.ps1'`: "./x.ps1",
		`"$PSScriptRoot/x.ps1"`: "./x.ps1", "  ./x.ps1  ": "./x.ps1",
		"../x.ps1": "../x.ps1", `..\x.ps1`: "../x.ps1", "'../lib/x.ps1'": "../lib/x.ps1",
	} {
		if got, ok := LocalPath(in); !ok || got != want {
			t.Errorf("LocalPath(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"Pester", `C:\x.ps1`, "/usr/x.ps1", "x.ps1", "", "$PSScriptRoot/$name.ps1", "$PSScriptRoot/$(Get-Name).ps1", "./(Join-Path a b)"} {
		if got, ok := LocalPath(in); ok {
			t.Errorf("LocalPath(%q) = %q", in, got)
		}
	}
}

func TestEffectsKeepAFunctionInPowerShell(t *testing.T) {
	for code, want := range map[string]string{
		"function F { Write-Host 1; 2 }":                 "prints (`write-host`)",
		"function F { param($X) $env:HOME + $X }":        "reads the environment (`$env:`)",
		"function F { $script:n += 1; $script:n }":       "uses state outside its arguments (`$script:`)",
		"function F { Get-Random }":                      "takes nothing and reads the clock",
		"function F { param($List) $List.Add(1); 1 }":    "mutates its argument `List` in place (.add())",
		"function F { param($X) <# Write-Host #> $X }":   "",
		"function F { param($X) \"Write-Host $X\" }":     "",
		"function F { param($X) \"$($env:HOME) $X\" }":   "reads the environment",
		"function F { param([int]$N) Get-Date; $N }":     "",
		"function F { param($Map) $Map['a'] = 1; $Map }": "mutates its argument `Map` in place (assigns an element)",
	} {
		var params []string
		fns, _ := Read("x.ps1", []byte(code))
		for _, p := range fns[0].Params {
			params = append(params, p.Name)
		}
		got := reason(params, code)
		if (want == "") != (got == "") || !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
}

func TestAfterFunctions(t *testing.T) {
	text := "$x = 1\nfunction A { 1 }\nfunction B {\n  2\n}\nExport-ModuleMember -Function A, B\n"
	at, ok := AfterFunctions(text)
	if !ok || !strings.HasPrefix(text[at:], "Export-ModuleMember") {
		t.Fatalf("%d %q", at, text[at:])
	}
	if _, ok := AfterFunctions("$x = 1\n"); ok {
		t.Fatal("no functions")
	}
}

func TestExportsOfAUnit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "TextTools.psm1"), fixture(t), 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := (Plugin{}).Exports(root, "TextTools.psm1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range u.Exports {
		got = append(got, e.Name)
	}
	if !reflect.DeepEqual(got, []string{"ConvertTo-Slug", "Get-WordCount", "Measure-Mean", "Get-Initials", "Test-Equal", "Get-Setting"}) {
		t.Fatal(got)
	}
	if len(u.Kept) != 3 {
		t.Fatalf("%+v", u.Kept)
	}
	if (Plugin{}).Detect(root) != 1 {
		t.Fatal("detect")
	}
}

// rust-anything src/lang/effects.rs: only `[datetime]::Now`, `UtcNow` and `Today` read the clock
// (#1383), a time-only `[datetime]` parse or cast reads today's date and a space after `::` is the
// same member (#1404, #1428), and a call is counted once per line (#1401).
func TestOnlyTheClockMembersAndATimeOnlyParseReadTheClock(t *testing.T) {
	for _, code := range []string{
		"function F { [datetime]::IsLeapYear(2024) }\n",
		"function F { [datetime]::DaysInMonth(2024, 2) }\n",
		"function F { [datetime]::Parse('2024-02-29') }\n",
		"function F { [datetime]::MinValue }\n",
		"function F { [datetime]::Parse('2024-02-29 09:00') }\n",
		"function F { [datetime]'1/2/2024' }\n",
		"function F($s) { [datetime]::Parse($s) }\n",
		"function F { # [datetime]::Parse('09:00')\n}\n",
		"function F { [datetime]::ParseExact('20240229 09:00', 'yyyyMMdd HH:mm', $null) }\n",
		"function F { [datetime]::ParseExact('09:00', 'HH:mm', $null, [Globalization.DateTimeStyles]::NoCurrentDateDefault) }\n",
		"function F { [datetime]::Parse('20240229 09:00') }\n",
		"function F { [datetime]::Parse('Sat, 18 Aug 2018 07:22:16 GMT') }\n",
		"function F { [datetime]::ParseExact('09:00', 'HH:mm', (Get-Culture), [Globalization.DateTimeStyles]::NoCurrentDateDefault) }\n",
		"function F { [datetime]::Nowhere }\n",
	} {
		if facts := Scan(code); len(facts.Risks[risks.ClockAndRandom]) != 0 {
			t.Errorf("%s: %v", code, facts.Risks)
		}
	}
	if r := reason(nil, "function F {\n  [datetime]::Parse(\n    '09:00')\n}\n"); !strings.Contains(r, "clock") {
		t.Errorf("arguments on the next line: %q", r)
	}
	for _, code := range []string{
		"function F { [datetime]::Parse('09:00') }\n",
		"function F { [datetime]'17:30' }\n",
		"function F { [datetime]:: Now }\n",
		"function F { [System.DateTime]::ParseExact(\"17:30:15\", 'HH:mm:ss', $null) }\n",
		"function F { [datetime]::ParseExact('0900', 'HHmm', $null) }\n",
		"function F { $t = [datetime]'17:30'; $NoCurrentDateDefault = 0; $t }\n",
		"function F { [datetime]::UtcNow }\n",
		"function F { [datetime]::Today.DayOfWeek.ToString() }\n",
		"function F { [DateTimeOffset]::Now }\n",
		"function F { Get-Date }\n",
	} {
		if facts := Scan(code); !reflect.DeepEqual(facts.Risks[risks.ClockAndRandom], []int{1}) {
			t.Errorf("%s: %v", code, facts.Risks[risks.ClockAndRandom])
		}
		if r := reason(nil, code); !strings.Contains(r, "clock") {
			t.Errorf("%s: %q", code, r)
		}
	}
}

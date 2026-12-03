package codegen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/powershell"
)

func init() { Wrappers.Register(core.LangPowerShell, powerShellWrapper{}) }

// powerShellWrapper is PowerShell's Wrapper: ps/<name>.ps1, a script with the original functions
// and their parameter blocks, each calling `GoAnythingCall` through P/Invoke methods that
// Reflection.Emit declares when the script loads (no C# compiler, no `Add-Type`), as
// rust-anything's `codegen_powershell.rs` does. Dot-source it after the original functions are
// defined (`enable` does that), or on its own.
type powerShellWrapper struct{}

func (powerShellWrapper) Files(m *core.Manifest, root string, _ bool) (map[string][]byte, error) {
	if len(m.Batches) > 0 {
		// rust-anything's ensure_batch_support.
		return nil, fmt.Errorf("`--batch` is not available for PowerShell units yet")
	}
	code, err := PowerShellWrapper(m, root)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{PowerShellWrapperPath(m): []byte(code)}, nil
}

// A PowerShell value reaches the wire as JSON: $null is null, ints stay ints ([int], [long]) and
// doubles are written with a fraction; bytes have no marker.
func (powerShellWrapper) NoneIsNull() bool           { return true }
func (powerShellWrapper) WireBytes() bool            { return false }
func (powerShellWrapper) FloatNumbers() bool         { return false }
func (powerShellWrapper) BatchCheckEncoders() string { return "" }
func (powerShellWrapper) NothingType() string        { return "void" }
func (powerShellWrapper) BytesType() string          { return "" }

// PowerShellWrapperPath is the wrapper's file, relative to the port module.
func PowerShellWrapperPath(m *core.Manifest) string {
	return filepath.Join("ps", LibName(m)+".ps1")
}

// PowerShellParams maps each export's name to its parameter names in order (the driver passes
// recorded arguments by name).
func PowerShellParams(m *core.Manifest) map[string][]string {
	out := map[string][]string{}
	for _, e := range m.Exports {
		names := []string{}
		for _, p := range e.Params {
			names = append(names, p.Name)
		}
		out[e.Name] = names
	}
	return out
}

// powerShellDecls are the parameter blocks of the manifest's exports, read again from the
// original by file and line (core.Export keeps no prototype).
func powerShellDecls(m *core.Manifest, root string) (map[string]powershell.Decl, error) {
	out := map[string]powershell.Decl{}
	read := map[string]bool{}
	for _, e := range m.Exports {
		if read[e.File] {
			continue
		}
		read[e.File] = true
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", e.File, err)
		}
		_, decls := powershell.Read(e.File, data)
		for _, d := range decls {
			out[fmt.Sprintf("%s:%d", e.File, d.Line)] = d
		}
	}
	return out, nil
}

// psCodec encodes and decodes values as the other bridges do (`$num` markers for NaN, the
// infinities and -0), and makes one call into the library. Kept in one script variable so that
// a module that exports every function does not export these too. It is rust-anything's
// CODEC_PS1 with the call made on go-anything's C ABI (docs/wire.md).
const psCodec = `if ($null -eq $script:GoAnythingCodec) {
    $script:GoAnythingCodec = @{}
    $script:GoAnythingCodec.Options = [System.Text.Json.JsonSerializerOptions]::new()
    $script:GoAnythingCodec.Options.Encoder = [System.Text.Encodings.Web.JavaScriptEncoder]::UnsafeRelaxedJsonEscaping
    $script:GoAnythingCodec.Integers = [System.Collections.Generic.HashSet[type]]::new([type[]]@(
        [int], [long], [int16], [byte], [sbyte], [uint16], [uint32], [uint64], [System.Numerics.BigInteger]))
    $script:GoAnythingCodec.Escaped = '["\\\p{Cc}\p{Cs}]'
    $script:GoAnythingCodec.Scalar = [regex]'^\{"ok":(?:(true|false|null)|(-?\d{1,18})|(-?\d+(?:\.\d+(?:[eE][-+]?\d+)?|[eE][-+]?\d+))|"([^"\\\p{Cc}]*)")\}$'
    $script:GoAnythingCodec.String = {
        param([string]$Text)
        [System.Text.Json.JsonSerializer]::Serialize($Text, [string], $script:GoAnythingCodec.Options)
    }
    $script:GoAnythingCodec.Write = {
        param($Value, [System.Text.StringBuilder]$Out)
        $codec = $script:GoAnythingCodec
        if ($null -eq $Value) {
            [void]$Out.Append('null')
            return
        }
        if ($Value -is [System.Management.Automation.PSObject]) { $b = $Value.psobject.BaseObject } else { $b = $Value }
        if ($b -is [string]) {
            if ($b -cmatch $codec.Escaped) {
                [void]$Out.Append([System.Text.Json.JsonSerializer]::Serialize($b, [string], $codec.Options))
            } else {
                [void]$Out.Append('"').Append($b).Append('"')
            }
        } elseif ($codec.Integers.Contains($b.GetType())) {
            [void]$Out.Append($b.ToString([cultureinfo]::InvariantCulture))
        } elseif ($b -is [char]) {
            [void]$Out.Append((& $codec.String ([string]$b)))
        } elseif ($b -is [bool]) {
            [void]$Out.Append($(if ($b) { 'true' } else { 'false' }))
        } elseif ($b -is [System.Management.Automation.SwitchParameter]) {
            [void]$Out.Append($(if ($b.IsPresent) { 'true' } else { 'false' }))
        } elseif ($b -is [double] -or $b -is [float]) {
            $d = [double]$b
            if ([double]::IsNaN($d)) {
                [void]$Out.Append('{"$num":"NaN"}')
            } elseif ([double]::IsPositiveInfinity($d)) {
                [void]$Out.Append('{"$num":"Infinity"}')
            } elseif ([double]::IsNegativeInfinity($d)) {
                [void]$Out.Append('{"$num":"-Infinity"}')
            } elseif ($d -eq 0 -and [double]::IsNegative($d)) {
                [void]$Out.Append('{"$num":"-0"}')
            } else {
                $s = $d.ToString('R', [cultureinfo]::InvariantCulture)
                if ($s -notmatch '[.eE]') { $s += '.0' }
                [void]$Out.Append($s)
            }
        } elseif ($b -is [decimal]) {
            $s = $b.ToString([cultureinfo]::InvariantCulture)
            if ($s -notmatch '[.eE]') { $s += '.0' }
            [void]$Out.Append($s)
        } elseif ($b -is [enum]) {
            [void]$Out.Append((& $codec.String $b.ToString()))
        } elseif ($b -is [System.Collections.IDictionary]) {
            $entries = [object[]]@($b.GetEnumerator())
            if ($b.GetType() -eq [hashtable]) {
                $names = [string[]]::new($entries.Count)
                for ($i = 0; $i -lt $entries.Count; $i++) { $names[$i] = [string]$entries[$i].Key }
                [Array]::Sort($names, $entries, [StringComparer]::Ordinal)
            }
            [void]$Out.Append('{')
            $first = $true
            foreach ($e in $entries) {
                if (-not $first) { [void]$Out.Append(',') }
                $first = $false
                [void]$Out.Append((& $codec.String ([string]$e.Key))).Append(':')
                & $codec.Write $e.Value $Out
            }
            [void]$Out.Append('}')
        } elseif ($b -is [System.Management.Automation.PSCustomObject]) {
            [void]$Out.Append('{')
            $first = $true
            foreach ($p in $Value.psobject.Properties) {
                if (-not $first) { [void]$Out.Append(',') }
                $first = $false
                [void]$Out.Append((& $codec.String $p.Name)).Append(':')
                & $codec.Write $p.Value $Out
            }
            [void]$Out.Append('}')
        } elseif ($b -is [System.Collections.IEnumerable]) {
            [void]$Out.Append('[')
            $first = $true
            foreach ($x in $b) {
                if (-not $first) { [void]$Out.Append(',') }
                $first = $false
                if ($x -is [string] -and $x -cnotmatch $codec.Escaped) {
                    [void]$Out.Append('"').Append($x).Append('"')
                } elseif ($x -is [int] -or $x -is [long]) {
                    [void]$Out.Append($x.ToString([cultureinfo]::InvariantCulture))
                } elseif ($null -eq $x) {
                    [void]$Out.Append('null')
                } else {
                    & $codec.Write $x $Out
                }
            }
            [void]$Out.Append(']')
        } else {
            [void]$Out.Append('{"$object":').Append((& $codec.String $b.GetType().FullName)).Append('}')
        }
    }
    $script:GoAnythingCodec.Json = {
        param($Value)
        $out = [System.Text.StringBuilder]::new()
        & $script:GoAnythingCodec.Write $Value $out
        $out.ToString()
    }
    $script:GoAnythingCodec.DocumentOptions = [System.Text.Json.JsonDocumentOptions]::new()
    $script:GoAnythingCodec.DocumentOptions.MaxDepth = 100000
    $script:GoAnythingCodec.Element = {
        param([System.Text.Json.JsonElement]$Element)
        switch ($Element.ValueKind) {
            'String' { return $Element.GetString() }
            'Number' {
                $raw = $Element.GetRawText()
                if ($raw -cmatch '^-?\d+$') {
                    $long = 0L
                    if ([long]::TryParse($raw, [System.Globalization.NumberStyles]::AllowLeadingSign, [cultureinfo]::InvariantCulture, [ref]$long)) { return $long }
                    return [System.Numerics.BigInteger]::Parse($raw, [cultureinfo]::InvariantCulture)
                }
                return [double]::Parse($raw, [cultureinfo]::InvariantCulture)
            }
            'True' { return $true }
            'False' { return $false }
            'Array' {
                $list = [System.Collections.Generic.List[object]]::new()
                foreach ($x in $Element.EnumerateArray()) { $list.Add((& $script:GoAnythingCodec.Element $x)) }
                return , $list.ToArray()
            }
            'Object' {
                $map = [System.Management.Automation.OrderedHashtable]::new()
                foreach ($p in $Element.EnumerateObject()) { $map[$p.Name] = & $script:GoAnythingCodec.Element $p.Value }
                return , $map
            }
        }
    }
    $script:GoAnythingCodec.Parse = {
        param([string]$Json)
        $document = [System.Text.Json.JsonDocument]::Parse($Json, $script:GoAnythingCodec.DocumentOptions)
        try {
            $v = & $script:GoAnythingCodec.Element $document.RootElement
        } finally {
            $document.Dispose()
        }
        if ($null -eq $v) { return }
        , $v
    }
    $script:GoAnythingCodec.Unmark = {
        param($Value)
        if ($null -eq $Value) { return }
        if ($Value -is [System.Collections.IDictionary]) {
            if ($Value.Count -eq 1 -and $Value.Contains('$num')) {
                switch ($Value['$num']) {
                    'NaN' { return [double]::NaN }
                    'Infinity' { return [double]::PositiveInfinity }
                    '-Infinity' { return [double]::NegativeInfinity }
                    '-0' { return [BitConverter]::Int64BitsToDouble([long]::MinValue) }
                }
            }
            if ($Value.Count -eq 1 -and $Value.Contains('$undefined')) { return }
            foreach ($k in @($Value.Keys)) { $Value[$k] = & $script:GoAnythingCodec.Unmark $Value[$k] }
            return , $Value
        }
        if ($Value -is [array]) {
            for ($i = 0; $i -lt $Value.Count; $i++) { $Value[$i] = & $script:GoAnythingCodec.Unmark $Value[$i] }
            return , $Value
        }
        $Value
    }
    $script:GoAnythingCodec.Error = {
        param([string]$Message)
        if ($Message -match '(?s)^([A-Za-z_][\w.+]*): (.*)$') {
            $type = $Matches[1] -as [type]
            if ($null -ne $type -and [Exception].IsAssignableFrom($type)) {
                try { return [Activator]::CreateInstance($type, [object[]]@($Matches[2])) } catch { }
            }
        }
        [System.Management.Automation.RuntimeException]::new($Message)
    }
    $script:GoAnythingCodec.Load = {
        param([string]$Path)
        if (-not (Test-Path -LiteralPath $Path)) {
            throw "go-anything: no built Go library at $Path (run ` + "``go-anything build``" + `)"
        }
        $name = 'GoAnything' + [guid]::NewGuid().ToString('N')
        $assembly = [System.Reflection.Emit.AssemblyBuilder]::DefineDynamicAssembly([System.Reflection.AssemblyName]::new($name), 'Run')
        $type = $assembly.DefineDynamicModule($name).DefineType("$name.Native", 'Public,Class,Abstract,Sealed')
        $call = $type.DefinePInvokeMethod('GoAnythingCall', $Path, 'Public,Static,PinvokeImpl,HideBySig',
            'Standard', [IntPtr], [type[]]@([byte[]], [UIntPtr], [UIntPtr].MakeByRefType()), 'Cdecl', 'Ansi')
        $call.SetImplementationFlags('PreserveSig')
        $free = $type.DefinePInvokeMethod('GoAnythingFree', $Path, 'Public,Static,PinvokeImpl,HideBySig',
            'Standard', [void], [type[]]@([IntPtr]), 'Cdecl', 'Ansi')
        $free.SetImplementationFlags('PreserveSig')
        $type.CreateType()
    }
    $script:GoAnythingCodec.Call = {
        param($Native, [string]$Name, [object[]]$Arguments)
        $codec = $script:GoAnythingCodec
        $request = [System.Text.StringBuilder]::new()
        [void]$request.Append('{"fn":').Append((& $codec.String $Name)).Append(',"args":')
        & $codec.Write $Arguments $request
        [void]$request.Append('}')
        $bytes = [System.Text.Encoding]::UTF8.GetBytes($request.ToString())
        $size = [UIntPtr]::Zero
        $ptr = $Native::GoAnythingCall($bytes, [UIntPtr]::new([uint64]$bytes.Length), [ref]$size)
        if ($ptr -eq [IntPtr]::Zero) { throw "go-anything: no answer from ` + "``" + `$Name` + "``" + `" }
        try {
            $text = [System.Runtime.InteropServices.Marshal]::PtrToStringUTF8($ptr, [int]$size.ToUInt64())
        } finally {
            $Native::GoAnythingFree($ptr)
        }
        $scalar = $codec.Scalar.Match($text)
        if ($scalar.Success) {
            $g = $scalar.Groups
            if ($g[1].Success) {
                if ($g[1].Value -eq 'true') { return $true }
                if ($g[1].Value -eq 'false') { return $false }
                return
            }
            if ($g[2].Success) { return [long]::Parse($g[2].Value, [cultureinfo]::InvariantCulture) }
            if ($g[3].Success) { return [double]::Parse($g[3].Value, [cultureinfo]::InvariantCulture) }
            return $g[4].Value
        }
        $answer = & $codec.Parse $text
        if ($answer.Contains('stdout') -and $answer['stdout']) { [Console]::Out.Write([string]$answer['stdout']) }
        if ($answer.Contains('panic')) { throw "Go panic: $($answer['panic'])" }
        if ($answer.Contains('error')) { throw (& $codec.Error ([string]$answer['error'])) }
        $value = $answer['ok']
        if ($text.Contains('"$')) { $value = & $codec.Unmark $value }
        if ($null -eq $value) { return }
        if ($value -is [array] -and $value.Count -ge 2) { return $value }
        if ($value -is [array]) { return , $value }
        $value
    }
}
`

// PowerShellCodec is the codec script: the wrapper and the driver both carry it.
func PowerShellCodec() string { return psCodec }

// powerShellNative is the script variable that holds the library's P/Invoke type.
func powerShellNative(m *core.Manifest) string { return "GoAnything_" + LibName(m) }

// PowerShellWrapper is ps/<name>.ps1.
func PowerShellWrapper(m *core.Manifest, root string) (string, error) {
	decls, err := powerShellDecls(m, root)
	if err != nil {
		return "", err
	}
	lib := LibName(m)
	native := powerShellNative(m)
	unit := strings.NewReplacer("\r", " ", "\n", " ").Replace(m.Unit)
	var out strings.Builder
	fmt.Fprintf(&out, "# The Go port of `%s`, generated by go-anything: the same functions, each calling the\n"+
		"# Go library through P/Invoke. Dot-source it after the original functions are defined\n"+
		"# (`go-anything enable` does that), or on its own. Regenerate with `go-anything refresh`.\n\n%s\n"+
		"if ($null -eq $script:%s) {\n"+
		"    $script:%s = & $script:GoAnythingCodec.Load (Join-Path (Join-Path (Split-Path -Parent $PSScriptRoot) 'build') $(if ($IsWindows) { '%s.dll' } elseif ($IsMacOS) { 'lib%s.dylib' } else { 'lib%s.so' }))\n"+
		"}\n", unit, psCodec, native, native, lib, lib, lib)
	for _, e := range m.Exports {
		d, ok := decls[fmt.Sprintf("%s:%d", e.File, e.Line)]
		if !ok || d.Name != e.Name {
			return "", fmt.Errorf("`%s` is not declared at %s:%d any more: run `%s bridge --force` again", e.Name, e.File, e.Line, core.Name)
		}
		argsVar := "goAnythingArgs"
		for clash := true; clash; {
			clash = false
			for _, p := range e.Params {
				if strings.EqualFold(p.Name, argsVar) {
					argsVar += "_"
					clash = true
				}
			}
		}
		fmt.Fprintf(&out, "\nfunction %s {\n", e.Name)
		for _, line := range strings.Split(strings.TrimSuffix(d.Params, "\n"), "\n") {
			fmt.Fprintf(&out, "    %s\n", strings.TrimRight(line, " \t\r"))
		}
		fmt.Fprintf(&out, "    $%s = [object[]]::new(%d)\n", argsVar, len(e.Params))
		for i, p := range e.Params {
			escaped := strings.NewReplacer("`", "``", "}", "`}").Replace(p.Name)
			fmt.Fprintf(&out, "    $%s[%d] = ${%s}\n", argsVar, i, escaped)
		}
		fmt.Fprintf(&out, "    & $script:GoAnythingCodec.Call $script:%s '%s' $%s\n}\n", native, strings.ReplaceAll(e.Name, "'", "''"), argsVar)
	}
	return out.String(), nil
}

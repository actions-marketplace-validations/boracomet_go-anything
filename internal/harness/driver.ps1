$GoAnythingRun = @{ InputsPath = $InputsPath; Mode = $Mode; TargetsPath = $TargetsPath; Wrapper = $Wrapper; MinMs = $MinMs }
$GoAnythingInputs = & $script:GoAnythingCodec.Parse ([System.IO.File]::ReadAllText($InputsPath))
$GoAnythingTargets = & $script:GoAnythingCodec.Parse ([System.IO.File]::ReadAllText($TargetsPath))
$GoAnythingSources = [System.Collections.Generic.List[string]]::new()
if ($GoAnythingInputs.Contains('sources')) {
    foreach ($GoAnythingSource in $GoAnythingInputs['sources']) {
        if (-not $GoAnythingSources.Contains([string]$GoAnythingSource)) { $GoAnythingSources.Add([string]$GoAnythingSource) }
    }
}
# The original's files are loaded at the top of the script, as its callers load them: a module
# imported into the global scope, a script dot-sourced. A script's own param() block cannot
# clobber the driver's arguments, which wait in $GoAnythingRun.
if ($GoAnythingRun.Mode -ne 'port') {
    foreach ($GoAnythingSource in $GoAnythingSources) {
        if ($GoAnythingSource.EndsWith('.psm1', [StringComparison]::OrdinalIgnoreCase)) {
            Import-Module -Name $GoAnythingSource -Force -Global -DisableNameChecking -ErrorAction Stop
        } else {
            . $GoAnythingSource
        }
    }
}
# What bench times on the original side: each function's script block, taken before the wrapper
# defines the same names.
$GoAnythingOriginals = @{}
foreach ($GoAnythingName in $GoAnythingTargets.Keys) {
    $GoAnythingCommand = Get-Command -Name $GoAnythingName -CommandType Function -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($null -ne $GoAnythingCommand) { $GoAnythingOriginals[$GoAnythingName] = $GoAnythingCommand.ScriptBlock }
}
if ($GoAnythingRun.Mode -eq 'port' -or $GoAnythingRun.Mode -eq 'bench') {
    . $GoAnythingRun.Wrapper
}
$GoAnythingRun.Inputs = $GoAnythingInputs
$GoAnythingRun.Targets = $GoAnythingTargets
$GoAnythingRun.Originals = $GoAnythingOriginals

& {
    param([string]$Mode, $Inputs, $Targets, $Originals, [string]$MinMs)
    $codec = $script:GoAnythingCodec
    $utf8 = [System.Text.UTF8Encoding]::new($false)
    $commands = @{}
    foreach ($name in $Targets.Keys) {
        $commands[$name] = Get-Command -Name $name -CommandType Function -ErrorAction SilentlyContinue | Select-Object -First 1
    }

    # The arguments of a case by parameter name; a left-out one ({"$undefined": true}) is not
    # passed, so the function's default applies.
    function GoAnythingSplat($Params, $Arguments) {
        $splat = [ordered]@{}
        for ($i = 0; $i -lt $Arguments.Count -and $i -lt $Params.Count; $i++) {
            $a = $Arguments[$i]
            if ($a -is [System.Collections.IDictionary] -and $a.Count -eq 1 -and $a.Contains('$undefined')) { continue }
            $splat[[string]$Params[$i]] = & $codec.Unmark $a
        }
        $splat
    }

    function GoAnythingArguments($Case) {
        if ($Case.Contains('args') -and $null -ne $Case['args']) { return , $Case['args'] }
        , @()
    }

    # Runs one call: its pipeline output is the result (nothing is null, one item is the item,
    # more are an array), its information, warning and error records the text it wrote.
    function GoAnythingInvoke($Command, $Splat) {
        $text = [System.Text.StringBuilder]::new()
        $fields = [System.Collections.Generic.List[string]]::new()
        try {
            $all = @(& $Command @Splat 2>&1 3>&1 6>&1)
            $items = [System.Collections.Generic.List[object]]::new()
            foreach ($o in $all) {
                if ($o -is [System.Management.Automation.InformationRecord]) {
                    [void]$text.Append([string]$o.MessageData).Append("`n")
                } elseif ($o -is [System.Management.Automation.WarningRecord]) {
                    [void]$text.Append('WARNING: ').Append($o.Message).Append("`n")
                } elseif ($o -is [System.Management.Automation.ErrorRecord]) {
                    [void]$text.Append('ERROR: ').Append($o.ToString()).Append("`n")
                } else {
                    $items.Add($o)
                }
            }
            if ($items.Count -eq 0) {
                $value = $null
            } elseif ($items.Count -eq 1) {
                $value = $items[0]
            } else {
                $value = $items.ToArray()
            }
            $fields.Add('"ok":' + (& $codec.Json $value))
        } catch {
            # The engine fills `CommandName` when it looks a command up and finds none; a unit that
            # throws `CommandNotFoundException` itself leaves it empty, so that one is behavior.
            # Recording the other would write a function missing from the harness into cases as
            # behavior of the unit, so the recording stops and keeps what it had.
            if ($Mode -eq 'original' -and
                $_.Exception.GetType().FullName -ceq 'System.Management.Automation.CommandNotFoundException' -and
                $_.CategoryInfo.Category -eq [System.Management.Automation.ErrorCategory]::ObjectNotFound -and
                -not [string]::IsNullOrEmpty($_.Exception.CommandName)) {
                [Console]::Error.WriteLine("error: the unit called ``$($_.Exception.CommandName)``, which the recording did not load: recording it would write a function that is missing from the harness into the cases as behavior of the unit.")
                [Console]::Error.WriteLine("  Load the file that defines ``$($_.Exception.CommandName)`` for this run (bridge a unit that contains both files) and record again.")
                exit 1
            }
            $fields.Add('"error":' + (& $codec.String $_.Exception.Message))
            $fields.Add('"error_type":' + (& $codec.String $_.Exception.GetType().FullName))
        }
        if ($text.Length -gt 0) { $fields.Add('"stdout":' + (& $codec.String $text.ToString())) }
        $fields
    }

    $cases = $Inputs['cases']

    if ($Mode -eq 'bench') {
        $groups = [ordered]@{}
        foreach ($c in $cases) {
            $name = [string]$c['fn']
            if (-not $Originals.ContainsKey($name) -or $null -eq $commands[$name]) { continue }
            if (-not $groups.Contains($name)) { $groups[$name] = [System.Collections.Generic.List[object]]::new() }
            $groups[$name].Add((GoAnythingSplat $Targets[$name] (GoAnythingArguments $c)))
        }
        $rows = [System.Collections.Generic.List[string]]::new()
        foreach ($name in $groups.Keys) {
            $prepared = $groups[$name]
            $ns = @{}
            foreach ($side in 'original', 'go') {
                if ($side -eq 'original') { $target = $Originals[$name] } else { $target = $commands[$name] }
                $once = {
                    foreach ($splat in $prepared) {
                        try { $null = & $target @splat 2>$null 3>$null 6>$null } catch { }
                    }
                }
                & $once
                $passes = 0
                $watch = [System.Diagnostics.Stopwatch]::StartNew()
                while ($true) {
                    & $once
                    $passes++
                    if ($watch.Elapsed.TotalMilliseconds -ge [double]$MinMs) { break }
                }
                $ns[$side] = $watch.Elapsed.TotalMilliseconds * 1e6 / ($passes * $prepared.Count)
            }
            $inv = [cultureinfo]::InvariantCulture
            $rows.Add('{"fn":' + (& $codec.String $name) + ',"cases":' + $prepared.Count +
                ',"original_ns":' + $ns['original'].ToString('R', $inv) + ',"go_ns":' + $ns['go'].ToString('R', $inv) +
                ',"speedup":' + ($ns['original'] / $ns['go']).ToString('R', $inv) + '}')
        }
        $out = [System.IO.StreamWriter]::new([System.IO.FileStream]::new([Microsoft.Win32.SafeHandles.SafeFileHandle]::new([IntPtr]3, $false), [System.IO.FileAccess]::Write), $utf8)
        $out.WriteLine('{"rows":[' + ($rows -join ',') + ']}')
        $out.Flush()
        return
    }

    $out = [System.IO.StreamWriter]::new([System.IO.FileStream]::new([Microsoft.Win32.SafeHandles.SafeFileHandle]::new([IntPtr]3, $false), [System.IO.FileAccess]::Write), $utf8)
    $out.AutoFlush = $true
    for ($index = 0; $index -lt $cases.Count; $index++) {
        $c = $cases[$index]
        $out.WriteLine('{"start":' + $index + '}')
        $name = [string]$c['fn']
        $command = $commands[$name]
        if ($null -eq $command -or -not $Targets.Contains($name)) {
            $out.WriteLine('{"i":' + $index + ',"missing":true}')
            continue
        }
        $fields = GoAnythingInvoke $command (GoAnythingSplat $Targets[$name] (GoAnythingArguments $c))
        $out.WriteLine('{"i":' + $index + ',' + ($fields -join ',') + '}')
    }
} -Mode $GoAnythingRun.Mode -Inputs $GoAnythingRun.Inputs -Targets $GoAnythingRun.Targets -Originals $GoAnythingRun.Originals -MinMs $GoAnythingRun.MinMs

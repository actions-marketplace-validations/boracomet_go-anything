# A caller of the three dbatools helpers, as dbatools' own commands call them: dot-source the
# function files, then call each by name. Reads calls ({"fn", "args"}) from standard input and
# prints one line per call: the answer, or the exception's type and message. It does not change
# when `go-anything enable` switches the functions to Go.
param([switch]$Which)
foreach ($file in Get-ChildItem -Path (Join-Path $PSScriptRoot 'functions') -Filter '*.ps1' | Sort-Object Name) {
    . $file.FullName
}
if ($Which) {
    foreach ($name in 'Convert-ByteToHexString', 'Convert-DbVersionToSqlVersion', 'Convert-DbaTimelineStatusColor') {
        "$name $([bool]((Get-Command $name).Definition -match 'GoAnythingCodec'))"
    }
    return
}
foreach ($line in [Console]::In.ReadToEnd() -split "`n") {
    if ($line.Trim() -eq '') { continue }
    $call = $line | ConvertFrom-Json -NoEnumerate
    $arguments = @(foreach ($a in $call.args) { , $a })
    try {
        $result = & $call.fn @arguments
        "$($call.fn) => [$result]"
    } catch {
        "$($call.fn) => $($_.Exception.GetType().FullName): $($_.Exception.Message)"
    }
}

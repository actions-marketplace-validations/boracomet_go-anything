# PowerShell ports

The bridge is a JSON dispatcher over P/Invoke, in a generated `ps/<module>.ps1` that redeclares each
function with its original `param()` block and declares `GoAnythingCall` with .NET's
Reflection.Emit when it loads (no C# compiler, no `Add-Type`). `enable` dot-sources it after the
last function of the original file, so every caller, the module's own functions too, gets Go;
`GO_ANYTHING_UNIT_<NAME>=original` sends one run back to the original. Filters, `begin`/`process`
blocks, pipeline input, `$input`, `$PSCmdlet`, `$args`, `[scriptblock]`, `[ref]` and other .NET
types stay in PowerShell, and so does a function that prints (`Write-Host`, `Write-Warning`, ...),
reads `$env:`, uses `$script:` state, or changes an argument in place. There is no `shadow`,
`--batch`, `profile`, `--pin-clock`, `--from-tests` or partial `enable` (`--only`), as in
rust-anything. Each call costs about 0.1 ms, so only functions doing more work than that get
faster; when a tool is slow because it starts a new `pwsh` per command, no port fixes that. Needs
PowerShell 7.4 or later (`doctor` checks `pwsh`).

## Constructs

- **Errors**: `throw "text"` raises `System.Management.Automation.RuntimeException`, and so does
  `errors.New("text")`; `errors.New("System.ArgumentException: message")` raises that type. `diff`
  compares the exception type, and the message after `record --messages`. The original's
  `param()` block runs in the wrapper too, so a parameter binding error (an empty `Mandatory`
  string) happens before Go, as in the original.
- **Output**: every value a function does not assign or discard is output, not only what `return`
  names, and arrays unroll on the way out: no output reads as `$null`, one item as that item,
  `,@(x)` keeps the array. Port the value `$r = f ...` sees: `goany.Null()` for none, the item for
  one, an array for several. Text written to the information, warning and error streams is
  recorded as `stdout`, which a port cannot produce.
- **Null and parameters**: an untyped parameter is a `goany.Value`; an untyped, array,
  `[hashtable]` or `[object]` parameter is optional unless it is `Mandatory` or has a default
  other than `$null`. A left-out argument takes the original's default in the wrapper, so Go
  always gets a value.
- **Numbers**: `[int]`, `[long]` and `[byte]` are `int64` and `[double]` and `[decimal]` are
  `float64` in the port; a double is recorded with a fraction (`2.0`).
- **Collections**: `@{}` iterates in hash order (recorded with keys sorted); `[ordered]@{}` keeps
  insertion order, which a port keeps by building its `goany.Object` in order.

## Traps

- **Case-insensitive by default**: `-eq`, `-ne`, `-like`, `-match`, `-replace`, `-split`,
  `-contains`, `-in`, `switch` and `@{}` keys ignore case unless written `-ceq`, `-cmatch`,
  `switch -CaseSensitive`. Compare folded strings, write regexes with `(?i)`, and key maps by a
  folded string. .NET folds per character: `ToLowerInvariant` leaves `İ` alone and
  `OrdinalIgnoreCase` never folds `ı` or `ſ` to ASCII, so Go's `strings.ToLower` and
  `strings.EqualFold` fail those cases.
- **UTF-16**: `.Length`, `.Substring` and `$s[0]` count UTF-16 units; an emoji is two.
- **Implicit conversion**: the right operand converts to the left one's type (`'10' -eq 10` and
  `10 -eq '10.0'` are true, `'a' + 1` is `a1`); `/` on two integers gives a double (`5 / 2` is
  2.5); an `[int]` that overflows becomes a `[double]`; `[int]` casts round halves to even
  (`[int]2.5` is 2). Write each conversion out in Go.
- **Machine-dependent matching**: a case-insensitive `-replace '[a-z]'` matches `İ` on macOS but
  not under .NET's invariant globalization: record on the machine the code runs on, or reproduce
  with `DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1`.
- **`ConvertFrom-Json`** turns a string shaped like an ISO date into `[datetime]` unless called
  with `-DateKind String`: a port of code that reads JSON must do the same.
- **Clock and random** (`Get-Date`, `Get-Random`, `New-Guid`): `--pin-clock` does not cover
  PowerShell; pass the time and the seed in as parameters.

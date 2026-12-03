# powershell-dbatools: three dbatools helpers, ported to Go

The first PowerShell unit taken through go-anything's loop from start to finish. The originals are
three private functions of [dbatools](https://github.com/dataplat/dbatools) (MIT License, Copyright
(c) 2018 Chrissy LeMaire; `LICENSE-dbatools.txt`), copied unchanged from `private/functions/` of
its `development` branch (commit ff39602): `Convert-ByteToHexString`, `Convert-DbVersionToSqlVersion`
and `Convert-DbaTimelineStatusColor`. Each is a file of its own, as in dbatools, dot-sourced by its
callers.

They are small, but each has a PowerShell trap a port has to keep: `[byte[]]` refuses values
outside 0..255 while binding; `$null | ForEach-Object` runs once, so no argument gives `0x00` and
an empty array `0x`; a `switch` on a string against number cases compares strings (`0869` is not
869); and the status colours are matched without case, by .NET's invariant rules.

## What is here

| | |
| --- | --- |
| `functions/*.ps1` | The originals, unchanged |
| `cli.ps1` | A caller: dot-sources the files and prints one line per call read from standard input |
| `inputs.jsonl` | The calls given to `record --inputs` (20) |
| `go/dbatools-strings-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `check.sh` | Builds everything and runs every check |

## How it was made

```sh
go-anything analyze .
go-anything bridge . functions/ --name dbatools-strings-go --force
go-anything record go/dbatools-strings-go --inputs inputs.jsonl --count 40 --messages
# write port/port.go
go-anything build go/dbatools-strings-go && go-anything diff go/dbatools-strings-go
go-anything gate go/dbatools-strings-go
```

`bridge` needs `--force`: tree-sitter-powershell 0.26.6 (the grammar rust-anything 5.1.1 uses too)
reports a syntax error at the switch clause `"In Progress" { ... }` of
`Convert-DbaTimelineStatusColor.ps1`. The function itself is still read whole, and all three
functions are bridged.

## Result

`./check.sh` (PowerShell 7.7.0, Go 1.27.4, macOS): `diff` 166/166 with error messages compared,
`gate` passes every check (size 0.7x; held-out 83 fresh and 134 perturbed inputs match), and after
`enable` dot-sources the port's wrapper into each function file, `cli.ps1`, unchanged, prints the
same 20 lines from Go as from the original; `disable` gives the files back byte for byte.

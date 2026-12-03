# swift-argparse-strings: Swift string helpers ported to Go

The first Swift unit taken through go-anything's loop from start to finish. The original is
the string helpers of [apple/swift-argument-parser](https://github.com/apple/swift-argument-parser)
(`Sources/ArgumentParser/Utilities/StringExtensions.swift`, Apache License 2.0 with Runtime
Library Exception, copied unchanged with its license): text wrapping, camel case to snake case,
the Levenshtein distance, prefixing in the style a name is written in, and indenting lines.

## What is here

| | |
| --- | --- |
| `Sources/ArgumentParserStrings/StringExtensions.swift`, `LICENSE-swift-argument-parser.txt` | The library's file, unchanged |
| `Sources/ArgumentParserStrings/Functions.swift` | The unit: six free functions, each calling the helper of the same name (see below) |
| `Package.swift`, `caller/main.swift` | The package, and a caller of the six functions compiled both ways by `check.sh` |
| `gen_inputs.py`, `inputs.jsonl` | The inputs given to `record --inputs` |
| `go/argparse-strings-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `check.sh` | Builds everything and runs every check |

## The one thing that is not the library's

A go-anything unit is a file of top-level functions, and the library's helpers are methods of an
extension of `StringProtocol`. `Functions.swift` gives each helper a free-function entry point
that calls it and does nothing else, and that file is what `bridge` reads and what the wrapper
replaces. It also stops the program on an indent above a million spaces: without that, an input
like `indentingEachLine(text, by: 2147483647)` makes Swift allocate gigabytes and run for tens of
seconds, which `record` and `gate` cannot tell from a hang. So this is the library's code behind
free functions, not the library's own API, and the port is of the library's algorithms.

## How it was made

```sh
go-anything analyze .
go-anything bridge . Sources/ArgumentParserStrings/Functions.swift --name argparse-strings-go
python3 gen_inputs.py > inputs.jsonl
go-anything record go/argparse-strings-go --inputs inputs.jsonl --cases 30
# write go/argparse-strings-go/port/port.go
go-anything build go/argparse-strings-go
go-anything diff go/argparse-strings-go
go-anything gate go/argparse-strings-go
```

`record` ran the real library through `swiftc` on 759 inputs: the examples of its own
documentation, and the edges of each function. Swift stops the program on some of them (a
negative indent, `columns - wrappingIndent` not above zero, an overflow) and those are recorded as
traps, which the port reproduces with a `panic` marked `// INFALLIBLE:` with the reason.

## What the port had to carry

Swift counts, compares and splits a `String` by `Character`, an extended grapheme cluster, and
compares two Characters by canonical equivalence (`"é" == "e\u{301}"`). Go's standard library does
neither, so `port.go` cuts the text into clusters with `github.com/rivo/uniseg`, compares them
in NFC (`golang.org/x/text/unicode/norm`) and maps case with `golang.org/x/text/cases`, one
Character at a time, with no final-sigma rule.

Two things only `diff` could tell:

- `Character.isUppercase` is the Unicode `Uppercase` property of the character's first scalar,
  not "changes under lowercasing": `𝐀` (a mathematical capital with no lowercase mapping) is
  uppercase to Swift, so `convertedToSnakeCase` separates before it. The first port assumed the
  other reading and `diff` showed the one recorded case.
- The functions take their arguments as the library does, so a `separator` that is not one
  Character is the first one (or `_`) as `Functions.swift` says.

The port is over three times the size of the unit's own file plus 50 lines, since that file only
calls the 195-line library file the port replaces: the unit has a size decision with its reason
(`go/DECISIONS.md`).

## What `check.sh` shows

1. `diff`: every recorded case matches the original.
2. `gate`: every check passes (`gofmt`, `go vet`, `staticcheck` when installed, `go test`, the unsafe
   audit, size, the cheat guard, build, behavior, and the held-out inputs).
3. `caller/main.swift`, unchanged, compiled with the original's sources and again with the
   generated `swift/ArgparseStringsGo.swift` in place of `Functions.swift` (and without
   `StringExtensions.swift`), prints the same bytes.

Needs `swiftc` (Xcode or a Swift 5.9+ toolchain), Go 1.25 or newer, and network access the first
time, for `uniseg` and `x/text`.

## What it does not show

It is a small piece of a library, behind free functions. The library's other code (the argument
parser itself, its types) is not ported, and nothing here replaces the library in an app that
uses it; the wrapper replaces `Functions.swift`, which no caller of the real library imports.

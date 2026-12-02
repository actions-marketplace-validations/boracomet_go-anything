# ts-textkit: a TypeScript module ported to Go

The second unit taken through go-anything's loop from start to finish. The original is the
`ts-textkit` eval of rust-anything: `textkit.ts`, four small text functions, and `cli.ts`, a
driver that reads one JSON call per line and prints one JSON answer per line. The task: make
textkit's functions run in Go while `cli.ts` stays as it is and prints exactly what it printed
before, error messages included.

## What is here

| | |
| --- | --- |
| `textkit.ts`, `cli.ts`, `package.json`, `examples.jsonl` | The original, unchanged |
| `gen_inputs.mjs`, `inputs.jsonl` | The inputs given to `record --inputs` |
| `go/textkit-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `check.sh` | Builds everything, runs every check, then switches the unit on and off with `go-anything enable` and `disable` |

## How it was made

```sh
go-anything analyze .
go-anything bridge . textkit.ts
node gen_inputs.mjs > inputs.jsonl && cat examples.jsonl >> inputs.jsonl
go-anything record go/textkit-go --inputs inputs.jsonl --messages
# write go/textkit-go/port/port.go
go-anything build go/textkit-go
go-anything diff go/textkit-go
go-anything gate go/textkit-go
go-anything enable go/textkit-go    # when it all passes; `disable` takes it out again
```

The types in `textkit.ts` gave `bridge` what it needed: the stubs came out as
`Slugify(input string)`, `Truncate(input string, max float64)`,
`FormatBytes(bytes float64, decimals *float64)` and `ParseDuration(text string)`.

`record` generates inputs from those types, which covers strings and numbers but not a format:
on its own it recorded two successful calls of `parseDuration`. `gen_inputs.mjs` writes the
calls a caller would make and the edges of each function; that is 1,482 of the 2,379 recorded
cases. `record --messages` compares error messages as well as error classes, because `cli.ts`
prints them.

## What the port had to carry

Each of these is a place where the Go that looks like the TypeScript gives a different answer:

- `input.length` and `input.slice` count UTF-16 code units, so `truncate` can cut inside a
  surrogate pair; the port works on `[]uint16`.
- `\s` in the regular expression and `trimEnd` use JavaScript's whitespace, with U+FEFF and the
  Unicode spaces. Go's `\s` is ASCII only, so the port spells the class out.
- `${bytes}` writes a number as `String(x)` does: `1e+21`, `1e-7`, never a trailing `.0`.
- `toFixed` rounds an exact tie up (`1.5.toFixed(0)` is `"2"`, `2.5.toFixed(0)` is `"3"`), where
  `strconv.FormatFloat` rounds it to even. The port rounds with exact fractions.
- `normalize("NFKD")` and `toLowerCase()` come from `golang.org/x/text`.

## Switching it on

`go-anything enable go/textkit-go` adds one marked block at the top of `textkit.ts`. It loads the
Go module's `index.cjs` from a path relative to the file and rebinds the four ported functions, so
the import in `cli.ts` gets the Go port and nothing else changes. The block falls back to the
original when the module does not load (it also looks for the built library and for koffi, which
the wrapper would otherwise only miss at its first call),
`GO_ANYTHING_UNIT_TEXTKIT=original` (or `GO_ANYTHING_MODE=old`) sends the calls back to the
original for one run, and `go-anything disable go/textkit-go` removes exactly the lines `enable`
added. The committed `textkit.ts` is the disabled one. The block needs Node 22.3 or newer
(`process.getBuiltinModule`, and `import.meta.dirname` for an ES module).

`check.sh` does all of this after `gate` passes, with `cli.ts` unchanged:

1. `enable`, then `cli.ts` on the 1,236 calls it can read (see below) prints the same bytes as it
   did with the original, and `slugify` is the Go wrapper's function, not the one in `textkit.ts`;
2. with `GO_ANYTHING_UNIT_TEXTKIT=original` and with `GO_ANYTHING_MODE=old`, `slugify` is the
   original's again, and `cli.ts` prints the same bytes;
3. `gate` once more while the unit is on: `record`, `diff` and `gate` run the original with the
   unit's switch set to `original`, and the recording's fingerprint ignores the block, so an
   enabled unit is neither measured against its own port nor "changed since record";
4. `disable`, and `textkit.ts` must be byte for byte the file `check.sh` started from.

`check.sh` puts `go/audit.jsonl` back as it found it: `enable`, `disable` and `gate` each append
a line, and running a check should not change what is committed.

## Known limits

`cli.ts` reads JSON, which has no `NaN` or `Infinity`, so `check.sh` leaves those calls out of
the comparison through `cli.ts`; `diff` and `gate` do check them.

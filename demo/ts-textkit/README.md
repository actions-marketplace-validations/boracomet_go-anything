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
| `switched/textkit.mjs`, `run_switched.mjs` | `cli.ts` with its import of `./textkit.ts` answered by the Go port |
| `check.sh` | Builds everything and runs every check |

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

## Not done here

`go-anything enable`, which switches callers over by adding one removable block to the original
file, belongs to milestone M2. Until then `run_switched.mjs` redirects the import from outside
and the original file stays byte for byte as it was.

`cli.ts` reads JSON, which has no `NaN` or `Infinity`, so `check.sh` leaves those calls out of
the comparison through `cli.ts`; `diff` and `gate` do check them.

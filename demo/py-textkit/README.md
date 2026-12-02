# py-textkit: a Python module ported to Go

The first unit taken through go-anything's loop from start to finish. The original is the
`py-textkit` eval of rust-anything: `textkit.py`, four small text functions, and `cli.py`, a
driver that reads one JSON call per line and prints one JSON answer per line. The task: make
textkit's functions run in Go while `cli.py` stays as it is and prints exactly what it printed
before, error messages included.

## What is here

| | |
| --- | --- |
| `textkit.py`, `cli.py`, `examples.jsonl` | The original, unchanged |
| `gen_inputs.py`, `inputs.jsonl` | The inputs given to `record --inputs` |
| `exports.json` | The exports given to `bridge --exports` (see below) |
| `go/textkit-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `switched/textkit.py`, `run_switched.py` | `cli.py` with `import textkit` answered by the Go port |
| `check.sh` | Builds everything and runs every check |

## How it was made

```sh
go-anything analyze .
go-anything bridge . textkit.py --exports exports.json
python3 gen_inputs.py > inputs.jsonl && cat examples.jsonl >> inputs.jsonl
go-anything record go/textkit-go --inputs inputs.jsonl --messages
# write go/textkit-go/port/port.go
go-anything build go/textkit-go
go-anything diff go/textkit-go
go-anything gate go/textkit-go
```

Two things the tool could not decide by itself:

- **The inputs.** textkit has no type annotations, so `record` cannot know that `text` is a
  string: on its own it recorded one successful call of `title_case`. `gen_inputs.py` writes
  the calls a caller would make and the edges of each function. That is 2,099 of the 2,416
  recorded cases.
- **The parameter types.** The language plugin inferred `value: number` for `format_number`. A
  Go `float64` cannot tell `1234567` from `1234567.0`, and Python formats the two differently, so
  `exports.json` hands every parameter over as a JSON value and the port reads the type itself.

`record --messages` compares error messages as well as error classes, because `cli.py` prints
them.

## What the port had to carry

The original is 62 lines because Python's standard library does the work. Go's does not do the
same work, so `port.go` carries it: `str.split` and `strip` with Python's whitespace (which
includes U+001C to U+001F), `splitlines` with its eleven line boundaries, `isidentifier`,
`repr`, the full case mappings (`ß` becomes `SS`; `golang.org/x/text` provides these), integers
of any size, and `repr` of a float. It also answers wrong argument types with Python's own
errors, since the original does not check its arguments and callers see those errors.

`isidentifier` follows Unicode's tables, and the two sides do not carry the same version of
them: Python 3.14 has Unicode 16, Go 1.25 and 1.26 have 15.0, Go 1.27 has 17. The first run on
CI, with an older Go than the one the port was written with, found the one recorded case where
that matters (`a\u200c=1`, a zero width non-joiner inside a key, allowed in identifiers since
Unicode 15.1), and the port now spells that rule out. A key made of letters added to Unicode
after the toolchain's tables would still be judged differently.

That makes the port several times the size of the original, over the limit `gate` allows by
default, so the unit has a size decision with its reason.

## Not done here

`go-anything enable`, which switches callers over by adding one removable block to the original
file, belongs to milestone M2. Until then `switched/textkit.py` does the switch from outside and
the original file stays byte for byte as it was.

A dict argument whose only key is a wire marker (`{"$num": "NaN"}`) is read by the port as the
value the marker stands for, where the original sees a dict. rust-anything's wire has the same
property.

# py-colorsys: CPython's `colorsys` ported to Go

The six public conversion functions of `colorsys.py` (`rgb_to_yiq`, `yiq_to_rgb`, `rgb_to_hls`,
`hls_to_rgb`, `rgb_to_hsv`, `hsv_to_rgb`) taken through go-anything's loop. `cli.py` is a caller
that reads one JSON call per line and prints one JSON answer per line; it stays as it is and must
print exactly what it printed before, the error messages included.

NOTICE: `colorsys.py` is CPython 3.14's `Lib/colorsys.py`, © Python Software Foundation, under
the PSF License Version 2.0 (https://docs.python.org/3/license.html). It is unchanged.

## What is here

| | |
| --- | --- |
| `colorsys.py` | The original, unchanged |
| `cli.py` | A caller: one JSON call in, one JSON answer out |
| `gen_inputs.py`, `inputs.jsonl` | The inputs given to `record --inputs` |
| `exports.json` | The exports given to `bridge --exports` (see below) |
| `go/colorsys-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `go/DECISIONS.md`, `go/obligations-decisions.toml` | The size decision that lets the port carry Python's dynamic numbers |
| `check.sh` | Builds everything, runs every check, then switches the unit on and off with `go-anything enable` and `disable` |

## How it was made

```sh
go-anything analyze .
go-anything bridge . colorsys.py --exports exports.json
python3 gen_inputs.py > inputs.jsonl
go-anything record go/colorsys-go --inputs inputs.jsonl --messages
# write go/colorsys-go/port/port.go, then `refresh` for the signatures it reads
go-anything build go/colorsys-go
go-anything diff go/colorsys-go
go-anything gate go/colorsys-go
go-anything enable go/colorsys-go    # when it all passes; `disable` takes it out again
```

Two things the tool could not decide by itself:

- **The inputs.** `colorsys` has no type annotations, so `record` cannot tell that the arguments
  are numbers: on its own it recorded almost only `TypeError` traps. `gen_inputs.py` writes the
  calls a caller would make and the edges of each formula: floats inside and outside `[0, 1]`,
  ints, `0`, `1`, `-0.0`, `NaN` and both infinities as the wire markers of `docs/wire.md`, every
  branch of the six formulas, and the values that make them raise. That is 6,781 of the 8,048
  recorded cases.
- **The parameter types.** The language plugin typed five of the six functions' parameters as
  `number` and one (`hsv_to_rgb`'s `v`) as `unknown`. A Go `float64` cannot tell `7` from `7.0`,
  and Python's int-ness leaks into the results (`hsv_to_rgb(0, 0, 7)` is `(7, 7, 7)`), so
  `exports.json` hands every parameter over as a JSON value and the port reads the type itself.

`record --messages` compares error messages as well as error classes, because `cli.py` prints
them and the formulas raise on the edges of their domain.

## What the port had to carry

`colorsys.py` is 121 lines because Python's dynamic types do the work, not because the formulas
are long. `port.go` carries:

- **int and float as separate Python types.** An int stays an int through `+`, `-`, `*`, `%` and
  comes back out; `/` gives a float; the float constants in the formulas make most results
  floats. Comparisons between ints and floats are exact, and `bool` counts as an int.
- **Python's `max`/`min`**, which fold with `>` and `<`: NaN in the first position survives, and a
  wrong type raises where Python's comparison reaches it.
- **Python's `%` on floats**, the floored remainder whose sign follows the divisor, which is not
  Go's `math.Mod`.
- **Python's error texts**, including Python 3.14's unified `ZeroDivisionError: division by
  zero`, `unsupported operand type(s) for *`, `can't multiply sequence by non-int of type 'float'`
  and `can only concatenate list (not "float") to list`.
- **The tuple result**: a `{"$tuple": [...]}` marker, so the caller gets a tuple and the
  comparison sees the same shape as the recording.

That makes the port 946 lines (7.8x the original), over the limit `gate` allows by default, so the
unit has a size decision with its reason.

## Switching it on

`go-anything enable go/colorsys-go` adds one marked block to the end of `colorsys.py`. It loads
the Go module from a path relative to the file and rebinds the six ported functions, so
`import colorsys` in `cli.py` gets the Go port and nothing else changes. The block falls back to
the original when the module does not load, `GO_ANYTHING_UNIT_COLORSYS=original` (or
`GO_ANYTHING_MODE=old`) sends the calls back to the original for one run, and `go-anything
disable go/colorsys-go` removes exactly the lines `enable` added. The committed `colorsys.py` is
the disabled one.

`check.sh` does all of this after `gate` passes, with `cli.py` unchanged:

1. `enable`, then `cli.py` on the 6,781 calls of `inputs.jsonl` prints the same bytes as it did
   with the original, and `colorsys.rgb_to_yiq` is defined in the Go wrapper, not in
   `colorsys.py`;
2. with `GO_ANYTHING_UNIT_COLORSYS=original` and with `GO_ANYTHING_MODE=old`,
   `colorsys.rgb_to_yiq` is the original's again, and `cli.py` prints the same bytes;
3. `gate` once more while the unit is on: `record`, `diff` and `gate` run the original with the
   unit's switch set to `original`, and the recording's fingerprint ignores the block, so an
   enabled unit is neither measured against its own port nor "changed since record";
4. `disable`, and `colorsys.py` must be byte for byte the file `check.sh` started from.

`check.sh` puts `go/audit.jsonl` back as it found it: `enable`, `disable` and `gate` each append
a line, and running a check should not change what is committed.

## How it was checked

On 2026-12-03, on macOS (arm64) with Python 3.14.7:

- `diff` matched 8,048 of 8,048 recorded cases, error messages included.
- `gate` passed every check: `size` at 7.8x under ADR-001, coverage 103 of the original's 103
  lines, and fresh held-out inputs matched.
- `check.sh` exited 0: `cli.py`, unchanged, printed the same bytes for 6,781 calls from the
  original and from the Go port, and `disable` gave `colorsys.py` back byte for byte.

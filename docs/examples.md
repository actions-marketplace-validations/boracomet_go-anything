# Examples

The units that have been taken through go-anything's loop from start to finish. Back to the [README](../README.md).
Each one is a demo folder in this repository, with its own README, its original, its port and a `check.sh` that
runs every check. The two originals are the `py-textkit` and `ts-textkit` evals of rust-anything, which is the
project this one is a port of.

## py-textkit: a Python module ported to Go

[`demo/py-textkit`](../demo/py-textkit/README.md): `textkit.py`, four small text functions, and `cli.py`, a
driver that reads one JSON call per line. The port makes `textkit`'s functions run in Go while `cli.py`
stays unchanged and prints the same bytes, error messages included.

The commands, as its README gives them:

```sh
go-anything analyze .
go-anything bridge . textkit.py --exports exports.json
python3 gen_inputs.py > inputs.jsonl && cat examples.jsonl >> inputs.jsonl
go-anything record go/textkit-go --inputs inputs.jsonl --messages
# write go/textkit-go/port/port.go
go-anything build go/textkit-go
go-anything diff go/textkit-go
go-anything gate go/textkit-go
go-anything enable go/textkit-go    # when it all passes; `disable` takes it out again
```

`check.sh` ran all of them on 2026-12-03 on the machine in [STATUS](STATUS.md), and exited 0. The run
recorded 2,416 cases, and `diff` matched 2,416 of 2,416; `gate` passed every check, with the `size` check
allowed 7x by ADR-001 (the port is 6.6x the original's lines); `cli.py`, unchanged, printed the same bytes
for 2,099 calls from the original and from the port; and `disable` left `textkit.py` byte for byte as it
was. The same run's `gate` checks are in [how it works](how-it-works.md#what-gate-refuses-to-count).

Two things the tool could not decide by itself, and the demo's README explains:

- The inputs. `textkit.py` has no type annotations, so `record` on its own recorded one successful call of
  `title_case`. `gen_inputs.py` writes the calls a caller would make, and the demo's `--inputs` file holds
  the rest of the cases.
- The parameter types. The plugin inferred `value: number` for `format_number`, and a Go `float64` cannot
  tell an int from a float ([pitfalls](pitfalls.md#a-go-float64-cannot-tell-an-int-from-a-float)). The demo
  overrides the types with `exports.json`.

## ts-textkit: a TypeScript module ported to Go

[`demo/ts-textkit`](../demo/ts-textkit/README.md): `textkit.ts`, four small text functions, and `cli.ts`, a
driver with the same job. The commands are the same as above, with `bridge . textkit.ts` and
`node gen_inputs.mjs > inputs.jsonl`.

`check.sh` ran on 2026-12-03 and exited 0. `diff` matched 2,379 of 2,379 recorded cases, and `gate` passed
every check at 3.3x the original's lines, with no size decision needed. Its held-out check drew 91 fresh and
200 perturbed inputs in that run (the counts change with the seed). `cli.ts`, unchanged, printed the same bytes
for 1,236 calls. Its README lists what the port had to carry: UTF-16 offsets, JavaScript's whitespace, the
number format, `toFixed`'s rounding of ties, and Unicode case mapping.

`cli.ts` reads JSON, which has no `NaN` or `Infinity`, so `check.sh` leaves those calls out of the comparison
through `cli.ts`; `diff` and `gate` still check them.

## What the demos are not

They are small originals, so they show that the loop works on real code, not that it works on a large
program. They are not a benchmark: `bench` on the Python demo measured the Go port slower per call than the
original (on 2026-12-03, with `--min-ms 20`, about 33 times slower in the geometric mean). The cause is the
JSON crossing on each call, which costs more than these four small functions do. [STATUS](STATUS.md) records
the demos and the limits the runs found.

No other project has been ported with go-anything.

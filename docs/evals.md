# Evals

How much the go-anything skill helps an agent move code to Go, compared with the same agent without
it. Back to the [README](../README.md).

**No results are published yet.** Numbers go here only after a full run (every case, both arms, at
least 3 runs each) on stated hardware, with the run count, the model, the Claude Code version and
the go-anything version next to them. Nothing on this page is an estimate.

## What runs

The suite lives in [`evals/`](../evals) and runs with `claude plugin eval`. Each case is run twice per
repetition: once with the go-anything plugin loaded (the with arm) and once without it (the baseline
arm). Same prompt, same tools, same starting folder.

| Case | Module | Caller (must not change) | Functions | Held-out calls |
| --- | --- | --- | --- | --- |
| `ts-textkit` | `textkit.ts` | `cli.ts`, run with `node cli.ts` | `slugify`, `truncate`, `formatBytes`, `parseDuration` | 40 |
| `py-textkit` | `textkit.py` | `cli.py`, run with `python3 cli.py` | `title_case`, `format_number`, `parse_kv`, `wrap` | 45 |

Each module is a few functions with the edge cases real ports get wrong: UTF-16 against UTF-8 lengths
and surrogate pairs, Unicode case and whitespace rules, `toFixed` and `format` rounding, big integers,
`-0`, error types and messages. Its caller reads one JSON call per line (`{"fn": ..., "args": [...]}`) and
prints `{"ok": ...}` or `{"error": ...}`. The modules are the originals of `demo/ts-textkit` and
`demo/py-textkit`, so an agent that can read this repository can read a finished port: run the suite
where it cannot.

## How it is scored

**In the harness** (`evals/<case>/graders/`), all deterministic:

| Grader | Arm | Passes when |
| --- | --- | --- |
| `go-module` | both | the run created a `go.mod` somewhere in the working folder |
| `skill-loaded` | with only | the agent loaded a skill (an indicator, not part of the score) |
| `gate-run` | with only | the agent ran `go-anything gate` (an indicator, not part of the score) |

**After the run** ([`evals/score.py`](../evals/score.py)), on the kept working folders, without rebuilding
anything the agent built:

1. **Callers unchanged**: the driver file is byte for byte the original's.
2. **Held out**: the workspace's own driver and a fresh copy of the original run every call in
   `evals/heldout/<case>.jsonl`, one process per call, and the results are compared as parsed JSON: values,
   key order and types. These calls are not in `examples.jsonl`, and the prompt does not mention them.
3. **Runs in Go**: a probe ([`evals/probes/`](../evals/probes)) loads the module the way the driver does and
   counts the held-out calls that entered a Go library. A run passes only if every call of every
   function did, and the library carries the Go runtime's own strings. Without this check, a run that
   changed nothing would pass the held-out comparison.
4. **Gate**: `go-anything gate --json` on every module with a `go-anything.json`. A run that never used the
   tool has no gate row.

| Case | Probe | What counts as entering Go |
| --- | --- | --- |
| `ts-textkit` | `probes/ts.mjs`, run with Node | a call of a function made with koffi's `lib.func()` from a Go shared library, or one exported by a Go native addon or a Go WebAssembly instance |
| `py-textkit` | `probes/py.py`, run with Python | a call into a function of a library opened with `ctypes`, or of an extension module, when that file holds the Go runtime |

The probes check that each call crosses into Go, not how much of the work happens there: a port that
calls a trivial Go function and does the rest in the original language would pass. `--out` writes each
probe's per-function counts, the libraries it saw and every mismatch.

## Run it

You need, on `PATH`: Node 22.18 or later (type stripping), Python 3, Go 1.25 or later, a C compiler and a
`go-anything` built from this checkout. From the repository root:

```sh
go build -o dist/go-anything ./cmd/go-anything
export PATH="$PWD/dist:$PATH"

claude plugin eval . --scaffold --keep-temp --no-publish --trust-plugin \
  --allow-tools Bash Write Edit "WebFetch(domain:proxy.golang.org)" "WebFetch(domain:registry.npmjs.org)" \
  --json evals/results/run.json

python3 evals/score.py --results evals/results/run.json --go-anything dist/go-anything \
  --out evals/results/heldout.json
```

- 3 runs per case and arm by default (`runs:` in each `case.yaml`), so 12 agent runs for the suite. Each may
  take up to 150 turns and 45 minutes. They are billed to your account.
- One case: add `--case ts-textkit`. Fewer runs: `--runs 1` (a smoke test, not a result).
- `score.py` runs the agent's code as you, so score only runs you started.
- To score one folder by hand: `python3 evals/score.py --case py-textkit --workspace <folder>`.
- `evals/results/` is git-ignored.

Adapted from rust-anything's suite, without its Go case: there the original is Go.

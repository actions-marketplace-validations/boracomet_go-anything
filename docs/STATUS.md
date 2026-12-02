# Status

What works today, how it was checked, and what is not built yet. Back to the [README](../README.md).
This file changes whenever what works changes. A command is listed as working only after it has
been run on the code it is in.

## Milestones

| Milestone | What works at the end | State |
| --- | --- | --- |
| M0 | Skeleton, shared contracts, `jsonv`, `syntax`, the porting plan | done |
| M1 | The unit loop by hand for Python and TypeScript/JavaScript functions: `analyze`, `bridge`, `build`, `record`, `diff`, `gate`, `selftest`, `doctor`, `rules`, `log` | in progress |
| M2 | The rest of the unit loop: `refresh`, `fuzz`, `bench`, `shadow`, `enable`/`disable`, `report`, `map`, `clean`; classes and methods; batches | planned |
| M3 | One-command loop and coding agents: `profile`, `go`, `setup`, `mcp` | planned |
| M4 | Whole apps: `app record`, `front-door`, `wire`, `replay`, `lift`, `drift`, `obligations` | planned |
| M5 | More source languages, one at a time: Ruby, Java, C, PHP, C#, Kotlin, PowerShell, Swift, Rust | planned |
| M6 | Distribution: npm package, GitHub Action, release builds, `package`, evals | planned |

The full plan, with the reference modules each milestone ports, is in [PLAN.md](../PLAN.md).

## Works today

| Command or package | State |
| --- | --- |
| `doctor` | Works. The M1 subset: Go 1.25 or newer, gofmt, a working C compiler for cgo, python3, node, and staticcheck and govulncheck as optional. Exits non-zero only when a required check fails. |
| `rules <repo>` and `rules <repo> --add "<rule>"` | Works. Reads and appends `go/RULES.md`, with the file format of rust-anything's `rules.rs`. Two adds at once keep both rules on unix; the lock is not taken on Windows yet. |
| `internal/core`, `internal/jsonv` | Skeleton (M0). Contracts and the case format. Their tests run under `go test ./...`. |
| `internal/syntax` | Skeleton (M0). tree-sitter wrapper. Its tests run under `go test ./...`. |

Every other command is not built and not registered yet: running it gives the unknown-command error
from the command line. The commands that M1 adds are `analyze`, `bridge`, `build`, `record`, `diff`,
`gate`, `selftest` and `log`.

## How it was checked

On 2026-12-02, on macOS (arm64) with Go 1.27.4, on branch `claude/m1-docs-small-cmds-5a4e82`:

- `gofmt -l .` printed nothing.
- `go vet ./...` passed.
- `go test ./...` passed for every package, including the `rules` and `doctor` tests, which use a
  fake runner and a temporary folder and do not depend on the machine.
- `go run ./cmd/go-anything doctor` exited 0 on the machine. `govulncheck` was reported missing as
  an optional tool.
- With `PATH` set to `/usr/bin:/bin` only, the built binary's `doctor` exited 1 and named `go`,
  `gofmt` and `cgo` as missing, each with its fix.
- `go run ./cmd/go-anything rules <temp folder> --add "x"` created `go/RULES.md`, and listing the
  rules afterwards showed the rule.
- Every Go example in [pitfalls](pitfalls.md) was run with `go run` in a scratch folder, and the
  output shown is what it printed. The Python lines were run with Python 3.14.
- The Python and JavaScript claims in the workflow skill (floor division, rounding, NaN, case folding,
  `sort`, number printing) were run with `python3`, `node` and `go run`.

Not checked yet: the CI workflow in `.github/workflows/ci.yml` has been written but has not run on
GitHub. Nothing in this file has been checked on Linux.

## Not yet

These are the reference modules of M1 that go-anything has not ported yet, from
`PLAN.md`'s M1 row, and the commands they serve:

- `analyze`, `risks`, `walk`, `lang/python`, `ts/*`: the analyze area (`analyze`).
- `bridge`, `codegen`, `codegen_py`: the bridge area (`bridge`, `build`).
- `harness`, `harness_py`, `recording`, `mismatch`: the harness area (`record`, `diff`).
- `gate`, `selftest`: the gate area (`gate`, `selftest`).
- `audit`: the log of every switch and gate (`log`).
- `doctor` and `rules`: ported, see above. The reference's agent setup and MCP checks in `doctor`
  wait for M3.

Later milestones, not M1: classes and methods, `--from-tests`, `--pin-clock`, sandboxed recording,
batches, and the binary wire for structured values (the JSON wire comes first). Each is in
[PLAN.md](../PLAN.md#milestones) under the milestone that owns it.

The evals that check the first two ports end to end (`evals/py-textkit`, `evals/ts-textkit`) come
after the four M1 areas are merged. They do not exist yet.

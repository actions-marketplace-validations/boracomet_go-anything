---
name: go-anything
description: Port or migrate Python and TypeScript/JavaScript functions to Go with the go-anything CLI, one unit at a time - analyze the code, bridge one unit, record the original's behavior, write the Go port, build, diff and gate it. Use when asked to rewrite, port or migrate Python or TypeScript/JavaScript code to Go, to plan such a migration, or to check that a Go port behaves the same as the original. Covers the milestone M1 unit loop only; whole apps and the other source languages are not covered yet.
---

# Migration to Go with go-anything

go-anything gives you ground truth; you write the Go. Port one unit at a time, and call a unit done
only when `gate` passes. A recording of the original's behavior is the proof, not your tests.

**Check the status first.** Only some commands run today. Read `docs/STATUS.md` in the repository
before you rely on a command. A command that STATUS does not list as working is not built yet: say
so to the user, and do not write that it works or that a check passed unless you ran it in this
session.

Source languages covered by this skill: [Python](languages/python.md) and
[TypeScript/JavaScript](languages/typescript.md). Read the file for the unit's language before you
write its port: it lists how the constructs map to Go, and the traps that make a port's output
differ from the original's.

Tools: the `go-anything` CLI. If it is not installed, install it from a checkout of the repository
(`go build -o go-anything ./cmd/go-anything`) or, once a version is published, with
`go install github.com/boracomet/go-anything/cmd/go-anything@latest`. When a step fails because a
tool is missing, run `go-anything doctor`: it checks each one and prints the command that fixes it.

Do not use the commands planned for later milestones (`refresh`, `fuzz`, `bench`, `shadow`,
`enable`, `disable`, `report`, `map`, `clean`, `profile`, `go`, `setup`, `mcp`, `app ...`,
`obligations`, `package`). They are not part of this loop.

## 0. Rules first

Before you write any code, run `go-anything rules <repo>` and follow every rule it lists. They are
behavior the user already corrected. When the user corrects how the port behaves, add the correction
right away with `go-anything rules <repo> --add "<the rule, in one sentence>"`, so the next unit and
the next agent keep it.

## 1. Plan, then stop

```sh
go-anything analyze <repo>
```

- Present the units in the order `analyze` gives, with their risks at `file:line`.
- Call out what `analyze` keeps in the original, and why.
- **Wait for the user's approval of the plan and of the first unit.**

## 2. Bridge and record one unit

```sh
go-anything bridge <repo> <unit>    # writes <repo>/go/<unit>-go/; never overwrites
go-anything record <module>         # the original's behavior -> cases.jsonl
```

`record` runs the original on generated edge-case inputs and saves what each call returns or throws,
and what it prints, one case per line. Never edit `cases.jsonl`, `recorded-from.json` or
`known-diffs.jsonl` to make a check pass.

Write the port in `port/port.go` only. The other files in the module are generated. Put your own Go
tests in `port/port_test.go`.

Rules for the port:

- **Keep the original's behavior, bugs included.** A known bug is ported as it is. A fix is a
  separate change, made only after `gate` passes and the user says yes, with each changed case
  listed in `known-diffs.jsonl` with its reason.
- **Errors**: return an `error` whose text starts with the original's class, as in
  `fmt.Errorf("ValueError: ...")`. Do not drop an error (`_ =`, or a call whose error is never
  checked). Do not `panic` where the original returns an error. A `panic` is allowed only on a line
  marked `// INFALLIBLE: <why>`, for a state the original also treats as impossible.
- **The port is pure Go.** No `cgo`, no `unsafe`, no `//go:linkname`, no `plugin`, and no `os/exec`.
  A port that runs the original for each call passes every recorded case and is refused by `gate`.
- **Do not write recorded answers into the port.** Compute every result. A table of the recorded
  answers is refused.
- **Integers.** Python's `int` never overflows; a Go `int64` wraps silently. Either check the range
  and fail loudly, or use `math/big` where the value can grow. Record which one you chose with `rules`.
- **Maps.** Go iterates a `map` in random order. Where the original's output depends on key order
  (a Python `dict`, a JavaScript object), keep the order in a slice. Sort the keys where the original
  sorts them.
- **Strings** are bytes in Go. Count and index code points (or UTF-16 units for JavaScript), not
  bytes.
- **Floats** do not print like Python's or JavaScript's. Format them with a function that follows
  the source's rule, see the language file.

## 3. Build and diff

```sh
go-anything build <module>
go-anything diff <module>           # must be N/N
```

`diff` replays every recorded case against the port and names where each mismatch first differs
(the return value, the error class, an argument after the call, or the printed output). A mismatch
is a behavior difference: fix the port. Never fix the recording.

An intended difference needs the user's yes first. Then add one line per case to `known-diffs.jsonl`,
with `fn`, `args`, `actual` and `reason` copied from the `diff` output, so the case passes only with
exactly that result. `gate` fails again once the entry no longer differs; remove the line then.

## 4. Done means gate passes

```sh
go-anything gate <module>
```

`gate` runs every recorded case, and the checks that stop a port from passing without porting
anything: no recorded answers in the port, no spawned programs, no weakened tests, an unedited
recording, no loading of the original at run time, no dropped errors, no stubs left, held-out inputs
the recording does not hold, and the size limit of three times the original's lines plus 50. Read
the verdict of each check; do not loosen one to get a pass.

Then report to the user what changed (files, functions), the output of `gate`, `diff` counts, and any
behavior difference you know of that the recording does not reach. **Wait for the user's go-ahead
before the next unit.**

## Selftest

`go-anything selftest` checks the checking: it plants wrong ports in a scratch folder and requires
`diff` and `gate` to refuse each one. It is not part of a port. Run it when you change the checks,
not for every unit.

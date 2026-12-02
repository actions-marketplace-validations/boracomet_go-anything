# How it works

How go-anything checks a port, what its commands decide, and where its limits are. Back to the
[README](../README.md). The status of each command is in [STATUS](STATUS.md); the limits of the
checks, and what they cannot catch, are in [risks](risks.md).

Everything on this page describes what the commands are being built to do. Each one is marked
in progress until it runs and is checked, and [STATUS](STATUS.md) says which do.

## The loop

The original stays the source of truth. `record` runs it on generated edge cases and saves what
each call returns or throws, and what it prints. `diff` replays every case against the Go port.
Nothing ships until they all match and `gate` passes. Callers keep the original's API throughout.

| Step | Command | What it does | Status |
| --- | --- | --- | --- |
| 1. Plan | `go-anything analyze <repo>` | Units, port order, risks with `file:line`, and the bridge each unit needs | M1, in progress |
| 2. Bridge | `go-anything bridge <repo> <unit>` | A Go module with the bindings the original loads, and stubs to port in `port/port.go`. It never overwrites a module | M1, in progress |
| 3. Record | `go-anything record <module>` | Runs the original on generated edge cases (non-ASCII text, emoji, negative zero, NaN, integers where floats are expected, and so on) and saves `cases.jsonl` | M1, in progress |
| 4. Port | you, or your agent | Writes the function in `port/port.go`, the only file a person writes in a port module | by hand |
| 5. Build | `go-anything build <module>` | Builds the shared library (`-buildmode=c-shared`) and the wrapper the original loads | M1, in progress |
| 6. Diff | `go-anything diff <module>` | Replays the recorded cases against the Go port, called the way the original's callers call it. Lists each mismatch with where it first differs | M1, in progress |
| 7. Gate | `go-anything gate <module>` | The definition of done: the checks in the next sections, on top of every recorded case matching | M1, in progress |
| Check the checks | `go-anything selftest` | Plants wrong ports and tampered recordings in a scratch folder, and requires `diff` or `gate` to refuse each one and to pass a correct port | M1, in progress |
| Rules | `go-anything rules <repo> --add "<rule>"` | Keeps a behavior you corrected, so every later port and agent prompt includes it | M1, in progress |
| History | `go-anything log <repo>` | Every gate result, from `go/audit.jsonl` | M1, in progress |
| Check | `go-anything doctor` | Checks the toolchain and prints the command that fixes each problem | M1, in progress |

Later milestones add the rest of the loop: `refresh` after a signature changes, `fuzz` for inputs
the recording missed, `bench` to compare speed, `shadow` and `enable` to switch callers over, and
`app` commands for whole programs ([PLAN.md](../PLAN.md#milestones)).

## What a call is compared on

`record` and `diff` compare what a call gives back: its return value, or the class of the error it
raised. For a Python or TypeScript/JavaScript function (not a method) they also compare what it did
besides returning:

- **The arguments after the call.** `record` serialises each argument before the call and again
  after it, and keeps the second copy when it differs. `diff` does the same to the port and
  compares the two. This is done whether the call returned or raised, since a function can change
  an argument before it fails.
- **What it printed to standard output.** `print` and `sys.stdout.write` in Python, `console.log`
  and `process.stdout.write` in TypeScript/JavaScript. Standard error is not captured, so a function
  that writes there stays in the original, and `bridge` says why.

In the port, an argument the body changes in place becomes a pointer or slice the port writes into
(`xs *[]float64`), and anything the original prints goes to a `stdout *strings.Builder`. The
generated wrapper writes the changed arguments back into the caller's own lists and objects, prints
`stdout` where the original printed it, and then returns the result or raises the error.

A port that writes to the process's standard output directly, instead of to `stdout`, shows
`stdout` empty in the case and fails it.

## What `bridge` decides

`bridge` reads the unit through the source language's plugin and sorts its exports into what can
cross the bridge and what stays in the original. An export that stays is listed with its reason,
and the module re-exports the original for it, so callers still work.

- **Python.** `*args`, `**kwargs` and generators stay in Python. A parameter's type comes from its
  hint; without one, from its default. An exception raised by the port is named by its class, as
  `ValueError: message`, and the bindings raise that class in the caller.
- **TypeScript/JavaScript.** Functions that take or return functions, generators, iterators,
  RegExp, `instanceof` checks, and generics stay, unless the user fills them with data as JSON.
- **Types.** An optional value (`T | None`, `T | undefined`) becomes `*T`. A function that can fail
  returns `(T, error)`, where the error text is `Class: message`.
- **JSON cannot express everything.** `undefined`, NaN, the infinities, negative zero and lone
  surrogates cross as markers (`{"$undefined": true}`, `{"$num": "NaN"}`, `{"$utf16": [...]}`), which
  the generated wrapper translates. The wire is in [wire](wire.md).

## What `gate` refuses to count

A port can pass `diff` without porting anything: answer the recorded cases from a table, run the
original for each answer, delete the tests that fail, or edit `cases.jsonl` until it agrees. `gate`
checks for each of these, and refuses the port when it finds one.

- **Every recorded case matches.** An error must have the original's class. Its message text is not
  compared unless the unit was recorded that way.
- **No recorded answers in the port.** Long string literals and large numbers in the port's own
  files that equal a recorded argument or result, when the original's source does not spell them
  out, fail the check. A constant the original takes from a library is excused with a reason on its
  line.
- **No spawned programs.** The port's own files may not start another program (`os/exec`, a
  shell, `syscall.Exec`). A port that runs `python3` on the original for each call would pass every
  case, so `diff` cannot tell it apart from a port.
- **Tests are not weakened.** The count of tests, assertions and skipped tests is saved each time
  `gate` passes. Fewer tests, or more skipped ones, fail the next run.
- **The recording is the one that was made.** `record` saves the number of lines in `cases.jsonl`
  and their hash in `recorded-from.json`. An edited or removed recorded line fails, and so does a
  missing `recorded-from.json`.
- **The port does not load the original at run time.** It may not load a library, embed the
  original, read the recording, or include files from outside the module.
- **Differences are accepted by a person.** `known-diffs.jsonl` lists the differences someone
  accepted, with a reason. An entry that no longer differs fails until it is removed, and many
  entries at once need an explicit acceptance.
- **Errors are not dropped.** A dropped error (`_ =`, or a call whose error is never checked) fails
  the check. It is the Go counterpart of the check that refuses `unwrap` and `expect` in a Rust port.
  A `panic` stands in for an error only where the original cannot fail, and the line carries
  `// INFALLIBLE: <why>`.
- **Stubs are finished.** A function still holding the stub `panic("go-anything: not ported: ...")`
  fails.
- **Held-out inputs.** `diff` and `gate` replay the recorded cases, so a port that memorised or
  approximated them passes. After the other checks, `gate` runs inputs the recording does not hold,
  through the original and the port, and a difference fails it. The seed is printed, so the failing
  input can be replayed.
- **Size.** The port may be at most three times the original's lines plus 50, for imports and
  signatures. That limit stays until it has been measured on real ports; then it gets its own
  decision in [DECISIONS](../DECISIONS.md).

Each check prints its verdict on its own line, so a failing gate says which one failed and why.

## Port rules

`rules` keeps the behavior you corrected, in `go/RULES.md` next to the port. The file holds one
`- rule` bullet per rule; an exact duplicate is skipped. Before a unit is written, the rules are
read and every agent prompt includes them, so a correction made once reaches every later unit.

## Where the limits are

The checks compare behavior on the cases that were recorded, plus held-out inputs. They cannot see
what the recording does not reach, and some differences between Python, TypeScript and Go are
invisible to a comparison of values: integer wrap-around, map order, the bytes of a string. See
[pitfalls](pitfalls.md) for those, and [risks](risks.md) for the risks `analyze` reports per unit.

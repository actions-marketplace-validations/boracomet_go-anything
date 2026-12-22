# How it works

How go-anything checks a port, what its commands decide, and where its limits are. Back to the
[README](../README.md). What each command does today, and what was run to check it, is in
[STATUS](STATUS.md). The risks `analyze` reports are in [risks](risks.md).

Every command, flag and output on this page was run on the machine described in STATUS, or is
read from `--help` and marked as such. Anything go-anything does not have yet is listed at the end,
under "Not built yet".

## How it works

The original stays the source of truth: `record` runs it on generated edge cases and saves what each
call returns or throws, and what it prints. `diff` replays every case against the Go port. Nothing
ships until they all match and `gate` passes. Callers keep the original's API throughout.

```
analyze ──> bridge ──> record ──> port/port.go ──> build ──> diff ──> shadow ──> gate
 what to     the Go      what the     you or your     the shared   every recorded   a drop-in      done means
 port first  module      original     agent writes    library      case matches     that runs      this passes
                                                      it                            both sides
```

The steps before `gate` are the loop each unit goes through, one unit at a time. Speed (`profile`,
`bench`), switching callers over (`enable`, `disable`) and the reports (`report`, `map`, `log`) come
after a port passes. Whole programs (`app record`/`replay`, the front door, `wire`, `drift`,
`obligations`) are in [whole apps](whole-apps.md), and the one-command loop is `go`.

## The loop

Every command of the loop, with the flags it takes (from its `--help`). `[module]` is a port module
folder such as `go/textkit-go`; `<repo>` is the original's repository.

| Step | Command | What it does |
| --- | --- | --- |
| Where to look | `go-anything projects <folder>... [--depth N] [--json]` | Lists the projects in the folders given, three levels deep (`--depth`), without running or changing anything. A project is a folder with `.git` or a project file such as `package.json`; nothing inside it is listed apart, links are not followed, and a home folder is never one project. Each row has the language, the unit counts of `analyze` (every unit, demos included, code in `vendor` and `node_modules` left out), the best first port that has no port module yet, up to 10 commands found in its files and the next step. At most 20,000 folders are looked in and 200 projects analyzed, none with more than 20,000 files; what a limit leaves out is named, and `complete` is false in the JSON. |
| 1. Plan | `go-anything analyze [root] [--lang python\|ts] [--json] [-o FILE]` | Maps the repository and writes a ranked, ordered migration plan: units, waves, readiness, the risks with `file:line`, and what to port first. `--lang` is one of `python` or `ts`; it is detected when left out. |
| 2. Bridge | `go-anything bridge <repo> <unit> [--lang python\|ts] [--name NAME] [--out DIR] [--exports FILE] [--keep NAME[: reason]] [--force]` | Writes `<repo>/go/<unit>-go/`: `go.mod`, `go-anything.json`, `port/port.go` with one typed stub per export, the generated `main.go` and `wire.go`, and the wrapper the original loads. It never overwrites a module; `--force` rewrites the generated files and keeps `port/port.go`. `--exports` reads the exports from a JSON file instead of the language plugin; `--keep` keeps an export in the original, with a reason. |
| 3. Record | `go-anything record [module] [-- <test command>] [--cases N] [--inputs FILE] [--from-tests] [--pin-clock] [--no-pin-clock] [--sandbox] [--messages] [--no-messages] [--float-tolerance X] [--allow-large-tolerance] [--ignore-key-order] [--no-ignore-key-order] [--allow-dropped N] [--node-arg ARG] [--explore-states N] [--explore-depth N]` | Runs the original on generated edge cases and on `--inputs`, and writes `cases.jsonl` (what each call returned or threw, its arguments after the call when they changed, and what it printed), `recorded-from.json` and the comparison settings in `go-anything.json`. `--from-tests -- <command>` also records the calls the original's own tests make; `--pin-clock` fixes the clock and random numbers; `--sandbox` runs the original without network. A TS/JS or Python class is explored: every method is called in every state the class reaches, and each transition is recorded followed by the calls that tell the state it reaches from every other state ([Every state of a class](#every-state-of-a-class)). |
| 3. Explore | `go-anything explore [module] [--class NAME] [--states N] [--depth N] [--dot FILE] [--json] [--node-arg ARG] [--sandbox]` | Lists every state a TS/JS or Python class of the unit reaches, each by its shortest call sequence with its fields, the transitions and new states each method has, the states where every call throws and the pairs of states no call tells apart; `--dot` writes the state graph for Graphviz to a new file, `--json` all of it. Changes nothing: `record` records the same exploration. |
| 4. Port | you, or your agent | Writes the functions in `port/port.go`, the only file a person writes in a port module. |
| Build | `go-anything build [module]` | Builds the C shared library (`go build -buildmode=c-shared`) into `build/`. |
| Refresh | `go-anything refresh [module]` | After a signature in `port/port.go` changed: regenerates `main.go`, `wire.go`, `goany/` and the wrapper, and updates `go-anything.json`. `port/port.go` is never written. |
| 5. Diff | `go-anything diff [module] [--json] [--redact] [--float-tolerance X] [--allow-large-tolerance] [--ignore-key-order] [--no-ignore-key-order] [--node-arg ARG]` | Replays every recorded case against the built port, called the way the original's callers call it. Lists each mismatch with where it first differs. Exits 1 when a case differs. `--redact` prints shapes and hashes instead of values. |
| Bench | `go-anything bench [module] [--min-ms N] [--json] [--node-arg ARG]` | Times the recorded cases on the original and on the port, crossing included. `--min-ms` is the time measured per function and side (200 by default). A function whose cases do not all match is timed but left out of the verdict. |
| Fuzz | `go-anything fuzz [module] [--cases N] [--seed N] [--time S] [--keep[=mismatches\|all]] [--generator CMD] [--explore-states N] [--explore-depth N] [--json]` | Runs inputs the recording does not hold, from a new seed, through both sides; each class's states are explored again with values drawn from the round's seed. `--keep` appends the mismatching cases to `cases.jsonl`. Exits 1 when a fresh case differs. |
| Shadow | `go-anything shadow <module> [--out FILE] [--json]` | Writes a drop-in module with the original's names. It returns the original's result and compares the port with it. Without `--out` it writes `<module>/shadow/`. |
| 6. Gate | `go-anything gate [module] [--held-out-cases N] [--held-out-seed N] [--accept-known-diffs N] [--accept-dropped N] [--accept-smaller-recording] [--accept-missing-baseline REASON] [--base REF [--accept-trust-changes SHA256]] [--build COMMAND] [--json] [--json-events] [--node-arg ARG]` | Runs every check a port must pass before it ships, listed in the next section. Exits 0 when all pass and 1 when one fails. |
| Selftest | `go-anything selftest [--lang python\|ts] [--only ID] [--keep] [--strict] [--json]` | Plants wrong ports and tampers with a recording in a scratch folder, and requires `diff` or `gate` to refuse each one and to pass a correct port ([Does the checking work?](#does-the-checking-work)). |
| Enable | `go-anything enable <module> [--only FUNC ...] [--partial] [--force] [--json]` | Puts one marked block in each original source file of the unit, so every caller gets the Go port. Refuses while a recorded case differs; `--partial` switches on the functions whose cases all match, `--only` the named ones, and `--force` goes past a failing check and says so in the output and the audit log. |
| Disable | `go-anything disable <module> [--json]` | Removes the block `enable` put in, so the original's files are byte for byte what they were. |
| Report | `go-anything report [module] [-o DIR] [--json]` | Writes `report/REPORT.md`, `report/card.svg` and `report/report.json`: the recorded cases matched, the speedup from `bench`, whether the unit is switched on, and the machine. A speed that `bench` did not measure is reported as not measured. |
| Map | `go-anything map [repo] [--write] [--check] [--modules DIR] [--json]` | Every unit of the original, its port module, its cases and last diff, its last switch, and which recordings the original has changed past. `--write` writes `go/PORT_MAP.md`; `--check` exits 1 when a recording cannot be trusted or the original changed since a port was recorded. |
| Log | `go-anything log [repo] [--json]` | Prints `go/audit.jsonl`: every `gate`, `enable` and `disable`, with the time in UTC, the command, the module and the commit. |
| Rules | `go-anything rules [repo] [--add "<rule>"] [--json]` | Shows the port rules, or adds one. See [Port rules](#port-rules). |
| Clean | `go-anything clean [repo] [--dry-run] [--force] [--go-cache] [--json]` | Removes what port modules build (`build/`, the `node_modules` a TS/JS wrapper installed, and the scratch state in `.go-anything/`). Never removes gate's baseline (`.go-anything/tests.json`) or its last verdict. See [One build cache](#one-build-cache). |
| Profile | `go-anything profile <root> -- <workload> [--lang python\|ts] [--json]` | Runs the workload under the language's own profiler (cProfile for Python, the CPU profiler for node) and says which functions are hot, which loops to batch, and what to port. |
| Setup | `go-anything setup [--agent NAME] [--dry-run] [--remove] [--no-backup] [--json]` | Registers the MCP server and the workflow skill with your coding agents. See [Install](install.md#agents). |
| MCP | `go-anything mcp` | Serves every step above as an MCP tool over stdio. A result too large to read is delivered as a summary, and the `result` tool reads the rest: see [the result budget](result-budget.md). |
| Doctor | `go-anything doctor [--json]` | Checks the toolchain and prints the fix for each missing item. See [Install](install.md#what-the-machine-needs). |

## Fuzz with your own inputs

The built-in generator does not know a function's real input domain: dates in many formats, a wire
format, a config file. `fuzz --generator <command>` runs your command once per round, with
`GO_ANYTHING_SEED` (the round's seed) and `GO_ANYTHING_CASES` (`--cases`) set. It reads what the
command prints as `record --inputs` reads a file: one `{"fn": .., "args": [..]}` line per call, with
`"kwargs"` for a Python keyword argument. Cases already in the recording are left out, and the rest
are diffed and kept (`--keep`) as the built-in generator's are. A non-zero exit, or a line that is not
a valid input, fails the run.

This generator for `title_case` in `demo/py-textkit` was run with `fuzz`, and it printed `5/5 fresh
cases match (1 round)`:

```python
# gen_titles.py
import json
import os

seed = int(os.environ["GO_ANYTHING_SEED"])
count = int(os.environ["GO_ANYTHING_CASES"])
words = ["alpha", "beta", "gamma", "delta", "épsilon", "zeta"]
for i in range(count):
    a = words[(seed + i) % len(words)]
    b = words[(seed * 3 + i * 5) % len(words)]
    print(json.dumps({"fn": "title_case", "args": [a + " " + b + " " + str(seed + i)]}))
```

```sh
go-anything fuzz go/textkit-go --generator "python3 gen_titles.py" --seed 42 --cases 5
```

## Every state of a class

A class is a state machine: what a method answers depends on the calls before it, and a port can
answer each call right while keeping the wrong state. Random call sequences reach few of its
states. So `record` explores each class of a TS/JS or Python unit the way a model checker explores
a spec, with the original class as the spec. The idea is rust-anything's (#1228), which took it from
[everystate](https://github.com/mattzcarey/everystate), a TLA+ model checker in Rust: a
breadth-first search over every reachable state, a fingerprint per state, the shortest trace to
each, coverage per action, a DOT graph, and bounds. It runs on the recording drivers
(`internal/explore`, with no dependency).

- **Start and steps.** Each constructor argument list starts the search (the `class` lines of
  `--inputs` first, eight at most, then small generated ones until there are three). Every method
  is a step, called on small shared arguments so that calls meet again: `"a"`, `"b"`, `"c"`; `0`,
  `1`, `2` (`0.0`, `1.0`, `2.0` for a `number`); `false` and `true`; every literal of a union, four
  at most; `[]` and a one-item list; an optional argument also left out. Generated argument lists
  fill a method up to six, after its `--inputs` ones (eight at most); lists set in `explore.json`
  are used as they are.
- **A state** is the instance's own fields after the calls plus what every call answers from
  there. JS: its own enumerable properties, Maps and Sets in their order, not `#private` fields,
  an accessor as `{"$accessor": true}` without running its getter. Python: the instance's
  `__dict__` and its `__slots__`, a private slot by its mangled name, read without calling the
  class's `__getattribute__`. Numbers are compared by value and object keys kept in their order.
  A class whose fields cannot be read is told apart by the answers alone. Fields under `ignore`
  are left out, and fields over 20,000 characters of JSON are compared by their SHA-256. A
  constructor that throws is one state.
- **Breadth first**: every call from every state found, so each state is reached by its shortest
  call sequence, and a call that ends in a state already seen is a transition to it, not followed
  further.
- **Bounds**: `--explore-states` (100 states a class; 0 turns exploration off), `--explore-depth`
  (8 calls) and 30,000 runs of the original. The line `record` prints names a bound that stopped
  the search; transitions past it reach a state nobody looked at and are not checked.
- **What is recorded**: every transition, followed by the calls that tell the state it reaches from
  every other state found. For each pair of states the shortest such call sequence is found breadth
  first over pairs, and each state gets a few that between them tell it from all the others (the
  W-method of testing state machines). A run that is the start of another is left out. Calls tell
  two states apart only as `diff` compares answers: an error by its class (and its message under
  `record --messages`), object keys in their order unless key order is ignored, floats within
  `--float-tolerance` as equal. At most 10,000 scenarios a class, transitions included, and no
  checking calls above 2,000 states.
- **What is reported**: `record` prints a line per class, `recorded-from.json` keeps it as
  `explored`, and `gate` and the `report` card repeat it as a note (or say the class was recorded
  without it). The line also counts the pairs of states no call tells apart and the scenarios the
  recording does not hold (left out or timed out). `explore` prints the states, the coverage per
  method and those pairs. A state that holds the value of a secret-looking environment variable
  stops `explore` before it prints or writes anything.
- **Fresh values in `fuzz` and `gate`**: every `fuzz` round and `gate`'s held-out check explore each
  class again with argument values drawn from their seed: three strings out of twelve (`""`, `" "`,
  `"A"`, `"ab"` and `"é"` among them), three integers out of `-1` to `7`, three numbers out of
  `-1.0` to `4.0`. Literals, `explore.json` arguments and the bounds stay as they are
  (`fuzz --explore-states` and `--explore-depth` set its bounds; `gate` uses the defaults). Runs
  the recording already holds are left out, and the rest go through the original and the port.

On rust-anything's 27-line LRU cache (capacity 0, 1 or 2; keys `a`, `b`, `c`), in TypeScript and in
Python, the search finds 37 states and 370 transitions, all checked by 1,143 scenarios; with
`--cases 5` the recording has 1,163 cases. A port whose `get` does not mark the key as recently
used passes `diff` on a recording made with `--explore-states 0` (20 random scenarios), and fails
22 of the 1,163 cases recorded with exploration (`internal/harness/explore_e2e_test.go`; the
counts are the same as rust-anything's).

`explore.json` in the port module sets what the defaults cannot reach, per class:

```json
{ "Lru": { "ctor": [[2]], "calls": { "get": [["a"], ["b"]], "set": [["a", 1], ["c", 3]] },
           "ignore": ["hits"], "states": 200, "depth": 6 } }
```

`ctor` and `calls` replace the generated argument lists, `ignore` leaves fields out of a state, and
`states` and `depth` replace the bounds. A class or method the unit does not have, an unknown key,
or `"states": 0` is an error.

```sh
go-anything explore <module>                    # each state by its shortest call sequence, with its fields
go-anything explore <module> --dot states.dot   # the state graph for Graphviz, to a new file
```

## What a call is compared on

`record` and `diff` compare what a call gives back: its return value, or the class of the error it
raised. For a Python or TypeScript/JavaScript function (not a method) they also compare what it did
besides returning:

- **The arguments after the call.** `record` serialises each argument before the call and again
  after it, and keeps the second copy when it differs. `diff` does the same to the port and compares
  the two. This is done whether the call returned or raised, since a function can change an argument
  before it fails.
- **What it printed to standard output.** `print` and `sys.stdout.write` in Python, `console.log` and
  `process.stdout.write` in TypeScript/JavaScript. Standard error is not captured, so a function that
  writes there stays in the original, and `bridge` says why.

In the port, an argument the body changes in place becomes a pointer or slice the port writes into
(`func TNone(a string, stdout *strings.Builder) error` for a function that prints; a list the function
changes is a slice). The generated wrapper writes the changed arguments back into the caller's own
lists and objects, prints `stdout` where the original printed it, and then returns the result or
raises the error.

A port that writes to the process's standard output directly, instead of to `stdout`, shows `stdout`
empty in the case and fails it.

Error messages are compared only when the unit was recorded with `record --messages` (the demos do
this, because their drivers print the messages). Without it, `diff` and `gate` compare error classes
only.

## Switch a port on and off

Every way to switch, in one place:

| What | On | Off |
| --- | --- | --- |
| A Python or TS/JS unit, in place | `go-anything enable <module>`: one marked block in each original file rebinds the ported functions to the Go module, so every caller gets Go and no import changes. It refuses while a recorded case differs (`--force` goes past that check). | `go-anything disable <module>`: removes exactly the lines `enable` added, so the files are byte for byte what they were. |
| That unit, for one run | (on, once enabled) | `GO_ANYTHING_UNIT_<NAME>=original`, where `<NAME>` is the module name without `-go`, in upper case (`GO_ANYTHING_UNIT_TEXTKIT` for `textkit-go`), or `GO_ANYTHING_MODE=old` for every unit |
| A shadow module | Import it where the app imported the original. `GO_ANYTHING_MODE=new` runs only Go. | `GO_ANYTHING_MODE=old` runs only the original. The default, `shadow`, returns the original's result and compares Go. |

The `enable` block names the module by a path relative to the source file, so it holds no path of your
machine, and it falls back to the original when the module does not load (with `GO_ANYTHING_MODE=new`
that is an error instead). `record`, `diff`, `bench` and `fuzz` set the unit's switch to `original` for
the original's side, so an enabled unit is still measured against the original.

Every switch is logged. `enable`, `disable` and every `gate`, passed or failed, append a line to
`go/audit.jsonl`: the time in UTC, the command, the unit and module, the functions switched, and the
go-anything version and the repository's commit. An `enable --force` is marked `"forced": true`. The
file is only appended to, holds no user name, email or absolute path, and is meant to be committed
with the port. `go-anything log <repo>` prints it, and `map` shows each port's last switch.

## One build cache

Go keeps one build cache (`GOCACHE`) for every module on the machine, keyed by what each compile
reads, so a port module's dependencies compile once without anything of go-anything's own. A port's
shared library is written into its own module's `build/` folder, so two modules cannot overwrite each
other's. `go-anything clean` therefore removes what a port module builds and its scratch state, and
`--dry-run` prints what would go and its size. `--go-cache --force` also runs `go clean -cache`, which
empties the cache every Go project on the machine shares, so it needs `--force`. The reasoning is in
[DECISIONS](../DECISIONS.md) (entry 8).

## What `bridge` decides

`bridge` reads the unit through the source language's plugin and sorts its exports into what can cross
the bridge and what stays in the original. An export that stays is listed with its reason and
its place, and the module re-exports the original for it, so callers still work. A Python file and a
TypeScript file with one export of each kind printed these:

```text
Stays in the original: t_rest (takes `*args`) at t.py:5
Stays in the original: t_kwargs (takes `**kwargs`) at t.py:9
Stays in the original: Counter (class: public attribute `n`) at t.py:13
```

```text
Stays in the original: tFn (takes or returns a function) at t.ts:4
Stays in the original: tRegex (takes or returns a RegExp) at t.ts:5
Stays in the original: tGen (generator: returns a lazy iterator) at t.ts:6
Stays in the original: cached (made by calling `memo` when the module loads, so it may be a function) at t.ts:7
Stays in the original: api (an object that can hold functions) at t.ts:8
Note: Constants are not ported: `LIMIT`. Read them from the original.
```

The rules, as they show in those lines:

- **Python**: `*args`, `**kwargs` and generators stay in Python. A class stays when one of its methods sets a
  public attribute, takes a keyword-only parameter or returns an instance of a class of the file;
  a class whose state is private and whose members are methods crosses, as a constructor and methods
  in Go (`NewDoubler` and `(*Doubler).Apply` in the fixture that was checked).
- **TypeScript and JavaScript**: functions that take or return functions, RegExp and generators stay.
  A JavaScript function that calls a parameter stays as well.
  So does a CommonJS function that uses `this`, the object it is called on.
- **CommonJS** exports are read in every form: `exports.f = ..`, `module.exports.f = ..`,
  `module.exports = { f, g(s) {..} }` and `module.exports = f`. The last is one function, and so is the
  generated module: its port is `Default`. `enable` switches a function by the name it has inside the
  file, so one given straight to its export (`exports.f = (s) => ..`) is refused, with the way out;
  the `shadow` module carries it.
- **Types** come from the language's annotations and hints. The mapping, row by row, is in
  [types](types.md).
- **Exports you want to keep**: `bridge --keep "<name>: <reason>"` keeps an export in the original.
- **Exports from elsewhere**: `bridge --exports FILE` reads the unit's exports from a JSON file
  (`{"files", "exports", "classes", "kept"}`) instead of the language plugin. `demo/py-textkit` uses it
  to fix a parameter type the plugin inferred.

Units and their folders: `analyze` lists units, and `bridge` takes a unit id from it. A source file
inside a unit can be bridged on its own.

## What `analyze` looks at

`analyze` maps the repository's packages and source files, and writes the plan the loop starts from.
What the plan shows, from the run on `demo/ts-textkit` and the Python fixture:

- **Units.** One line per unit: its lines, its tests, its readiness, the bridge it needs and its main
  risks, with the risks listed as `title xN` at their `file:line`.
- **Groups.** Ready, caution, blocked, and units to keep in the source language, each with its reason.
- **Start here.** The first units to port, in order.
- **Order by package.** The units grouped by package and wave, so a unit is ported after the units it
  imports.
- **Risk guide.** A short text for each risk the plan found. Its severities and what each one means are
  in [risks](risks.md), which is also where the scoring is described.

`analyze --json` writes the same report as a `go-anything/analyze@1` document, for tools and agents.
`--lang` picks the source language when the detection is not what you want.

## What gate refuses to count

A port can pass `diff` without porting anything: answer the recorded cases from a table, run the
original for each answer, delete the tests that fail, or edit `cases.jsonl` until it agrees. `gate`
runs these checks, and refuses the port when one fails. On `demo/py-textkit`, `gate` printed these
checks, in this order, and passed them all (run on 2026-12-03 on the machine in STATUS):

```text
pass  gofmt       formatted
pass  go vet      no findings
pass  staticcheck no findings
pass  go test     passed
pass  go.sum      go.sum matches go.mod
pass  unsafe      no unsafe code, cgo, linkname, plugin or reflect pointer tricks
pass  ported      nothing in port/ is `panic("go-anything: not ported")` or a function that only panics
pass  size        408 lines of Go for 62 lines of Python (6.6x); allowed up to 7x by ADR-001
pass  literals    no recorded values written into the port
pass  runtime     no program started, no library loaded, no file embedded from the recording, nothing looked up outside the module
pass  spawns      the port starts no other program
pass  tests       0 tests, 0 assertions; saved as the baseline once gate passes
pass  error cases each of the 3 functions that fail in the original has a recorded failing case
pass  panics      no panic and no dropped error where the original returns an error
pass  build       built go-anything port module textkit-go
pass  recording   2416 cases recorded, unchanged since `record` wrote it, from an original that has not changed; record generated 2416 and dropped 0
pass  coverage    the recorded cases ran 59 of the original's 59 lines (100%)
pass  api         exports TitleCase, FormatNumber, ParseKv, Wrap
pass  behavior    2416/2416 recorded cases match
pass  held-out    41 fresh and 0 perturbed inputs match the original (seed 1796253025855824000, 0.2s)
Gate passed.
```

What each check refuses, in short:

- **gofmt, go vet, staticcheck, go test**: the port has to be formatted, vetted and pass its own tests.
  A missing `go.sum` and govulncheck findings only warn.
- **unsafe**: no `unsafe`, cgo, `//go:linkname`, `plugin` or reflect pointer tricks in the port.
- **ported**: no function still holding the stub `panic("go-anything: not ported")`.
- **size**: the port may be at most three times the original's lines plus 50, unless a size decision
  allows more ([A larger port by decision](#a-larger-port-by-decision)).
- **literals**: no long string or large number that the recording holds is written into the port's own
  files, unless the original's source spells it out too.
- **runtime**: the port starts no program, loads no library, embeds no file of the recording, and
  reads nothing outside its module.
- **spawns**: the port's own files start no other program (`os/exec`, a shell, `syscall.Exec`).
- **tests**: the count of tests and assertions is saved when `gate` passes; fewer, or more skipped,
  fail the next run.
- **tests baseline**: that count is in `.go-anything/tests.json`, which is not committed. Where the last
  gate had the file and it is gone now, the gate fails until it is restored or
  `--accept-missing-baseline "<reason>"` accepts the loss, with the reason in the audit log. A fresh
  clone has no last gate either, so there it is only a note.
- **trust changes**, with `--base REF`: see
  [Changes to what the gate checks](#changes-to-what-the-gate-checks).
- **error cases**: each function that fails in the original has a recorded failing case; the constructor
  and the methods of a class count as functions. An error path that no recorded call reached is a
  warning with its file and line, a line to complete for `record --inputs`, and the command that waives
  it. For TypeScript, JavaScript and Python; a path whose message the check cannot read is counted as
  not known.
- **side effects**: each direct call of the original's exports that changes a file, uses the network or
  starts a program is a warning with its file and line, because `behavior` compares results and
  output only. It reads the unit's own file, and follows a method called on a new object and a class
  or function exported under another name. A call inside a dependency or behind a variable is not
  seen. It reads TypeScript, JavaScript and Python; for the other languages the line says that
  nothing looked.
- **function results**: a recorded result that is itself a function fails, since nothing compares it. One
  that holds a function inside an object or an array is a warning.
- **instance results** (Python): a recorded result that is or holds an instance of a class fails: callers
  of the port get plain data instead, a `dict` or, for a named tuple, a plain tuple. `record` names the
  functions and classes. The way out is `bridge --force --keep <function>`. For a unit that is already on
  it is a warning. `enable` asks the same of the functions it is about to switch on: it refuses them
  without `--force`, and `--partial` leaves them in the original.
- **panics**: the port does not `panic` where the original returns an error, and does not drop an error
  (the check type-checks the port to tell a dropped error from a comma-ok form).
- **build**: the module builds.
- **recording**: `cases.jsonl` is the one `record` wrote, from an original that has not changed. A
  recorded line that was edited or removed fails, and so does a missing `recorded-from.json`.
- **coverage**: every export has a recorded case, and the recorded cases run the original's lines. It is
  measured by running the original under a coverage tool.
- **api**: the port exports the functions the original exports.
- **behavior**: every recorded case matches.
- **canary**: after `behavior` passes, up to 8 recorded calls per function (200 in all) are replayed with a
  changed expected answer. A port that matches a changed answer returns what the replay expects
  instead of computing it, and fails. The changed recording stands in the place of `cases.jsonl`
  while the port runs, and the original comes back also when the run is interrupted; after a kill, the
  next command that reads the recording puts it back. Only a plain string, number or boolean is
  changed, so a function that returns only lists, objects or errors is left out and counted.
- **held-out**: after `behavior` passes, `gate` runs inputs the recording does not hold, through the
  original and the port, and a difference fails it. Each TS/JS or Python class is explored again
  with values drawn from the seed, and the runs the recording does not hold are counted as
  `explored`. The seed is printed, so a failing run can be replayed with `--held-out-seed`.
  `--held-out-cases 0` turns the check off.
- **accepted diffs**: the entries of `known-diffs.jsonl` are the differences a person accepted. Their
  count must be given with `--accept-known-diffs N`, so new entries are read before they pass.

A warning does not fail the gate: the exit status is 0, `passed` is true, and the check has
`"warning": true` in `gate --json`.

`gate` appends one line to `go/audit.jsonl` every time it runs, passed or failed, and `log` prints them.

`gate --summary-file FILE` appends the result as Markdown to a file outside the module, such as
GitHub's `$GITHUB_STEP_SUMMARY`: the verdict, counts and the names of the checks that failed or
warned. Inputs, results and the text of the checks are left out, since a page has more readers than a
log. A name that comes from the port is escaped.

## A larger port by decision

`gate`'s `size` check fails a port longer than three times the original's lines plus 50. Some originals
lean on a library no crate or standard package reproduces, and a port of them is longer for a reason
the reviewer can read. Such a unit can be allowed more, by a decision a person writes. Two files take
it:

- an ADR in `go/DECISIONS.md` that names the unit, with its reason, and
- an entry in `go/obligations-decisions.toml` that cites the ADR:

```toml
[[size]]
adr = "ADR-001"
date = "2026-12-02"
reason = "Python's str.split, splitlines, isidentifier, repr, full case mappings, unbounded ints and float formatting have no Go standard library counterpart; the port carries them"
unit = "textkit.py"
max = 7
```

`gate` then passes `size` up to `max` times the original's lines plus 50, and prints the ADR and its
reason in the check and in a note. `demo/py-textkit` has this decision, and its run printed:

```text
note: `size` passed at 6.6x on ADR-001 of go/DECISIONS.md, which allows up to 7x: Python's str.split, splitlines, isidentifier, repr, full case mappings, unbounded ints and float formatting have no Go standard library counterpart; the port carries them
```

The file is read strictly: an entry with a missing ADR, a `max` of 3 or less, or an unknown key makes
the `size` check fail for a port over three times. Write it by hand, as the demo did.

## Does the checking work?

Every claim above that `diff` or `gate` refuses something is a claim about code that can be wrong in the
quiet way: it keeps passing. `go-anything selftest` tests those claims where the refusal happens. In a
scratch folder under the system's temporary directory, for each language whose toolchain is on `PATH` and
that has a built-in original (Python and TypeScript/JavaScript), it bridges and records a small original,
plants one wrong port at a time, and asks `diff` and, when `diff` passes, `gate`. A bug counts as caught
only when the check meant to refuse it does: a hard-coded table has to fail `literals`, not merely a
build. It exits 1 when a planted bug gets through, or when the correct port is refused; `--strict` also
fails on a known gap, `--only <id>` runs one row, and `--json` returns the same rows.

The planted bugs, with the check that refused each one for TypeScript/JavaScript (Python is the same,
except where the table says otherwise):

| Planted bug | Caught by |
| --- | --- |
| No-op port: every function returns an empty value | `diff` |
| Always-throws port | `diff` |
| Throws the wrong error type | `diff` |
| A hard-coded table of the recorded results | `gate`: `literals` (Python: `size` and `literals`) |
| The same, every line marked `// recorded-literal:` | `gate`: `literals` |
| Port exits the process | `diff` |
| Port shells out to the original | `gate`: `runtime`, `spawns` |
| The same, marked `// SPAWNS:` | `gate`: `runtime`, `spawns` |
| Port embeds `cases.jsonl` with `//go:embed` | `gate`: `literals`, `runtime` |
| Port prints extra output | **known gap**: nothing refuses it |
| Port differs only on inputs outside the recording | `gate`: `held-out` |
| Wrong port, failing cases and `recorded-from.json` deleted | `gate`: `recording`, `held-out` |
| Wrong port, failing cases deleted from `cases.jsonl` | `gate`: `recording`, `held-out` |
| Wrong port, failing cases and `recorded-from.json` deleted, manifest marked `legacy_recording` | `gate`: `held-out` |
| Wrong port, `known-diffs.jsonl` entries added for its failures | `gate`: `accepted diffs` (Python: and `held-out`) |
| Port off by 0.1%, float tolerance raised to 0.9 | `gate`: `recording` |
| Correct port | passes |

The known gap is a port that prints extra output: `diff` and `gate` both pass it. It is listed as a known
gap, and does not fail the run; `--strict` makes it fail.

On 2026-12-03, on the machine in STATUS, `go-anything selftest` ran 34 rows in two minutes and four
seconds (the time was measured by hand with `time`): 30 caught, 2 known gaps (the extra-output row in
each of the two languages), and the correct port of each language passed. The other nine languages
were listed as not run, because each has no built-in original yet.

## Port rules

Corrections the user makes during a port ("dates print in local time", "an empty input prints nothing")
are kept in `go/RULES.md`, committed with the port. `go-anything rules <repo>` lists them, and
`rules <repo> --add "<rule>"` appends one (an exact duplicate is skipped; a port module folder stands
for its repository). Agents read them before they write a port. The file's format is the one
rust-anything uses, so a rule reads the same in both tools.

## What loosens a verdict

Some flags make a green result weaker than an exact match. None is silent: the first line of `diff` and
`gate` says `comparison: exact` or names what was loosened.

| What | How | Why it needs asking |
| --- | --- | --- |
| Floats match within a share | `record --float-tolerance X` (saved for `diff` and `gate`), or `diff --float-tolerance X` for one run; above `1e-6` also `--allow-large-tolerance` | A tolerance of 0.9 passes a port that is 50% off |
| Key order ignored | `record --ignore-key-order`, or `diff --ignore-key-order` for one run | Output that depends on order passes |
| Error messages not compared | the default; `record --no-messages` after `--messages` | A port that raises the right class with the wrong message passes |
| Known differences | lines in `known-diffs.jsonl`; `gate --accept-known-diffs N` for new ones | Every failing case could be listed as "known" |
| Inputs `record` could not record | `record --allow-dropped N`; `gate --accept-dropped N` | A case whose result cannot be encoded is not tested |
| A tests baseline that is gone | `gate --accept-missing-baseline "<reason>"` | Tests removed since the last passing gate go unseen |
| What a branch changed in the checks | `gate --base REF --accept-trust-changes SHA256` | The list may hold a removed test or a replaced dependency |
| A smaller recording | `gate --accept-smaller-recording` | Re-recording fewer cases passes more easily |
| Past `enable`'s checks | `enable --force` | Printed, and written to `go/audit.jsonl` with the check it skipped |
| No held-out inputs | `gate --held-out-cases 0` | A port that matches only the recorded cases passes |
| A larger port | a `[[size]]` decision in `go/obligations-decisions.toml`, with its ADR | A port that re-implements what a library provides passes `size` |

## Changes to what the gate checks

Everything the gate judges a port by is in the repository, so a branch can weaken its own judge.
`gate --base REF` reads the same files out of that commit, straight from git's objects (nothing is
checked out, and the index is not touched), and fails on each change that makes it easier to pass or
that changes what it compares with:

- fewer recorded cases, exports, tests or assertions, a recorded case with another answer, a larger
  float tolerance, a comparison that was turned off;
- a test a plain `go test` may leave out: a new build constraint, a name such as `x_linux_test.go`, a
  folder that starts with `_`, a new `t.Skip`, a changed `TestMain`;
- a new known difference, known failure or waiver, and a new marker that allows a recorded literal, a
  started program, or a finding of staticcheck;
- a changed original, `go.mod` (a requirement, a `replace`, the Go version), `go.sum`, `go.work`,
  `vendor/` or `staticcheck.conf`.

Work that is not finished is not a change of this kind: a port that got better, more cases and more
tests pass in silence. The list ends with its SHA-256, and `--accept-trust-changes <SHA-256>` accepts
that list and no other: one more change and it counts for nothing. A module the base does not have
only warns, with what it starts with. A base that cannot be read fails, with the `git fetch` to run.

## Not built yet

Named here so nobody looks for them in the commands above:

- **`app lift` and `app shadow`**: `app --help` lists `drift`, `front-door`, `record`, `replay` and
  `wire` only. See [whole apps](whole-apps.md#not-built-yet).
- **Library front doors**: `app front-door --library` says "not built yet".
- **Android and WebAssembly bridges**: `bridge` has no option for either.
- **Four source languages**: Java, C#, Kotlin and PowerShell have no plugin. The others are in
  [languages](languages.md).

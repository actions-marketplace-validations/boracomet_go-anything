# Changelog

What changed for a user of go-anything, newest first. What was run to check each change is in
[docs/STATUS.md](docs/STATUS.md). Back to the [README](README.md).

## 0.5.1 (2026-12-22)

Two old bugs: a Python function that returns an instance of a class passed `gate` although its callers would get a `dict`, and now stays in Python or is refused; and `gate` refused every unit with a class. Also the fixes rust-anything made on 2026-12-22.

**A port that passed `gate` in 0.5.0 can fail now**, when a recorded Python result was an instance of a class, or when a class raises without a recorded failing case. Each point below says what to do.

Units with a bridged class (Python, TypeScript and JavaScript):

- `gate` and `enable` find the scenarios `record` wrote for a class. Both refused every such unit with "no recorded case for Counter: a port nothing checks proves nothing", in 0.4.1, 0.4.2 and 0.5.0. No new recording is needed.
- The coverage line of `record` and `gate` counts the lines the scenarios ran. The body of a class read as never run, and a unit with only classes as not measured.
- **A port of a class can fail `gate` now**: `literals` and `runtime` also look for the values its scenarios recorded, so a port that spells the answers out is refused, as one of a function is.
- **`gate` refuses more units with a class**: `error cases` and `panics` read the constructor and the methods too, by the name the original gives them (`Tally.__init__`, `Tally.add`). One that raises and has no recorded failing case fails `error cases`; before, the line said "the original fails on purpose nowhere". A panic or a dropped error in the Go of one that fails in the original fails `panics`, and stops `enable`. Record an input that makes it fail (`record <module> --inputs <file>`), or return an error.
- `enable` lists a class it leaves in the original. A unit with only classes ended in "nothing to switch on in counter-go: " and nothing after it.
- `api` says that the build checks the constructor and methods of a class. It said nothing checked them yet.
- `report` counts the scenarios of a class the Go module lacks in the fallback share.

Python originals, and fixes rust-anything made on 2026-12-22 where this port had the same gap ([docs/parity-6.3.md](docs/parity-6.3.md)):

- Python: a function that takes an instance of an `Enum` or a class of its own file stays in Python, and `bridge` says so. It used to be bridged, and every recorded input was a failing call (`'str' object has no attribute 'name'`). `@dataclass` and `TypedDict` parameters still cross. A unit bridged before keeps its list until `bridge --force`.
- Python: a function that returns an instance of a class of its own file stays in Python, and `bridge` says so (rust-anything 4d49891, 52a7026 and bcc32c9, 2026-12-13). It used to be bridged, a port that returned the recorded plain data passed `gate`, and after `enable` its callers got a `dict` instead of a `Point`. A returned `@dataclass`, `Enum` or `NamedTuple` counts, also inside a list, an `Optional` or a type alias. A `TypedDict` still crosses, unless one of its fields holds such an instance.
  - **Units bridged before:** a unit that is on stays on, so its callers keep getting the `dict`, and `gate` warns (`instance results`, next point). For one that is not on, `gate` fails. Run `bridge <repo> <unit> --force`: from then on callers get the class again. Then `build`, `record`, `gate --accept-smaller-recording` (the function's cases are gone) and `enable`.
- Python: a returned instance that no hint of the file tells about is now seen when the original runs: no return hint, a class from another file, `namedtuple("Pair", "a")`, a `Counter`, `Decimal` or `datetime`. Such a function is still bridged, and a port that returned the recorded plain data passed `gate`, so after `enable` callers got a `dict`, or a plain tuple for a named one. rust-anything reads only the hints.
  - `record` names each function or method and the class, and keeps them in `recorded-from.json` (`instances`).
  - **`gate` can fail now** on the new check `instance results`, and `enable` refuses to switch such a function on without `--force`; `--partial` leaves it in the original. For a unit that is already on, `gate` only warns and nothing is switched off.
  - What to do: `bridge <repo> <unit> --force --keep <function>`. From then on callers get the class again, also when the unit was on. Then `build`, `record`, `gate` (with `--accept-smaller-recording` if a gate passed before) and `enable`.
  - **Recordings made before** show most of these already. A named tuple or a `Counter` is seen only after the next `record`; `gate` has a note when a function returned a tuple.
  - `go` stops before it hands such a function to an agent: no port can pass.
- Python: three more kinds of class stay in Python, each with its reason from `bridge`. All three used to be bridged:
  - A method that returns an instance of another class of the file (`def size(self) -> Size`), also inside a list, an `Optional` or a type alias: callers of the bridged class got a `dict`. rust-anything still bridges these.
  - A keyword-only parameter of the constructor or of a public method (`def __init__(self, *, size: int)`): every recorded scenario that passed it was a `TypeError`. Keyword-only parameters of functions still cross.
  - A public attribute set by any method, not only by a plain `self.name = ...` in `__init__`: `self.name += ...`, `self.a, self.b = ...`, `setattr(self, "name", ...)` or a write through `self.__dict__`. The bridged class had no such attribute.
  - **Units bridged before:** `gate` fails on `instance results` (above) when a recorded method returned an instance, and only warns when the unit is on. The other two change nothing by themselves. `enable` never switches a class, so code that imports the original always had the real one; code that imports the wrapper package keeps the `dict`, or the missing attribute. Run `bridge <repo> <unit> --force`: from then on the wrapper hands out the original's class. Then `build`, `record`, `gate --accept-smaller-recording` (the class's scenarios are gone) and `enable`.
- `gate`'s `runtime` check, also before `enable`, no longer counts a value of a `//go:embed` file that the original's source spells out, such as a catalog generated from the original's own table. A table of recorded answers the original never spells out still fails.
- `gate` reads an original saved as UTF-16 as text, so what it spells out is found.
- A function, method or class whose name starts with a letter that has no upper case (`名前`, `नाम`) gets a Go name with an `X` in front (`X名前`), in every source language. Before, `build` failed with `undefined: port.名前`.

## 0.5.0 (2026-12-22)

The rest of what rust-anything had up to its commit f7624f8 (2026-12-21) and this port lacked ([docs/parity-6.3.md](docs/parity-6.3.md) says what is still left).

**A port that passed `gate` can fail now**, and some recordings must be made again:

- `gate` has a new check, `canary`: up to 8 recorded calls per function (200 in all) are replayed with a changed expected answer, and a port that matches one fails. Before, a port that read `cases.jsonl` could pass the whole gate.
- `gate` fails when a recorded result is itself a function: nothing compares it.
- `gate` fails when the tests baseline (`.go-anything/tests.json`) is gone although the last gate in that folder had it. `--accept-missing-baseline "<reason>"` accepts it and logs why. A fresh clone only gets a note.
- A recording of a unit that loads files through a built `require` path (`path.join(__dirname, "lib.js")`) covers those files too, so it reads as out of date: run `record` again.
- `app record --effects`: a request with broken or oversized framing gets 400, 413 or 431 from the HTTP sink and is not recorded.
- `gate` asks a TypeScript, JavaScript or Python original every recorded input again, and says when the original changed and not the port, for example under another Python version.
- `build` records what the library was built from (`.go-anything/built-from.json`). `diff`, `fuzz`, `bench` and `contract` refuse a library that does not match its sources by content, also when a source has an old date. **Run `go-anything build <module>` once per module after upgrading.**
- `enable` refuses, without `--force`, a port whose last gate failed in `behavior`, `batch`, `canary` or `held-out`.
- MCP: `force`, `accept_*` and `app_record`'s `dumped` need the user's word (`owner_decision_required`) unless the server runs as `go-anything mcp --allow-loosening`.
- Python: `record` tries three integers outside int64 for each `int` parameter, so a port that takes `int64` fails `diff` after the next `record`. Take `*big.Int` in `port.go` and run `refresh`, or accept the difference with one `int-beyond-int64` line in `known-diffs.jsonl`. That line never excuses a panic.
- Python: an enum member is recorded as a member, not as its value. An input whose recorded line is over 64 MiB is dropped and listed.

What the gate and the recording say:

- `gate` names each direct call of the original that changes a file, uses the network or starts a program (`side effects`), and each error path no recorded call reached, with its line and an input to complete (`error cases`). Both are warnings, for TypeScript, JavaScript and Python.
- `gate --base <ref>` compares what the gate checks with a commit and fails on each change that makes it easier to pass or changes what it compares with. `--accept-trust-changes <SHA-256>` accepts one exact list. The GitHub Action has `base` and `accept-trust-changes`.
- `gate --build <command>` gates a port written by hand at `go/` against every recorded app case.
- `gate --summary-file FILE` appends the result as Markdown, without inputs or results; the GitHub Action writes the job summary with it.

- `record`, `app record` and `fuzz --journal --keep` warn when the inputs you supplied look like an email address, a card number or a key, by line and never by value.
- Python inputs: constants compared with `ord()` are tried as characters, an argument after a left-out default is passed by name, and type aliases inside `if TYPE_CHECKING:` and `try:` are read.

CommonJS and `analyze`:

- `exports.f = ..`, `module.exports.f = ..`, `module.exports = {..}` and `module.exports = f` are bridged, recorded, gated and shadowed. `enable` switches the ones declared by name and says why it refuses the others.
- `analyze` follows `require` paths built from string literals, `__dirname`, `path.join`/`path.resolve` and `const`s. One it cannot follow makes the unit `caution`, with its line.
- `bridge` lists every TypeScript/JavaScript export that stays in the original with its reason and its place, and `gate` notes the exports a module leaves out.
- A top-level `return` is a parse error in ES modules only.
- `analyze --sarif` writes the risks as SARIF 2.1.0 for code scanning.
- Fixed: `analyze` and `obligations` crashed on a source file outside every package.

New commands and options:

- `worth-it <repo> -- <workload>`: says from a real workload's profile whether a port could reach the speed-up you want, with a realistic range and a token cost once five ports are on record. No language has five yet, so today it says "not enough evidence" for those two.
- `drift <module>`, also over MCP: each recorded input whose answer from the original is different now, with the old answer, the new one and which of them the port gives.
- `equiv <module>`: compares a port with a reference port or an earlier commit and shows the smallest differing input it found.
- `mutate --hunt`: looks for an input that tells each surviving change apart and prints the command that records it.
- `profile <module> --hotpath`: which functions inside a finished port take the time, and what they allocate.
- `fuzz` and the held-out check show a failing input made smaller.
- `go --agent` records tokens per port in `go/agent-runs.jsonl`; `--agent codex` works with codex versions that dropped `--full-auto`.
- MCP: a request over 32 MiB, one that is not UTF-8 and a 33rd running call each get an error, and the server goes on.
- Fixed: a change that makes the port hang no longer uses up `mutate`'s whole time limit. It counts as inconclusive, not as killed.
- `app handoff`: checks that a build and the original read the files the other one wrote, over the recorded cases of a CLI.
- `app record --dumped FILE`: compares a SQLite file by what `--db-dump` prints instead of byte for byte.
- `projects <folder>...`: the projects in a folder and how many of their units can be ported. Reads only.
- `brief [module]`: one screen about a bridged unit.
- `obligations --package`, `--include` and `--exclude`, also in `go/obligations-source.toml`.
- `setup` and `skills install` support VS Code with GitHub Copilot (`--agent vscode`), and no longer fail on a commented settings file that needs no change.
- 36 more migration guides (52 in all): deciding what to port, language pitfalls, retries, server-sent events, WebSockets, Kafka consumers, editors, media and more. Their Go code is compiled and run by tests.

Security: the released binaries are built with the newest Go. Up to v0.4.2 they were built with Go 1.25.0, whose standard library has 45 known vulnerabilities that `govulncheck` finds reachable from this program (0 with Go 1.27.5, checked on 2026-12-22). With `go install`, the Go version on your machine decides.

Corrected: the weekly check of the Laravel demo against the newest Laravel Go was green on GitHub without passing, from 2026-12-05 on ([docs/STATUS.md](docs/STATUS.md)). The demo itself passes; its recording depended on the version of `sqlite3`.

For contributors: the CI runs the suite in parts at the same time (`scripts/test-part.sh`), `evals/` measures what the skill changes for an agent, and [ROADMAP.md](ROADMAP.md) has six new items.

## 0.4.2 (2026-12-17)

- Release workflow only: the npm job gave npm a path it read as a GitHub repository. The program is the same as 0.4.1.

## 0.4.1 (2026-12-17)

The rest of rust-anything's fixes from 5.2.0 to its commit of 2026-12-16 ([docs/parity-6.2.md](docs/parity-6.2.md), "Second pass").

- `app replay`: a recorded HTTP case whose files were deleted fails. It used to pass.
- `gate`: a known difference that replaces another one counts as added.
- `diff`: a missing export is never explained by a known difference.
- `refresh` cannot write outside its module.
- Plan and wrapper fixes for PHP, Python, PowerShell, Ruby, Java, Kotlin, C#, Swift, C and TypeScript/JavaScript. UTF-16 sources are read in every language.
- MCP: the stateless protocol revision and failure codes. `setup` installs the skill for Cursor and reads settings files with comments.
- The Homebrew tap and the Scoop bucket pick up each release by themselves.

## 0.4.0 (2026-12-17)

**A port that passed `gate` can fail now.** A port that wrote `>` for `>=` passed when no recorded input sat on the threshold. `record` now tries every constant the original compares with and its neighbours, `gate` names the constants no case hits, and held-out inputs and `fuzz` draw them too.

- New commands: `coverage`, `mutate`, `confidence`, `next`, `explain`, `cases`, `contract`, `app report`, `app capture`, `app inspect`, `app shadow-replay` and `app client-check`.
- New `deps`: the Go side of 74 npm and 61 PyPI packages, offline. Each difference is marked `run` or `unverified`.
- New `security`: 11 checks of the original against the port, on loopback.
- New `skills`: 16 migration guides.
- New options: `gate --junit`, `--history` and `--accept-known-failures`; `bench --compare`, `--explain`, `--baseline` and `--batch-sweep`; `profile --pprof`; `diff --all`, `--group`, `--show` and `--write-known-failures`; `analyze --package`, `--include` and `--exclude`; `fuzz --sandbox` and `--journal`; `shadow --sample`, `--until` and `--side-effects`; `app record --stderr` and `--error-bodies`.
- `app shadow` prints `M/N responses matched (...)`, and can sample reads.
- `security run` exits non-zero when a check could not run.

## 0.3.2 (2026-12-13)

- Release workflow only: the version check of the darwin-arm64 build no longer fails. 0.3.1 has no release page for that reason.

## 0.3.0 (2026-12-07)

- **Spring Boot → Go**: Spring Boot projects are detected, their obligations are read, and `app front-door --spring` puts a Go front door before the app. Demo: [demo/real-world/spring-payroll](demo/real-world/spring-payroll).
- `record` explores the states of every TypeScript/JavaScript and Python class it records. MCP has an `explore` tool.
- MCP: a tool result over 32 KB comes back as a summary, and the new `result` tool reads the rest.
- A recording names the runtime it was made under, and a stale recording names the files that changed.
- `profile` reads source maps, `go` says why compiled JavaScript captured no calls, and `record --module` is new.
- `doctor` skips the JVM's "Picked up JAVA_TOOL_OPTIONS" line when it reads a Java or Kotlin version.
- A request path that starts with `//` is sent as a path, not as an absolute URL.

## 0.2.1 (2026-12-05)

- go-anything is MIT only. Versions up to 0.2.0 were released under MIT OR Apache-2.0 (see [NOTICE](NOTICE)).
- A Python `async def`, and a function that returns a `lambda` or an inner `def`, stay in Python with the reason.
- An executable script without an extension (a shebang) is found by `analyze`, `obligations` and `record`.
- C: every way of printing to stdout keeps the function in C, and `getenv` and the other environment reads are counted.
- Clock, randomness and environment detectors in all eleven languages.
- Python strings with a high surrogate followed by a low one keep two code points on input.
- `refresh` reads a port split over several files of `port/`.
- An export named `GoPanic` no longer replaces the Python wrapper's panic type.
- `doctor` and `app drift` say when a newer Laravel Go is released.
- `.deb` and `.rpm` packages for Linux.

## 0.2.0 (2026-12-04)

- Java, Kotlin, C# and PowerShell as source languages: eleven in all, each with a demo that passes `gate`.
- **Laravel → Laravel Go**: `analyze --whole-app` maps a Laravel app to Laravel Go, `obligations` reads its routes, and `app front-door --laravel-go` moves it route by route ([docs/laravel.md](docs/laravel.md)).
- Prettier 3.10.1 and ESLint 10.15.0 behind Go front doors ([demo/real-world](demo/real-world)).
- `build --profile android` for Java and Kotlin units, and `bridge --kind wasm`.
- An error prints `error: <message>` on stderr; a verdict keeps its `go-anything:` line. `--version` prints `go-anything <version>`.
- `gate`'s held-out inputs stay inside what a C parameter's type can hold.

## 0.1.0 (2026-12-03)

The first release: the unit loop from `analyze` to `gate` for Python, TypeScript/JavaScript, Ruby, C, Rust, PHP and Swift, whole apps with `app record`, `app front-door`, `app wire` and `app replay`, `obligations`, `go`, `setup` and the MCP server.

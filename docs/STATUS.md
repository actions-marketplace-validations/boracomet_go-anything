# Status

What works today, how it was checked, and what is not built yet. Back to the [README](../README.md).
This file changes whenever what works changes. A command is listed as working only after it has
been run on the code it is in.

## Milestones

| Milestone | What works at the end | State |
| --- | --- | --- |
| M0 | Skeleton, shared contracts, `jsonv`, `syntax`, the porting plan | done |
| M1 | The unit loop by hand for Python and TypeScript/JavaScript functions: `analyze`, `bridge`, `build`, `record`, `diff`, `gate`, `selftest`, `doctor`, `rules`, `log` | works end to end: two ports pass `gate`; parity with every reference test has not been audited |
| M2 | The rest of the unit loop: `refresh`, `fuzz`, `bench`, `shadow`, `enable`/`disable`, `report`, `map`, `clean`; classes and methods; batches | done, with what is listed under "Not yet" |
| M3 | One-command loop and coding agents: `profile`, `go`, `setup`, `mcp` | done: `profile`, `go`, `setup`, `mcp`; `go` has not been run with a real coding agent |
| M4 | Whole apps: `app record`, `front-door`, `wire`, `replay`, `lift`, `drift`, `obligations` | in progress: `app record`/`replay` (CLIs and `--http` servers), `app front-door` (with `--laravel-go`), `app wire`, `app drift`, `app lift`, `obligations`, `new`, `spec check`, `package` and `app shadow` are merged; a Laravel app was moved to Laravel Go and lifted (demo/real-world/laravel-go); `--spring` moves a Spring Boot app to `net/http` (demo/real-world/spring-payroll: a real Spring Boot 3 app, lifted) |
| M5 | More source languages, one at a time: Ruby, Java, C, PHP, C#, Kotlin, PowerShell, Swift, Rust | all eleven have plugins and a demo that passes `gate` (Java, Kotlin, C# and PowerShell since 2026-12-04). See [languages](languages.md) |
| M6 | Distribution: npm package, GitHub Action, release builds, `package`, evals | GitHub Action, release builds and `package` done (v0.1.0; v0.2.0 released with binaries). Install channels (2026-12-05): `.deb`/`.rpm` from the release workflow, a Nix flake, and npm (one optional package per platform; its release job is skipped until `NPM_TOKEN` exists, nothing published yet). The Homebrew tap and the Scoop bucket update themselves from the latest release with a workflow of their own and no secret (2026-12-17: both were run, each wrote and pushed its file for v0.4.0); `brew install` and `brew test` were run on macOS arm64 (0.4.0), `scoop install go-anything` on a GitHub Windows runner (0.4.0). The flake has not been built with Nix. A `go install ...@v0.3.0` binary reports its module version instead of `0.0.0-dev` (2026-12-12; the module version `go install` records was read from a real v0.3.0 install with `go version -m`, and a local `go build` was run). See [install](install.md#install) |

The full plan, with the reference modules each milestone ports, is in [PLAN.md](../PLAN.md).

## Works today

| Command or package | State |
| --- | --- |
| Python functions that take the file's own `Enum` or class | Stay in Python with their reason, run by tests and by hand on a small unit (2026-12-22). Read from the type hints of one file: a class imported from another file of the unit, or a parameter without a hint, is not seen. |
| Python functions that return an instance of their file's own class | Stay in Python with their reason, run by tests and by hand on small units, one of them bridged and enabled before the change (2026-12-22). Read from the return hint and the module-level classes of one file. Still bridged: a function without a return hint, a class imported from another file, and a class made by a call (`namedtuple("Pair", "a")`). The row on `instance results` is what tells about those. |
| Python classes whose methods return another class of the file, take a keyword-only parameter or set a public attribute | Stay in Python with their reason, run by tests and by hand on small units, one of them bridged before the change (2026-12-22). None of the repository's fixtures and demos has such a class. In Python 3.14's own library 38 of the 313 classes that crossed stay now, each for a construct its source has. Not seen, so still bridged: a method without a return hint and a returned class of another file or named with a dot (`Other.Part`), which the next row tells about, an attribute set from outside the class or through another name for `self` or its `__dict__`, and one set by a method of a nested class. |
| `gate` `instance results`, the same check before `enable`, and `record`'s warning | Work for Python, run by their tests and by hand on a small unit through `record`, `gate`, `enable` (whole, `--only`, `--partial`, `--force`, already on) and a recording without the list (2026-12-22). Seen when a recorded call returned the instance: a branch no input reached is not. A `frozenset` or `bytearray` still arrives as a `set` or `bytes`, and an instance the function puts into one of its arguments is not named. In a recording made before, a named tuple or a subclass of `dict`, `list` or `str` is not told apart. Whether a unit is on is read per unit: once one function is on, `gate` only warns about the others, and `enable` still refuses them. |
| `gate` `runtime` and embedded data files | A value the original's source spells out as a whole word or number does not count; run by tests in the check, the whole gate and the check before `enable` (2026-12-22). The same number written another way (`0x12D687`, `1_234_567`) still counts. |
| Function names that are not ASCII | Run by a test through `bridge`, `record`, `build` and `diff` for Python, TypeScript and C, and by hand through `enable` for Python and TypeScript (2026-12-22). A C function keeps its own symbol (`é`). Not tried on Windows. A Python name typed as a letter plus a combining accent stops `record` with "is not a function the original exports": Python joins the two. |
| `gate --base`, `--accept-trust-changes` | Work, run by their tests on Linux CI and by hand on a clone of py-textkit (2026-12-22). The action's `base` input is tested with a stand-in binary, not in a real workflow. |
| `gate --accept-missing-baseline` | Works, run by its tests on Linux CI and by hand on py-textkit (2026-12-22). Deleting `last-gate.json` as well looks like a fresh clone, which `--base` covers. |
| `gate --build` | Works, run by its tests on Linux CI and by hand on a 13-case Python CLI (2026-12-22); not run on a large real port. |
| `gate` `side effects`, `error cases` per path, `function results` | Work, run by their tests and by hand on a Python and a JS unit (2026-12-22). Direct calls only; TypeScript, JavaScript and Python. |
| `gate` `canary` | Works (2026-12-22): a real Python port that reads `cases.jsonl` fails and the honest port passes. Functions that return only lists, objects or errors are left out and counted. |
| `gate --summary-file`, the job summary in `action.yml` | Works, run by its tests (2026-12-22). The action itself has not been run on GitHub. |
| CommonJS export forms | Work (2026-12-22), run by hand through `record`, `build`, `diff`, `gate` and `enable`/`disable`. `enable` only for functions declared by name; `shadow` for the rest. An ES `export default` is not bridged: it is listed as kept, with its reason. |
| `require` built from fixed parts, reasons for exports that stay, top-level `return` | Work, run by their tests. Reasons are TypeScript/JavaScript only. |
| `analyze --sarif` | Works, run by its tests; not checked against the official schema or uploaded to code scanning. |
| `app handoff` | Works for CLIs whose data is inside the case folder. Run on a Python fixture with two planted bad ports (2026-12-22). No MCP tool. |
| `app record --dumped` | Works for SQLite files of CLIs, not with `--http`. Needs `--db-dump`. |
| `obligations --package/--include/--exclude` | Work in the CLI, in `go/obligations-source.toml` and in the MCP tool `obligations`. They narrow only when asked. |
| `projects`, `brief` | Work, run by their tests and by hand on the demos (2026-12-22). `projects` has no measured answers (`--results`, `--target`). `brief` is command line only. |
| HTTP effect sink limits | Work, run by their tests: 256 KiB head, 256 KiB trailers, 16 MiB body. |
| `worth-it <repo> -- <workload>` | Works for TS/JS and Python (Ruby is accepted and was not tried). No language has five recorded functions yet, so the range says "not enough evidence" unless the repository has its own benched ports. |
| `equiv <module>` | Works for TS/JS and Python. A match is with the reference, not with the original. |
| `mutate --hunt` | Works for TS/JS and Python. |
| `profile <module> --hotpath` | Works; tried on 12 demos (2026-12-22). Shares of the port's own time, without the bridge. |
| `go --agent` token counts | Read from the JSON output of Claude Code and codex; tested with stand-ins only. |
| `drift <module>`, and `gate` asking the original again | Work, run by their tests on TS, Python and PHP and by hand on TS and Python (2026-12-22). `gate` asks TS/JS and Python only. On Python 3.15 the committed py-textkit recording has answers that changed, so its gate says so; the demo is checked on 3.14. |
| `enable` after a failed gate | Works, run by its tests on a TS unit and on the gate fixture for each check. |
| Library freshness by content (`.go-anything/built-from.json`) | Works, run by its tests and by hand on both textkit demos (2026-12-22). The Android side was not run on a device. |
| MCP `--allow-loosening` and request limits | Work, run by their tests; all but the call limit also by hand against the real server. |
| `*big.Int` in Python ports, `int-beyond-int64` | Work, run by their tests and by hand on a small unit through `record`, `diff`, `gate` and `fuzz` (2026-12-22). Not in batches; Python only. |
| Personal data warning | Works for `record --inputs`, `--from-tests`, `app record --inputs` and `fuzz --journal --keep`, run by its tests and by hand with made-up values (2026-12-22). A base64 request body is not decoded. |
| Python inputs: `ord()` constants, named arguments, the 64 MiB limit, type aliases, enum members | Work, run by their tests and by hand on small units (2026-12-22). |
| `mutate`, `confidence`, `next`, `explain`, `gate --junit`, `bench --compare`, `app report` | Work, run by their tests and by hand on a small TS unit (2026-12-17): `mutate` showed `>=` to `>` surviving a recording with no case on the threshold. See [evidence](evidence.md). |
| Boundary values: `record`, the `boundaries` check of `gate`, held-out inputs and `fuzz`, `coverage` | Work, tested on TS and Python (2026-12-17): a port with `>` for `>=` is refused by `diff` on a new recording and by held-out inputs on an old one. Constants are read in all eleven source languages. Not scanned: class methods, imported constants, C strings. Object fields are tried one level deep and only warned about. |
| `cases`, `contract`, `profile --pprof`, `diff --all` | Work, run by their tests; `cases --minimize` and `contract --check` also by hand on a small TS unit (2026-12-17). `--minimize` drops exact duplicates only. See [evidence](evidence.md). |
| Upstream fixes, 5.2.0 to 6.2.0 | Brought over by language, with tests, up to upstream's commit 83ce49c (2026-12-16, after 6.2.0). Every changelog entry from 5.2.0 on was read (753, 2026-12-17); many were judged to be here already by reading our code, not by a test. [parity-6.2](parity-6.2.md) lists what was fixed and what is left; [parity-6.2-features](parity-6.2-features.md) lists the commands and options still missing. |
| Known failures: `diff --write-known-failures`, `--prune-known-failures`, `gate --accept-known-failures`, `gate --history` | Work, run by their tests (2026-12-17) on the gate fixture with a stand-in harness, and by unit tests of the list, its write and prune, and the MCP verdict; not run on a real port by hand. `known-failures.txt` lists a case by function and the hash `diff --redact` prints. Without `--accept-known-failures` gate ignores the list and any mismatch fails. With it a listed failure is a known failure, never a match: the verdict reads `passed with N known failures`, JSON `passed` is false, exit status 0, the audit log says so, `enable` and `app lift` refuse it; a new mismatch outside the list fails, a listed case keyed by hash does not hide another case of the function, a listed case that now passes fails the gate until its line is deleted, and N must match the entries added since the last passing gate. Held-out is skipped while listed cases fail. `gate --accept-missing-baseline` came with 0.5.0, below (see [parity-6.2-features](parity-6.2-features.md)). |
| Shadow journal privacy: `GO_ANYTHING_SHADOW_JOURNAL` | The TS and Python shadow modules create the journal with mode 0600 and tighten a looser file; run by a test on both languages (2026-12-17), which fails with the old templates. The front door's fallback journal is still created 0644: its code is in committed demos, so it is only documented ([privacy](privacy.md)). Not tested on Windows. |
| More upstream options: `analyze --package/--include/--exclude`, `diff --group/--show`, `bench --explain/--baseline/--batch-sweep`, `fuzz --journal/--sandbox/--node-arg`, `shadow --sample/--until/--side-effects`, `go --stop-on-repeat`, `report --min-ms`, `app record --stderr/--error-bodies` | Registered and covered by their tests, which passed on 2026-12-17 in `internal/cli`, `shadow`, `gate`, `mcp`, `loop` and `report`. `internal/harness` has three failing tests that fail the same way on the v0.4.0 merge commit before this work (`TestExploreCommandBoundsSettingsAndDot`, `TestASandboxedRecordingHasNoNetworkAndCannotWriteTheSource`, `TestASandboxedReplayCannotWriteTheSource`: not caused by this branch, not fixed); the rest of that package passed. `bench --baseline` and `--batch-sweep` are TS/JS only. Details and limits per option: [parity-6.2-features](parity-6.2-features.md). Not run by hand here: any of these on a real repository. |
| `deps` | Works. 74 npm and 61 PyPI packages, offline. The differences marked `run` have a Go test here; the rest say `unverified`. npm and PyPI only. See [deps](deps.md). |
| `security` | Works on its built-in servers: all 11 checks refuse the broken port and pass the fixed one. Not yet run on a real app. A run with a check that could not run exits non-zero. See [security checks](security-checks.md). |
| `skills` | Works. 52 guides; their Go code is compiled by tests, and the code of the 36 added in 0.5.0 is also run against a wrong version. Not yet followed by a coding agent in a real port. See [skills](skills.md). |
| `app capture`, `inspect`, `shadow-replay`, `client-check`, `app shadow --path-prefix --sample-every` | Work, run by their tests on macOS. Plain HTTP on loopback only. See [app HTTP](app-http.md). |
| `doctor` | Works. The M1 subset: Go 1.25 or newer, gofmt, a working C compiler for cgo, python3, node, and staticcheck and govulncheck as optional; the Android NDK, adb and the SDK's build-tools as optional rows. Exits non-zero only when a required check fails. A JVM tool's "Picked up JAVA_TOOL_OPTIONS" (or `_JAVA_OPTIONS`, `JDK_JAVA_OPTIONS`) line is skipped when the version is read, so a proxy setting's `127.0.0.1` is not read as version 127 (tested 2026-12-07, and run with the variable set). |
| `rules <repo>` and `rules <repo> --add "<rule>"` | Works. Reads and appends `go/RULES.md`, with the file format of rust-anything's `rules.rs`. Two adds at once keep both rules on unix; the lock is not taken on Windows yet. |
| `analyze <repo>` | Works for Python and TS/JS. Units, waves, readiness, priority, "start here", the risks with `file:line`, as Markdown and as `--json` (schema `go-anything/analyze@1`). `--whole-app` adds the whole-app plan (shape, entry points, every dependency, pieces, decisions) and, for a Laravel app (composer.json requires `laravel/framework`, with `artisan` or `routes/*.php`), a Framework table mapping each part to its Laravel Go package and saying which have none (run on the Laravel fixture by its tests and on the laravel-go demo's app, 2026-12-04). |
| `bridge <repo> <unit>` | Works for Python and TS/JS functions. Reads the unit's exports through the language plugin and writes the port module: `go.mod`, `go-anything.json`, stubs in `port/port.go`, the generated `main.go`, `wire.go` and `goany/goany.go`, and the wrapper the original's callers load. Classes, generators, callables and `**kwargs` stay in the original, each with its reason. |
| `build <module>` | Works. Builds the C shared library into `build/` (a wasm bridge: `build/<lib>.wasm`). |
| `build --profile android` | Works for Java and Kotlin units (DECISIONS 29): one JNI library per ABI (arm64-v8a, armeabi-v7a and x86_64 by default; x86 with `--abi`) into `jniLibs/<abi>/`, built by Go for GOOS=android with the NDK's clang, API 26 or higher, the JNI entry point and the two C symbols checked with `llvm-nm`, 16 KB LOAD alignment of the 64-bit libraries checked with `llvm-readelf`. NDK discovery: `--ndk`, `ANDROID_NDK_HOME`/`ANDROID_NDK_ROOT`, the newest complete NDK of `ANDROID_HOME`/`ANDROID_SDK_ROOT`, the usual SDK folders. Run on 2026-12-04 with NDK 28.2.13676358 for arm64-v8a, x86 and x86_64 (armeabi-v7a only by hand, `go build` with the same flags). |
| `record` / `diff --profile android [--device S] [--jni-libs D]` | Works for Java and Kotlin units: the original (record) or the wrapper over the library built for the device's ABI (diff) runs under ART on a connected device, dexed with the SDK's d8 and started with `app_process` through adb; `diff` refuses a missing or stale `jniLibs` library. Run on 2026-12-04 on an emulator (AVD `Medium_Phone_API_37.0`, system image android-37.0 google_apis_playstore, arm64-v8a): the Java fixture recorded 489 cases and the Kotlin fixture 197, and both ports diffed under ART. A port written against the desktop JVM differed there in 6 cases, all whitespace splitting (ART's regex `\s` is Unicode, docs/pitfalls.md); with `strings.Fields` every case matched. Never run on a physical device. `bench` has no Android profile. |
| `bridge --kind wasm` | Works for TS/JS units (DECISIONS 28): the port as a WASI module (`GOOS=wasip1`, `//go:wasmexport`), run by `index.cjs` with no package. `record`, `diff`, `gate` and `enable`/`disable` work against it; run on the TS fixture by the harness tests (every recorded case matches, four planted bugs refused, the callers run it, `enable` switches it in place) and by hand through the CLI on `src/nums.ts` (227/227, `gate` passed with held-out inputs). Calls take the JSON wire only; `package` does not cover it. The default bridge is still the C shared library. |
| `record <module>` | Works for Python and TS/JS functions. Runs the original on generated inputs, the semantic traps and `--inputs`, and writes `cases.jsonl` with the arguments after the call and what was printed. |
| `diff <module>` | Works for Python and TS/JS functions. Replays every recorded case through the wrapper and reports where each first differs; exits 1 when any case differs. |
| Recording provenance | Works, run by its tests (`internal/recording`, `internal/gate`): `record` keeps the SHA-256 of each file of the unit and its imports (`file_sha256`) and the runtime it ran the original under (`runtime`) in `recorded-from.json`. A stale recording names the files (`changed: util.ts (imported); added: ...; removed: ...`), a change the 64-bit fingerprint misses is stale, and a recording without digests is judged by its fingerprint. `diff` and `gate` add a note, not a failure, when run under another runtime; recordings without `runtime` get none. The MCP `stale_recording` code matches the new message. The real probe was run on this machine for node, python3, cc, ruby, php, dotnet, pwsh, swiftc and cargo (java is not installed here: a failing probe records no runtime); JVM's "Picked up" line is skipped, tested with a fake `java` script. |
| Classes and methods | `bridge`, `record` and `diff` take a class of the unit across the bridge for Python and TS/JS: objects live in Go behind a handle, a recorded scenario is a constructor and a sequence of calls, and `diff` locates a difference at `call N`. `gate` passes on a unit with a class and its coverage line counts what the scenarios ran: run by tests on Python, and by hand on a TypeScript class and on a Python file with a class and a function, through `record`, `build`, `gate` and `enable` (2026-12-22). `error cases` and `panics` read the constructor and the methods of a class: run by tests on a Python and a TypeScript class with a stand-in for the harness, and by hand on both through `bridge`, `record`, `gate` and `enable` (2026-12-22). rust-anything reads functions only there. `enable` switches functions only: it lists a class it leaves in the original, and a unit with nothing else stops at "nothing to switch on" with the class named. Neither demo has a class. |
| Class state exploration | `record` explores the states of every TS/JS and Python class it records, breadth first (`--explore-states N`, default 100, 0 off; `--explore-depth N`, default 8), adds a scenario per checked transition and prints a line per class that names the bound that stopped it; `recorded-from.json` keeps the summaries under `explored`, and `gate` and `report` repeat them as a note. `explore.json` in the module folder sets constructor arguments, calls, ignored fields and bounds per class. The `explore` command and MCP tool print the states without recording (`--dot FILE` writes the graph). `gate`'s held-out check explores again with values from the seed. On the rust-anything LRU (TS and Python) it gives the same figures as rust-anything: 37 states, 370 checked transitions, 1143 scenarios, 1163 cases with `--cases 5`; the port that keeps the old order on `get` passes without exploration and fails 22 of 1163 with it. Run 2026-12-07 by `internal/harness/explore_e2e_test.go`, `internal/explore/explore_test.go` and `internal/gate/explore_test.go`. Differences from rust-anything: fresh values come from go-anything's own generator, so the values a seed draws differ; the original's file writes during exploration are not rolled back; `fuzz` explores with no `--node-arg`; `gate` uses the default bounds. |
| `refresh <module>` | Regenerates the generated side and the wrapper from the signatures in `port/port.go`. Run by its tests only. |
| `bench <module>` | Works. Times the recorded cases on both sides, crossing included, and leaves its rows for `report`. A port called once per item is still slower than its original on the two demos, whose functions are tiny: measured by the session that wrote the binary wire, under a loaded machine, about 6x slower on `demo/py-textkit` (14x before, over JSON) and about 2.4x on `demo/ts-textkit` (7x before). A batch is what makes a port faster than its original. `bench` does not time batches. |
| Binary wire | A call whose arguments have the declared shape crosses a third C symbol, `GoAnythingWire`, as compact bytes, with encoders and decoders generated per function in Go, Python and JS; any other call, and every class method, crosses the JSON wire with the same answer. See [wire.md](wire.md). |
| Batches | `bridge --batch fn:param` and `refresh --batch` give the wrapper a `<Fn>Batch` class: the items stay in Go, `run` maps them on all cores, `rank` orders them, and a port may define `<Fn>Index` to prepare the items once. On the batch fixture with 20,004 keys, from the end-to-end test logs: Python 5.3 to 5.7 ms for the original, 1.3 to 1.6 ms for the batch; TS 5.6 to 7.0 ms and 0.97 to 1.9 ms. `gate`'s `batch` check requires a batch to answer what calling its function once per item answers. |
| `bridge --as-json T` | Bridges a type parameter the app only fills with data as a JSON value. Run by its tests only. |
| `enable` / `disable <module>` | Works for Python and TS/JS. One marked block per original file rebinds the ported functions to the Go module; `GO_ANYTHING_UNIT_<NAME>=original` and `GO_ANYTHING_MODE=old` send calls back; `disable` gives the file back byte for byte; an enabled unit is still recorded, diffed and gated against the original. Both demos' `check.sh` do all of this. |
| `shadow <module>` | Writes the drop-in that runs both sides and returns the original's result. Run by its tests only. |
| `fuzz <module>` | Works. `--seed`, `--cases`, `--time`, `--keep`, `--generator`, `--json`. On `demo/py-textkit` with seed 7 it found no mismatch in 39 fresh cases. Each round explores every TS/JS and Python class again with values from the round's seed (`--explore-states`, `--explore-depth`); `TestFuzzExploresTheClassesAgainWithValuesFromTheSeed` finds the stale LRU port this way (run 2026-12-07). |
| `report <module>` | Works. Writes `report/REPORT.md`, `report/card.svg` and `report/report.json`. The card has no mascot. |
| `map <repo>` | Works. Every unit, its port module, cases, last diff and last switch. |
| `clean` | Removes port modules' build output; see `DECISIONS.md` for why it is not the reference's shared-cache command. Run by its tests only. |
| `record --from-tests -- <test command>` | Works for Python (`pytest`) and TS/JS (any runner): records every call the original's own test suite makes to the unit. Run by its tests only; the two demos have no test suite. |
| `record --pin-clock` | Works: `TZ=UTC` and a pinned clock and random numbers on the original's side, and a generated Go file that gives the port the same values. Run by its tests only. |
| `record --sandbox` | macOS (`sandbox-exec`): works, run by its tests. Linux (`bubblewrap`): written from the reference and never run. `doctor` does not check for either tool yet. |
| `profile <repo> -- <workload>` | Works for Python (cProfile) and TS/JS (node's CPU profiler): hot functions with their callers and units, what only waits, what to batch, and a warning for a short run. On the Python fixture workload it named the hot function first, did not advise porting the function that sleeps, and advised a batch for the leaf called 120,000 times. Compiled JavaScript with a source map is reported at the source and line the map names (`internal/profile/sourcemap.go`): run on 2026-12-07, `node dist/main.js` of the `testdata/fixtures/profile/tsc-project` fixture (a `tsc` build, `dist/` and its maps committed so tests need only node) shows `scoreAll` at `src/score.ts:11`, in unit `src/score.ts`, with "port it"; tests cover the mapped frame, a source on the map's `ignoreList` dropped as a library, each unusable map (missing, on the network, an index map, a source not on disk) left at the compiled file with the reason in `source_maps`, and a source edited since the build named. Maps are read from the `sourceMappingURL` comment only (a file or a `data:` URL); index maps and maps on the network are reported, not read. |
| `setup` | Registers the MCP server and the skill with Claude Code, Codex, Cursor, Gemini CLI, OpenCode and VS Code with GitHub Copilot, with `--dry-run`, `--agent`, `--remove`. Run against temporary home folders only, never against a real one. VS Code's settings (`~/.copilot`) were never read by a real VS Code. |
| `go -- <workload>` | The loop in one command: profile, pick the hot function, bridge, record, hand the port to an agent command (or write `TASK.md` and stop without one), build, diff, gate, bench, and `enable` only when all pass and the port is not slower as its callers call it. Run end to end on a Python and a TS/JS fixture by its tests, with scripts standing in for the agent. It has never been run with a real coding agent. When the workload runs compiled JavaScript (a `tsc` build) and no call was captured, it says why (calls are captured in the TypeScript source, which the workload never loads) and how to capture them; when Node cannot load the source as a module it suggests `record <port> --module <compiled script>`. `record --module <file.js>` is new in the same change: it imports the original from that JS file instead of the source (TS/JS units only; `go` itself still records from the source). Checked on 2026-12-07: `go --count 30 -- node dist/main.js` on the tsc fixture printed the message; `record --module dist/score.js` recorded the built script's answers. The "Node cannot load the source" suggestion is covered by a unit test of the message, not by a run that makes Node fail to load a real source. |
| `mcp` | Works: an MCP server over stdio. It answers `initialize` and lists one tool per step that exists; [docs/tools.md](tools.md) is generated from the same table, and a test fails when a command gains an option its tool lacks. |
| MCP result budget: `analyze`, `obligations`, `obligations_check`, `result` | Works. Over 32,768 bytes of compact JSON (`GO_ANYTHING_RESULT_BUDGET_BYTES`, `0` for off) the three tools answer with a summary view and `delivery` facts (`omitted`, each item's `at`, `result_id`, `next`); the complete result is kept 7 days in the user cache and `result` (tool and `go-anything result <id>`: `pointer`, `match`, `offset`, `limit`) reads any part of it. `detail: "complete"` / `--detail complete` (the CLI's default) gives everything. Run by its tests and by hand; measurements in [result-budget.md](result-budget.md). |
| `app record` / `app replay` | Works for command-line apps in any language (run as a command): exit code, stdout, stderr, files written and removed, normalizers, `--fresh`. Run on Python, Node and shell fixture CLIs by its tests. With `--http`, HTTP servers too: status, headers and body, content types compared as media types. Run on Python and Node fixture servers by its tests. A request path goes out byte for byte, one that starts with `//` included (it used to go out as an absolute-form `GET http://…`; found by the Spring demo, fixed 2026-12-07 with a test). Side effects (`--effects`, `--effect-env`, `--db-dump`), `app front-door`, `app wire`, `app drift`, `app lift` and `app shadow` are registered. `app record --sandbox` runs the original with no network and the repository read-only (macOS: run by its tests, loopback kept for `--http` and the effect sinks; Linux: refuses `--http` and `--effects` with it). `app front-door --library` writes a Go module listing a library's public API; wiring a library's units through it is not built. See [whole apps](whole-apps.md). |
| Laravel → Laravel Go | `obligations` reads PHP with three detectors (Laravel routes, artisan commands, `env()` reads), closed-world, each refusal tested with a planted case. `app front-door --laravel-go` makes `go/app` a Laravel Go app (`go.laravel.com` v0.2.0) that answers the ported routes and hands every other request to the PHP app; `app replay` reports the fallback per route (from `go/OBLIGATIONS.json`); `app lift` lifts it and refuses while a case falls back or code still reaches the original; `app wire` refuses it. Run end to end on 2026-12-04 by `demo/real-world/laravel-go/check.sh` (below) and by the front door's tests (generation, refusals, the lift on a copy; the build is not in the tests, it needs the Laravel Go module). See [Laravel → Laravel Go](laravel.md). |
| Spring Boot → Go | `analyze --whole-app` recognises a Spring Boot app (a build that uses `org.springframework.boot` and a `@SpringBootApplication` class) and adds a Framework table mapping each part to the standard library or a named Go package, the parts with none first; Spring's own packages and the units blocked on them are the framework decision's. `obligations` reads Java with two detectors (`java-spring-routes`: controller mappings under the class prefix; `java-spring-env`: `System.getenv`, `@Value` placeholders and `Environment` lookups by their relaxed-binding variable), closed-world, each refusal tested with a planted case. `app front-door --spring` makes `go/app` a server on `net/http` (no dependency) whose `http.ServeMux` answers the ported routes and hands every other request, and every one the mux would redirect on its own, to the jar; `app lift` lifts it; `app wire` refuses it. Run end to end on 2026-12-07 by `internal/lift`'s Spring test and `demo/spring-notes/check.sh` (56/56 at 100% fallback, 56/56 at 0% once ported, lifted, 56/56 with the original hidden), with a JDK-only stand-in for the jar, and by `demo/real-world/spring-payroll/check.sh` on a real Spring Boot 3.5 jar (spring-guides/tut-rest's `nonrest`, built with Maven): 164/164 at 100% fallback through a fresh front door, 164/164 at 0% once ported, lifted, 164/164 with the jar hidden. See [Spring → Go](spring.md). |
| `gate <module>` | Works against the real bridge and harness for Python and TS/JS. Runs gofmt, go vet, staticcheck (when installed), go test, the unsafe audit, nothing unported, size, the cheat guard (`literals`), `runtime`, `spawns`, the tests baseline, a recorded failing case per error path, no panic or dropped error where the original returns an error, build, API, behavior, held-out inputs, the recording checks (stale, altered, missing `recorded-from.json`, shrunk, dropped) and accepted diffs. What `bridge` generates (`main.go`, `wire.go`, `goany/goany.go`) is left out of the checks about the port's own code, and a changed copy of it fails `generated`. `panics` type-checks the port (go/packages) and reports a dropped value only when it has type `error`: a comma-ok form or `b, _ := v.AsBool()` is not one; if the port does not type-check the check fails. `size` allows one unit a larger port by decision: an ADR in `go/DECISIONS.md` that names the unit, and a `[[size]]` entry in `go/obligations-decisions.toml` (same format as rust-anything's, read strictly); gate prints the ADR and its reason in the check and in a note. staticcheck runs with its default checks except ST1005, because a port's error text is "Class: message" and a plain JavaScript `Error` has the class `Error`. A missing go.sum and govulncheck findings only warn. |
| `selftest` | Works. Bridges a built-in original (Python, TS/JS) with the language plugin and `bridge.Scaffold`, records it with the real `record`, plants the reference's 17 bugs and runs each through the real build, `diff` and `gate`. A language whose toolchain is missing is listed as not run. |
| `log <repo>` | Works. Reads `go/audit.jsonl`, with `--json`; every `gate` appends a line. |
| `internal/core`, `internal/jsonv` | Skeleton (M0). Contracts and the case format. Their tests run under `go test ./...`. |
| `internal/syntax` | Skeleton (M0). tree-sitter wrapper. Its tests run under `go test ./...`. |

Every other command is not built and not registered yet: running it gives the unknown-command error
from the command line.

Two units have been taken through the whole loop and pass `gate`: [demo/py-textkit](../demo/py-textkit/README.md)
and [demo/ts-textkit](../demo/ts-textkit/README.md), the originals of rust-anything's two textkit
evals (62 and 53 lines). They are small, so Python and TypeScript/JavaScript are "tested" in the
README's sense, not "verified": no library someone uses in production has been ported yet.

### Fixed after v0.2.0

The five bugs of [ROADMAP](../ROADMAP.md) item 1, each with a test that ran in the session that fixed
it (2026-12-05):

- Python: an `async def` stays in Python ("async: calling it returns a coroutine"), and so does a
  function that returns a `lambda` or one of its inner functions (a port returning a constant
  would have passed `gate`). A function that only uses a lambda or an inner helper is still bridged.
- Discovery reads the `#!` line of a file with no extension: `python`/`python3`, `node`/`bun`/`deno`,
  `ruby`, `php` and `pwsh` scripts are source files of their language, for `analyze`, detection and
  `obligations` (an executable Python CLI was a TS library before). PowerShell discovery still skips
  `bin/`, as it does for every file.
- `go/obligations-source.toml` (rust-anything's `rust/obligations-source.toml`, its PR #1504): `lang`
  forces the language of `obligations`, `obligations --check` and `app lift`; `entry` names
  executables read for their surface and error paths even when ignored or extensionless (the app
  then counts as a CLI; their functions are not exports); `commands` and `flags` list what no
  detector sees. Parsed strictly, every fault at once. `obligations --check --lang X` is accepted
  when the file says `lang = "X"`, and points to the file otherwise.
- C: printing through `putc`, `fputc`, `dprintf`, `vfprintf`, `vdprintf`, the `_unlocked` and wide
  forms keeps the function in C as `printf` does (`ops->putc(c)` does not count); `getenv`,
  `secure_getenv`, `gethostname`, `getpid`, `getppid`, `getlogin`, `getuid`, `geteuid` and `getcwd`
  keep it as reading the environment, with or without a space before the parenthesis.
- Not part of item 1, begun from item 2: the Python and TS/JS clock, randomness and environment lists
  are wider (Python `time.localtime`, `strftime`, `ctime`, `perf_counter`, `datetime.datetime.now`,
  `os.urandom`, `os.getpid`, `getpass.getuser`, `tempfile.gettempdir`; TS/JS `process.hrtime`,
  `crypto.randomInt`, `os.tmpdir`, `os.userInfo`, `process.pid`), and a space before the
  parenthesis (`time.time ()`) no longer hides a call.
- ROADMAP item 2, the rest (2026-12-05, each language with rust-anything's test cases, run in
  that session's package tests): C reads the clock through `clock_gettime`, `gettimeofday`,
  `timespec_get`, `random`, `arc4random*`, the rand48 family and `rand_r` (a C function that takes
  nothing and calls one now stays in C, which it did not before); C# `Environment.TickCount`,
  `Stopwatch` timestamps, `DateTimeOffset.Now`, `Environment.ProcessId`/`ProcessorCount`/`OSVersion`,
  `Path.GetTempPath`, `Directory.GetCurrentDirectory`, `AppContext.BaseDirectory`, and names written
  under `System.`, `System.IO.`, `System.Diagnostics.` or `global::System.` in full; Swift
  `arc4random*`, `drand48`, `CFAbsoluteTimeGetCurrent`, `DispatchTime.now`, `mach_absolute_time`,
  `NSHomeDirectory`, `NSTemporaryDirectory`, `NSUserName`, `NSFullUserName`, `getenv` and
  `FileManager.default.temporaryDirectory`, a generic `Set<T>`/`Dictionary<K, V>` or one built by a
  call as hash ordered, and the file scan lists these risks once per line; Java and Kotlin
  `ThreadLocalRandom`, `SecureRandom`, `java.util.Random`, shuffles and random picks, the default
  locale, time zone and charset (Kotlin keeps a function that reads them; Java lists them in its
  file scan, which now has the environment and clock lists); Java `Set.of`, `Map.of`, `copyOf`,
  `ofEntries` and the unordered collectors (`toSet`, and `toMap`/`groupingBy` without an ordered
  map) as hash ordered; Ruby `Dir.tmpdir`, `Dir.mktmpdir`, `Socket.gethostname`, `Process.pid`/`uid`,
  `Gem.user_home`, `.shuffle`, `.sample`, and `Time.new` only with no arguments (`Time.new(2000, 1, 1)`
  is a fixed date); a Ruby clock read keeps a function only when it takes nothing, as in the
  reference; PHP `gmdate`, `idate`, `getdate`, `localtime`, `mktime`, `gmmktime`, `strtotime`,
  `gettimeofday`, `shuffle`, `str_shuffle`, `array_rand`, `random_bytes`, `lcg_value`,
  `sys_get_temp_dir`, `getmypid`, `getmyuid`, `get_current_user`, `php_uname` (a PHP function that
  takes nothing and reads the clock now stays in PHP; a method reached through `->` or `::`, also
  with blanks after it, is not the global function); PowerShell only `[datetime]::Now`, `UtcNow`
  and `Today` (and the `System.` and `DateTimeOffset` forms) among the static members, a time-only
  `[datetime]::Parse`, `ParseExact` or `[datetime]'17:30'` cast, and `[datetime]:: Now` with a
  space. Rust, which the reference has no source language for, gets lists after its Go ones:
  `std::env::var`, `env::temp_dir`, `process::id` and the like keep a function, and so do
  `SystemTime::now`, `Instant::now`, `rand::random`, `thread_rng`, chrono's `Utc::now` and
  `Uuid::new_v4` in one that takes nothing. In every language a space before the parenthesis
  (`time ()`) no longer hides a call.
- The Python `$codepoints` wire marker (rust-anything #1504 part 2, [wire](wire.md)): a Python
  string with a high surrogate directly followed by a low one records and crosses as its code
  points, so `"\ud800\udc00"` decodes as two code points and not as `"\U00010000"`; the record
  driver, the wrapper and `goany.String` read it, and `$utf16` recordings decode as before. Tested
  in the driver, wrapper and goany tests (2026-12-05).
- ROADMAP 1b: `refresh` (and `bridge`'s batch index lookup) reads the port package as `go build`
  does: every non-test `.go` file of `port/` whose build constraints hold, all of one package, not
  `port/port.go` alone. A port split over files (the ESLint demo's report-go, whose functions are
  in `port/report.go`) refreshes; it failed with "binds no function or class" before. Tested with
  a split port that also has a `_test.go` and a `//go:build ignore` file; report-go refreshed and
  its check.sh passed (2073/2073 cases, gate passed) on 2026-12-05.
- The Python wrapper's panic class is private (`_GoPanic`, still named `GoPanic` in tracebacks
  and recordings), so an export of the original named `GoPanic` no longer replaces it: a Go panic
  raised the export's function before. The module offers `GoPanic` only when no export, batch
  class, class or kept function has that name. The Ruby wrapper refuses a module function of a
  top-level module named `GoPanic` (the class every Ruby wrapper raises and the drivers rescue),
  naming `--keep`. The JS, Rust, Java, Kotlin and C# wrappers have no clash: JS and Rust name a
  panic by a string, and Java, Kotlin and C# keep the class in their own package or native class.
  Tested with python3 and in the Ruby wrapper tests (2026-12-05).
- ROADMAP 6, the small part: `doctor` in a repository with a Laravel Go front door (`go/app/go.mod`
  requiring `go.laravel.com`, found from the folder or a parent) adds a `laravel-go` row with the
  pinned version and the latest release from the module proxy (`/go.laravel.com/@latest`, 3 s
  limit). It is optional and always ok; offline or with `GOPROXY=off` the latest is skipped.
  Tested with a fake proxy; run in demo/real-world/laravel-go on 2026-12-05, where the proxy gave
  v0.2.0, the pinned version.
- ROADMAP 6: `app drift` in a repository with a Laravel Go front door (`<repo>/go/app/go.mod`)
  adds a `Laravel Go:` line to its output, its JSON (`laravel_go`) and `drift-report.md` when
  the module proxy has a newer `go.laravel.com` than the one pinned. It never counts as drift,
  and offline it is left out. Tested in the drift and doctor tests (2026-12-05).
- ROADMAP 6: `.github/workflows/laravel-go-latest.yml` runs the Laravel Go demo on ubuntu every
  Monday and on `workflow_dispatch` (optionally with a version), with PHP 8.3, composer and
  sqlite3, after moving the ported `go/app` to the latest `go.laravel.com` from the module proxy
  (`LARAVEL_GO_VERSION` in check.sh). `LARAVEL_GO_VERSION=latest sh check.sh` passed locally
  (58/58 at every step, on v0.2.0, the latest) on 2026-12-05; the workflow itself has not run yet.
- **The weekly `laravel-go-latest` runs from 2026-12-05 to 2026-12-22 were green and had not passed.** The
  step's last command hid the check's exit status. Each run passed 0 of 58 cases on ubuntu, because the
  recorded database dump held three lines that ubuntu's `sqlite3` does not print. The dump leaves them out
  now, the 58 cases were recorded again (only those lines changed), and the job fails when the check
  fails. `check.sh` passed all five steps on macOS on 2026-12-22.
- ROADMAP 6: `setup` run in a Laravel app (`laravel.Detect`: composer.json requires
  `laravel/framework`, with `artisan` or `routes/*.php`) ends its output with a pointer to Laravel
  Go's own agent skills (the `.agents/skills` folder of github.com/laravel/go; JSON
  `laravel_go_skills`) and installs none of them; the Laravel skill page says the same. Tested in
  the setup tests (2026-12-05).
- Tests: the Java and Kotlin tests of internal/cli, internal/app and internal/profile skip, with
  the reason, when `javac` or `java` is macOS's stub without a JDK (or a JDK older than 22): their
  helpers ask `doctor.JDKTooOld`, as internal/shadow and internal/harness did (kotlinc counts as
  java). Checked with stub `javac`/`java` on PATH, and passing with the JDK, on 2026-12-05.
  internal/codegen keeps its `javac -version` check (it cannot import doctor, a cycle).
- `selftest` has three more rows that check what `bridge` keeps, with no harness: a Python function
  returning a `lambda`, one returning its inner `def`, and a C function printing with `putc`.
  The Python rows run after Python's table. C has no built-in original, so `selftest --lang c`
  is still an error and its row runs only when named: `selftest --only bridges-a-putc-printer`
  (the ids are `bridges-a-closure`, `bridges-an-inner-def`, `bridges-a-putc-printer`).

## How it was checked

Android and the wasm bridge, on 2026-12-04, on macOS (arm64) with Go 1.27.4, JDK 27, Node 26 and the
Android SDK already on the machine (NDK 28.2.13676358, build-tools 36.0.0, an emulator with the
android-37.0 arm64-v8a image), on branch `claude/angry-khorana-7abfdc`: both gofmts printed nothing,
`go vet ./...` passed, and `go test -count=1 -timeout 90m ./...` with the emulator running passed in
63 of 64 packages. The one failure, `internal/cli`'s `TestDocsToolsMdMatchesTheToolTable`, came from
`docs/tools.md` regenerated after that run had started; `internal/cli` and `internal/mcp` then passed
again. Run, not only compiled: the Android build for arm64-v8a, x86 and x86_64, on-device record and
diff (Java and Kotlin), and the wasm loop and `enable`. armeabi-v7a was built only by hand
with the same flags; nothing ran on a physical device.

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

On 2026-12-02, on the same machine, on branch `claude/m1-gate-bdb900` after merging `main`:

- `gofmt -l .` printed nothing, `go vet ./...` passed and `go test -count=1 ./...` passed in every
  package.
- `go run ./cmd/go-anything selftest` exited 0: Python and TS/JS, 17 bugs each, 15 caught and the
  correct port passed in both; `prints-extra-output` is the documented gap. Every other language
  was listed as not run ("no built-in original for ... yet").
- The gate tests scaffold a Python original with `bridge.Scaffold`, record it, build it and require
  `gate` to pass every check with the real harness, then fail each of 13 planted cheats.

On 2026-12-02, on the same machine, with the four M1 areas merged:

- `go-anything analyze` printed a plan for the Python fixture (`testdata/fixtures/analyze/python`)
  and for the TS/JS fixture (`testdata/fixtures/analyze/mini`), and `--json` printed the
  `go-anything/analyze@1` report.
- On a copy of the Python fixture: `bridge . src/textkit/` wrote the port module through the real
  Python plugin (6 functions to port, 5 exports kept in the original with their reasons); `record`
  wrote 1,253 cases; `build` produced the shared library; `diff` on the unported stubs reported
  1,253 of 1,253 cases differing and exited 1; `gate` on the same stubs failed and exited 1.
- The harness tests (`go test ./internal/harness`) bridge, record, port, build and diff a Python
  and a TS/JS fixture: a correct port matches every case, and each planted wrong port is refused.

On 2026-12-02, after the `panics` and `size` changes: `go run ./cmd/go-anything gate go/textkit-go`
in `demo/py-textkit` passed every check and exited 0 (size 405 lines for 62, 6.5x, allowed up to 7x by
ADR-001); `go test -count=1 ./...` passed in every package; `selftest` exited 0.

On 2026-12-02, on the same machine, with the gate fixes merged (`panics` judged by types, size
decisions, staticcheck without ST1005):

- `go test -count=1 ./...` passed in all 23 packages.
- `demo/py-textkit/check.sh` exited 0: `diff` matched 2,416 of 2,416 recorded cases with error
  messages compared, `gate` passed every check (`size` at 6.5x under the unit's size decision,
  ADR-001), and `cli.py`, unchanged, printed the same bytes for 2,099 calls from the original and
  from the Go port.
- `demo/ts-textkit/check.sh` exited 0: `diff` matched 2,379 of 2,379, `gate` passed every check
  including 200 fresh and 200 perturbed held-out inputs, and `cli.ts`, unchanged, printed the same
  bytes for 1,236 calls.

On GitHub, on commit `420a71d`, the `ci` workflow's two Linux jobs passed: `test` (gofmt,
`go vet`, `go test`) and `demos` (both `check.sh` scripts, with go-anything and the ports built by
Go 1.25). The first two runs of `demos` failed and each found something real: a recorded case
that depended on the toolchain's Unicode tables, then a port module whose `go.mod` asked for a
newer Go than the tool was built with. Both are fixed and listed under "Not yet" as limits.

On 2026-12-03, on the same machine, with M2 round 1 merged (classes, `refresh`, `bench`,
`enable`, `disable`, `shadow`, `fuzz`, `report`, `map`, `clean`):

- `go test -count=1 ./...` passed in all 30 packages after three integration fixes: a merge
  conflict between the classes and switching areas, `fuzz` not passing node arguments, and
  `bench` timing the port on both sides of an enabled unit.
- Both `demo/*/check.sh` exited 0 with their new steps: `enable`, `cli` unchanged printing the
  same bytes, the unit's switch sending calls back, `gate` passing while enabled, and `disable`
  leaving the original byte for byte what it was.
- On `demo/py-textkit`: `map .`, `bench`, `fuzz --seed 7 --cases 50` and `report` ran as the table
  above says.

On 2026-12-03, with the gate area's second pass merged:

- `gate` gained `coverage` (how many of the original's lines the recorded cases ran, measured
  by running the original under a coverage tool), `--accept-dropped`, and the committed tests
  baseline. On the two demos it reports 59 of 59 lines for `textkit.py` and passes.
- [docs/parity/gate.md](parity/gate.md) lists every check, flag and message of the reference's
  `gate` and every reference test of the gate, selftest, audit, rules and doctor modules, with
  what each became here. Tests whose behavior differs in another area are skipped with a message
  that starts with `PENDING` and names the difference; they are the work list below.
- The exit status follows the reference now: 1 when a command's answer is "no" (`diff`, `gate`,
  `fuzz`, `selftest`), 2 when a command fails.
- `go test -count=1 ./...` passed in all 31 packages (over ten minutes now), and both
  `demo/*/check.sh` exited 0.
- On GitHub, on commit `8ea894d` (M2 round 1), both Linux jobs passed.

On 2026-12-03, with `record`'s options, `profile`, `setup` and `mcp` merged:

- `go test -count=1 ./...` passed in all 38 packages, `selftest` exited 0 (30 caught, 2 known
  gaps, the correct port passed) and both `demo/*/check.sh` exited 0.
- One integration fix: `record` now reads the words after `--` as the test command, and the
  `record` MCP tool put the module there. A test that compares every command's options with its
  tool's arguments caught it.
- By hand: `mcp` answered `initialize` and `tools/list`; `setup --dry-run` with a temporary home
  listed what it would write and wrote nothing; `profile . -- python3 bench.py` on the fixture
  printed the report the table above describes.
- On GitHub, on commit `a5bfc66`, all three CI jobs passed, the macOS one for the first time.

On 2026-12-03, on branch `mimo-tasks`: `gate` now refuses a `cases.jsonl` that is a link out of
the port module (the check was already there; its parity test ran instead of skipping), and it puts
back the recording an interrupted `fuzz` left in `.go-anything/fuzz-restore/` before reading it.
`go test -count=1 ./internal/gate/ ./internal/fuzz/` passed.

Known and not fixed yet, found by the parity tests and by running the demos:

- `apphttp`'s test of a ready request that never answers 2xx fails on GitHub's macOS runners only:
  the server is reported as not listening within the ready timeout (2s, then 10s), where it
  listens at once on a Mac by hand and on Linux CI. The test is skipped there until it is understood.

On 2026-12-03, with the five new source languages merged, each demo's `check.sh` exited 0 on this
machine (macOS arm64): `demo/ruby-shellwords` 671/671 cases, `demo/c-musl` 1,310/1,310,
`demo/php-xml-util` 2,244/2,244, `demo/swift-argparse-strings` 759/759, `demo/rust-strsim` 944/944,
each with `gate` passed. `rust-strsim`'s `gate` first failed on one fresh input of `jaro_winkler`, a
fused multiply-add on arm64 (see [pitfalls](pitfalls.md)); the port now rounds the product first.

On 2026-12-07, on branch `claude/mcp-result-budget-b0a7f8`, the MCP result budget (see the table row and
[result-budget.md](result-budget.md)): `gofmt -l .` printed nothing, `go vet ./...` was clean, and
`go test ./internal/cli ./internal/mcp ./internal/delivery ./internal/jsonv` passed (the whole `./...` was not
run). By hand, with the built binary's `mcp` server on a 1,519-file ESLint checkout (a local copy, not in this
repository), the answer the model reads went from 110,597 bytes (`analyze`), 380,339 (`obligations`) and 324,044
(`obligations_check`) to 14,284, 23,971 and 23,633 bytes; on `demo/real-world/eslint-go` `obligations` went from
34,838 to 26,469 and `analyze` (13,790) and `obligations_check` (5,526) were under the budget and unchanged.
Not done: the reference's `tests/delivery.rs` end-to-end file is covered by `internal/mcp/result_budget_test.go`
and `internal/cli/cmd_result_test.go`, not ported line by line, and no agent client was run against it.

On 2026-12-04, on branch `claude/infallible-lamarr-d02967`, three CI failures on `main` (run
47208917652) were fixed:

- TS coverage was nil on Node 24 (the runners' Node): go-anything passed
  `--experimental-transform-types` to every run, and a file Node transforms comes with a source map,
  which coverage leaves out. Coverage runs now only strip types and transform only when Node cannot
  load the file otherwise, as the reference does. The coverage tests and `internal/harness`,
  `internal/recording` passed here with Node 24.23 and Node 26.8.
- The runners' JDKs are older than the 22 the FFM wrapper needs: CI now installs Temurin 25, and
  the Java and Kotlin FFM tests and selftest's plants skip with the reason on an older JDK (checked
  here with JDK 21 and 27). The Java shadow test loaded the cgo header `libjdk_go.h` on Linux.
- The PowerShell fixture port kept `İ` in `[a-z]` as pwsh does on macOS; it now asks pwsh, as the
  reference's test does (passed here with and without `DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1`,
  and in Linux containers with pwsh 7.4 and 7.6).

Known and not fixed: on GitHub's Ubuntu runners, pwsh with a Go library loaded sometimes dies of a
segmentation fault in the middle of a `diff`, on a different case each time and more often under
load. It was not reproduced on macOS or in Linux containers (arm64, and amd64 under emulation), and
`GODEBUG=asyncpreemptoff=1` does not stop it. The PowerShell end-to-end test runs `diff` again
when its driver dies of a signal; a user's `diff` reports the crash as the case's outcome.

On GitHub, run 47267357608 on that branch passed all three `ci` jobs: `test` on Ubuntu and on
macOS (with Node 24 and JDK 25), and `demos`.

On 2026-12-04, on branch `claude/sharp-hofstadter-aad05e`, every parity row marked not
applicable (except Android and wasm) was reviewed; the rows with a Go counterpart were ported and
the behavior implemented where it was missing, each run by its tests in that session:

- `record`, `bench` and `fuzz --resolve-from <folder>` (and the tools' `resolve_from`): a TS/JS
  original's npm imports its tree has not installed resolve from that folder's node_modules.
- `map --json` says per port whether it is `enabled` and the `port` version it saw.
- `gate` on a unit `app lift` folded into the app runs the source and recording checks and a
  `lifted` check (believed only while `go/app/original` and every `original.` call are gone),
  not `build`, `api` and `behavior`. `coverage` honours waived and hand-bound obligations, and
  fails when `go/obligations-decisions.toml` cannot be read.
- The obligations registry lists the exports of every language, not only TS/JS and Python.
- Java and Kotlin follow the app state a unit reaches through helpers in other files, by
  qualified name; `bridge`'s refusal of a unit with nothing to cross lists each kept export and
  why. The Rust plugin keeps a function that writes to standard error.
- `--batch` is refused for Java, Kotlin, C# and Rust, whose wrappers have no batch class
  (DECISIONS 25). The C# codec builds an exception from (message) alone unless it is an
  `ArgumentException`.
- The module table has the reference's Java, C# and Kotlin rows; Gradle comments are stripped
  quote-aware; a Maven module, or a build script without sources, is Java; PowerShell `<# #>`
  help is not counted as code.

`docs/parity/{core,app,gate,plan}.md` end with what the review changed. Left not built, each a
row that stays not applicable: packaging a CLI front door (`package --bin`), wiring a library's
units through its front door (and lifting it), `bench` for Swift, a Rust original's `&mut`
parameters and `println!` (the Rust driver records neither), and Java and Kotlin batch classes.

Not checked yet: `go` with a real coding agent; `setup` against a real home folder; a port of a
library someone uses in production. The Linux sandbox has run in CI only (one test: a write
into the repository and a connection to this machine are both refused).

## Real-world ports

What has been ported of real applications, as [PLAN.md](../PLAN.md) lists them. Only the
prettier-go and eslint-go ports have speed figures (below).

[demo/real-world/json-server-go](../demo/real-world/json-server-go/README.md): the four pure
units of json-server at commit `89a34a4`. On 2026-12-03, on macOS (arm64) with Go 1.27.4 and
Node 26.8.1, `check.sh` cloned json-server, rebuilt go-anything and the four modules, and exited
0:

| Unit | Recorded cases | `diff` | `gate` |
| --- | ---: | --- | --- |
| `where-operators` | 257 | all match | passed |
| `parse-where` | 394 | all match | passed, `size` at 8.7x by ADR-001 |
| `matches-where` | 1,428 | all match | passed, `size` at 6.2x by ADR-002 |
| `paginate` | 858 | all match | passed |

What it showed about the tool, still open:

- `bridge` refuses all four units, and says only how many exports it kept, not why: it cannot
  see through a type from `node_modules` (type-fest's `JsonObject`), reads the value in a type
  predicate (`value is (typeof WHERE_OPERATORS)[number]`) as an unknown type, and keeps an export
  generic over a type parameter, with no counterpart of rust-anything's `bridge --as-json T`.
  The demo bridges each unit with `--exports`.
- `gate`'s held-out step generated nothing new for matches-where's two JSON-value parameters;
  the recorded traps carry the check there.

Not run yet: `service`, `app`, the lifted binary and the benchmark, which wait for M4; Prettier
after that.

[demo/real-world/prettier-go](../demo/real-world/prettier-go/README.md): Prettier 3.10.1 behind a
Go front door (JavaScript, TypeScript, JSON, CSS, SCSS, Less, Markdown, YAML and GraphQL ported,
and Babel's "Unexpected character" and "Missing semicolon" errors with Prettier's message and
code frame). On 2026-12-04 (macOS arm64, Apple M2 Pro, Go 1.27.4, Node 26.8.1) `check.sh --bench`
ran: `print-doc-go` 2,300/2,300 and `format-go` 107/107 with `gate` passed (`size` by ADR-007),
`app replay` 413/413 at 4.6% fallback (19 cases: TypeScript, postcss and json5 syntax-error traps
and 3 Markdown files; rust-anything's `prettier-rs` reports 7.9% on its 17,224 cases; this
corpus was at 16.5% before the Babel errors), and the benchmark on the 59 JS/TS files of ms,
Fuse.js and json-server, one process per file: 59/59 identical with no fallback, Prettier
5,007 ms, Go 363 ms (13.8x; measured on a machine shared with other sessions, load 11 to 14).
The Babel errors were checked on 14,316 cases made from Prettier's fixtures
(`scripts/error-cases.mjs`): 955 answered, all identical, none answered where Prettier formats.
`app lift` was not run (fallback is not zero).

[demo/real-world/eslint-go](../demo/real-world/eslint-go/README.md): the whole ESLint 10.15.0
port rust-anything made (its `eslint-rs`), from ESLint's JavaScript: acorn, acorn-jsx and
espree, regexpp, eslint-scope, code path analysis, eslint-utils, the linter core, the CLI's stdin
path with `json` and `stylish`, and the 90 rules, behind a front door. On 2026-12-04, on macOS
(arm64, Apple M2 Pro) with Go 1.27.4 and Node 26.8.1:

| Step | Result |
| --- | --- |
| `app record` | 11,149 cases (8,854 rule tests, 896 real-file runs, 1,099 core runs, 300 traps), in four batches |
| `app front-door`, `app wire` | the `lintStdin` unit (`go/eslint-stdin-go`) wired to `eslint` |
| `app replay --build` | 11,149/11,149, fallback 3.4% (383): 10,766 runs answered in Go |
| unit `diff` | 10,667/10,667 recorded `lintStdin` calls match |
| unit `gate` | passes on 10,667/10,667 calls, coverage 29 of 29 wrapper lines, held-out check off (`--held-out-cases 0`, ADR-007) |
| bench | 441 real files, one process per file: ESLint 68.30 s, the front door 3.50 s (19.5x); in process 2,207 ms against 1,135 ms (1.9x) |

What it showed about the tool, still open: one `app record` of all the inputs was killed (exit
137) and wrote nothing; `bridge` kept a plain CommonJS function without a reason (`--exports`
worked); `app wire` wrote the unit's `replace` path relative to a symlinked app folder and left
out the port's own dependency; the front door's flag table missed three recorded flags; `app
record` lower-cases case names; `gate`'s held-out inputs cannot be limited to a unit's domain
(run with `--held-out-cases 0`). Not done: `app lift`, which rust-anything did not do either.

[demo/real-world/laravel-go](../demo/real-world/laravel-go/README.md): a Laravel 11 RealWorld API
(yukicountry/realworld-laravel-layered-architecture, MIT, commit `49fb3b2`, with a four-line patch
for SQLite) moved to Laravel Go v0.2.0. On 2026-12-04 (macOS arm64, Apple M2 Pro, PHP 8.4.26,
Go 1.27.4) `check.sh` cloned it and ran: the PHP app 58/58 against its recording (58 requests, a
SQLite dump after each); a fresh `app front-door --laravel-go` 58/58 at 100% fallback; the ported
Laravel Go app 58/58 at 0% fallback; `obligations --check` with nothing blocking (one case binding,
137 waived obligations and six attested families, each an ADR in the demo; the 12 PHP exports, listed since PHP exports are read, are waived as the app's internals, as the reference's rule gives exports no exception for a server); `app lift`, then
58/58 against the lifted binary with `artisan` moved away. Ported in four steps, 58/58 at each:
fallback 91.4%, 53.4%, 32.8%, 1.7%, 0%. `app lift` on the first step was refused (53 of 58 cases
fall back). Benchmark (three runs, medians, load average 12 to 25 from other sessions): Laravel Go
3,173 / 9,233 / 20,907 requests per second on `/api/articles`, `/api/articles/{slug}` and
`/api/tags` against 1,317 / 1,411 / 1,623 for PHP's built-in server with 8 workers (2.4x, 6.5x,
12.9x); in process 2.8x, 3.3x and 6.4x. PHP-FPM and Octane were not measured.

## Not yet

What the M1 areas leave out, with the reference module each comes from:

- `analyze`: the nine other source languages (`lang/*`).
- `bridge`, `build`, `record`, `diff`: classes and methods, batches (`codegen_batch*`), the binary
  wire (`wire`), `refresh`, `record --from-tests` (`from_tests`), `--pin-clock` (`pin`),
  `--sandbox` (`process`). Android (`android*`) and the wasm bridge landed on 2026-12-04 (see above).
- `selftest`: one planted bug is not caught in either language, a port that prints extra output
  (`prints-extra-output`). `selftest` lists it as a known gap and still exits 0.
- `gate`, `selftest`, `audit`: ported, see above. Not in them yet: `--accept-dropped`, the `[[waive]]`
  and `[[attest]]` tables of the decisions file (only the entries' ADR, date and reason are checked),
  the `coverage` check, `batch_check`, the signatures of a class in `api` (the build checks them), the import closure in the
  recording's fingerprint (`recording.Fingerprint` does not follow it yet), and the `--node-arg` flag.
- `doctor` and `rules`: ported, see above. The reference's agent setup and MCP checks in `doctor`
  wait for M3.

Not built yet in the unit loop: the binary wire for class methods, `bench` timing batches, the
binary wire inside a wasm module, `package` for a wasm bridge, `bench --profile android`, and
`doctor` checking for the sandbox tool. `diff` checks custom batch indexes (`Batch
<Index> (<fn>):` lines, `batches` in `--json`); `gate` checks them with fresh items too, and
neither checks a default index (DECISIONS 13).

Added by the PENDING pass of 2026-12-04, each run by its tests in that session: `bridge
--end-state`, `--version --json` and the `go-anything/error@1` object on stdout for a failure
under `--json` (the stderr line still starts `go-anything:`, DECISIONS 12), `record`'s "Decoded
inside:" line, the goany runtime's UTF-16 indexing, `uint64` for Rust `u64`/`usize` and Swift
`UInt64`/`UInt`, non-UTF-8 paths and typed map parameters (DECISIONS 18). With the JDK (keg-only
Homebrew openjdk on PATH) and .NET, the Java, Kotlin and C# tests and the `java-jdk`,
`kotlin-string-similarity` and `csharp-protobuf` demos pass; without a JDK they skip, and
`selftest` lists the JDK as missing. `held-out` keeps a C unit's integer arguments inside their
parameters' C types (DECISIONS 19); `demo/real-world/ffmpeg-go/check.sh` passes again.

What the two demo ports showed about the tool itself, still open:

- `record` cannot guess the inputs of an untyped Python parameter or of a text format: on its own
  it recorded one successful call of `title_case` and two of `parseDuration`. Both demos give it
  `--inputs`. rust-anything infers no more than this; `record --from-tests` (M2) is the remedy.
- The Python plugin typed `format_number`'s `value` as `number`, which loses the difference
  between an int and a float; the demo overrides the exports with `bridge --exports`.
- A dict or object argument whose only key is a wire marker (`{"$num": "NaN"}`) is read as the
  value the marker stands for. rust-anything's wire has the same property.
- `gate` type-checks the port, so go-anything must be built with a Go at least as new as the
  `go` line of the port module's `go.mod`; otherwise `panics` fails and says so. The demos pin
  `golang.org/x/text` to a version that needs Go 1.25, the oldest Go this repository supports.
- A port's answer can depend on the Go toolchain's Unicode tables (15.0 in Go 1.25 and 1.26, 17
  in Go 1.27; Python 3.14 has 16). CI found one such case in py-textkit's `isidentifier`.
- `evals/` scores an agent that does the port ([evals](evals.md)). Its scorer was run on finished ports
  and on untouched copies (2026-12-22); no agent has been run through it yet.

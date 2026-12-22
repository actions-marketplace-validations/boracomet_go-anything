# Tools

Generated from the MCP server's tool list by `internal/cli/cmd_agents_test.go`; do not edit by hand (`UPDATE_TOOLS_DOC=1 go test ./internal/cli -run DocsToolsMd` rewrites it). Every tool is also a command with the same options.

## Analyze repository

Tool `analyze` · CLI `go-anything analyze`

Map a repository (Python or TypeScript/JavaScript): units, port order (waves), readiness, risks with file:line, the bridge each unit needs, and where to start: the best first ports.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `root` | string | yes | Repository root. |
| `lang` | string |  | Source language; detected from the repository when omitted. |
| `whole_app` | boolean |  | Plan a whole-app port: entry points and shape (cli, server, library), every dependency (imported or declared) with its Go fit, pieces in port order (units that import each other move together), and numbered decisions for the user, each with a recommended answer. |
| `package` | string[] |  | Plan only these packages (name or folder). The result's `scope` says how many files were planned and what was left out. |
| `include` | string[] |  | Plan only files matching these gitignore-style patterns. `**` plans everything. |
| `exclude` | string[] |  | Leave out files matching these gitignore-style patterns. |
| `detail` | string |  | How much to give. `auto` (the default): the complete result when its JSON fits the delivery budget (32,768 bytes, about 11,000 tokens; GO_ANYTHING_RESULT_BUDGET_BYTES sets it, 0 turns it off), otherwise its summary view with `delivery` facts, the complete result being kept for the `result` tool. `summary`: the summary view whatever the size. `complete`: everything in one answer whatever the size. |

## Scaffold port module

Tool `bridge` · CLI `go-anything bridge`

Write the port module of one unit, `<root>/go/<unit>-go/`: go.mod, go-anything.json, stubs to port in port/port.go, the generated cgo side (main.go, wire.go) and the wrapper the original's callers load (ctypes for Python, koffi for TypeScript/JavaScript). Never overwrites port/port.go. Read the repository's port rules (`rules`) before writing the port.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `root` | string | yes | Repository root. |
| `unit` | string | yes | Unit id from analyze, or a source file inside a unit to bridge on its own. |
| `lang` | string |  | Source language of the unit; detected when omitted. |
| `out` | string |  | The port module's folder; defaults to `<root>/go/<unit>-go`. |
| `name` | string |  | The module name; defaults to `<unit>-go`. |
| `kind` | string |  | TS/JS units: the C shared library loaded with koffi (default) or a WebAssembly module (GOOS=wasip1) that runs with no package. Other languages have their own bridge. |
| `force` | boolean |  | Write the generated files of an existing port module again (port/port.go is kept). Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `exports` | string |  | Read the unit's exports from this JSON file instead of the language plugin: {"files", "exports", "classes", "kept"}. |
| `keep` | string[] |  | Exports to keep in the original: `name` or `name: reason`. |
| `batch` | string[] |  | Batch classes, `function:param`: the function runs over many `param` values kept in Go, on all cores, in one call. A `<Function>Index` type in port/port.go replaces the default per-item loop. |
| `as_json` | string[] |  | Type parameters the app only fills with data (`T` in `paginate<T>(items: T[])`): bridged as JSON values instead of keeping the export in the original. |
| `end_state` | string |  | What the bindings are for once the port is done; ask the user before bridging. replace: the original is deleted after cut-over. bindings: callers keep importing it for good, so the bindings are public API. scaffold: the bindings are deleted at cut-over. |

## Regenerate bindings

Tool `refresh` · CLI `go-anything refresh`

Regenerate the port module's cgo side and its wrapper (the Python package or index.cjs) from the signatures in port/port.go, after changing them. A parameter the port now takes by pointer is changed in place and written back to the caller's object. Never touches port/port.go.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `batch` | string[] |  | Batch classes to add, `function:param`: the function runs over many `param` values kept in Go, on all cores, in one call. A `<Function>Index` type in port/port.go replaces the default per-item loop. |

## Record original behavior

Tool `record` · CLI `go-anything record`

Run the original functions on generated edge-case inputs (non-ASCII, emoji, -0, NaN, ...) plus optional extra inputs, and save the results as cases.jsonl: the behavior the port must match.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `cases` | integer |  | Generated cases per function (default 200). |
| `inputs` | string |  | JSONL file of extra cases: {"fn": name, "args": [...]}, plus "kwargs": {...} for Python arguments passed by keyword. |
| `float_tolerance` | number |  | Numeric code: floats match when they differ by at most this times the larger magnitude (absolute below 1), e.g. 1e-9. Saved with the port module for diff and gate; 0 removes it. Above 1e-6 needs allow_large_tolerance: it forgives differences that are not rounding. |
| `allow_large_tolerance` | boolean |  | Allow a float_tolerance above 1e-6. |
| `ignore_key_order` | boolean |  | Compare objects regardless of key order, now and in every later diff and gate; false saves the opposite. |
| `messages` | boolean |  | Compare error messages as well as error classes, now and in every later diff and gate. Off by default: a thrown error matches on its class only. false saves the opposite. |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `resolve_from` | string |  | TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed. |
| `allow_dropped` | integer |  | Let record leave out up to this many generated inputs it could not record (the original ended the run). Default 0: record fails and keeps the old recording. gate refuses a recording that dropped any. |
| `test_command` | string[] |  | TS/JS or Python: also record every call the original's own test suite makes to the unit's functions. The test command as words, e.g. ["npx", "jest"] or ["pytest"]; it runs in the original's folder. Cannot be combined with sandbox. |
| `pin_clock` | boolean |  | TS/JS and Python: true pins the clock and random numbers on both sides while recording and diffing (TZ=UTC, Date.now, new Date, Math.random; time.time, datetime.now, date.today, random), kept for later runs; false stops pinning. |
| `profile` | string |  | Record on this machine (default) or on a connected Android device (Java and Kotlin units). |
| `device` | string |  | Android device serial; picked automatically when only one is connected. |
| `sandbox` | boolean |  | Run the original with no network, its repository read-only and a CPU limit and, on Linux only, a memory limit: bubblewrap on Linux, sandbox-exec on macOS. Fails when the tool is missing rather than recording unsandboxed. Not with test_command or profile android. |
| `explore_states` | integer |  | TS/JS and Python classes: explore up to this many distinct states of each class (default 100; 0 explores nothing). Every method is called in every state reached, and each transition is recorded followed by the calls that tell the state it reaches from every other state, so a port that answers right but lands in the wrong state fails diff. record prints a line per class, and recorded-from.json keeps it as `explored`. |
| `explore_depth` | integer |  | The longest call sequence state exploration follows (default 8). |

## Explore class states

Tool `explore` · CLI `go-anything explore`

Explore every state a class of the original reaches (TS/JS and Python), breadth first: from the constructor, call every method on small shared arguments in every state found. A state is the instance's own fields and what each call answers there. Returns each class's states (by the shortest call sequence that reaches them, with their fields), transitions, per-method coverage, which bound stopped the search, and the number of scenarios `record` adds for them (`summaries`, `lines`). Reads `explore.json` in the module for chosen arguments and bounds; leaves the recording as it was.

Read-only, runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `class` | string |  | Only this class. |
| `states` | integer |  | Stop after this many distinct states of a class (default 100). |
| `depth` | integer |  | The longest call sequence to follow (default 8). |
| `dot` | string |  | Also write the state graph as Graphviz DOT to this new file, in a folder that exists (an existing file is refused). |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `resolve_from` | string |  | TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed. |
| `sandbox` | boolean |  | Run the original as record's sandbox does: no network, its repository read-only and a CPU limit and, on Linux only, a memory limit. |

## Build port module

Tool `build` · CLI `go-anything build`

Build the port module: its C shared library into build/ (go build -buildmode=c-shared), the one binary every source language loads, or its WebAssembly module for a wasm bridge. With `profile: "android"`, build the JNI library for Android ABIs into `jniLibs/` (Java and Kotlin units; needs the Android NDK).

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `profile` | string |  | Build for this machine (default) or for Android. |
| `abi` | string[] |  | Android ABIs; defaults to arm64-v8a, armeabi-v7a and x86_64. |
| `api` | integer |  | Android API level (at least 26; default 26). |
| `ndk` | string |  | Android NDK root; found from ANDROID_NDK_HOME or the SDK when omitted. |
| `jni_libs` | string |  | Where to install the Android libraries; defaults to `<module>/jniLibs`. |

## Diff port against recording

Tool `diff` · CLI `go-anything diff`

Replay cases.jsonl against the built port, called as the original's callers call it, and list mismatches. `comparison` says what was loosened (float tolerance, key order, error messages) and `recording` whether the recording can be trusted (changed original, edited cases, no fingerprint, dropped cases); a failed verdict sets isError and `verdict: "fail"`.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `ignore_key_order` | boolean |  | Compare objects regardless of key order for this run; false compares key order whatever record saved. |
| `float_tolerance` | number |  | Floats match within this tolerance for this run (the one saved by record otherwise). Above 1e-6 needs allow_large_tolerance. |
| `allow_large_tolerance` | boolean |  | Allow a float_tolerance above 1e-6. |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `all` | boolean |  | List every mismatch, not only the first 20 (the distinct differences always count them all). |
| `group` | string |  | Show the mismatches of one distinct difference, by the `id` the groups list. The verdict stays the whole diff's. Not with all. |
| `show` | integer |  | How many mismatches of group to show (default 5). Needs group. |
| `redact` | boolean |  | Mismatches as shapes only: where they differ, types, lengths and hashes, never values or arguments; safe to paste into an issue or hand to another agent. |
| `write_known_failures` | boolean |  | List every case that fails now in known-failures.txt, replacing it, while the port is under way. A listed case is still reported as a difference, never as a match: `known_failures` counts passing, known-failing and failing cases, and gate fails on a listed case unless it is given accept_known_failures. Refused when the port lacks a function or the recording cannot be trusted. Not with group. |
| `prune_known_failures` | boolean |  | Delete the entries of known-failures.txt that no longer fail (`known_failures.fixed` names them). |
| `profile` | string |  | Diff on this machine (default) or on a connected Android device, against the library built for its ABI (Java and Kotlin units). |
| `device` | string |  | Android device serial; picked automatically when only one is connected. |
| `jni_libs` | string |  | Android libraries folder to diff; defaults to `<module>/jniLibs`. |

## Profile a workload

Tool `profile` · CLI `go-anything profile`

Run a real workload (a command: a node or python3 script) under the language's profiler and rank the repository's hot functions by inclusive time, with their callers, call counts and advice: what to port together, which loops to batch, what is already compiled, and the time spent waiting on child processes, which porting does not shorten. Compiled JavaScript whose script names a source map (`//# sourceMappingURL=`, tsc's `sourceMap`) is reported at the TypeScript source and line the map gives; `source_maps` lists each such script with its sources, why one could not be used, and sources edited since the build. With `pprof`, import a local symbolized CPU profile exported by Pyroscope or Go (protobuf, optionally gzip) instead of running a workload. With `hotpath`, `root` is a finished port module, and the profile is of the functions inside the port on its recorded cases. Profile before porting: leaf functions called one at a time are slower in Go once each call crosses the bridge.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `root` | string | yes | Repository root. |
| `command` | string[] |  | The workload, run in root: ["node", "bench.mjs"] or ["python3", "bench.py"]. Required unless `pprof` or `hotpath` is given. |
| `lang` | string |  | Source language; detected from the repository when omitted. |
| `pprof` | string |  | Path to a regular file containing a symbolized pprof CPU profile (protobuf, optionally gzip). MCP uses stdin for JSON-RPC. Use the CLI to import from stdin. |
| `strip_prefix` | string |  | Map this profile source directory (for example `/app`) to the repository root. Only with `pprof`. |
| `hotpath` | boolean |  | Profile the functions inside the finished port module `root`, without the bridge: shares of the port's own time, not a comparison with the original. Not with command, pprof, strip_prefix or lang. |

## Run the hot-path loop

Tool `go` · CLI `go-anything go`

The hot-path loop in one call: profile the workload, pick the top portable function (the outermost loop), bridge it into `<root>/go/<function>-go`, record generated cases plus the calls the workload makes, write TASK.md, hand the port to `agent` (claude, codex, or a command reading the prompt on stdin), then build, diff and gate, and switch the unit on with `enable` only when every case matches, gate passes and `bench` shows it is not slower as its callers call it. Without `agent` it stops at `waiting_for_port`: port port/port.go as TASK.md says and call go again; finished steps are kept. Returns the stage (waiting_for_port, thin, mismatch, gate_failed, slower, on, passed), where `thin` means too few recorded cases to trust a port against and cases accepted through known-diffs.jsonl stop it at mismatch, the speedup, the pick, the steps and what to do next. TASK.md includes the repository's port rules (`rules`).

May overwrite files, runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `root` | string | yes | Repository root. |
| `command` | string[] | yes | The workload, run in root: ["python3", "app.py"]. |
| `agent` | string |  | claude, codex, or a command that reads a prompt on stdin. Omit to port it yourself. |
| `function` | string |  | Port this hot function instead of the profile's pick. |
| `lang` | string |  | Source language; detected from the repository when omitted. |
| `count` | integer |  | Generated cases per function (default 200); fewer come out for untyped parameters, and the outcome says how many were generated and how many captured. |
| `rounds` | integer |  | Agent turns: the port, then one per failing diff or gate (default 3). Needs agent. |
| `stop_on_repeat` | boolean |  | Stop at two consecutive complete failed comparisons with identical mismatches, port source and built library. The stage stays `mismatch` and the unit stays off; incomplete runs, wasm, batch checks, compile errors and gate failures are left to the turn limit, and a passing result is never reused. Needs agent. |
| `min_cases` | integer |  | Recorded cases that did not throw in the original, at least, before the port goes to the agent or is switched on (default 20); the stage is `thin` below it. |

## Switch a unit on

Tool `enable` · CLI `go-anything enable`

Switch a ported unit on (Python or TypeScript/JavaScript): one marked block in each original source file rebinds the unit's functions to the built Go module, for every caller, with no import changed. `GO_ANYTHING_MODE=old` or `GO_ANYTHING_UNIT_<NAME>=original` runs the original for one run. Refuses while recorded cases differ unless `force`, `partial`, or `only` names functions that match, and, as `gate` does, while the recording is stale, edited, empty or missing cases for an export, or while the last `gate` of exactly this port failed in `behavior`, `batch`, `canary` or `held-out`; `force` goes past those too and says so in the result `notes` and the audit log.

May overwrite files.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `only` | string[] |  | Switch on only these exported functions. |
| `partial` | boolean |  | Switch on only the functions whose recorded cases all match; leave the rest in the original. |
| `force` | boolean |  | Switch it on even when a check fails. Only the user decides this: refused unless they started the server with `--allow-loosening`. |

## Switch a unit off

Tool `disable` · CLI `go-anything disable`

Switch a unit off: removes exactly the lines enable added, leaving the source files byte for byte as they were.

May overwrite files.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |

## Write a report card

Tool `report` · CLI `go-anything report`

Write `<module>/report/REPORT.md`, `card.svg` and `report.json` for a pull request or README: the unit, recorded cases matched (diff), speedup call included (bench), whether it is on or off, and the machine. Builds first; a number comes from a bench run and is marked not measured when there is none.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `out` | string |  | Output folder; defaults to `<module>/report`. |
| `min_ms` | integer |  | Time the port first, with at least this many milliseconds per function and side, and report that fresh result instead of the one bench saved. |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `resolve_from` | string |  | TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed. |

## Benchmark port

Tool `bench` · CLI `go-anything bench`

Time the recorded cases on the original and on the built Go module, crossing the bridge included; speedup below 1 means the port is slower as its callers call it. With `compare` ([before, after]), compares two saved bench --json reports offline by function without running either program. Returns one row per function in `rows`.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string |  | Folder of the port module (holds go-anything.json). Omit when using `compare`. |
| `min_ms` | integer |  | Minimum measured time per function and side, in milliseconds (default 200). |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `baseline` | boolean |  | Time the original alone, before there is a port (TS/JS; nothing is built, no bench result is saved). Returns one row per function in `rows`, with `original_ns` only. Not with explain or batch_sweep. |
| `batch_sweep` | string |  | TS/JS: for one function with a batch (`bridge --batch function:param`), time the recorded calls across batch sizes: the original once per item against the port's batch class, in paired trials. Returns `rows` per size and `smallest_win`, the smallest size from which the batch keeps winning (null when none). Separate from the ordinary bench options. |
| `batch_sizes` | string |  | Up to 16 comma-separated sizes for batch_sweep, such as 1,2,5,10. Default steps through 1/2/5 multiples to the recording size. |
| `explain` | boolean |  | Say per function what the numbers allow to conclude and what to do about it; `rows` stays, and `explain` lists the lines. |
| `compare` | string[] |  | Two saved bench --json files ([before, after]) to compare offline without running either program. |
| `resolve_from` | string |  | TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed. |

## Fuzz port against original

Tool `fuzz` · CLI `go-anything fuzz`

Live differential test: generate fresh inputs from a new seed (the record generator, without the cases already recorded), run them through the original and the built port, and report mismatches the recording missed. Returns the seed to replay, counts, the first mismatches and, in `smaller`, the first one on the smallest input the search found; `keep` appends mismatching (or all) fresh cases to cases.jsonl so the next diff and gate check them. Works for Python and TypeScript/JavaScript ports.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `cases` | integer |  | Fresh cases per function in each round (default 200). |
| `seed` | integer |  | Seed of the first round; random when omitted (returned as `seed`). Later rounds count up from it. |
| `time` | number |  | Keep running new rounds until this many seconds have passed; one round when omitted. |
| `keep` | string |  | Append the mismatching fresh cases, or all of them, to cases.jsonl. |
| `generator` | string |  | Command that prints each round's inputs in record's --inputs format ({"fn": .., "args": [..]}), in place of the built-in generator; it runs with GO_ANYTHING_SEED and GO_ANYTHING_CASES set, so a seed replays it. A non-zero exit or a bad line fails the run. |
| `journal` | string |  | A shadow module's mismatch journal (the file GO_ANYTHING_SHADOW_JOURNAL named): replay its calls in place of generated inputs (no generator, seed or time with it). Each call runs twice through the original and is compared only when both answers agree; `keep` appends the ones the port still gets wrong. The result's `journal` counts the lines, the new calls, and those not compared because the original answered differently twice. |
| `explore_states` | integer |  | TS/JS and Python classes: in every round, explore up to this many distinct states of each class as record does, with argument values drawn from the round's seed (default 100; 0 explores nothing). Every transition is run followed by the calls that tell the state it reaches from every other state. The result's `explored` counts the fresh cases that came from it. |
| `explore_depth` | integer |  | The longest call sequence state exploration follows (default 8). |
| `sandbox` | boolean |  | Run the original with no network, its repository read-only and a CPU limit, as record's sandbox does; fails when the sandbox tool is missing. The port's side is not sandboxed. |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `resolve_from` | string |  | TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed. |

## Generate shadow module

Tool `shadow` · CLI `go-anything shadow`

Generate a drop-in shadow module that runs the original and the Go port side by side and reports mismatches; GO_ANYTHING_MODE=old|shadow|new switches at runtime.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `out` | string |  | Where to write the module; defaults to `<module>/shadow/`. |
| `sample` | number |  | TS/JS and Python: compare this share of calls (above 0, at most 1); the rest run the original alone. Every call when omitted. |
| `until` | string |  | TS/JS and Python: compare until the end of this UTC day (YYYY-MM-DD); after it the original runs alone, so a forgotten shadow stops costing calls. |
| `side_effects` | string[] |  | TS/JS and Python: exports or classes with side effects (writes, sends, charges). The original runs alone for them and the port is never called, so nothing happens twice. A name that is no export or class is refused. |

## Map the port

Tool `map` · CLI `go-anything map`

Port map of a repository: each unit of the original with the port module that ports it, its functions in Go and kept in the original, its cases and last diff, the units not ported yet in the order analyze suggests, every port whose original changed since it was recorded (`changed_upstream`: re-record it and diff), and each port's last switch from the audit log. Read-only; the CLI's `map --write` saves it as go/PORT_MAP.md.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `modules` | string[] |  | Folders with port modules kept outside the repository. |

## Read a kept result

Tool `result` · CLI `go-anything result`

Read a part of a complete result that was too large to give whole. A tool whose answer is over the delivery budget (`analyze`, `obligations`, `obligations_check`) gives its summary view and `delivery.result_id`; this tool reads the complete result it kept (for 7 days, in the user cache): `pointer` selects a part by JSON pointer (every item of a summary list has its own `at`), `match` keeps the items of a list whose fields have the given values, `offset` and `limit` page the list (`next_offset` is null on the last page). A list gives the items that fit the budget, each with its `at`; an object too large to give gives the outline of its keys. Read-only.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | yes | The 64 hexadecimal digits of `delivery.result_id`. |
| `pointer` | string |  | JSON pointer (RFC 6901) into the result, such as `/units/12` or `/obligations`; empty or omitted for the whole result. |
| `match` | object |  | Keep the items of the selected list whose fields equal these values, such as `{"family": "flag"}`. |
| `offset` | integer |  | The first item of the list to give (after `match`); the previous answer's `next_offset`. |
| `limit` | integer |  | At most this many items, fewer when the budget is reached first. |

## List what the original offers

Tool `obligations` · CLI `go-anything obligations`

List what the original offers, read from its source: exports, commands, flags, routes, environment variables and the places where it fails on purpose (schema go-anything/obligations@1). Read-only: nothing is written and nothing runs. Do not conclude that the original is listed in full: only exports can be `complete`; commands, flags, routes and environment variables are what the detectors recognised (a family no detector reads is `unknown`, never `none-found`), and only a person can attest them. Do not conclude that a listed obligation is ported, or that one with a case is right: the list says what to exercise, not that it was.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `lang` | string |  | Source language; detected from the repository when omitted. |
| `evidence` | boolean |  | Return the evidence (go-anything/evidence@1) instead of the ledger: each obligation linked to the recorded cases that exercise it, and the ones no case exercises with a candidate input. |
| `package` | string[] |  | List only these packages (name or folder), as `analyze` plans them. go/obligations-source.toml gives the scope when omitted; without either everything is listed. The result's `scope` says what was left out. |
| `include` | string[] |  | List only files matching these gitignore-style patterns. |
| `exclude` | string[] |  | Leave out files matching these gitignore-style patterns. |
| `detail` | string |  | How much to give. `auto` (the default): the complete result when its JSON fits the delivery budget (32,768 bytes, about 11,000 tokens; GO_ANYTHING_RESULT_BUDGET_BYTES sets it, 0 turns it off), otherwise its summary view with `delivery` facts, the complete result being kept for the `result` tool. `summary`: the summary view whatever the size. `complete`: everything in one answer whatever the size. |

## Check what blocks the lift

Tool `obligations_check` · CLI `go-anything obligations`

Say what blocks app_lift in a repository: obligations no recorded case exercises, families that are not complete and that nobody attested, expected-output files with a `...` line, and fallbacks no case or registry entry explains. Returns the standing (go-anything/standing@1) plus `clear`, `lift_blockers` (one sentence per group, with the command that unblocks it) and `closed_by_binding`: the obligations a person closed by hand in go/obligations-bindings.toml, with no ADR and whatever case they named (report them next to `waived` and `attested`). An open registry is the normal answer, not an error; a decisions or bindings file that cannot be read is an error. Read-only. `clear: true` means no listed blocker is left, not that the original was listed in full (an attestation is a person's word) nor that the port is right. Waiving an obligation, attesting a family and binding cases to an obligation by hand are decisions for a person, so there is no tool for them: ask the user, and never run `go-anything obligations waive` or `attest`, or write a binding, on your own to make this clear.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `detail` | string |  | How much to give. `auto` (the default): the complete result when its JSON fits the delivery budget (32,768 bytes, about 11,000 tokens; GO_ANYTHING_RESULT_BUDGET_BYTES sets it, 0 turns it off), otherwise its summary view with `delivery` facts, the complete result being kept for the `result` tool. `summary`: the summary view whatever the size. `complete`: everything in one answer whatever the size. |

## Sort the front door's fallbacks

Tool `obligations_fallbacks` · CLI `go-anything obligations fallbacks`

Read the fallback journals a generated front door wrote (set GO_ANYTHING_JOURNAL to a file when running it) and sort each distinct command line or request: refused by the original, already recorded, explained by the registry, or outside the registry (go-anything/fallbacks@1). With `write`, the entries outside the registry are stored in go/obligations-fallbacks.jsonl, where app_lift stops on them until a case is recorded; that file holds command lines as typed, so the user should review it before committing. With `inputs`, a new file of app_record `inputs` lines is created (never overwritten), wherever the caller names it, outside the repository included, as the CLI does. Without `write` and `inputs` the tool only reads. A journal with a bad line is refused whole. Do not conclude from an empty report that nothing is missing: a journal holds only what the runs it came from did, and a stdin or a body is never in it.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `journals` | string[] | yes | Journal files (JSON lines), as the CLI takes them: absolute, or relative to the server's working directory. |
| `write` | boolean |  | Store the entries outside the registry in go/obligations-fallbacks.jsonl. |
| `inputs` | string |  | File to create with the `app_record` inputs lines for the entries outside the registry and the ones a case would cover: absolute, or relative to the server's working directory; the folder must exist and the file must not. |

## Read the audit log

Tool `log` · CLI `go-anything log`

The audit log of a repository (go/audit.jsonl, append-only, committed with the port): every enable and disable and each gate result, oldest first, with the UTC time, the command, the unit, what changed, gate pass or fail with check counts, the go-anything version and the repository's git commit. Read it to see what changed what runs in production, and when; it holds no user names or emails.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root, or a port module folder made by `bridge`. |

## Port rules

Tool `rules` · CLI `go-anything rules`

Show the port rules every agent prompt includes (go/RULES.md, committed with the port), or add one: behavior the port must keep exactly, learned from a correction. Read them before porting; when the user corrects how the port behaves, add the correction as a rule so every later unit and agent keeps it. An exact duplicate is skipped.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `root` | string | yes | Repository root, or a port module folder made by `bridge`. |
| `add` | string[] |  | Rules to append. |

## Lay out packages

Tool `package` · CLI `go-anything package`

Lay out installable packages for a port that passes gate; writes files and builds this machine's wheel, never builds other platforms or publishes. TypeScript/JavaScript: an npm package whose loader picks `<name>-<platform>` from optionalDependencies and falls back to the original when it is one plain JS file, one package per platform holding that platform's library. Python: a wheel importable under the original's module name, built by the package's build_wheel.py. Both also get a GitHub Actions workflow that builds each platform on its own runner (cgo needs that platform's C compiler). The recorded cases are replayed through what it wrote, and a case that differs fails the call.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `name` | string |  | Package name on npm or PyPI; defaults to the module's name. |
| `version` | string |  | Package version; defaults to the original package's. |
| `out` | string |  | Output folder; defaults to `<module>/build/package`. |
| `fallback` | string |  | npm: the module to load where no library fits; defaults to the original file when it is plain JS that imports nothing. |
| `dry_run` | boolean |  | List the files, write nothing. |

## Check definition of done

Tool `gate` · CLI `go-anything gate`

Definition of done: gofmt, go vet (and staticcheck when installed), go test, no unsafe/cgo/linkname/plugin in the port, no unported function left, a recorded failing case for every error path, no panic or dropped error where the original returns one, build, API present, recorded behavior matches, up to 8 recorded calls per function replayed with a changed answer are each reported as different (`canary`), held-out inputs (fresh ones from a new seed and recorded ones with one change) match the original, no recorded values hard-coded in the port, the port neither runs the original nor starts any other program nor reads the recording, no tests removed since the last passing gate, the size limit, and a recording that is the one `record` wrote (fingerprint present, original unchanged, no case edited, removed or dropped). `comparison` and `notes` say what the verdict leaned on. A check with `warning: true` does not fail the gate and names what no comparison covers: `error cases` an error path no recorded call reached, `side effects` a direct call that changes a file, uses the network or starts a program (TypeScript, JavaScript and Python). A recorded result that is a function fails `function results`. A Python result that is an instance of a class fails `instance results` (callers would get plain data), and only warns when the unit is on already. A failed gate sets isError and `verdict: "fail"`; a gate that passed only with known failures (accept_known_failures) is not an error and has `verdict: "passed with N known failures"`: the port is not done. A port written by hand (a Go module at go/, no go-anything.json, recorded cases in go/app-cases) is gated by its repository folder and `build`: the Go checks, `app replay` of every case, and its obligations.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `base` | string |  | A commit, branch or tag to compare what the gate checks with (read from git, nothing is checked out), usually where the pull request started: fails on fewer cases, tests or exports, a larger tolerance, a new accepted difference or known failure, a changed original, dependency or build setting. Show the user the list it prints; only they can accept it, on the command line. |
| `accept_missing_baseline` | string |  | The tests baseline (.go-anything/tests.json) is gone although the last gate here had it, and why. The reason goes into the audit log. Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `build` | string |  | Only for a port written by hand: the command that runs its build, replayed against every recorded app case. The build of the last full `app replay --build` that passed when omitted. |
| `accept_known_diffs` | integer |  | You have read the entries of known-diffs.jsonl (this many): cases they accept count as matches. Without it, entries added since the last passing gate, or more than a tenth of the cases, fail the gate. Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `accept_known_failures` | integer |  | You have read known-failures.txt: this many entries were added to it since the last passing gate (all of them when there is none). Listed cases that fail then count as known failures and the verdict reads `passed with N known failures` (`passed` false, `result` says so, `known_failures` has the counts): never a clean pass, and enable and app_lift refuse it. Without it any mismatch fails; a new mismatch outside the list fails; so does a listed case that now passes, until its line is deleted. Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `history` | boolean |  | Return the passing, known-failing and failing counts of the last gate runs (.go-anything/progress.jsonl) instead of running the gate. |
| `accept_smaller_recording` | boolean |  | The recording has fewer cases than at the last passing gate, and that is meant. Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `accept_dropped` | integer |  | record could not record this many generated cases and you have looked at them. Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |
| `held_out_cases` | integer |  | Fresh inputs per function (and as many perturbed recorded ones) the held-out check runs after behavior passes (default 50); 0 turns it off. |
| `held_out_seed` | integer |  | Draw the held-out inputs from this seed to replay a failing run (the failure prints it); the clock otherwise, on every run. |
| `junit` | string |  | Write JUnit XML (check names and outcomes only, no raw inputs) to this file. |

## Check that diff and gate catch planted bugs

Tool `selftest` · CLI `go-anything selftest`

Check the checking: bridge and record a tiny built-in original in a scratch folder (Python and TypeScript/JavaScript, each when python3 or node is on PATH), then plant deliberately wrong ports and tamper with the recording, and require `diff` or `gate` to refuse each one; one correct port must pass. Returns one row per planted bug and `passed`; a documented known gap is reported but only fails the run with `strict`. Takes minutes: it builds real ports.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `lang` | string[] |  | Languages to test (`python`, `ts`); every one with a built-in original when omitted. |
| `keep` | boolean |  | Leave the scratch folder in place and return where it is. |
| `strict` | boolean |  | Fail on a documented known gap too, not only on a bug that should have been caught. |
| `only` | string[] |  | Run only the planted bugs with these ids (`hard-coded-table`, `delete-cases`, ...); all of them when omitted. |

## Record whole app

Tool `app_record` · CLI `go-anything app record`

Record a whole CLI or server's behavior: run the original on its own documented examples, an inputs file and semantic traps (non-ASCII and emoji, negative division, overflow, float extremes, map order), twice each. What differs between runs is reported by kind in `noise`: values (now [..] wildcards), order (lines compared in any order) and lines (a ... that matches anything): show every one to the user. Cases are trycmd files in `<repo>/go/app-cases/` for CLIs (argv, stdin, env, files in; stdout, stderr, exit code, files out) or HTTP cases in `<repo>/go/app-cases/http/` for servers (request; status, headers, body).

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `run` | string[] |  | Command that runs the original, paths relative to repo: ["python3", "cli.py"]. Optional after the first record. |
| `inputs` | string |  | JSONL of extra cases: {"name", "args": [...], "stdin", "env": {...}, "files": {path: text}, "remove": [paths]}; `remove` deletes paths from the `fresh` copy before the case runs. For a server: {"name", "method", "path", "headers", "body" \| "body_base64" \| "body_file"}. |
| `normalize` | string[] |  | Normalizers: timestamps, uuids, key-order, or name=regex; saved with the cases. |
| `name` | string |  | Name the app is invoked by in its docs. |
| `timeout` | integer |  | Seconds before a run is killed (default 30). |
| `traps` | boolean |  | Add semantic-trap cases (default true). |
| `http` | boolean |  | The app is a server: `run` starts it (it takes its port from PORT or {port}); cases are requests from curl lines in its docs, `inputs` and traps. Pass `false` to drop a saved server recording and record as a CLI again. |
| `port` | integer |  | A port the server always listens on (implies http); 0 removes a saved fixed port. |
| `args` | string[] |  | Servers: arguments every start gets after its command, the original's and every build's (["db.json"]). Implies http; saved. `app record --no-args` on the command line clears them. |
| `fresh` | string[] |  | Repository files or folders the app reads or writes (a project tree, a database file), snapshotted and copied into a fresh working directory before every case (CLIs) or start (servers); a CLI's removed files are compared too. Saved. `app record --no-fresh` on the command line clears them. |
| `pace` | integer |  | Servers: milliseconds to wait after each response, for work the server does after answering (a file watcher). Implies http; saved and used by replay; 0 removes it. |
| `ready_timeout` | integer |  | Servers: seconds to wait for the port before giving up (default 60). Implies http; saved with the cases and used by replay; 0 restores the default. |
| `ready` | string |  | Servers: a request that says the app is ready once it answers 2xx, e.g. "GET /health", for a framework that opens its port before its routes work. Implies http; saved with the cases and used by replay. |
| `effects` | string[] |  | Record what leaves the process: "http" (a local sink set as HTTP_PROXY, http_proxy and GO_ANYTHING_HTTP_SINK), "smtp" (a local mail server, SMTP_HOST and SMTP_PORT, recording decoded headers and MIME parts) and "smtp-raw" (raw MIME DATA). Each case stores what reached them, in order, in `<case>.effects`, and replay compares it. Saved with the cases. |
| `effect_env` | string[] |  | Point the app's own settings at a sink: VAR=http-url, VAR=smtp-host, VAR=smtp-port or VAR=smtp-url. |
| `effect_response` | string[] |  | Canned responses for the HTTP effect sink: "METHOD /path=STATUS [BODY\|@FILE]" (e.g. "POST /v1/charges=201 @fixtures/charge.json", "POST /hooks/*=500"). Matched in order with `*` wildcards, falling back to `200 {}`. Enables the outbound HTTP effect; saved for replay. |
| `db_reset` | string |  | Shell command that resets the database before each case (each start for servers), run in the folder the case runs in; a script it names by a relative path with a script extension (.py, .sh, .js, .ts, .rb, .php, .pl, .ps1, .bat, .cmd, .sql and similar) is the repository's, other relative paths are the case folder's. Cases then run one at a time. |
| `db_dump` | string |  | Shell command that prints the database's state (e.g. `sqlite3 app.db .dump`), run after each case or request in the folder the case runs in, and recorded with the effects. |
| `dumped` | string[] |  | CLIs: SQLite files the cases write (`data/app.db`, relative to the folder the case runs in), compared by what `db_dump` prints instead of byte for byte, since another SQLite version writes another header for the same rows. It drops a comparison: ask the user before setting it. Needs `db_dump`; refused when that does not show what the cases changed in the file. `dumped` in the result lists the files, and in `dump_unchanged` the cases whose write the dump did not show. Saved. Pass `[]` to compare the bytes again. Only the user decides this: refused unless they started the server with `--allow-loosening`. |
| `float_tolerance` | number |  | Numeric output: numbers match when they differ by at most this times the larger magnitude (absolute below 1), e.g. 1e-9. Saved with the cases; 0 removes it. Above 1e-6 needs allow_large_tolerance: it forgives differences that are not rounding. |
| `allow_large_tolerance` | boolean |  | Allow a float_tolerance above 1e-6. |
| `stderr` | string |  | CLIs: how standard error is compared when a case fails with the exit code the original failed with. `exact` (the default) compares it byte for byte; `status-only` only asks that the build prints some error text where the original did (and none where it did not). Replaces the saved mode when passed. The result's `saved` says what was saved. |
| `error_bodies` | string |  | Servers: how the body of an answer with status 400 or above is compared when the build answers with the same status. `exact` (the default) compares it byte for byte; `status-only` only asks for a body where the original sent one. Replaces the saved mode when passed. |
| `float_file` | string[] |  | Written files of raw floats, compared value by value within float_tolerance: `PATH=f32le` or `PATH=f64le`. Saved with the cases. |
| `sandbox` | boolean |  | Run the original with no network, the repository read-only and a CPU limit and, on Linux only, a memory limit: bubblewrap on Linux, sandbox-exec on macOS. Fails when the tool is missing rather than recording unsandboxed. On macOS loopback stays open for http and effects; on Linux they do not combine with it. |

## Replay app cases

Tool `app_replay` · CLI `go-anything app replay`

Replay `<repo>/go/app-cases/` against a build (the original, the final binary): passed/total, fallback rate when the build reports it, and a report with a diff per failing case (go/app-cases/replay-report.md). For a server, each difference is named by status, header and body; a case that differs sets isError and `verdict: "fail"`.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `command` | string[] |  | The build as words, instead of build: ["python3", "server.py"]. |
| `build` | string |  | Command line of the build to test; the original when omitted. |
| `http` | boolean |  | The recording must be a server's: fails instead of replaying a CLI recording. |
| `port` | integer |  | Servers: the port the build always listens on; otherwise it gets a free one through PORT and {port}. |
| `timeout` | integer |  | Seconds before a run is killed (default: the one saved by `app record`, 30 seconds unless it was changed). |
| `case` | string |  | Replay only this case, by the name the report gives it: the fast loop for fixing one mismatch. |
| `redact` | boolean |  | Write the report and return mismatches as shapes only (no outputs, arguments or request paths). |

## Lift to pure Go app

Tool `app_lift` · CLI `go-anything app lift`

Make go/app a pure Go app. Refuses (and lists the blockers it found) unless replay passes with fallback rate 0, every unit's glue is written and answers without the original, every unit passes gate and the obligations are settled; `obligations_check` says what to do about each obligation blocker. Then, on a copy first: removes the fallback and the kill switches, turns each port module into a plain Go module (no bindings or generated wrappers), runs gofmt, go vet and go test, checks that nothing starts the original, builds the targets named in go/DECISIONS.md, and replays the pure binary with the original's files moved away. Never touches the original.

May overwrite files, runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |

## Check app drift

Tool `app_drift` · CLI `go-anything app drift`

Check that the recording still describes the original and the port still matches: replays the original against go/app-cases (cases it no longer matches changed upstream, listed in `changed`), lists examples in its docs that no case records (`new`), and replays the build (`failing`, each with a verdict: "original changed, port still old" or "port regression"). Writes go/app-cases/drift-report.md and leaves replay-report.md as it was. For CLIs and servers; any drift sets isError (`drifted: true`).

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `command` | string[] |  | The build as words, instead of build: ["./greet"]. |
| `build` | string |  | Build to check; defaults to go/app, built with go build, when it has a go.mod. |
| `timeout` | integer |  | Seconds before a run is killed (default: the one saved by `app record`, 30 seconds unless it was changed). |

## Scaffold Go front door

Tool `app_front_door` · CLI `go-anything app front-door`

Scaffold `<repo>/go/app`, the Go entry point for a CLI, server or library: for a CLI, a parser for the recorded commands and flags, every command running the original with the same argv, stdin and env; for a server, a net/http server that starts the original on a port of its own and proxies every route no unit answers; for a library, a Go module for its public API, unit by unit. Each fallback is counted and journaled (GO_ANYTHING_FALLBACK_JOURNAL). Builds it and replays the cases: 100% passed at 100% fallback. Needs app_record first (a library does not); never overwrites go/app.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `check` | boolean |  | Build and replay (default true). |
| `library` | boolean |  | Treat the repository as a library even if it has a main: the front door is a Go module with the public API. Found by default when nothing is recorded and there is no main and no server. |
| `commands` | string[] |  | Explicit CLI subcommands (skips command inference from recorded cases). |
| `laravel_go` | boolean |  | For a recorded server: make go/app a Laravel Go application (go.laravel.com) whose router answers the ported routes and proxies the rest to the original. |
| `spring` | boolean |  | For a recorded Spring Boot server: make go/app a net/http server on the standard library whose http.ServeMux answers the ported routes and proxies the rest to the original jar. |

## Wire unit into app

Tool `app_wire` · CLI `go-anything app wire`

After a unit passes gate, hand its commands (or a server's routes) to its port: makes go/app require the port module, writes a glue stub (`units/<unit>/<unit>.go`, yours to write: read the arguments or the request, call `<module>/port`, answer what the original answers), regenerates the routing with a kill switch `GO_ANYTHING_UNIT_<NAME>=original`, then builds and replays. Run it again after writing the glue: 100% passed and a lower fallback rate.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `unit` | string | yes | Port module folder, its name under go/, or the unit id it was bridged from. |
| `commands` | string[] |  | Commands the unit answers; kept from the last wire when omitted. |
| `routes` | string[] |  | Servers: routes the unit answers: "GET /users/{id}", "/path" for any method, "*" for everything else; kept from the last wire when omitted. |
| `skip_gate` | boolean |  | Do not run gate on the unit first. |
| `check` | boolean |  | Build and replay (default true). |

## Start a new app

Tool `new` · CLI `go-anything new`

Start a new app in Go, spec first: makes a Go module in an empty or missing folder with spec/SPEC.md (what it does, out of scope, open questions), spec/RULES.md, spec/cases/ (cases in the app-cases format: <name>.toml with args, stdin and exit code, <name>.stdout and <name>.stderr beside it; `hello` is an example to replace) and a main that fails every case until the app is written. Write SPEC.md and the cases with the user, then ask the user to approve them in a terminal with `go-anything spec approve <dir>`: there is no tool for that step.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `dir` | string | yes | Folder for the app: empty or not there yet. |
| `name` | string |  | Module and binary name; defaults to the folder's name. |

## Check app against spec

Tool `spec_check` · CLI `go-anything spec check`

The verdict for an app made by `new`: builds it, runs every case in spec/cases against the binary, runs gofmt, go vet, go test and a panic("TODO") scan, and says whether it is done (`done`): every case approved by the user and passing, none changed or removed since its approval, no open question (`- [ ]`) in spec/SPEC.md. Otherwise `next` names the step. A failing approved case means the code is wrong: never edit an approved case to make it pass. `trend.stalled` means the last changes to the app's Go files gained nothing: stop and ask the user.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `dir` | string | yes | The app's folder. |
| `case` | string |  | Run only this case. |

## Migration skills

Tool `skills` · CLI `go-anything skills`

Browse go-anything's free embedded migration skills (original task guides for porting HTTP services, partial updates, databases, CLIs, Python extensions, protobuf, scheduled jobs, streams, queue workers, and verifying JSON IDs, fallbacks, benchmarks, child processes, file state, concurrency and migrations). Use action `list` (the default) to list all skills with descriptions, or `get` with `name` to read the full SKILL.md.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `action` | string |  | What to do: `list` (default) lists every migration skill; `get` returns the full SKILL.md for `name`. |
| `name` | string |  | Skill name to fetch when `action` is `get` (for example `port-partial-updates`). |

## Look up Go equivalents for dependencies

Tool `deps` · CLI `go-anything deps`

Offline lookup of Go equivalents (standard library first) and concrete porting behavior differences for npm and PyPI packages. Give a package name (e.g. "axios", "requests"), a repository folder (e.g. ".") to read direct dependencies from package.json, requirements.txt and pyproject.toml (marking dev dependencies and listing unknown ones), or set list=true to list every cataloged package. Each behavior difference states whether its evidence is "run" (demonstrated by a Go test in this repository) or "unverified".

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `target` | string |  | Package name (e.g. "axios") or repository folder (e.g. "."); omit when list is true. |
| `ecosystem` | string |  | Filter lookup, scan, or list to one ecosystem ("npm" or "pypi"). |
| `list` | boolean |  | List every package in the offline catalog. |

## Security parity checks

Tool `security` · CLI `go-anything security`

Defensive, local security parity checks comparing your original build against your Go port on loopback. Supports three actions: `list` (catalog all 11 checks), `demo` (run checks on built-in synthetic original, broken port, and fixed port servers), and `run` (execute a TOML plan against `--original` and `--port` loopback URLs only; refuses non-loopback hosts and off-loopback redirects). Requests mutate state and require a disposable test database. Reports never include bodies, cookies, or secret tokens.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `action` | string | yes | Action to execute: `list`, `demo`, or `run`. |
| `check` | string |  | Check ID for `demo` (omit or "all" to run all 11 checks). |
| `plan` | string |  | Path to a TOML security plan (required for `run`). |
| `original` | string |  | Loopback base URL of the original build (e.g. `http://127.0.0.1:8080`). |
| `port` | string |  | Loopback base URL of the Go port build (e.g. `http://127.0.0.1:8081`). |
| `strict` | boolean |  | Treat stricter port behavior as a failure instead of an informational difference. |

## Capture loopback HTTP traffic

Tool `app_capture` · CLI `go-anything app capture`

Proxy local HTTP/1 traffic to one running loopback server without a second build. By default trace.jsonl records only fixed metadata (method category, status, sizes, timing, result) with no URLs, headers or bodies. Pass `save_cases: true` on synthetic data only to write plaintext replay cases to `<out>/go/app-cases/http/` in `app replay` format.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `upstream` | string | yes | Loopback IP:PORT of the running server, e.g. 127.0.0.1:3000. |
| `out` | string | yes | New private output directory; existing paths are never overwritten. |
| `listen` | integer |  | Port on 127.0.0.1 to listen on (0 picks a free port). |
| `requests` | integer |  | Stop after N parsed requests. |
| `timeout` | integer |  | Seconds allowed for each client request and upstream exchange (default 30). |
| `save_cases` | boolean |  | Write plaintext replay cases (paths, headers, bodies); synthetic test data only. |

## Inspect HTTP capture offline

Tool `app_inspect` · CLI `go-anything app inspect`

Inspect a capture directory written by `app capture` without contacting any server. Returns counts, status/outcome histograms, slowest latency, and metadata rows only unless `show_case` is explicitly given to read one saved plaintext fixture and response body.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `dir` | string | yes | Directory written by `app capture`. |
| `method` | string |  | Filter by method category, e.g. GET or OTHER. |
| `status` | integer |  | Filter by exact HTTP status. |
| `min_ms` | integer |  | Include exchanges taking at least this many milliseconds. |
| `limit` | integer |  | Show the first N rows (0 for totals only); default 20. |
| `show_case` | integer |  | Print the saved plaintext fixture and response body for this 1-based exchange number (exclusive with filters). |

## Shadow-compare a server build

Tool `app_shadow` · CLI `go-anything app shadow`

Put a shadow proxy in front of the original server and a candidate build. Clients always receive the original's response; selected requests are forwarded to the build (with local HTTP/SMTP sinks and fresh files) and compared as shapes only. Setting `path_prefix` or `sample_every` restricts sampling to GET, HEAD and OPTIONS and reports separate counters (`requests`, `eligible`, `selected`, `compared`, `matched`, `original_errors`, `build_errors`).

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |
| `build` | string | yes | Command line of the build to compare. |
| `listen` | integer |  | Port the proxy listens on (0 picks a free port). |
| `upstream` | string |  | HOST:PORT of an already running original server; otherwise the saved command starts it. |
| `path_prefix` | string |  | Compare only this path and its subpaths (raw path, excluding query); restricts sampling to GET, HEAD and OPTIONS. |
| `sample_every` | integer |  | Compare every Nth eligible request, starting with N; never samples writes. |
| `requests` | integer |  | Stop after this many requests. |
| `timeout` | integer |  | Seconds to wait for each answer (default: saved timeout_secs, 30 unless changed). |
| `keep` | boolean |  | Append each mismatching request (credentials stripped) to go/app-cases/shadow/inputs.jsonl. |

## Replay sampled dependency traces

Tool `app_shadow_replay` · CLI `go-anything app shadow-replay`

Replay sampled JSONL dependency traces through an isolated line-oriented adapter. Checks each checkpoint and dependency request produced by the port before sending the recorded dependency reply, stopping on the first divergence or error without disclosing recorded values.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `build` | string | yes | Adapter command line; the default sandbox blocks network access. |
| `inputs` | string | yes | Path to the JSONL trace file. |
| `expected` | integer |  | Require exactly this many completed requests. |
| `timeout` | integer |  | Deadline per adapter process in seconds (1..3600, default 10). |
| `externally_isolated` | boolean |  | Disable the built-in sandbox only when the adapter is already isolated. |

## Check HTTP client conformance

Tool `app_client_check` · CLI `go-anything app client-check`

Emit an offline conformance test plan for HTTP/SDK client ports (sse, retry, cancel, schema, credentials, memory, transport), probe the built-in loopback transport on this OS (`local: true` with `transport`), or validate separate `original` and `candidate` observation JSON files independently against each suite's oracle.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `suite` | string | yes | Conformance suite: sse, retry, cancel, schema, credentials, memory, or transport. |
| `local` | boolean |  | Probe the built-in HTTP transport on this OS using loopback fixtures (transport suite only). |
| `original` | string |  | Path to the original client's observations JSON file (must be separate from candidate). |
| `candidate` | string |  | Path to the candidate client's observations JSON file (must be separate from original). |

## Mutation-test a port against its recording

Tool `mutate` · CLI `go-anything mutate`

Plant small deliberate AST changes in a temporary copy of the Go port (comparison operators, +/-1, negation, constants, dropped early returns), build each mutant, and replay the recording against it. Refuses to start unless the unchanged port builds and passes diff. A mutant that hangs is stopped and counted as inconclusive. Bounded by limit and timeout, deterministic by seed, and never modifies the user's port files.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `limit` | integer |  | Maximum number of mutations to test (1 to 64, default 20). |
| `seed` | integer |  | Seed for deterministic selection of mutation sites (default 1). |
| `timeout` | number |  | Wall-clock time limit in seconds across all mutations (default 60). |
| `hunt` | boolean |  | Then look for an input that tells each surviving change from the port (TS/JS and Python ports), for up to `timeout` more seconds. `keep` is the command that records those inputs with the original; the recording is not changed. |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |

## Compare a port with a reference port

Tool `equiv` · CLI `go-anything equiv`

After changing a port that already passed, for example to make it faster: build it and a reference port in private copies, run the recorded inputs and new ones through both, and show the smallest input found on which they differ. The reference is a file, a folder or port/ at a commit; give one of `reference` and `base`. TS/JS and Python ports. A match is with the reference only, never with the original: run diff and gate for that. A difference, or an export that was not compared, sets isError.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `reference` | string |  | The reference: a Go file (it stands for the file of port/ with its name, else for port/port.go), a folder with a port's Go files, or another port module. |
| `base` | string |  | The reference: port/ in this commit, branch or tag. Not with `reference`. |
| `cases` | integer |  | New inputs per function (default 100), besides those around the constants of the original and of both ports. |
| `seed` | integer |  | Seed of the new inputs (default 1). |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |

## Is a port worth it?

Tool `worth_it` · CLI `go-anything worth-it`

Before anything is ported: run a real workload once under the language's profiler and say whether a port could reach the speed-up the user wants. `verdict` is keep-the-original, worth-a-closer-look, only-a-larger-port or not-enough-evidence. A ceiling is how much faster the whole run could get if that code took no time at all: a real port lands below it, and the cost of crossing the bridge is not in it. `realistic` (whole-run range) and `tokens` (per port) rest on ports that were finished and measured; their `status` is not-enough-evidence below five, and then there is no figure to quote. Use the user's own workload; ask before running a command you found in the repository.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `root` | string | yes | Repository root. |
| `command` | string[] | yes | The workload, run in root: ["node", "bench.mjs"] or ["python3", "bench.py"]. |
| `target` | number |  | The speed-up of the whole run that would be worth a port, above 1 and at most 100 (default 1.3). |
| `lang` | string |  | Source language; detected from the repository when omitted. |

## Summarize saved evidence for a port

Tool `confidence` · CLI `go-anything confidence`

Read-only summary of saved evidence for one port module: recording freshness, last diff, last gate, last mutate, fallback rate, and shadow status, plus one concrete next step. Never runs the port and never invents a numeric score.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |

## Diagnose the next migration step

Tool `next` · CLI `go-anything next`

Inspect saved evidence for a port module or repository and name one concrete next step as an argument vector (or stop-and-review notice). Read-only: never executes the suggested command.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `target` | string | yes | Port module folder (holds go-anything.json) or repository root. |

## Build whole-app evidence report

Tool `app_report` · CLI `go-anything app report`

Build a whole-app evidence report across all units (internal/portmap): cases, matched, accepted differences, dropped cases, stale recordings, gate result and date, fallback rate, unmet obligations, what has no evidence, and rollback steps. Read-only, no raw recorded inputs; missing evidence is listed as missing, never as a pass.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `repo` | string | yes | Repository root. |

## Explain a Go porting pitfall

Tool `explain` · CLI `go-anything explain`

Offline guidance on common Go mistakes made when porting code (shadowed-err, typed-nil, map-order, integer-wrap, goroutine-races, slice-aliasing, defer-in-loops, bytes-vs-runes, time-zones, float-formatting), each with what to test. Omit `topic` to list all topics.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `topic` | string |  | Topic ID or alias (omit to list all available topics). |

## What the recording holds

Tool `cases` · CLI `go-anything cases`

Read a port module's recording (cases.jsonl): per function or class, its cases, how many threw, the errors thrown most and where the cases came from. Prints kinds and counts, never argument or result values. `stats` adds the kinds of each argument and result, error classes and codec markers. `minimize` lists the cases that repeat an earlier one exactly; with `write` it drops them from cases.jsonl and refreshes recorded-from.json (the only way this tool changes anything).

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string |  | Port module folder; the current folder when omitted. |
| `stats` | boolean |  | Also count kinds of arguments and results, error classes and codec markers. |
| `minimize` | boolean |  | List the cases that repeat an earlier one exactly. |
| `write` | boolean |  | With `minimize`: drop those cases from cases.jsonl. |

## Validate the recording and check the Go bridge against it

Tool `contract` · CLI `go-anything contract`

Treat a unit's recording as the contract the original and its port share. Without `check`, validate the recording (unaltered, matching the original's source, with cases) and return a SHA-256 over the bridge manifest, cases.jsonl, recorded-from.json and pinned.json. With `check` set to that digest (from another job or machine), refuse a folder that hashes differently and run every recorded case against the built Go bridge, with no accepted differences and nothing written. `passed` is false when the check fails.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string |  | Port module folder; the current folder when omitted. |
| `check` | string |  | SHA-256 from the original-side check; requires a built port. |

## List projects

Tool `projects` · CLI `go-anything projects`

List the projects in one or more folders, to see where to look first. Reads only: it runs no project code, writes nothing and sends nothing. A project is a folder with `.git` or a project file (package.json, pyproject.toml, pom.xml...); nothing inside one is listed apart, and links are not followed. Each has its language, commit, unit counts from `analyze` (without vendor and node_modules), `start_here` (the best first ports), the number of units ported, `commands` found in its files (suggestions: ask the user before you run one) and the `next` step. The counts say nothing about speed: only `profile` of a real workload does. `skipped` names what was not looked at, and why; `complete` is false when a limit left something out. The list holds local paths: keep it on the user's machine.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `folder` | string[] | yes | Folders to look in. |
| `depth` | integer |  | How many folders deep to look (default 3). |

## Find gaps in recorded inputs

Tool `coverage` · CLI `go-anything coverage`

Inspect the variety and the gaps of the recorded inputs without running anything: the constants the original compares a parameter with that no case hits exactly (`untested_boundaries`: a port with `>` for `>=` passes there), arguments that never change or are always omitted, repeated calls, functions that only threw, class methods no scenario reached. `findings` lists each gap with a code and what to add. Prints no argument values.

Read-only.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `intervals` | string[] |  | Ranges that matter, each `FUNCTION:INDEX:LOWER:UPPER` with the argument's index from 0: counts the recorded values inside by quarters, on the ends and outside. |

## Check unit drift

Tool `drift` · CLI `go-anything drift`

Whether the original still gives the recorded answers: asks it every recorded input of one unit again and lists each answer that is different now in `cases`, with the input, `was`, `now` and `port` (`old`, `new`, `neither` or `both`: which of the two the built port gives; `port_not_checked` says why when it was not asked). Finds what a file check cannot: a package update, another runtime version, a data file. `drifted` is true when an answer changed; `unstable` counts inputs the original answers differently from one run to the next, which is not a change. Writes no file of the recording, so one that is out of date stays so (`recording_problems`): `record` again to follow the original. No change found means no recorded answer changed, not that the original is the same. For a whole CLI or server use `app_drift`.

Runs the original's code or commands.

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `module` | string | yes | Folder of the port module (holds go-anything.json). |
| `resolve_from` | string |  | TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed. |
| `sandbox` | boolean |  | Run the original as record's sandbox does: no network, its repository read-only and a CPU limit and, on Linux only, a memory limit. |
| `all` | boolean |  | List every case, not only the first 20 (`cases_left_out` counts the rest). |
| `node_args` | string[] |  | Extra arguments for node, e.g. ["--import=tsx"]. |

## Not offered yet

Tools of rust-anything's server whose command is a later milestone.

| Reference tool | Command | Milestone |
| --- | --- | --- |

# Decisions

The decisions go-anything has already made, one entry each, with the reason. They are taken from
[PLAN.md](PLAN.md). A decision is changed here, with its reason, not silently in the code. Back to
the [README](README.md).

## 1. Go is the tool and the target language

**Decision.** go-anything is written in Go, and it ports code to Go.

**Why.** A port module is a Go module, so the tool that builds, records and checks it uses the
same toolchain the result is written in. The machine needs one toolchain, plus the C compiler that
port modules need for cgo anyway.

## 2. One C shared library and two exported symbols for every source language

**Decision.** Every port module is built with `-buildmode=c-shared` into one shared library, and
exports exactly two symbols, `GoAnythingCall` and `GoAnythingFree`. Each source language loads it
through its own foreign-function interface.

**Why.** One binary interface, not one bridge per language (no N-API, no PyO3, no separate
extension build). A new source language only needs a loader for the FFI it already has. The wire
between the two sides is the same JSON for all of them, so the port is checked the same way
whatever the source is.

## 3. tree-sitter for all parsing, instead of oxc

**Decision.** Every source language, TypeScript and JavaScript included, is parsed with tree-sitter,
through `internal/syntax`.

**Why.** rust-anything uses oxc for TypeScript and JavaScript and tree-sitter for the rest. Go has
no oxc. Using one parser family for everything means one binding to maintain, and the cgo binding
is already needed to build port modules. The cost is that parse results can differ from oxc at the
edges, so `analyze` checks what it reads.

## 4. `internal/jsonv` instead of `encoding/json` for recordings

**Decision.** `cases.jsonl` is read and written through `internal/jsonv`, which keeps object key
order and the text of each number.

**Why.** A recording made by either tool must read in the other, line for line. `encoding/json`
decodes objects into maps, which loses key order, and decodes numbers into `float64`, which loses
integers beyond 2^53. The reference keeps both with `serde_json`'s `preserve_order` and
`float_roundtrip`. `internal/jsonv` does the same.

## 5. `kept` instead of `js_only`

**Decision.** An export that stays in the original is listed under `kept` in `go-anything.json`,
with the reason. The manifest schema is `go-anything/bridge@1`.

**Why.** `js_only` names one source language, but the field holds the exports of every source
language that a unit keeps in its original, so the name would mislead. `kept` says what the field
is.

## 6. Rust replaces Go as a source language

**Decision.** Where rust-anything has Go as a source language, go-anything has Rust, in the last
milestone (M5).

**Why.** The target here is Go. Porting Go to Go has no meaning, so the place Go takes in the list
of source languages goes to the language that is the natural reverse of it, Rust.

## 7. The size limit stays 3x plus 50 until measured

**Decision.** `gate` refuses a port larger than three times the original's lines plus 50, the limit
rust-anything uses.

**Why.** Go is wordier than Rust: error handling takes lines, and there are no iterator chains. The
limit may therefore be too tight for Go. There is no measurement yet on real ports, so the limit is
kept as it is, and it changes only by a new entry here, once measured.

## 8. `clean` cleans port modules; Go's build cache stays Go's

**Decision.** `clean [repo]` removes, in every port module under the repository (or in the one
named), the built shared library (`build/`), the `node_modules` a TS/JS wrapper installed koffi
into, and the scratch state in `.go-anything/` (`left-out.json`, `bench.json`, `last-diff.json`,
leftovers of a killed run). It never removes `.go-anything/tests.json` and `last-gate.json`: the
first is `gate`'s baseline, without which a port could pass by deleting tests or shrinking its
recording; the second is the last verdict `map` shows. `--dry-run` prints what would go and its
size, as the reference's does. The Go build cache (`GOCACHE`) is left alone unless `--go-cache` is
given, and then only with `--force`, which runs `go clean -cache`. `owners.json`, its lock and
the library-name guard are not ported.

**Why.** rust-anything's `cache.rs` exists because cargo needs one shared target folder, or every
port compiles napi-rs and PyO3 again, and because cargo names a library after its package name
alone, so two crates with one name would overwrite each other's artifact there; `owners.json`
decides who owns a name. Go has neither problem. Every module on the machine already shares one
build cache (`GOCACHE`), keyed by the content of what it compiles, so a port module's dependencies
compile once without anything of ours; and a port's shared library is written into that module's
own `build/` folder, so two modules cannot overwrite each other's. There is no shared folder to own
and no lock to take. What a person still needs from `clean` is to reclaim disk and to get a clean
rebuild, and those live in the port modules. `GOCACHE` is the one place `clean` could do harm:
every Go project on the machine uses it, which is exactly why the reference asks for `--force`
before it empties a `CARGO_TARGET_DIR` that other projects may share, so the same flag guards it
here.

## 9. A C unit keeps its C spelling where two names would become one Go name

**Decision.** A C function's Go port is named by the usual rule (`foo_bar` is `FooBar`), except
when two exports of one C unit would get the same Go name (`fooBar` and `foo_bar`): then each of
them keeps its C name with the first letter upper-cased (`FooBar` and `Foo_bar`). `bridge`,
`refresh`, `record` and `gate` all name the port's functions through `codegen.ExportGoName`.
TS/JS, Python and the other languages still refuse such a pair with the `--keep` way out.

**Why.** rust-anything ports a C function under its own C name, so a C unit with both spellings
bridges (`tests/overloads.rs` `a_c_unit_keeps_its_c_names_so_camel_and_snake_spellings_are_fine`).
A Go function must start with an upper-case letter to be exported, so the C name cannot be kept
as it is; upper-casing only the first letter keeps two distinct C names distinct. It is used only
on a clash, so the ports already written for C units (the ffmpeg demos) keep their names.
staticcheck's underscore check (ST1003) is not among the checks `gate` runs.

## 10. A port module outside its repository names the repository by its absolute path

**Decision.** `go-anything.json`'s `root` is relative to the module folder when the module is
inside the repository it ports (`../..`), and absolute when it is outside it (`bridge --out`
elsewhere). `core.Manifest.OriginalRoot`, `map` and the TS/JS wrapper read both.

**Why.** The reference writes the relative root only where it is portable (`relative_root`
returns `None` outside the repository, bridge.rs:3009): a relative path that climbs out of the
repository ties the module to one layout of folders without saying so, while the absolute path
says plainly that this module works on this machine only.

## 11. `bridge --end-state` is kept in the manifest

**Decision.** `go-anything.json` has an optional `end_state` (`replace`, `bindings` or
`scaffold`), written only by `bridge --end-state` (and the MCP `bridge` tool's `end_state`), and
read by `report` for the card's "End state" row.

**Why.** It is the reference's `Manifest::end_state` (`tests/end_state.rs`): what the bindings are
for once the port is done is a decision of the person porting, asked before bridging, and the
report shows it to reviewers. It is a new optional field of a shared contract in `internal/core`;
a manifest without it reads and writes as before.

## 12. The `--json` contract lives in `cmd_json.go`, and stderr keeps go-anything's prefix

**Decision.** `--version` prints `go-anything <version>` and `--version --json` prints
`{name, version, schemas}`; under `--json` (or `--json-events`) a command that fails prints
`{"schema": "go-anything/error@1", "error": {"code", "message"}}` on stdout and exits 2. Both are
attached to the root from `internal/cli/cmd_json.go` through `Register` (a version template and a
persistent pre-run that wraps the command's `RunE`). The error line on stderr stays
`go-anything: <message>`, not the reference's `error: <message>`; the MCP server reads either.

**Why.** Tools reading `--json` must never parse a sentence from stderr (src/main.rs
`wants_json`, `error_code`, `version_json`). The repository keeps `internal/cli/root.go`, where
`Execute` writes the stderr line, to the integrator, so the stderr prefix is the one part not
changed here (`TestParityCLIAFailureUnderJSONIsJSONOnStdout` still skips on it alone).

## 13. The batch check holds custom indexes only, in `gate` and in `diff`

**Decision.** `gate`'s `batch` check runs on the batches whose port defines its own `<Fn>Index`;
a default index is not checked. `diff` runs the same check on the recorded cases (no fresh
items), prints a `Batch <Index> (<function>):` line per custom index, writes `batches` in
`--json` and exits 1 when one fails; `enable` refuses such a port. The check stays in
`internal/gate`; `harness` reaches it through `harness.SetBatchChecker`, which gate installs.

**Why.** This replaces an earlier choice to check the default index on purpose. The reference
leaves it out (tests/loop.rs:2425 `..._while_default_index_is_not_checked_twice`): the default
index calls the port once per item, which every recorded case already checks, so checking it
again only costs time. A custom index is code the recorded cases never run, and `diff` is where
a person looks first.

## 14. A cancelled call's app cases are reaped by a watcher process

**Decision.** Each case `app record`/`replay` runs in a process group of its own; the group is
registered (`process.Track`) with a small `awk` watcher started in a group of its own. When
go-anything exits, however it ends, the watcher's input closes and it kills every group still
registered. Unix only; without `awk` nothing is tracked.

**Why.** The reference's MCP server runs the command in its own process and kills the groups it
tracked when a call is cancelled. go-anything's MCP server runs each command as a child process
and kills that child's group, which cannot reach groups the child made for its cases; a process
outside both groups that notices the child is gone is the one way that also covers SIGKILL.

## 15. The Ruby shadow keeps one thread-aware `$stdout`

**Decision.** The Ruby shadow installs the reference's stdout proxy (`codegen.RubyStdout`,
`GoAnythingStdout`): during a call, only the calling thread's output is captured; the original's
output reaches the app as it is printed, and the port's is held back for the comparison.

**Why.** Swapping the process-wide `$stdout` per call captured what other threads printed and
could leave `$stdout` on a buffer when calls overlapped (codegen_ruby.rs `STDOUT_RB`).

## 16. Generated files are known by where they are

**Decision.** `gate` knows the files the tool writes into a port module (`main.go`, `wire.go`,
`goany/`, and the pinned helper `record --pin-clock` writes) by their paths, and leaves them out
of the checks about the port's own code whatever they hold. One whose contents are not what this
go-anything writes (an older `bridge`, or an edit) fails the `generated` check by name, and is
fixed by `refresh`. `enable` runs gate's pre-build checks (`gate.EnablePreflight`: the recording,
`literals`, `runtime`, `panics`) before it edits a file.

**Why.** rust-anything's `is_generated` (src/gate.rs:296-302) judges by location. Judging by
contents read an older bridge's generated code, or the pinned helper's cgo, as the port's and
failed `unsafe` and `size` on it, a verdict about code the person never wrote. The reference's
`enable_preflight` (gate.rs:1813) runs the same checks before switching on.

## 17. A library front door is a Go module that lists the public API

**Decision.** `app front-door --library` (or a repository with nothing recorded that `analyze`
reads as a library) writes `go/app`, a Go module whose `lib.go` names each unit of the public
API and its exports, as `analyze` and the language plugin find them; with no exports found it
says so and suggests `app record` and checking the folder is the root. Until a unit is wired,
the original answers every export: the replay is 0/0 cases at a 100% fallback rate.

**Why.** It is the reference's library path (`front_door.rs`, `library.rs`). Go has no
re-export of a package, so the reference's `pub use text_rs::port as text;` has no one-line
counterpart; wiring a library's units through their bindings is left for when a library port
needs it, and the file says which units are still only in the original.

## 18. goany grows UTF-16 indexing, unsigned integers, byte paths and typed maps

**Decision.** The runtime every port module embeds (`goany/goany.go`) gains: JS string indexing
in UTF-16 code units (`Units`, `IndexOf`, `LastIndexOf`, `SliceUnits`, `SliceText`, `ByteOffset`,
`UTF16Offset`, `UTF16String`, `StringUnits`), with a bridge note on a TS/JS unit that works with
string offsets; a `uint` dialect type for Rust `u64`/`usize` and Swift `UInt64`/`UInt`, which the
port takes as `uint64` (`Uint`, `Uint64`, `EncUint`); `{"$path": {"$bytes": [..]}}` for a path
whose name is not UTF-8; and a `Record<string, T>` parameter the port types as `*goany.Map[T]`
(kept by `refresh` as the manifest parameter's `typed`), decoded and refused by name. Every
committed port module under `demo/` and `testdata/` was regenerated with the new runtime.

**Why.** Each is what the reference gives its port (src/utf16.rs and bridge.rs's `utf16` note;
codegen_swift.rs and go_unsigned.rs give `u64`; harness_py.rs records a non-UTF-8 path by its
bytes; refresh keeps the port's own `HashMap`). Without them a JS port slices strings by bytes,
an unsigned value above `math.MaxInt64` cannot reach the port, and a non-UTF-8 path cannot cross.
`typed` is a new optional field of a shared contract in `internal/core`.

## 19. Held-out inputs of a C unit stay inside the parameters' C types

**Decision.** For a C unit, `gate`'s held-out inputs leave out a call with an integer argument
outside its parameter's C type (`char` holds -128..127, `unsigned short` 0..65535): a fresh one
is counted with the inputs outside the declared types, and a perturbation that leaves the type
(-128 flipped to 128) is drawn again. The ranges come from the C plugin's prototypes.

**Why.** The manifest's dialect says only `int`, but the C driver casts each argument to its C
type, so 2147483648 for a `char` reaches the original as 0: not a call the signature allows,
and for ffmpeg's `av_match_list` separator one that makes `strchr` read past the string, an
undefined answer no port owes. The reference's held-out draws only calls the signature allows
(`conforms`); its Rust port takes the C type itself (`i8`), so such a value never fits there.
This keeps that promise without a demo-specific rule or a tolerance.

## 20. A Laravel app goes to Laravel Go through a front door that is a Laravel Go app

**Decision.** `app front-door --laravel-go` writes `go/app` as a Laravel Go application (`module
app`, `go.laravel.com` v0.2.0) instead of the `net/http` front door with port modules: a route is
ported as a handler in `go/app/handlers` and a line in `routes/api.go` or `routes/web.go`, and
`app wire` refuses this front door. The flag is explicit; `analyze --whole-app` recommends it for
a Laravel app. Laravel Go is beta: the mapping in `internal/laravel` and the generated code follow
v0.2.0's own docs, and the version is a constant there.

**Why.** The target is a framework, not a set of pure units: what moves is routes, middleware,
validation and models, which belong in the Laravel Go app's own layout, the one its docs, its
`laravel` CLI and its tests expect. Port modules bridged into PHP would not end as a Laravel Go
app. rust-anything has no Laravel path to follow; this is go-anything's own.

## 21. The Laravel Go front door marks a fallback inside Laravel Go and proxies outside it

**Decision.** `ToOriginal` is a Laravel Go fallback route (at the root in `routes/bare.go`, and at
the end of `routes/api.go`, since Laravel Go answers an unknown `/api` path with a JSON 404 of its
own unless the app registers a fallback there first). It only marks the request; `WithOriginal`,
wrapped around the whole app, then proxies the request as it came in, and discards whatever Laravel
Go wrote. A 405 with `Allow` from Laravel Go's router is a fallback too. `app lift` removes exactly
the generated `ToOriginal(route, cfg) // go-anything: ...` lines, `routes/original.go` and
`original/`, and refuses any other reference to the fallback.

**Why.** A catch-all route (`/{path...}`) would hide every fallback, the port's own 404 included,
so the last behaviour could never be answered in Go before the lift; a fallback is what Laravel Go
runs only when nothing matches, and a prefix's own fallback wins over the root's. Proxying from
inside Laravel Go would run its global middleware on the original's requests (method spoofing,
trimming, a host check that answers 400) and add its headers to the original's answers. The 405
rule exists because Laravel Go answers a known path with an unknown method before any fallback,
while the original may still have that method's route to port.

## 22. The generated Laravel Go app does what Laravel (PHP) does by default

**Decision.** The generated `bootstrap/app.go` removes Laravel Go's `SecurityHeaders`, `TrustHosts`
and `HandleCORS` middleware, reads its settings from its own `.env` (`bootstrap.Root`, the folder
above `bin/`) with its base path there too, and `bootstrap.Serve` drops the `X-Request-Id` header
Laravel Go's kernel adds to every answer.

**Why.** A 1:1 port answers what the original answers. Laravel PHP sends none of those headers by
default and checks no host; the replay of the demo failed on each of them. Laravel Go reads the
same variable names as Laravel with other allowed values (`LOG_CHANNEL=stack` is refused), so
reading the PHP app's `.env` stopped it from starting; its static files come from `<base>/public`,
which in the PHP app's folder holds `index.php`. The kernel sets `X-Request-Id` after every
middleware has run, so only a wrapper around the server can take it off.

## 23. The fallback rate is reported per route of the obligations ledger

**Decision.** `app replay` of a server adds `fallback.routes` (and a table in the report): for each
route, its cases and how many fell back. A request's route is the route of `go/OBLIGATIONS.json`
its method and path fit (`{name}` one segment, a final `*` the rest, ANY any method, GET takes
HEAD), the most literal first, else the request's method and path.

**Why.** Porting a framework app goes route by route, so the question at each step is which routes
still fall back. The ledger already names the routes as the framework declares them; when it was not
written, the request itself is still a useful key. It is read from the file, so replay does not run
the detectors.

## 24. PHP obligations: Laravel's routes, commands and env reads, closed-world

**Decision.** Three PHP detectors read every `Route::` chain, artisan command and `env()`-style read
with tree-sitter; any form they do not read is a site. `routes/api.php` is under `/api`, Laravel's
default, and a non-default `apiPrefix` or a file mounted under another prefix is a site. A folder
whose own `.gitignore` has a `*` line (Laravel's `bootstrap/cache`) is generated, and no longer a
gap.

**Why.** The same rule as the Python and TypeScript detectors (docs/pitfalls.md, "Obligations"):
the registry must not call a family complete because a detector failed to see a form. Laravel's
generated caches would otherwise leave every Laravel app's families partial.

## 25. `--batch` is refused where the wrapper has no batch class

**Decision.** `bridge --batch` and `refresh --batch` refuse Java, Kotlin, C# and Rust units with
"`--batch` is not available for <language> units yet", as they already did for C, PHP, Swift and
PowerShell.

**Why.** Those wrappers (FFM for Java and Kotlin, P/Invoke for C#, the `dlopen` crate for Rust)
write no `<Function>Batch` class, so the batch was Go code no caller could reach while `bridge`
reported success. rust-anything refuses C# the same way (`ensure_batch_support`); its Java and
Kotlin batch classes (JNI) have no FFM counterpart here yet, which is a gap, not a choice.

## 26. Calls through other files follow the declaring class

**Decision.** Java and Kotlin follow the state a unit reaches through helpers in other files of the
repository (`lang.OutsideState`, rust-anything's `outside_state`), and an owner-qualified call
matches a function by its qualified name (`b.PostDataHelper.createQueryTV`, Kotlin's `Decl.Path`).
Java writes a call without an owner as `Class.method`, so a kept reason names
`` calls `Query.getContinuationQuery` `` as the reference does.

**Why.** A function whose only call is to a helper in another package that reads a singleton was
bridged as pure: its port would answer with no app state at all. Matching on the bare method name
instead would keep a caller of `PureHelper.value` because `StatefulHelper.value` reads state.

## 27. `--resolve-from` is a context value of the harness

**Decision.** `record`, `bench` and `fuzz` take `--resolve-from <folder>` (and the MCP tools
`resolve_from`): `harness.ResolveFrom` puts the folder, made absolute and checked, in the run's
context, and the original's side of a TS/JS run gets `GO_ANYTHING_RESOLVE_FROM`, which
`driver.mjs` uses to retry a bare import its tree has not installed. `report` takes no such flag:
it reads the rows `bench` saved and runs nothing, where rust-anything's `report` benchmarks.

**Why.** A context value reaches every run a command starts (diff inside bench, every fuzz round)
without a field in `core`'s shared option types.

## 28. The wasm bridge is a WASI reactor (`GOOS=wasip1`), run by a shim in `index.cjs`

**Decision.** `bridge --kind wasm` (TS/JS units only, as rust-anything's `--kind wasm`) builds the
port as a WASI module: `GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared` into
`build/<lib>.wasm`, exporting `GoAnythingAlloc`, `GoAnythingCall` and `GoAnythingFree` with
`//go:wasmexport` (generated `main_wasip1.go`; cgo is off there, so `main.go` is left out). The
JSON wire of docs/wire.md crosses the module's linear memory: the answer comes back as
`address << 32 | length`. `index.cjs` loads the module with a small WASI shim of its own (args,
environment, clocks, random bytes, stdout/stderr, sleep; every other call answers ENOSYS) behind
the same `call`/`free`/`decode` shape as the koffi loader, so the rest of the wrapper, `record`,
`diff`, `gate` and `enable` are unchanged. The default stays the C shared library, even for a
unit `analyze` calls portable.

**Why.** `js/wasm` needs `wasm_exec.js`, which is tied to the Go toolchain that built the module
and must be shipped and kept in step with it; `wasip1` is a standard ABI with `//go:wasmexport`
(Go 1.24+) that Node, Deno, browsers (with a shim like this one) and wasmtime all run. Node's own
`node:wasi` would do, but it is flagged experimental, warns on standard error and exists only in
Node; the shim is about a hundred lines and needs no flag. The binary wire is not carried into the module: its
buffers live in the host and koffi passes them by address, which a WebAssembly module cannot
read; calls take the JSON wire. The C shared library stays the default because every recorded
demo, benchmark and the binary wire use it (the two have not been timed against each other); the
wasm bridge is for code that must also run where no native library loads, as in rust-anything
(A4).

## 29. Android: Go's own cross-compiler with the NDK's clang, and a JNI entry point next to FFM

**Decision.** `build --profile android` builds the port with `GOOS=android GOARCH=<arm64|arm|
amd64|386> CGO_ENABLED=1 CC=<NDK>/…/<target><api>-clang go build -buildmode=c-shared`, one
library per ABI into `jniLibs/<abi>/lib<lib>.so`, with rust-anything's NDK discovery, ABIs, API
26 floor, 16 KB LOAD alignment check and exported-symbol check. The build adds one C file for the
duration of the build (`goanything_jni_android.c`): a JNI function that hands a `byte[]` to
`GoAnythingCall`. The Java and Kotlin wrappers keep the FFM loader for the desktop JVM in a class
of its own and call the JNI function when `java.vendor` is "The Android Project". `record` and
`diff --profile android` run go-anything's own drivers under ART: compiled for Java 22, dexed with
the SDK's d8 into one jar (the driver loads the classes from its own class loader, `@self`), and
started with `app_process` through adb.

**Why.** Android's runtime has no FFM API, so the desktop wrappers cannot load the library there;
JNI is what ART offers, and keeping FFM in a nested class means ART never loads it. Go needs no
`cargo-ndk` counterpart: its toolchain cross-compiles for every Android ABI, and the NDK clang is
only the C compiler and linker for cgo. d8 reads class files up to Java 22's on this machine's
build-tools (not JDK 27's), hence `--release 22` for the device's classes. The device drivers'
results come back on descriptor 3 as a local driver's do (a pipe to `cat` on the device: its
shell's own descriptors are a socket `/dev/fd/3` cannot reopen, and SELinux allows no FIFO in
`/data/local/tmp`), so time limits, restarts and the comparison are the host's, unchanged.
`bench` has no Android profile, as in rust-anything.

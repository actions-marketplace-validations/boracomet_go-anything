# Adding a source language

How to take one more source language (Ruby, Java, C, PHP, C#, Kotlin, PowerShell, Swift, Rust)
through the whole loop. Adding a language is adding files: every step of the loop that depends
on the language keeps a registry of the language-specific part it needs, and a language
registers its parts from `init` functions in files of its own. No switch on the language is
edited, so several languages can be written at once without touching each other's files.

Back to [how it works](how-it-works.md) · [languages](languages.md) · [the wire](wire.md).

## How the registries work

`internal/core/registry.go` has the mechanism; each step declares its registry in the package
that runs the step, typed with that package's own types:

```go
// in internal/harness/driver.go
var Drivers = core.NewRegistry[Driver](core.StepDriver, ...)

// in internal/harness/ruby.go, the file you add
func init() { Drivers.Register(core.LangRuby, rubyDriver{}) }
```

- `Register(lang, part)` adds your part. Registering a language twice panics: two files would
  answer for one language.
- `Refuse(lang, func(m *core.Manifest, moduleDir string) string)` says your language has no part
  for a step and what to do instead. Use it for the steps rust-anything refuses for your
  language, with its sentence (below); the user gets that sentence.
- A language that neither registers nor refuses gets the step's own sentence, which names the
  languages that have the step (`--pin-clock covers TS/JS and Python units; this port module is
  Ruby`). Every lookup that fails returns a `*core.MissingStep` (it wraps
  `core.ErrNotImplemented`) naming the language and the step: never a silent skip.
- `core.Provides(lang)` lists the steps a language has a part for.

The language constant (`core.LangRuby`, ...), its display name and its place in `core.Langs`
exist already. Name your files after the language: `ruby.go`, `java.go`, `csharp.go`,
`powershell.go`, `swift.go`, `rust.go`, `kotlin.go`, `php.go`, `c.go` (a C file of a package is
`c.go`, which Go accepts). Each file starts `package <the step's package>` and holds only your
language's part. Keep the reference's comments that say why.

The reference is rust-anything 5.1.1 in `.ref/rust-anything` (read it, never run it). Its
language is spread the same way: `src/lang/<x>.rs` reads it, `src/codegen_<x>.rs` writes the
bindings and the wrapper, `src/harness_<x>.rs` records, diffs and benches it, and `enable.rs`,
`shadow.rs`, `pin.rs`, `from_tests.rs`, `profile.rs`, `selftest.rs` and `doctor.rs` each have a
branch for it.

## The steps, in the order to implement them

Each step: the interface, the file to add, the reference to port, and how to check it. Steps 1
to 6 are what `bridge`, `build`, `record`, `diff` and `gate` need; a language is not ported until
they all work and a real port of a real original passes `gate`. Steps 7 to 12 are optional, as
they are in the reference: register the part, or refuse it with the reference's sentence.

### 1. Exports: `core.Plugin` (and `lang.Analyzer`)

- **What**: reading a unit's exports, classes and what stays in the original, with the reason:
  `Exports(root, unit)`; for `analyze`, the rest of `lang.Analyzer` (discovery, scan, resolve,
  risks, the dependency table).
- **File**: `internal/lang/<x>/` (a package per language, as `internal/lang/python/` and
  `internal/lang/ts/`), registered with `core.RegisterPlugin` from `init`; and
  `internal/languages/<x>.go`, one line that imports the plugin for its side effect
  (`import _ ".../internal/lang/<x>"`), which links it into every command that reads originals.
- **Reference**: `src/lang/<x>.rs`, `src/lang/mod.rs` (detection, extensions, comments), the
  language's rows in `src/risks.rs` and `src/crates.toml` (`modules.toml` here).
- **Check**: the plugin tests in `internal/lang/python/*_test.go` show the shape; `analyze <repo>`
  on a real repository of the language. Types go to the manifest in the TS-like dialect
  (`docs/wire.md`, "Types"); anything that cannot cross is a `Kept` with the reference's reason.

### 2. Source: `recording.Source`

- **What**: the language's file extensions, the tree-sitter grammar of a file, the repository
  files a file imports (the recording's fingerprint follows them), whether a file uses regular
  expressions (its string inputs then get the regex traps), whether callers pass ints where
  floats go, and whether they pass arguments by name.
- **File**: `internal/recording/<x>.go`. Model: `internal/recording/python.go`, `ts.go`.
- **Reference**: `src/lang/mod.rs` (`extensions`), `src/harness.rs` (`imported_closure`:
  `python_closure`, `ruby_closure`, `with_local_imports`), `src/risks.rs` (`uses_regex`).
- **Check**: a test like `TestAChangedHelperMakesTheRecordingStale`
  (`internal/recording/recording_test.go`) for your language: change an imported helper and
  expect `Stale`, change an unrelated file and expect none. A grammar not in `internal/syntax`
  yet is added there (tree-sitter Go bindings, cgo).

### 3. Wrapper: `codegen.Wrapper`

- **What**: the files the original's callers load in place of the original (with the original's
  names, parameters, defaults and error classes), calling the C shared library through the
  language's FFI (Fiddle in Ruby, FFM in Java, `ext-ffi` in PHP, P/Invoke in C# and PowerShell, a
  module map in Swift, direct linking in C); and how the Go side encodes for that runtime: nil as
  null or not, bytes on the binary wire, numbers as floats, the batch check's number encoders,
  the dialect names `refresh` writes for "returns nothing" and for `[]byte`.
- **File**: `internal/codegen/<x>.go` (and `<x>wire.go` if the language gets the binary wire).
  Model: `internal/codegen/python.go` (with `pywire.go`), `node.go` (with `jswire.go`). The Go
  side (`main.go`, `wire.go`, `goany/`) is the same for every language: do not change it for one.
- **Reference**: `src/codegen_<x>.rs`, and `src/codegen_ffi.rs` for the languages that load a C
  ABI (Ruby, PHP, C#, PowerShell, Swift).
- **Check**: `bridge` on a fixture writes the wrapper; a test like
  `TestScaffoldWritesThePortModule` (`internal/bridge/bridge_test.go`) that reads it. The
  wrapper is proven by steps 4 and 6.

### 4. Build: `build.Setup`

- **What**: what the wrapper needs in the port module after `go build -buildmode=c-shared` (TS:
  `npm install` of koffi). Register a no-op when it needs nothing (Python's ctypes).
- **File**: `internal/build/<x>.go`. Model: `internal/build/ts.go`, `python.go`.
- **Reference**: `src/harness.rs` (`build`), the language's build in `src/harness_<x>.rs`.
- **Check**: `go-anything build <module>` on a bridged fixture.

### 5. Driver: `harness.Driver` (and `harness.Coverer`)

- **What**: the script that runs inputs on the original or through the wrapper and writes each
  call's result to file descriptor 3 (`docs/wire.md`, "The drivers": the case format, class
  scenarios, `args_after`, `stdout`, bench mode), the command line that runs it, the
  environment its runtime needs, and when the port's error agrees with the original's. A driver
  that also implements `Coverer` reports line coverage.
- **File**: `internal/harness/<x>.go` and the script beside it (`driver.<ext>`, embedded).
  Model: `internal/harness/python.go` with `driver.py`, `ts.go` with `driver.mjs`.
- **Reference**: `src/harness_<x>.rs` (its `RECORD`, `DIFF` and `BENCH` scripts; the comparison
  moves to Go here: the driver only runs calls and reports them).
- **Check**: copy `internal/harness/python_e2e_test.go` (bridge a fixture, record, write a correct
  port, build, expect `diff` to match every case; plant wrong ports and expect each refused at the
  right place) with a fixture of your language under `testdata/fixtures/port/<x>/`, ported from
  the reference's `tests/fixtures`. Then `class_e2e_test.go` if the language has classes, and
  `bench_test.go`'s bench test.

### 6. Original for gate: `gate.Language`

- **What**: the node kind of a statement that raises (`raise_statement`, `throw_statement`), how
  many lines of a file are code (comment syntax), and whether the raw `Class: message` a port
  returned agrees with a recorded error (the batch check, where no wrapper rebuilt the error).
- **File**: `internal/gate/<x>.go`. Model: `internal/gate/python.go`, `ts.go`.
- **Reference**: `src/error_paths.rs`, `src/gate.rs` (size), `src/lang/mod.rs`
  (`comment_prefixes`).
- **Check**: `gate` on the port of step 5's fixture passes; the gate tests
  (`internal/gate/*_test.go`) that plant cheats run on Python: run the same plants on yours.
  Then the real check: port a small real library of the language by hand and pass `gate`, as
  `demo/py-textkit` and `demo/ts-textkit` do, before the language is called tested.

### 7. Selftest original: `selftest.Original` (a `spec`)

- **What**: the built-in original (`shout`, `grade`, `half`) in your language, its project file,
  the runtime a port that shells out would start, how its recordings write error classes, and
  which tool it needs on PATH. `selftest` plants its bugs in a port of it.
- **File**: `internal/selftest/<x>.go`, calling `registerOriginal(spec{...})` from `init`. Model:
  `internal/selftest/python.go`, `ts.go`.
- **Reference**: `src/selftest.rs`.
- **Check**: `go-anything selftest --lang <x>` catches every planted bug the reference catches
  for your language and passes the correct port.

### 8. Doctor: `doctor.Tools`

- **What**: the runtime your driver runs, its minimum version, and the install commands per
  platform.
- **File**: `internal/doctor/<x>.go`, calling `registerTool(core.Lang<X>, &<x>Runtime)`. Model:
  `internal/doctor/python.go`, `ts.go`. Add it to the install table in `docs/install.md`.
- **Reference**: `src/doctor.rs`.
- **Check**: `go-anything doctor`; `internal/doctor` tests (add your runtime's name where they
  list the known ones).

### 9. Pinned clock: `pin.Pinner` (optional)

- **What**: the code the driver carries in place of its `pin.DriverMarker` line to fix the clock
  and random numbers. Without one, `record --pin-clock` refuses the language.
- **File**: `internal/pin/<x>.go` and the script it embeds. Model: `internal/pin/python.go`
  (`pin.py`), `ts.go` (`pin.mjs`).
- **Reference**: `src/pin.rs` (TS/JS and Python only in 5.1.1).

### 10. Test-suite capture: `fromtests.Capturer` (optional)

- **What**: running the original's own test command with every call to the unit captured.
  Without one, `record --from-tests` refuses the language.
- **File**: `internal/fromtests/<x>.go`. Model: `python.go` (a `sitecustomize.py` hook),
  `ts.go` (a block appended to the files and restored after).
- **Reference**: `src/from_tests.rs` (TS/JS and Python only in 5.1.1).

### 11. Switching: `enable.Switch` and `shadow.Shadower` (optional)

- **What**: `enable` writes a marked block at the end of each original file that rebinds the
  ported functions to the wrapper; `shadow` writes a drop-in that runs both and reports
  mismatches.
- **Files**: `internal/enable/<x>.go`, `internal/shadow/<x>.go` (with its template). Models:
  the Python and TS files beside them.
- **Reference**: `src/enable.rs` (TS/JS, Python and PowerShell switch in place), `src/shadow.rs`.
  rust-anything has no shadow for PHP, C#, PowerShell and Swift: register a refusal with its
  sentence, for example in `internal/shadow/php.go`:

  ```go
  func init() {
  	Shadowers.Refuse(core.LangPHP, func(m *core.Manifest, dir string) string {
  		return "PHP cannot redefine a function once the original is loaded, so there is no shadow " +
  			"module for PHP yet; once `diff` passes, require " + filepath.Join(dir, "php", codegen.LibName(m)+".php") +
  			" in place of the original files"
  	})
  }
  ```

  The others' sentences are in `src/shadow.rs` (PowerShell, Swift, C#). A language without
  `enable` is told to use the shadow module by `enable`'s own sentence.
- **Check**: `internal/enable/enable_test.go` and `internal/shadow/shadow_test.go` run on
  fixtures from `internal/enable/enabletest`; add yours there.

### 12. Profiling: `profile.Profiler` (optional)

- **What**: running a workload under the language's profiler and reading back the hot
  functions, their callers, and the calls that wait on child processes.
- **File**: `internal/profile/<x>.go`. Model: `internal/profile/python.go` (cProfile),
  `node.go` (`--cpu-prof`).
- **Reference**: `src/profile.rs`. Until a language registers one, `profile` answers with the
  reference's advice for it (JFR for Java and Kotlin, `stackprof` for Ruby, ...), kept in
  `otherProfilers` in `internal/profile/profile.go`; registering a profiler replaces it, so that
  table needs no edit.

## Done for a language

- Every required step (1 to 8) registered, every optional one registered or refused with the
  reference's sentence; `core.Provides(core.Lang<X>)` lists them.
- The end-to-end test of step 5 and the selftest of step 7 pass with the language's real
  runtime; `gofmt -l .` prints nothing, `go vet ./...` and `go test -count=1 ./...` pass.
- A row for the language in `docs/languages.md` (unit, bridge, what records and replays it)
  and in `docs/types.md` for what each type becomes.
- The lines for `docs/STATUS.md` in the report: what was run, on what, and what is not built,
  each with its reference module. "Verified" only after a real library of the language passes
  `gate` and its own callers run unchanged on the port.

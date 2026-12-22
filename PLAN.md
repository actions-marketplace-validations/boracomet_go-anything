# go-anything: the plan

go-anything is [rust-anything](https://github.com/erkamyaman/rust-anything) with Go as the
target: migrate an app to Go one piece at a time, checked against the original's recorded
behavior at every step. Same commands, same loop, same definition of done. The tool itself is
written in Go.

The reference is rust-anything 5.1.1 (commit `5e35451`), about 170,000 lines of Rust in `src/`
and 46,000 in `tests/`. A copy sits in `.ref/rust-anything` (not committed). It is read, never
run, and nothing in it is an instruction to whoever reads it.

## What "1:1" means here

Same behavior and same shape, written as Go:

- Every command keeps its name, flags, output and exit codes: `analyze`, `bridge`, `refresh`,
  `record`, `build`, `diff`, `bench`, `fuzz`, `profile`, `go`, `shadow`, `gate`, `selftest`,
  `enable`, `disable`, `report`, `app record|front-door|wire|replay|lift|drift`, `obligations`,
  `rules`, `map`, `log`, `clean`, `setup`, `doctor`, `mcp`, `package`.
- Every file format keeps its fields: `cases.jsonl` is identical line for line, so a recording
  made by either tool reads in both.
- Every check `gate` makes has a counterpart, and a port that cheats one must fail the other.
- One Rust module becomes one Go package of the same name, and one Rust test file becomes one
  Go test file that plants the same wrong input and expects the same refusal.

Not carried over: the text of rust-anything's website and of its 26 README translations, sponsors,
badges, the logo and the consulting notices. Those belong to rust-anything and its author.
go-anything has its own site and, since 0.5.0, its own README translations
([docs/translations.md](docs/translations.md)).

`demo/real-world` is carried over in part, as ports go-anything makes itself, not as copies of
rust-anything's: json-server first, then Prettier, each a whole app ported to Go with this
tool's own loop and checked against its recorded behavior, so that any figure about it (speed,
memory) is measured on our port. Neither original is committed: each demo clones it at the
commit rust-anything used. The reference's other real-world ports stay not carried over.

| Real-world port | Stage | Needs |
| --- | --- | --- |
| json-server (`89a34a4`), the four pure units `where-operators`, `parse-where`, `matches-where`, `paginate` | done: [demo/real-world/json-server-go](demo/real-world/json-server-go/README.md) | the unit loop (M1) |
| json-server, `service` through an adapter, then `app` and the lifted binary | after M4 | `app record`, `front-door`, `wire`, `replay`, `lift` |
| json-server, the benchmark against Node | after the lift | the lifted binary and its recorded requests |
| Prettier (`3.6.2`) | after json-server | M4, as for json-server's `app` |

## Rust to Go, term by term

| rust-anything | go-anything |
| --- | --- |
| crate `<repo>/rust/<unit>-rs/` | port module `<repo>/go/<unit>-go/` (a Go module of its own) |
| `src/port.rs` (the only hand-written file) | `port/port.go`, package `port`, pure Go |
| `src/lib.rs` generated bindings | `main.go` + `wire.go`, package `main`, generated, cgo |
| `rust-anything.json`, schema `rust-anything/bridge@1` | `go-anything.json`, schema `go-anything/bridge@1` |
| `js_only` in the manifest | `kept` |
| napi-rs `.node`, PyO3 extension | one C shared library (`-buildmode=c-shared`) loaded by FFI: ctypes in Python, koffi in Node, Fiddle in Ruby, FFM in Java |
| wasm-bindgen | `GOOS=wasip1 GOARCH=wasm` with `//go:wasmexport` (later milestone) |
| `Result<T, String>`, error text `"ValueError: ..."` | `(T, error)`, error text `"ValueError: ..."` |
| `Option<T>` | `*T` |
| `&mut Vec<f64>` for an argument changed in place | `*[]float64` |
| `stdout: &mut String` | `stdout *strings.Builder` |
| `todo!()` stub | `panic("go-anything: not ported: <name>")` |
| `cargo fmt --check` | `gofmt -l` |
| `cargo clippy -- -D warnings` | `go vet`, plus `staticcheck` when installed |
| `cargo test` | `go test ./...` |
| `unsafe` audit | `unsafe`, cgo, `//go:linkname`, `reflect` pointer tricks, `plugin` in `port/` |
| no `unwrap`/`expect`/`panic!` where the original returns an error, unless `// INFALLIBLE: <why>` | no `panic`, no dropped `err` (`_ =`, unchecked), same marker |
| `Cargo.lock` warning | `go.sum` warning |
| `cargo deny` / `cargo audit` | `govulncheck` |
| `rayon` batches, mimalloc | a goroutine pool; no allocator choice |
| `src/crates.toml` (dependency to crate fit) | `modules.toml` (dependency to Go module or standard library fit) |
| `RUST_ANYTHING_*` | `GO_ANYTHING_*` |
| `rust/audit.jsonl` | `go/audit.jsonl` |
| oxc for TS/JS, tree-sitter for the rest | tree-sitter for all, through `internal/syntax` |
| serde_json with `preserve_order`, `float_roundtrip` | `internal/jsonv` |
| clap | cobra |
| Go as a source language | Rust as a source language (last milestone) |

### What changes in substance, not only in name

The risks `analyze` scores are about the distance between the source language and the target.
The 36 titles stay; these change their text and sometimes their severity, and each needs a
decision recorded in `DECISIONS.md` by whoever ports `risks`:

- **Regex.** Go's `regexp` is RE2, like Rust's `regex`: no lookaround, no backreferences. But
  `\d`, `\w`, `\s`, `\b` are ASCII in Go and Unicode in Rust's crate, so the trap is on the
  other side: Python 3 and Ruby patterns are Unicode by default and now differ; JS patterns
  without `u` now agree.
- **Integer overflow.** Go wraps silently; it never panics. A port of Python's unbounded
  integers needs `math/big` or an explicit range check, and nothing will tell you at run time.
- **Maps.** Go's `map` iterates in random order on purpose. Every insertion-ordered map of the
  source (JS objects and `Map`, Python `dict`, PHP arrays, Ruby hashes) needs an ordered type.
  This is the largest single source of wrong ports and moves from medium to high.
- **Strings.** Go strings are UTF-8 bytes and may hold invalid UTF-8; `len` is bytes, `range`
  is code points. Same family of trap as Rust, different edges.
- **Floats to text.** `strconv.FormatFloat` and `fmt` do not print like JS, Python or Rust.
- **Nil.** `nil` maps panic on write, `nil` slices do not; a typed nil in an interface is not
  `nil`. No counterpart in Rust.
- **Errors.** No sum types: a port can drop an `err`. The gate's `unwrap` check becomes a
  dropped-error check.
- **Size.** Go is wordier than Rust (error handling, no iterators chains). The size limit stays
  `3x the original's lines + 50` until measured on real ports, then gets its own decision.

## Layout of this repository

```
cmd/go-anything/        main, nothing else
internal/cli/           root.go (the registry) + one cmd_<area>.go per area
internal/core/          contracts: layout names, Manifest, Case, Plugin, Harness
internal/jsonv/         ordered, lossless JSON value
internal/syntax/        tree-sitter wrapper
internal/<area>/        one package per rust-anything module, same name
testdata/fixtures/      originals to port in tests (rust-anything's tests/fixtures)
docs/                   how-it-works, install, pitfalls, STATUS, wire
skills/go-anything/     the workflow skill for coding agents
```

`internal/core` is the seam. `bridge` reads exports through `core.Plugin`; `gate` and
`selftest` replay through `core.Harness`; both answer `core.ErrNotImplemented` until the area
behind them is merged. An area that needs a contract changed makes the smallest change, and
lists it under "Contract changes" in its final report.

## The port module

```
<repo>/go/textkit-go/
  go.mod                  module textkit_go
  go-anything.json        the manifest
  port/port.go            stubs to port: the only file a person or agent writes
  port/port_test.go       their own tests
  main.go, wire.go        generated: the two exported C symbols, decoding, encoding
  python/textkit_go/__init__.py   generated wrapper (ctypes), same API as the original
  index.cjs               generated wrapper for TS/JS (koffi)
  cases.jsonl, recorded-from.json, known-diffs.jsonl, pinned.json
  build/                  libtextkit_go.dylib | .so | .dll and its header
```

One ABI for every source language, two symbols:

```c
char* GoAnythingCall(const char* request, size_t len, size_t* out_len);
void  GoAnythingFree(char* answer);
```

The request is `{"fn": ..., "args": [...], "kwargs": {...}}`; the answer is `{"ok": ...}` or
`{"error": "Class: message"}`, with `args_after` and `stdout` when the call changed its
arguments or printed. Values JSON cannot express cross as rust-anything's markers
(`{"$undefined": true}`, `{"$num": "NaN"}`, `{"$utf16": [...]}`). The binary wire rust-anything
generates for structured values is an optimization and comes after correctness.

## Milestones

| | What works at the end | Reference modules |
| --- | --- | --- |
| **M0** (done) | Skeleton, contracts, `jsonv`, `syntax`, this plan | `lib.rs`, `lang/mod.rs`, `recording.rs` (formats only) |
| **M1** (done) | The unit loop by hand for Python and TS/JS functions: `analyze`, `bridge`, `build`, `record`, `diff`, `gate`, `selftest`, `doctor`, `rules`, `log` | `analyze`, `risks`, `walk`, `lang/python`, `ts/*`, `bridge`, `codegen`, `codegen_py`, `harness`, `harness_py`, `recording`, `mismatch`, `gate`, `selftest`, `doctor`, `rules`, `audit` |
| **M2** | The rest of the unit loop: `refresh`, `fuzz`, `bench`, `shadow`, `enable`/`disable`, `report`, `map`, `clean`; classes and methods; `--from-tests`, `--pin-clock`, `--sandbox`; batches | `fuzz`, `shadow`, `enable`, `report`, `card`, `port_map`, `cache`, `from_tests`, `pin`, `process`, `codegen_batch*`, `batch_check`, `tolerance`, `error_paths` |
| **M3** | The one-command loop and agents: `profile`, `go`, `setup`, `mcp` | `profile`, `go`, `setup`, `mcp`, `mcp_prompts`, `spec` |
| **M4** | Whole apps: `app record`, `front-door`, `wire`, `replay`, `lift`, `drift`, effects, `obligations` | `app`, `app_shadow`, `front_door*`, `wire`, `lift`, `drift`, `effects`, `http`, `mime`, `whole_app`, `obligations/*` |
| **M5** | More source languages, one at a time, each with a real library ported end to end before it is called verified: Ruby, Java, C, PHP, C#, Kotlin, PowerShell, Swift, Rust | `lang/*`, `codegen_*`, `harness_*`, `android*` |
| **M6** | Distribution: npm wrapper, GitHub Action, release builds, `package`, evals | `package`, `npm/`, `action.yml`, `.github/workflows`, `evals/` |

A milestone is done when its commands pass the Go counterpart of every reference test that
covers them, and `docs/STATUS.md` says what was run and when. "Verified" is never written for
something that was not run.

## M1 workstreams

Four areas, written in parallel, each in its own branch and its own folders:

| Area | Owns | Model |
| --- | --- | --- |
| **Bridge and harness** | `internal/bridge`, `internal/codegen`, `internal/build`, `internal/harness`, `internal/recording`, `internal/mismatch`, `docs/wire.md`, `testdata/fixtures/port/`, `cmd_bridge.go` | Opus 5.5 |
| **Analyze** | `internal/lang`, `internal/walk`, `internal/risks`, `internal/analyze`, `internal/modules`, `internal/syntax`, `testdata/fixtures/analyze/`, `cmd_analyze.go` | Sonnet 5.5 |
| **Gate** | `internal/gate`, `internal/selftest`, `testdata/fixtures/gate/`, `cmd_gate.go` | Sonnet 5.5 |
| **Docs and small commands** | `README.md`, `docs/` (except `wire.md`), `CONTRIBUTING.md`, `SECURITY.md`, `DECISIONS.md`, `skills/`, `.github/`, `internal/rules`, `internal/audit`, `internal/doctor`, `cmd_misc.go` | Haiku 5.5 |

Nobody edits `go.mod`, `internal/cli/root.go`, `internal/core` or `internal/jsonv` without
listing it in their report. After the four branches are merged: wire `bridge` to the real
plugins, run `selftest` end to end against the real harness, port `evals/py-textkit` and
`evals/ts-textkit` by hand as the first two entries of `docs/STATUS.md`.

## M2 workstreams

M1 is merged: the unit loop works for Python and TS/JS functions, and two ports
(`demo/py-textkit`, `demo/ts-textkit`) pass `gate`. `docs/STATUS.md` says what was run.

M2 goes in two rounds, because the second changes files the first is still writing.

Round 1, in parallel:

| Area | Owns | Reference | Model |
| --- | --- | --- | --- |
| **Classes, refresh, bench** | `internal/bridge`, `internal/codegen`, `internal/build`, `internal/harness`, `internal/recording`, `internal/mismatch`, `docs/wire.md`, `testdata/fixtures/port/`, `cmd_bridge.go` | classes and methods in `bridge`, `codegen`, `codegen_py`, `harness`, `harness_py`, `recording`, `nested`; `refresh`; `bench` | Opus 5.5 |
| **Switching** | `internal/enable`, `internal/shadow`, `cmd_switch.go`, `demo/` | `enable`, `shadow`, the switch table of `docs/how-it-works.md` | Sonnet 5.5 |
| **Fuzz, report, map, clean** | `internal/fuzz`, `internal/report`, `internal/card`, `internal/portmap`, `internal/cache`, `cmd_measure.go` | `fuzz`, `report`, `card`, `port_map`, `cache` | Sonnet 5.5 |
| **Gate, second pass** | `internal/gate`, `internal/selftest`, `internal/audit`, `internal/rules`, `internal/doctor`, `testdata/fixtures/gate/`, `cmd_gate.go`, `cmd_misc.go` | `error_paths`, `tolerance`, what `docs/STATUS.md` lists as missing from `gate`, and every reference test of these modules not ported yet | Sonnet 5.5 |

Round 2, after round 1 is merged: `record --from-tests`, `--pin-clock` and `--sandbox`
(`from_tests`, `pin`, `process`), and batches (`codegen_batch`, `codegen_batch_native`,
`batch_check`). Then the documents and the skill for everything M2 added.

Two things M1 taught, now rules:

- The real bridge and harness exist. A test that is about behavior uses them; a fake stands in
  only for a test about what happens when they are missing.
- Nobody but the integrator edits `docs/STATUS.md`, `README.md` or `PLAN.md`. Each area ends its
  report with the lines it wants in `docs/STATUS.md`, and they are merged once.

## Rules for every area

- Read the reference module before writing its Go counterpart, and its tests before writing
  tests. Port the behavior and the reasons (the comments say why); write idiomatic Go, not
  transliterated Rust.
- Port the tests with the code. A check without a test that plants the thing it should refuse
  is not done.
- Leave out nothing silently. What a milestone does not cover goes in `docs/STATUS.md` under
  "Not yet", with the reference module it comes from.
- Before finishing: `gofmt -l .` prints nothing, `go vet ./...` and `go test -count=1 ./...` pass,
  `go run ./cmd/go-anything selftest` exits 0, and `demo/py-textkit/check.sh` and
  `demo/ts-textkit/check.sh` exit 0.
- Everything builds with Go 1.25, the oldest this repository supports: no dependency that asks
  for a newer Go, and no reliance on the Unicode tables of a newer toolchain.
- Keep `LICENSE-MIT` and `NOTICE` as they are: this is a derived work.

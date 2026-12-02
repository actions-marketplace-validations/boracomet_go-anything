# Parity with rust-anything: the gate area

The reference is rust-anything 5.1.1 (`src/gate.rs`, `error_paths.rs`, `tolerance.rs`,
`selftest.rs`, `audit.rs`, `rules.rs`, `doctor.rs`, and the sections "What gate refuses to
count", "A larger port by decision" and "Does the checking work?" of `docs/how-it-works.md`).
This file says, for each check, flag, note and message of the reference's `gate`, whether
go-anything has it, has it differently, or lacks it; what `selftest` does with the plant it
cannot catch; and, for each reference test of these modules, what it became here.

Status values: **same** (same behavior, the Go idiom for the Rust word), **differs** (the same
promise kept another way; the reason is given), **added in this pass**, **lacks** (and why:
a later milestone or round, or blocked on another area).

## 1. `gate`: every check

| Reference check (`gate.rs`) | go-anything | Status |
| --- | --- | --- |
| `fmt` (`cargo fmt --check`) | `gofmt` | same |
| `clippy -D warnings` | `go vet`, and `staticcheck` when installed (ST1005 off: a port's error text is `Class: message`) | same |
| `cargo test` | `go test` | same |
| `unsafe` without `// SAFETY:` | `unsafe`: `unsafe`, cgo, `//go:linkname`, `plugin`, `reflect` pointer tricks in `port/` | differs: Go has no safety comment to accept, so none of these may stand |
| `ported` (`unimplemented!`, `todo!`, a function that only panics) | `ported` (`panic("go-anything: not ported: ...")`, a function that only panics) | same |
| `size` (3x + 50, `[[size]]` decision with its ADR, notes) | `size`, same limits, same ADR file and `go/obligations-decisions.toml` | same |
| `literals` (strings 8+ chars, numbers 5+ digits, 3 fail, 2 named, `// recorded-literal:` needs a reason and excuses two, the three recording files named in code) | `literals` | same |
| `runtime` (starts a process, loads a library, embeds the original or the recording, reaches outside the crate, `build.rs`) | `runtime` (os/exec and the other ways to start a process, `plugin`, embedded interpreters and WebAssembly runtimes, `//go:embed` of the recording, paths that reach the recording or leave the module, lookups of where the module lives) | same, with Go's spellings |
| `spawns` (`// SPAWNS:` counts only if the original starts processes) | `spawns` | same |
| `tests` (counts tests, assertions, `#[ignore]`; baseline in `.rust-anything/tests.json`) | `tests` (`func TestX`, `t.Run`, `t.Errorf` and the other failing calls, `t.Skip`; baseline in `.go-anything/tests.json`) | same; Go has no `should_panic` |
| `error cases` (every export that fails on purpose has a recorded failing case) | `error cases`, found in the syntax tree of the function (tree-sitter) instead of by lines | differs: a `throw` in a comment, string or other function is never counted; same detail strings |
| `panics` (`unwrap`, `expect`, `panic!` where the original returns an error; `// INFALLIBLE:`) | `panics`: `panic(` and a dropped `error` (type-checked), through the calls an export reaches | differs: the Go counterpart is wider (a dropped `error` is the `unwrap` of Go) |
| `lockfile` (Cargo.lock matches; warning only) | `go.sum` (warning only) | same |
| `advisories` (`cargo deny`/`cargo audit`; warning only) | `govulncheck` (warning only) | same |
| `build` (`harness::build`, last 15 lines, `spawn_fix`) | `build` through `core.Harness`, last 15 lines, "install `x`, or run `go-anything doctor`" when a tool did not start | same |
| `recording` (stale, edited, missing `recorded-from.json`, legacy mark, loosened after record, empty, dropped, per-export case, shrank, `--accept-smaller-recording`) | `recording`, every part | same |
| `recording`: `--accept-dropped N` (dropped cases fail unless named; the note; `dropped_accepted` in the baseline) | `Options.AcceptDropped`, the reference's wording, the note, `dropped_accepted` in `.go-anything/tests.json` | **added in this pass** |
| `recording`: `fuzz::recover_interrupted` (puts back the recording a killed `fuzz` left) | not there | lacks: `fuzz` is the measure area's (M2 round 1) |
| `coverage` (every export has a recorded case; how much of the original the cases ran, as a line; the exports listed up to 20) | `coverage`: the line is measured at gate time by the new `core.Harness.Coverage` (Python: `sys.monitoring`/`sys.settrace`; TS/JS: V8 coverage); the exports without a case fail it; the figure is in `gate --json` as `coverage` | **added in this pass**; differs: rust-anything measures at `record` time and saves it in `recorded-from.json`, here the harness measures the recorded cases again at gate time (nothing in `record` changed). A harness that cannot measure leaves the line out and says so in a note |
| `coverage`: waived obligations (`[[waive]]`, bound obligations) | not read | lacks: obligation ids are M4 (`obligations`) |
| `api` (`d.missing`) | `api`: every export is a top-level `port.<GoName>` with the signature the manifest lists | differs: checked from the port's source, so it also runs before a build |
| `behavior` (`passed/total recorded cases match`, `no recorded cases`, accepted known diffs counted apart) | `behavior` | same |
| `batch` (`batch_check.rs`) | not there | lacks: batches are round 2 |
| `accepted diffs` (`--accept-known-diffs N`, a tenth of the cases, no baseline counts every entry) | `accepted diffs` | same |
| `known diffs` (entries that no longer differ fail; an entry that explained a held-out input is not stale) | `known diffs`; the held-out replay now reads `known-diffs.jsonl` (`DiffOptions.KnownDiffs`) and the entries it used are not stale | **added in this pass** (the second half) |
| `held-out` (fresh and perturbed inputs; seed; `--held-out-seed`; `--held-out-cases N`, 0 off with a note; shortest failure first, `also:` lines; known diffs accepted and counted; "nothing new to try"; none recordable fails; run stopped after twelve case timeouts; replay command in the fix) | `held-out`, all of these | **added in this pass**: known diffs, none recordable, left-out count, shortest first, the twelve-timeout stop (a deadline of twelve case timeouts on the replay), `--node-arg` in the replay command |
| `held-out`: inputs outside the declared parameter types counted as left out (`ill_typed`) | not needed: the generator draws from the declared types | differs |
| `held-out`: skipped for a language `fuzz` is untested on | not needed: both languages that exist are run end to end | n/a until M5 |
| `held-out`: the fix names `fuzz --seed N --keep` | names `gate --held-out-seed N` only | lacks: `fuzz` is round 1 of the measure area |
| `lifted` (a unit lifted into an app) | not there | lacks: `app lift` is M4 |
| `enable_preflight`, `known_diffs_problem`, `tests_baseline` (what `enable` and `map` call) | `gate.EnablePreflight`, `gate.KnownDiffsProblem`, `gate.RecordedCasesAtLastGate` | **added in this pass**, for the switching and measure areas |

## 2. `gate`: flags, output and notes

| Reference | go-anything | Status |
| --- | --- | --- |
| `gate [crate]`, default `.` | `gate [module]` | same |
| `--json` (the report, `schema`, `comparison`, `notes`, `checks`, `failed`, `behavior`) | `--json` (`go-anything/gate@1`, plus `coverage`) | same |
| `--json-events` (one line per check, then a `result` line; conflicts with `--json`) | `--json-events`, same conflict | same |
| `--held-out-cases N` (default 50), `--held-out-seed N` | same | same |
| `--accept-known-diffs N`, `--accept-smaller-recording` | same | same |
| `--accept-dropped N` | `--accept-dropped N` | **added in this pass** |
| `--node-arg` (extra arguments for every node process) | `--node-arg`, carried through the context (`core.WithNodeArgs`) to the harness | **added in this pass** |
| first lines: `comparison: exact` / `comparison loosened: ...`, the error-messages line | same | same |
| `note:` lines: size by decision, `--accept-known-diffs`, legacy recording, dropped accepted, smaller recording accepted, held-out off, escape hatches, tests baseline missing | same; plus `coverage not measured: why` | same |
| detail column aligned, continuation lines indented, `fix:` under a failed check, `Gate passed.` / `Gate failed.` | same | same |
| every gate appends to `rust/audit.jsonl` and saves `last-gate` | `go/audit.jsonl`, `.go-anything/last-gate.json` | same |
| exit status 1 when a check fails | same | same |

### The tests baseline on a fresh checkout

`demo/*`'s `gate` prints "the tests baseline is missing although this module passed gate before".
That is the reference's behavior, not a bug: the baseline is `.go-anything/tests.json`
(`.rust-anything/tests.json` there), which is not committed, while the audit log is. A fresh clone
of a committed port has the log and no baseline, so the first gate says so once; the passing gate
saves the baseline and the next one does not. Without a baseline every entry of
`known-diffs.jsonl` counts as new (the reference's comment: "a fresh clone: `.rust-anything/` is
not committed"). `TestAFreshCheckoutOfAPortThatPassedBeforeSaysItsTestsBaselineIsMissing` pins it.

## 3. `selftest`: "port prints extra output"

The reference lists this plant as a known gap too, with the same reason
(`src/selftest.rs:222-226`, `docs/how-it-works.md` line 483): a unit's `diff` compares printed
text only as the `stdout` the port is handed when the original prints, not what the port prints
with `println!` (here `fmt.Println`) to the real standard output, which the capture never sees
(`docs/how-it-works.md` line 109). Nothing in go-anything makes it catchable differently from the
reference: the Go port's `fmt.Println` writes to the driver process's file descriptor 1, which the
harness reads as "what the code prints outside a call is not part of any case". It stays a known
gap; `selftest` lists it with the reason and exits 0 (`--strict` fails on it), and `selftest`
turns the row into `UNEXPECTED` if the gap ever closes.

## 4. Left for round 2 or later

- `batch` and `batch_check.rs` (batches): round 2.
- Anything about classes in `gate` (`api`, the per-export `coverage`, error cases of methods):
  round 2. The Go code reads a class from the manifest and a recorded case that has a `class`
  member; once `core.Case` has the scenario fields (classes, in the bridge area) `exportsWithoutCase`
  and `verifyRecording` should read `Case.Class` instead of the member.
- The `[[waive]]` and `[[attest]]` tables of the decisions file and the obligation ids of
  `coverage`: M4.
- `lifted` (`app lift`): M4.
- The recording lock and `recover_interrupted` of `fuzz`: with `fuzz`.
- The import closure in the recording's fingerprint: `recording.Fingerprint` hashes the unit's
  files only, so a change in a helper the unit imports does not make the recording stale (the
  reference hashes the imported repository files too). `record` and `gate` both call it, so they
  agree, but the stale check is weaker than the reference's. The code that follows imports exists
  in `internal/gate/original.go` (`importedClosure`); it belongs in a package both can import. The
  recording area owns `internal/recording`: a finding for it.

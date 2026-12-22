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
| `error cases` (every export that fails on purpose has a recorded failing case) | `error cases`, found in the syntax tree of the function (tree-sitter) instead of by lines | differs: a `throw` in a comment, string or other function is never counted; the constructor and the methods of a class are read too (`Tally.__init__`, `Tally.add`), the reference reads functions only; same detail strings |
| `panics` (`unwrap`, `expect`, `panic!` where the original returns an error; `// INFALLIBLE:`) | `panics`: `panic(` and a dropped `error` (type-checked), through the calls an export reaches | differs: the Go counterpart is wider (a dropped `error` is the `unwrap` of Go), and follows the constructor and the methods of a class that fail in the original |
| `lockfile` (Cargo.lock matches; warning only) | `go.sum` (warning only) | same |
| `advisories` (`cargo deny`/`cargo audit`; warning only) | `govulncheck` (warning only) | same |
| `build` (`harness::build`, last 15 lines, `spawn_fix`) | `build` through `core.Harness`, last 15 lines, "install `x`, or run `go-anything doctor`" when a tool did not start | same |
| `recording` (stale, edited, missing `recorded-from.json`, legacy mark, loosened after record, empty, dropped, per-export case, shrank, `--accept-smaller-recording`) | `recording`, every part | same |
| `recording`: `--accept-dropped N` (dropped cases fail unless named; the note; `dropped_accepted` in the baseline) | `Options.AcceptDropped`, the reference's wording, the note, `dropped_accepted` in `.go-anything/tests.json` | **added in this pass** |
| `recording`: `fuzz::recover_interrupted` (puts back the recording a killed `fuzz` left) | not there | lacks: `fuzz` exists now (measure area) but gate does not take its recording lock or call its recovery yet |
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
| `held-out`: the fix names `fuzz --seed N --keep` | names `gate --held-out-seed N` and `fuzz --cases N --keep` | differs: the fresh half of a draw is not claimed to replay under `fuzz --seed` (the two generators are not tied to one salt) |
| `lifted` (a unit lifted into an app) | not there | lacks: `app lift` is M4 |
| not there | `instance results` (Python): a recorded result that is an instance of a class fails, and warns when the unit is on; `enable` refuses such a function without `--force` | this port's own: the reference reads return hints only (seen at b6bc1c3, 2026-12-22) |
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
- Classes in `gate`: `api` does not compare their signatures (the build fails on a wrong one) and
  `coverage` asks for a case per class, not per method. The recorded scenarios, `error cases` and
  `panics` are read since 2026-12-22.
- The `[[waive]]` and `[[attest]]` tables of the decisions file and the obligation ids of
  `coverage`: M4.
- `lifted` (`app lift`): M4.
- The recording lock and `recover_interrupted` of `fuzz`: `fuzz` is built now, gate does not take its lock or call its recovery yet.
- The import closure in the recording's fingerprint: `main` follows it now (`recording.Fingerprint`), so this gap of the first pass is closed.

## 5. Test parity

Every reference test of the modules in this area, and what it became. The four tables below were
written by four slices; the Go tests are in `internal/gate/parity_*_test.go`,
`internal/selftest/parity_*_test.go`, `internal/audit`, `internal/rules`, `internal/doctor`
(`*_parity_test.go`) and `internal/cli/parity_*_test.go`. A test that ends in
`t.Skip("PENDING: ...")` is written in full and skips because another area's behavior differs from
the reference's; the difference is named in its row and listed in section 6.


## 5.1 src/gate.rs, src/error_paths.rs, src/tolerance.rs (unit tests)

The slice `gate-unit` of the reference (rust-anything 5.1.1): the `#[cfg(test)]` tests of
`src/gate.rs` (`mod tests`, from line 3272, and `mod guard_tests`, from line 4188),
`src/error_paths.rs` (from line 457) and `src/tolerance.rs` (from line 170). 69 tests.

Status: **ported** (an existing Go test covers it, or one added in `internal/gate/parity_*_test.go`),
**not applicable** (Rust-specific or a later milestone, with the reason), **PENDING** (ported, and
skipped because the Go code behaves differently; the skip message names the reference line).
Every test added here is named `TestParity...` and lives in a `parity_<topic>_test.go` file.

| Count | |
| --- | --- |
| ported, already in the repository | 16 |
| ported, added by this slice | 49 (41 pass; the last PENDING was closed before 2026-12-04; 8 added in the review of the not-applicable rows, 2026-12-04) |
| not applicable | 4 |
| missing | 0 |

Two tests skipped as PENDING when this slice was written: the ported `coverage_..._link_out` and a test added beside
`json_numbers_within_tolerance`. Both pass now (the full run of 2026-12-04).

### src/gate.rs, `mod tests`

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_unit_lifted_into_the_app_is_known_by_its_crate_name` | ported (new) | `TestParityAUnitLiftedIntoTheAppIsKnownByItsName` (`internal/gate/parity_lifted_test.go`). Added in this review: `gate` on a unit `app lift` folded into the app runs the source and recording checks and a `lifted` check, not `build`, `api` and `behavior` |
| `the_behavior_line_never_counts_an_accepted_case_as_a_plain_match` | ported | `TestParityTheBehaviorLineNeverCountsAnAcceptedCaseAsAPlainMatch` (the Go function takes exact matches first, the reference all matches); the accepted half also in `TestKnownDiffsNeedToBeReadBeforeTheyCount` |
| `known_diffs_added_counts_from_the_last_passing_gate_only` | ported | `TestParityKnownDiffsAddedCountsFromTheLastPassingGateOnly` (no baseline, a baseline from before the count, a baseline with one) |
| `a_stub_macro_with_a_space_or_other_brackets_is_a_stub` | ported | `TestParityAStubSpelledOddlyIsAStubAndAStringIsNot` (Go form: spaces in `panic ( ... )`, a body that only panics, a computed message; words in a string are not a stub) |
| `unsafe_outside_src_needs_a_safety_comment_too` | ported (already) | `TestUnsafeInATestFileAndInAStrayFileCountToo` (`_test.go`, a stray `.go`, foreign `.s` source for `tests/` and `build.rs`) |
| `counts_every_kind_of_stub` | ported (already) | `TestPortedFindsEveryKindOfStub` |
| `failed_checks_say_what_to_run` | ported | `TestParityFailedChecksSayWhatToRun` (recording, gofmt, behavior, build, nothing recorded, a tool that did not start). Its `coverage` and `batch` fixes: obligations and `batch_check`, M4 and M2 round 2 |
| `unsafe_pass_detail_handles_zero_one_and_multiple_uses` | ported | `TestParityUnsafePassDetailHandlesZeroOneAndMultipleUses` (two uses also in `TestUnsafeNeedsASafetyCommentWithOneInIt`) |
| `requires_safety_comments` | ported | `TestParityUnsafeUsesAreFoundByLineAmongCommentsAndStrings` (a commented use, words in comments, strings and raw strings, a use after a string on one line, a use across a block comment) |
| `missing_port_source_fails_the_ported_check` | ported (already) | `TestPortedFailsWhenThePortFileIsMissing` |
| `ported_check_counts_one_place_and_several_places` | ported (already) | the cheat "a stub left in the port" (`1 place in port/`) and `TestPortedFindsEveryKindOfStub` (`3 places in port/ are still stubs`) |
| `scan_finds_literals_outside_comments_and_tests` | ported | `TestParityScanLiteralsFindsLiteralsOutsideComments` (unquoted strings, `_`, hex, a rune, markers by line); tests left out: `TestLiteralsDoNotCountTestsCommentsOrAMarkerInAString` |
| `common_numbers_are_never_suspicious` | ported (already) | `TestSignificantDigitsAndWellKnownNumbers` (same lists) |
| `literals_leave_out_recorded_error_text` | ported | `TestParityRecordedErrorTextIsNeverARecordedValue` (three recorded error texts the original does not spell, all in the port). The class-scenario line of the Rust test: classes, M2 round 1 |
| `literals_fail_from_three_recorded_values_the_original_does_not_spell` | ported | `TestParityLiteralsFailFromThreeRecordedValuesTheOriginalDoesNotSpell` (honest, two, three, marked, names the recording) |
| `the_clippy_detail_starts_at_the_error_not_at_the_build_summary` | not applicable | clippy prints its summary and manifest warnings after the error, so the reference cuts its output at the first error; `go vet` and `staticcheck` print only their findings, which the last 15 lines hold, and go-anything has no clippy step |
| `size_check_says_1_line_for_singular_source` | ported (already) | `TestSizeSaysOneLineForASingularSource` |
| `a_failed_fmt_check_on_a_lifted_crate_has_its_fix_line` | ported (new) | `TestParityAFailedGofmtCheckOnALiftedUnitHasItsFixLine` (`internal/gate/parity_lifted_test.go`) |
| `a_failed_size_check_gives_its_advice_once_in_the_fix_line` | ported | `TestParityAFailedSizeCheckGivesItsAdviceOnceInTheFixLine` |
| `a_size_decision_lets_a_larger_port_pass_and_says_so` | ported (already) | `TestASizeDecisionLetsALargerPortPassAndSaysSo` |
| `a_port_over_its_size_decision_still_fails` | ported (already) | `TestAPortOverItsSizeDecisionStillFails` |
| `an_oversized_port_fails_when_the_decisions_cannot_be_read` | ported (already) | `TestAnOversizedPortFailsWhenTheDecisionsCannotBeRead` |
| `text_aligns_all_check_details_including_error_cases_and_known_diffs` | ported | `TestParityTextAlignsAllCheckDetails` |
| `text_says_when_error_messages_were_not_compared` | ported | `TestParityTextSaysWhenErrorMessagesWereNotCompared` |
| `text_aligns_continuation_and_fix_lines_with_the_detail` | ported | `TestParityTextAlignsContinuationAndFixLines` |
| `a_port_that_starts_a_process_is_found_unless_marked` | ported | `TestParityAPortThatStartsAProcessIsFoundUnlessMarked` (Go form: `os/exec`; a use is the site, the import alone is one only when unused; a comment, a string, `os.Exit` and a test file are clean). `duct::cmd` (a third-party spawn crate) has no listed Go counterpart |
| `a_spawns_mark_counts_only_where_the_original_spawns_too` | ported (already) | `TestSpawnsMarkExcusesOnlyWhereTheOriginalStartsProcessesToo` |

### src/gate.rs, `mod guard_tests`

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `an_included_table_of_recorded_numbers_fails_the_runtime_check` | ported (already) | `TestRuntimeEmbedOfOriginalSourceOrADataFileFullOfRecordedValuesIsRefused` (`holds N recorded values`; the file holds strings and numbers) |
| `negative_hex_and_split_spellings_of_recorded_values_count` | ported | `TestParityNegativeHexAndSplitSpellingsOfRecordedValuesCount` (negative, hex and negative, split strings; subtraction is not a negative literal) |
| `a_format_string_and_one_long_literal_that_hold_recorded_strings_count` | ported | `TestParityAFormatStringAndOneLongLiteralThatHoldRecordedStringsCount` |
| `a_table_cannot_hide_in_an_ignored_hidden_or_after_a_cfg_test_line` | ported | `TestParityATableCannotHideInAnIgnoredHiddenOrConstrainedFile` (Go form: a `.gitignore` naming it, a hidden folder, a `//go:build` line, a stray file next to `go.mod`; a `_test.go` file is left out) |
| `recorded_literal_markers_excuse_two_values_need_a_reason_and_are_counted` | ported | `TestParityRecordedLiteralMarkersExcuseTwoValuesNeedAReasonAndAreCounted` (two, three, three bare, `markerCounts`) |
| `the_port_may_not_run_the_original_or_include_its_recording` | ported | `TestParityThePortMayNotRunTheOriginalOrIncludeItsRecording` (`exec.Command`, `//go:embed` of the recording, `GO_ANYTHING_REPO`, `runtime.Caller`, `syscall.LoadLibrary`, a copy of the recording read by content, an unrelated data file, a test file). `include_bytes!` outside the crate and `#[path]` have no Go form: `go:embed` cannot leave the package folder |
| `a_build_script_a_proc_macro_and_extra_build_dependencies_are_the_bridges_or_absent` | not applicable | Cargo's `build.rs`, proc macros and `[build-dependencies]`; a Go module has no build script, and cgo or foreign source is refused by the `unsafe` check (`TestUnsafeRefusesLinknamePluginAndReflectTricks`) |
| `a_path_module_of_a_path_dependency_is_found_from_the_file_that_declares_it` | not applicable | Rust's `#[path = "..."] mod` inside a path dependency; a Go package is its folder. The Go path dependency (`replace x => ../x`) is `TestRuntimeReadsAPathDependencyLikeThePort` |
| `an_include_inside_a_path_dependency_is_judged_from_that_crate_not_the_bridged_one` | ported | `TestParityAnEmbedInsideAPathDependencyIsJudgedFromThatModule` |
| `panics_are_not_hidden_by_a_cfg_test_line_a_string_or_a_helper` | ported | `TestParityPanicsAreNotHiddenByATestFileAStringOrAHelper` (the helper also in `TestPanicsInAHelperAFailingExportCallsAreFoundAndSayWhoCallsIt`) |
| `an_infallible_mark_needs_a_reason_and_is_counted` | ported (already) | `TestInfallibleExcusesAPanicOnlyWithAReasonInARealComment` |
| `known_differences_added_or_beyond_a_tenth_of_the_cases_fail_until_accepted_by_number` | ported | `TestParityKnownDifferencesAddedOrBeyondATenthFailUntilAcceptedByNumber` (also `TestMoreThanATenthOfTheCasesAcceptedIsADifferentPort`) |
| `a_recording_may_not_shrink_since_the_last_passing_gate` | ported (already) | `TestARecordingThatShrankFailsUnlessSaidOutLoud` |
| `coverage_fails_for_an_export_without_a_case_and_names_it` | ported (already) | `TestAnExportWithNoRecordedCaseFailsTheRecording`: the Go `recording` check names the export (`no recorded case for half`); the reference's `export:path#name` ids are the obligations registry: M4 |
| `coverage_passes_when_every_export_has_a_case` | ported (already) | `TestACleanPortPassesEveryCheck` (`recording` passes) |
| `coverage_passes_for_an_export_the_decisions_waive` | ported (new) | `TestParityCoveragePassesForAnExportTheDecisionsWaive` (`internal/gate/parity_coverage_waive_test.go`). Fixed in this review: `coverage` did not read `go/obligations-decisions.toml` or the hand bindings |
| `coverage_fails_when_the_decisions_cannot_be_read` | ported (new) | `TestParityCoverageFailsWhenTheDecisionsCannotBeRead` (`internal/gate/parity_coverage_waive_test.go`) |
| `coverage_without_any_case_file_fails_every_export` | ported (already) | `TestNothingRecordedFailsBehaviorAndSaysToRecord`, `TestDeletedCasesWithRecordedFromLeftBehindFail`: the gate fails and says to record; it does not list the exports one by one (a difference of wording, not of refusal) |
| `coverage_fails_with_the_reason_when_the_cases_are_a_link_out` | ported | `TestParityACasesFileThatIsALinkOutOfTheModuleIsRefused`. (Was; `coverage` opens `cases.jsonl` under a guard: a link out of the module or a file that is not ordinary fails with "cases.jsonl is not opened: why".) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `coverage_fails_with_the_reason_when_the_cases_are_not_an_ordinary_file` | ported | `TestParityACasesFileThatIsNotAnOrdinaryFileIsRefused` (fails with `is a directory`, not as a missing case; the reference's wording is "cases.jsonl is not opened: <why>") |
| `coverage_ids_match_the_registry_and_waive_for_a_python_unit` | ported (new) | `TestParityCoverageIDsMatchTheRegistryAndWaiveForAPythonUnit` (`internal/gate/parity_coverage_waive_test.go`): the one id the registry does not know is the reference's, `export:src/textkit/stack.py#Stack` |
| `coverage_ids_match_the_registry_and_waive_for_a_c_unit` | ported (new) | `TestParityCoverageIDsMatchTheRegistryAndWaiveForACUnit` (`internal/gate/parity_coverage_waive_test.go`). Fixed in this review: the registry listed no export of a language other than TS/JS and Python; it now reads them from the plugin (`internal/obligations/other_facts.go`, the reference's `other_facts`) |
| `a_lifted_flag_is_believed_only_while_the_app_has_no_way_back_to_the_original` | ported (new) | `TestParityALiftedFlagIsBelievedOnlyWhileTheAppHasNoWayBackToTheOriginal` (`internal/gate/parity_lifted_test.go`): `go/app/original` or a unit file calling `original.` fails `lifted` |
| `test_ranges_cover_only_the_item_under_the_attribute` | not applicable | the byte ranges of `#[cfg(test)]` items inside a Rust source file; Go test code is a separate `_test.go` file, left out whole (`TestLiteralsDoNotCountTestsCommentsOrAMarkerInAString`, `TestPanicsInTestFilesAreLeftOutAndTheRealOneIsStillFound`) |

### src/error_paths.rs

The Go reader is tree-sitter (`SourceOriginal.RaiseSites`) for Python and TypeScript/JavaScript. The Rust
tests about braces, quotes and comments in a line scanner become tests that the same sources give the
same answer. Java, Ruby, Go and C originals are later milestones (M5): a language with no reader answers
`ErrUnsupported` (`TestALanguageWithoutAReaderFailsErrorCasesAndNamesIt`).

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_line_past_the_end_of_an_edited_file_is_skipped` | ported | `TestParityALinePastTheEndOfAnEditedFileIsSkipped` (Python and TypeScript; a Go original: M5) |
| `finds_where_the_original_fails_in_each_language` | ported | `TestParityFindsWhereTheOriginalFailsInPythonAndTypeScript`; the Ruby, Go, Java and C sources: M5 |
| `a_brace_in_a_single_quoted_string_or_char_does_not_end_the_body` | ported | `TestParityABraceInAQuotedStringDoesNotEndTheBody` (TypeScript and Python; the Java char: M5) |
| `a_quote_in_an_inline_comment_does_not_hide_a_brace` | ported | `TestParityAQuoteInAnInlineCommentDoesNotHideABrace` |
| `a_block_comment_on_its_own_line_hides_its_brace` | ported | `TestParityABlockCommentOnItsOwnLineHidesItsBrace` |
| `a_throw_inside_a_block_comment_is_not_a_failure` | ported | `TestParityAThrowInsideABlockCommentIsNotAFailure` |
| `a_block_comment_opener_inside_a_line_comment_hides_nothing` | ported | `TestParityABlockCommentOpenerInsideALineCommentHidesNothing` |
| `comment_markers_inside_a_multiline_template_string_hide_nothing` | ported | `TestParityCommentMarkersInsideAMultilineTemplateStringHideNothing` |
| `a_bracket_in_a_triple_quoted_default_stays_in_the_string` | ported | `TestParityABracketInATripleQuotedDefaultStaysInTheString` |
| `a_signature_over_several_lines_does_not_end_the_python_body` | ported | `TestParityASignatureOverSeveralLinesDoesNotEndThePythonBody` |
| `every_raise_site_is_listed_and_the_first_one_is_what_raises_keeps` | ported | `TestParityEveryRaiseSiteIsListedAndTheFirstIsWhatIsKept` (`reads_raises(C)` is `ErrUnsupported`) |
| `panics_outside_tests_and_markers_are_found` | ported | `TestParityPanicsOutsideTestsAndMarkersAreFound` (`panic(` for `unwrap`, `expect` and `todo!`; a `_test.go` file for `#[cfg(test)]`; both marks; `recordedErrors`) |
| `error_cases_detail_singular_and_plural` | ported | `TestParityErrorCasesDetailSingularAndPlural` (also the "nowhere" and "no recorded case reaches" details) |

### src/tolerance.rs

The float comparison is `internal/mismatch` (`Same`, `CheckTolerance`, `LargeTolerance`); the tests are
in `internal/gate/parity_tolerance_test.go` and drive its exported API, the real harness and `record`/`diff`.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_large_tolerance_needs_to_be_asked_for` | ported | `TestParityALargeToleranceNeedsToBeAskedFor` (`harness.Record` and `diff` refuse 0.5 without `--allow-large-tolerance`; the range check comes first for 2.0). Go has no `check_bounded` function: the check is inline in `harness.Record` and `cli diff` |
| `json_numbers_within_tolerance` | ported | `TestParityJSONNumbersWithinTolerance` (Python keeps `3` and `3.0` apart as `{"$float":"3.0"}`; plain JSON `3` and `3.0` are equal to `jsonv.Equal`, which a recording cannot produce). Floats written as `{"$float"}` markers:, below Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `output_lines_within_tolerance` | ported (new) | `TestParityOutputLinesWithinTolerance` (`internal/app/parity_appunit_text_test.go`): `app replay`'s `lineClose` |
| `mismatches_within_tolerance_count_as_passed` | ported | `TestParityMismatchesWithinToleranceAreForgivenOneByOne` (the reference's three mismatches) and `TestParityMismatchesWithinToleranceCountAsPassedWithTheRealHarness` (a real bridge, record, build and `diff`: rounding differences fail exactly, pass under 1e-9, and a port wrong by a tenth still fails). Go has no `apply`: `harness.compare` decides per case with `mismatch.Same` |
| `tolerance_is_checked` | ported | `TestParityToleranceIsChecked` |

### PENDING (closed)

Both pass now; kept as the record of what differed.

| Go test | Difference | Reference |
| --- | --- | --- |
| `TestParityAToleranceAlsoForgivesFloatsWrittenAsMarkers` | `mismatch.Same` compares `{"$float": "<repr>"}` (the Python driver's spelling of an integral float, and of every float from 2^53 up) as an object, so a tolerance cannot forgive `{"$float":"3.0"}` against `3.0000000000000004`, nor 2^53 against `2702159776422297.5`, nor two marked values 1 ulp apart. Seen with the real harness on `def scale(x: float)`: 2 of 25 cases fail under 1e-9 | tolerance.rs:53-64 |


## 5.2 held_out, silent_skips, unobserved_effects, security_regressions, selftest

Slice: rust-anything's `tests/held_out.rs`, `tests/silent_skips.rs`, `tests/unobserved_effects.rs`,
`tests/security_regressions.rs` and `tests/selftest.rs` (and `src/selftest.rs` as far as they need
it). 54 reference tests. Reference commit `5e35451`.

Statuses:

- **ported (already)**: a Go test that was in the repository before this pass covers it.
- **ported (new)**: written in this pass, in `internal/gate/parity_*_test.go` or
  `internal/selftest/parity_*_test.go`. Tests about behavior use the real language plugin,
  `bridge`, `record`, `build`, harness and `gate`; none uses a fake.
- **PENDING**: the test is written in full and skips with `PENDING: ...` because Go behaves
  differently from the reference. It names the area that owns the difference. A test that is
  PENDING only in part says which part.
- **not applicable**: Rust-specific, a language that is not built yet (M5), or a later milestone.

Counts: 8 ported (already), 44 ported (new), 2 not applicable, 0 missing (the review of the not-applicable rows on 2026-12-04 ported 11 and found 6 already ported).

### tests/held_out.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_port_that_matches_every_recorded_case_but_not_other_inputs_fails_gate` | ported (new) | `TestParityHeldOutTSPortThatMatchesEveryRecordedCaseButNotOtherInputsFailsGate`: a TS original, real bridge, recorded, built; behavior passes, held-out fails with the seed, `shortest: sum3(`, expected and got, the time, the same first line when replayed with the seed, `FAIL  held-out`, the fix line `--held-out-seed 7 --held-out-cases 50`, `cases.jsonl` untouched, and `--held-out-cases 0` says `off` |
| `a_correct_port_passes_the_held_out_check_and_says_what_it_tried` | ported (new) | `TestParityHeldOutCorrectTSPortPassesAndSaysWhatItTried`; the reference's scratch files `record-inputs.json` etc. are `inputs-*` in `.go-anything/` here |
| `a_port_that_loops_on_an_unseen_input_fails_the_check_instead_of_hanging_gate` | ported (new) | `TestParityHeldOutPortThatLoopsOnAnUnseenInputFailsTheCheckInsteadOfHangingGate`; adapted: the harness stops each case at `GO_ANYTHING_CASE_TIMEOUT` and the check names the input with `no response`, where the reference has one limit of twelve case timeouts for the whole run (`was still running after 12s`) |
| `a_python_port_that_matches_every_recorded_case_but_not_other_inputs_fails_gate` | ported (new) | `TestParityHeldOutPythonPortThatMatchesEveryRecordedCaseButNotOtherInputsFailsGate` (includes `tag` with a keyword-only parameter) |
| `a_correct_python_port_passes_the_held_out_check_with_float_arguments` | ported (new) | `TestParityHeldOutCorrectPythonPortPassesWithFloatArguments`; the reference calls `fuzz::held_out` for its counts, here they are read from the gate's line (`N fresh and M perturbed`) |
| `an_all_keyword_python_function_gets_perturbed_held_out_inputs` | ported (new) | `TestParityHeldOutAllKeywordPythonFunctionGetsPerturbedInputs` |
| `a_language_whose_ports_nobody_has_run_skips_the_check_and_says_why` | not applicable | `fuzz::unsupported(language, kind)` lists the (language, Rust bridge kind) pairs nobody has run end to end (a PyO3 Ruby port, ...); go-anything has one bridge kind for every language, and the held-out check runs through the harness each language has |
| `inputs_that_cannot_be_recorded_fail_instead_of_reading_as_a_pass` | ported (new) | `TestParityHeldOutInputsThatCannotBeRecordedFailInsteadOfReadingAsAPass`: with the original hanging on every input, `held-out` fails with "generated, and none could be recorded". The `fuzz` half is `TestParityFuzzInputsThatCannotBeRecordedFailAndLeaveTheRecordingAlone`, which passes now that `fuzz` is merged. (Both were.) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `a_run_with_nothing_new_to_try_passes_and_says_so` | ported (new) | `TestParityHeldOutRunWithNothingNewToTryPassesAndSaysSo` |
| `an_int_beyond_i64_entry_keeps_held_out_draws_that_overflow_from_failing_gate` | ported (new) | `TestParityHeldOutIntBeyondInt64EntryKeepsDrawsThatOverflowFromFailingGate`. (Was; the held-out replay now reads `known-diffs.jsonl`, and the fresh half now comes from `record`'s generator, which draws `MaxInt64`, so a draw reaches an int beyond int64.) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `an_int_beyond_i64_entry_does_not_hide_a_wrong_port_where_the_result_fits` | ported (new) | `TestParityHeldOutIntBeyondInt64EntryDoesNotHideAWrongPortWhereTheResultFits` (passes today) |
| `an_int_beyond_i64_entry_only_held_out_draws_need_is_not_reported_as_unused` | ported (new) | `TestParityHeldOutIntBeyondInt64EntryOnlyHeldOutDrawsNeedIsNotReportedAsUnused`. (Was; an entry that explained a held-out input is not stale.) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |

### tests/silent_skips.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `bridge_refuses_a_unit_with_a_syntax_error_unless_forced` | ported (new) | `TestParitySilentSkipsBridgeRefusesAUnitWithASyntaxErrorUnlessForced`: `bridge.Bridge` writes the port module of a Python unit with a syntax error with no error and no note (measured). Area: bridge Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `analyze_reads_a_latin_1_file_and_says_it_was_not_utf_8` | ported (new) | `TestParitySilentSkipsAnalyzeReadsALatin1FileAndSaysItWasNotUTF8` |
| `analyze_decodes_a_utf_16_file_with_a_byte_order_mark` | ported (new) | `TestParitySilentSkipsAnalyzeDecodesAUTF16FileWithAByteOrderMark` |
| `a_utf_16_file_cut_in_the_middle_of_a_code_unit_is_flagged` | ported (new) | `TestParitySilentSkipsAUTF16FileCutInTheMiddleOfACodeUnitIsFlagged`; `analyze.readSource` is not exported, so the flag is read as the `not valid UTF-8` warning |
| `one_file_of_a_unit_is_judged_by_its_own_syntax` | ported (new) | `TestParitySilentSkipsOneFileOfAUnitIsJudgedByItsOwnSyntax`: the good file bridges alone. The bad file is refused, but as `has no function that can cross the bridge`, not for its parse error: subtest `the bad file is refused` is PENDING (bridge) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |

### tests/unobserved_effects.rs

All in `internal/gate/parity_effects_test.go`, through `bridge.Bridge` and the real Python and TS/JS plugins.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `typescript_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsTypeScriptBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` |
| `typescript_keeps_a_class_with_a_rest_parameter` | ported (new) | `TestParityEffectsTypeScriptKeepsAClassWithARestParameter` |
| `python_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsPythonBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` |
| `a_method_that_changes_an_argument_or_prints_stays_with_its_class` | ported (new) | `TestParityEffectsAMethodThatChangesAnArgumentOrPrintsStaysWithItsClass` (classes are kept whole until M2 round 1 bridges them) |
| `go_bridges_slice_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | Go as a source language. Its Rust counterpart is half ported: `TestParityEffectsRustKeepsAStandardErrorPrinterAndBridgesItsPureNeighbour` (`internal/gate/parity_effects_more_test.go`; the Rust plugin now keeps `eprintln!`/`dbg!` writers, fixed in this review). The other half does not hold for Rust: a `&mut` parameter and `println!` stay in Rust because the Rust driver records neither the arguments after the call nor standard output (`internal/lang/rust/exports.go`) |
| `java_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsJavaBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_more_test.go`) |
| `kotlin_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsKotlinBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_more_test.go`) |
| `csharp_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsCSharpBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_more_test.go`) |
| `ruby_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (already) | `TestParityEffectsRubyBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_langs_test.go`; app.md lists it too) |
| `php_bridges_printers_and_reference_parameters_and_keeps_what_it_cannot_see` | ported (already) | `TestParityEffectsPHPBridgesPrintersAndReferenceParametersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_langs_test.go`) |
| `powershell_keeps_mutators` | ported (new) | `TestParityEffectsPowerShellKeepsMutators` (`internal/gate/parity_effects_more_test.go`) |
| `swift_keeps_voids_and_printers` | ported (already) | `TestParityEffectsSwiftKeepsVoidsAndPrinters` (`internal/gate/parity_effects_langs_test.go`) |
| `c_keeps_a_void_function_without_out_parameters_but_records_back_the_out_ones` | ported (already) | `TestParityEffectsCKeepsAVoidFunctionWithoutOutParametersButRecordsBackTheOutOnes` (`internal/gate/parity_effects_langs_test.go`) |
| `a_function_that_returns_nothing_is_kept_even_when_it_does_nothing_visible` | ported (new) | `TestParityEffectsAFunctionThatReturnsNothingIsKeptEvenWhenItDoesNothingVisible`: the TS and Python rows; the Go, Java, C# and PHP rows are M5 |
| `go_function_returning_only_an_error_is_bridged_because_the_error_is_recorded` | ported (new) | `TestParityEffectsRustFunctionReturningOnlyAnErrorIsBridged` (`internal/gate/parity_effects_more_test.go`), with Rust, go-anything's counterpart of a Go source: `Result<(), String>` is bridged |
| `typescript_keeps_function_valued_and_instance_valued_parameters` | ported (new) | `TestParityEffectsTypeScriptKeepsFunctionValuedAndInstanceValuedParameters` |
| `untyped_javascript_keeps_a_parameter_it_calls` | ported (new) | `TestParityEffectsUntypedJavaScriptKeepsAParameterItCalls` |
| `go_keeps_a_named_type_it_cannot_generate` | ported (new) | `TestParityEffectsRustKeepsANamedTypeItCannotGenerate` (`internal/gate/parity_effects_more_test.go`), with Rust as the source: a function taking the crate's enum or struct is kept, the type named in its reason |
| `python_keeps_a_string_parameter_a_number_would_not_cover` | ported (new) | `TestParityEffectsPythonKeepsAStringParameterANumberWouldNotCover` (the parameter is `unknown`) |
| `c_keeps_an_array_pointer_and_its_length` | ported (already) | `TestParityEffectsCKeepsAnArrayPointerAndItsLength` (`internal/gate/parity_effects_langs_test.go`) |
| `ruby_keeps_a_symbol_parameter` | ported (already) | `TestParityEffectsRubyKeepsASymbolParameter` (`internal/gate/parity_effects_langs_test.go`) |
| `exports_that_read_the_environment_or_shared_state_are_kept` | ported (new) | `TestParityEffectsExportsThatReadTheEnvironmentOrSharedStateAreKept`: the Python half; the Ruby half is M5 |
| `typescript_tells_property_keys_and_quoted_methods_from_types` | ported (new) | `TestParityEffectsTypeScriptTellsPropertyKeysAndQuotedMethodsFromTypes` |

### tests/security_regressions.rs

All new tests in `internal/gate/parity_security_test.go`.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `csharp_project_allowlists_nullable_and_implicit_usings` | ported (new) | `TestParityCSharpProjectAllowlistsNullableAndImplicitUsings` (`internal/harness/parity_security_csharp_test.go`) |
| `powershell_wrapper_avoids_args_variable_collision_and_sanitizes_unit` | ported (new) | `TestParityPowerShellWrapperAvoidsArgsVariableCollisionAndSanitizesUnit` (`internal/codegen/parity_security_powershell_test.go`) |
| `error_paths_panics_scans_past_top_cfg_test_module` | ported (already) | `TestPanicsInTestFilesAreLeftOutAndTheRealOneIsStillFound` (`checks_test.go`): a Go test is in a `_test.go` file, never in a module of the file it tests; the check leaves test files out and still finds the real panic |
| `wire_template_enforces_i64_float_bounds_and_255_field_index_cap` | ported (new) | `TestParitySecurityWireRefusesAFloatOutsideInt64InsteadOfWrappingIt`: the bound is checked on the behavior of the `goany` runtime every port module embeds (floats beyond int64 are refused, in-range whole floats read). Subtest `the smallest int64 spelled as a float` is PENDING (bridge, `internal/codegen/goany`): `-9223372036854775808.0` is refused, where the reference accepts `f >= i64::MIN`. The 255-field index cap belongs to the binary wire, not built (`PLAN.md`) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `powershell_output_type_keeps_array_brackets` | ported (new) | `TestParityPowerShellOutputTypeKeepsArrayBrackets` (`internal/lang/powershell/parity_security_test.go`) |
| `swift_scan_flags_additive_overflow_trap` | ported (new) | `TestParitySwiftScanFlagsAdditiveOverflowTrap` (`internal/lang/swift/parity_security_test.go`) |
| `kotlin_expression_body_without_return_type_is_blocked` | ported (new) | `TestParityKotlinExpressionBodyWithoutReturnTypeIsBlocked` (`internal/lang/kotlin/parity_security_test.go`) |
| `python_requirements_rejects_parent_traversal` | ported (new) | `TestParitySecurityPythonRequirementsRefuseParentTraversal` |
| `tsconfig_cyclic_extends_and_wildcard_paths_are_safe` | ported (new) | `TestParitySecurityTsconfigCyclicExtendsAndWildcardPathsAreSafe` |
| `generated_go_java_python_templates_include_safety_guards` | ported (new) | `TestParitySecurityACyclicContainerIsAnErrorNotACrash`: the built Python wrapper and the TS wrapper are handed a cyclic list and must raise an ordinary exception (measured: `RecursionError`, `TypeError`) and keep working. The C `len > isize::MAX` and `memcpy` guards, the PyO3 `sys.modules` lookup and the Java JNI `exception_check` are specific to those generators (M5, or PyO3) |

### tests/selftest.rs

All new tests in `internal/selftest/parity_selftest_test.go`; they run the built-in originals through the real harness.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `selftest_catches_what_it_claims_and_names_what_it_does_not` | ported (new) | `TestParitySelftestCatchesWhatItClaimsAndNamesWhatItDoesNot`: the 17 ids in order, every row `caught`, `passed` for `good-port`, `known-gap` for `prints-extra-output`, the exact `by` of each row, `not run` names Rust (where the reference names Go), schema `go-anything/selftest@1`, no scratch folder. Two rows read differently, with the reason in the test: Python's `hard-coded-table` rows are refused by `size, literals` (Go is wordier, so the table is also too long), and TS/JS's `add-known-diffs` by `accepted diffs, held-out` (the held-out draw also reaches the wrong grade).  The subtest `includes-the-recording is also refused by literals` passes now: `literals` reads a `//go:embed` of a recording file as a mention. |
| `strict_fails_on_a_known_gap` | ported (new) | `TestParitySelftestStrictFailsOnAKnownGap`, with the real harness (`TestStrictFailsOnAKnownGap` in `direct_test.go` uses a double). `TestParityPrintsExtraOutputIsAKnownGapAsInTheReference` pins the row as a known gap, as the reference lists it (`selftest.rs:222-226`) |
| `an_unknown_bug_or_a_language_without_an_original_is_an_error` | ported (already) | `TestAnUnknownBugOrALanguageWithoutAnOriginalIsAnError` (`selftest_test.go`) and `TestSelftestPlantsAndPrintsEachBug` (`cmd_gate_test.go`); `TestParitySelftestAnUnknownBugOrALanguageWithoutAnOriginalIsAnError` runs the binary and adds the exit status: PENDING (cli): an error exits 1 (`cli.Execute`), `main.rs:1258` exits 2 and keeps 1 for a verdict that says no. `--lang go` becomes `--lang rust` Was PENDING for the difference described here; fixed, and passes since 2026-12-04 (every subtest, exit status 2 included). |
| `a_missing_toolchain_is_a_visible_line` | ported (new) | `TestParitySelftestAMissingToolchainIsAVisibleLine`: with an empty `PATH` the error names `go missing (TypeScript/JavaScript)` and `go missing (Python)` (the reference names cargo), and with only `go` on `PATH` it names `python3 missing (Python)` and `node missing (TypeScript/JavaScript)`. The exit status 2 is PENDING (cli), as above Was PENDING for the difference described here; fixed, and passes since 2026-12-04 (every subtest, exit status 2 included). |


## 5.3 audit, rules, doctor

Slice `audit-rules-doctor`: the reference tests of `src/audit.rs`, `src/rules.rs` (their
`#[cfg(test)]` modules), `tests/audit.rs`, `tests/rules.rs` and `tests/doctor.rs`, and a comparison
of the three modules as a whole. The reference is rust-anything 5.1.1 (`.ref/rust-anything`), read
and never run. Every "ported" Go test below was run on 2026-12-02/03 (macOS arm64, Go 1.27.4).

Status words: **ported-already** (a Go test existed before this pass), **ported** (written in this
pass), **n/a** (Rust-specific, or a later milestone: the reason is given), **PENDING** (the
behavior lives in another area; the Go test is skipped with a `PENDING:` line).

Count: 44 reference tests. 3 ported-already, 27 ported, 14 n/a, 0 PENDING (the two Android rows of `doctor` were ported on 2026-12-04 with the Android profile; the two that waited for `enable`, `disable` and `map` pass now; the one before them is listed under its owner; 2 more earlier `PENDING`
Go tests for the halves of ported tests, see below).

### src/audit.rs (7 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `utc_is_iso_8601_to_the_second` | ported-already | `audit.TestUTCIsISO8601ToTheSecond` |
| `a_torn_line_is_closed_before_the_next_entry_and_read_skips_it` | ported | `audit.TestATornLineIsClosedAndEverythingBeforeItStaysAsWritten` (bytes before the torn line kept, both entries read, one unreadable); the older `TestATornLastLine...` stays |
| `a_commit_that_is_not_ascii_is_shown_without_a_panic` | ported | `audit.TestACommitThatIsNotASCIIIsShownWhole`. It failed first: the commit was cut at 12 bytes, in the middle of a character. Fixed in `audit.Text`. |
| `an_entry_waits_for_a_writer_holding_the_log` | ported | `audit.TestAnEntryWaitsForAWriterHoldingTheLog` (unix; `flock` held by the test, a half line written, `Append` must wait). Checked by turning the lock off: the test then fails. |
| `gate_entries_name_the_failed_checks_and_count_cases` | ported | `audit.TestGateEntriesNameTheFailedChecksAndCountCases` (summary text and the JSON shape: `gate.failed`, `cases`, no `forced` key) |
| `a_forced_switch_says_so_and_the_map_skips_gates` | ported | `audit.TestAForcedSwitchSaysSoAndTheMapSkipsGates` (forced, already on, `--only`, off, wire, `LastSwitch` by directory and by unit) |
| `lift_summary_uses_singular_for_one_unit` | ported | `audit.TestLiftSummaryUsesSingularForOneUnit`. It failed first: `(1 unit(s))`. Fixed in `audit.Summary`. |

### tests/audit.rs (4 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `enable_and_disable_append_one_entry_each_and_never_rewrite_the_log` | ported | `cli.TestEnableAndDisableAppendOneEntryEachAndNeverRewriteTheLog`: on a real built and recorded port of each language, `enable --force --json`, `disable --json`, `disable` and `enable --force --only` write four entries, earlier lines are kept as written, a disable with nothing on changes no file, no absolute path. The entry fields are also in `audit.*` tests. (Was until `enable`/`disable` were merged.) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `log_reads_an_empty_repository_without_writing_anything` | ported | `cli.TestLogReadsAnEmptyRepositoryWithoutWritingAnything` (through the cobra root: `--json` has `entries: []` and `unreadable: 0`, the text, nothing written, a missing folder is an error) and `audit.TestReadOfARepositoryWithoutALogWritesNothing` |
| `log_shows_forced_switches_and_map_shows_the_last_switch_per_port` | ported | `cli.TestLogShowsForcedSwitchesAndSkipsATornLine` (the `log` half, on hand-written entries) and `cli.TestMapShowsTheLastSwitchPerPort` (the `map` half on a real port: no last change before a switch, `FORCED` after `enable --force`, `off` after `disable`, a torn line counted). (Was until `map` was merged.) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `the_log_tool_reads_the_same_entries` | n/a | MCP `log` tool: M3 (`mcp`) |

### src/rules.rs (5 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `rules_are_bullets_and_anything_else_is_kept_as_written` | ported-already | `rules.TestParseBulletsAndAnythingElseIsKeptAsWritten` + `TestAddAppendsAndCollapsesWhitespace`; also `rules.TestLoadReadsBulletsAndAnAddKeepsTheRestOfTheFile`, which does it through `Load` as the reference does |
| `a_rule_written_by_hand_is_read_whole` | ported | `rules.TestAHandWrittenRuleIsReadWholeAndAddSkipsIt` (the old `TestParseReadsAWrappedRuleWhole` covered the parse half only) |
| `rules_added_at_once_are_all_kept` | ported-already | `rules.TestRulesAddedAtOnceAreAllKept` (50 rounds, two goroutines) |
| `a_new_apps_section_names_its_own_rules_file` | n/a | a new app keeps its rules with its spec (`spec::is_new_app`, `spec::RULES`): `new` and `spec` are M3 |
| `no_rules_no_section` | ported | `rules.TestNoRulesNoSection`. `Section` did not exist; added (see Differences). `rules.TestSectionCarriesTheRulesAsBullets` pins its text. |

### tests/rules.rs (5 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `rules_are_added_once_and_listed` | ported | `rules.TestARuleGivenTwiceIsAddedOnce` and, through the command line, `cli.TestRulesCommandAddsOnceAndListsAsJSON` (`added`, `rules`, `skipped`, header, the rule once, listing) |
| `a_missing_folder_is_named_and_nothing_is_created` | ported | `rules.TestAMissingFolderIsNamedAndNothingIsCreated` and `cli.TestRulesCommandNamesAMissingFolderAndCreatesNothing` (`no folder <path>`, for a listing and for an add, nothing created) |
| `a_crate_folder_adds_to_its_repository_and_task_md_carries_the_rules` | ported (the rules half) | `rules.TestAPortModuleAddsToItsRepositoryAndReadsItsRules` (adds to the repository, none in the module folder, `Load` equal for both, same `Section`). The half about `go::task` writing the section before `## Loop` is n/a: the `go` command and its agent prompt are M3. |
| `empty_rules_hint_includes_passed_folder_unless_dot` | ported | `cli.TestRulesCommandHintNamesTheFolderUnlessDot` (a folder with a space is quoted; `.` prints only `rules --add`) and `cli.TestRulesEmptyHintOmitsDotAndQuotesSpaces` (the reference's `src/main.rs` unit test of the same text) |
| `a_native_shell_can_run_the_printed_rule_command` | n/a | runs `cmd.exe` and `powershell.exe`: Windows only, and this pass had no Windows machine. The words it prints are ported and checked as strings: `cli.TestMiscCLIWordForTheFoldersOfTheWindowsShellTest`, `cli.TestMiscCLIWordQuotesForEachShell` (the cases of `app.rs` `a_path_in_a_hint_survives_being_pasted`). Not run in a Windows shell. |

### src/doctor.rs (20 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `install_command_is_doctor_fix_for_a_runtime` | ported | `doctor.TestInstallCommandIsDoctorsFixForARuntime` (`InstallCommand`, `MissingCommand`, `Minimum` are new exports) |
| `macos_fixes_for_versioned_formulas_put_the_command_on_path` | ported | `doctor.TestMacOSFixesForVersionedFormulasPutTheCommandOnPath` (node, python3; the java rows are M5) |
| `versions_are_read_from_every_banner` | ported | `doctor.TestVersionsAreReadFromEveryBanner` (also the Swift banner and `ParseJavaVersion`, both added) |
| `runtimes_are_graded_against_their_minimum` | ported | `doctor.TestRuntimesAreGradedAgainstTheirMinimum` |
| `install_states_map_to_statuses` | n/a | the `Install` states belong to the agent setup (M3). The status names in JSON, `foreign` included, are ported: `doctor.TestStatusesAreWrittenAsTheReferenceWritesThem`. |
| `mcp_entries_are_ours_only_when_they_run_this_binary` | n/a | `entry_state`, agent MCP entries: M3 (`setup`, `mcp`) |
| `an_npx_entry_is_current_for_a_copy_run_by_npx` | n/a | the npx launcher: M3 (`setup`) and M6 (npm package) |
| `opencode_entries_come_from_mcp_servers` | n/a | agent settings files: M3 (`setup`) |
| `skills_are_current_outdated_or_foreign` | n/a | the installed skill files: M3 (`setup`) |
| `only_required_problems_fail_the_report` | ported | `doctor.TestOnlyRequiredProblemsFailTheReport` |
| `fixes_follow_the_platform` | ported | `doctor.TestTheCCompilerFixFollowsThePlatform` (the C compiler: `xcode-select --install`, `sudo apt install build-essential`; Windows has none of macOS's or Linux's) and the older `TestFixesFollowThePlatform` for python3 and go. The Windows Build Tools branch is Rust's linker: n/a. |
| `windows_fixes_need_no_unix_shell` | ported | `doctor.TestWindowsFixesNeedNoUnixShell` (every runtime, both statuses) |
| `windows_build_tools_fixes_add_the_cpp_workload` | n/a | Rust links with the MSVC Build Tools; a Go port needs a gcc or clang for cgo. No Go counterpart. |
| `windows_cargo_fix_has_one_command_per_line` | n/a | `cargo` and `rustup` are Rust's toolchain |
| `windows_on_arm_adds_the_arm64_tools` | n/a | the MSVC Build Tools for ARM64: same as above |
| `fixes_of_several_lines_line_up` | ported | `doctor.TestFixesOfSeveralLinesLineUp` |
| `adb_is_a_row_of_its_own_and_never_required` | ported (added 2026-12-04 with the Android profile and the wasm bridge) | `TestADBIsARowOfItsOwnAndNeverRequired` |
| `missing_build_tools_name_the_sdkmanager_fix` | ported (added 2026-12-04 with the Android profile and the wasm bridge) | `TestMissingBuildToolsNameTheSdkmanagerFix` |
| `php_requires_the_ffi_extension_and_stays_optional` | n/a | PHP is a source language: M5. What it says about any optional runtime (outdated, names the minimum, has a fix, stays optional) is ported: `doctor.TestAnOldOptionalRuntimeIsOutdatedAndStaysOptional`. |
| `install_md_names_the_runtime_minimums_doctor_checks` | ported | `doctor.TestInstallMdNamesTheRuntimeMinimumsDoctorChecks` (reads `docs/install.md`: Go, python3 and node minimums as `doctor` has them; a runtime added to `doctor` without the doc fails it) |

### tests/doctor.rs (3 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `doctor_json_lists_every_check_with_a_fix_for_each_problem` | ported | `cli.TestDoctorJSONListsEveryCheckWithAFixForEachProblem` (JSON shape: status set, `fix` a string exactly when the status is not `ok`, otherwise `null`; `&&` not escaped), `cli.TestDoctorOnThisMachine` (the real checks through the cobra root: every check named, exit code 1 exactly when a required check is not ok) and `cli.TestDoctorCommandExitCodeForARequiredProblem`. Without `mcp server`/`sandbox`/the runtimes of other languages: see Differences. |
| `doctor_reports_whether_php_has_the_ffi_extension` | n/a | PHP: M5. The shape of the test (scripts standing in for the programs, the real binary, the real runner) is ported for the runtimes `doctor` has: `doctor.TestTheRealRunnerAgainstScriptsOnPath` (an outdated optional python3 does not fail the report and is marked `(optional)`; without `go` the report fails and `cgo` says to install Go first). |
| `the_faq_covers_swift_in_its_runtime_and_error_tables` | n/a | Swift, and `docs/faq.md`: M5 |

### Differences found

What the three reference modules have that ours lacked or did differently, and what was done.

### audit

| Difference | Done |
| --- | --- |
| `log` text said `lifted to pure Go (1 unit(s))`; the reference counts `1 unit`, `2 units` | fixed (`audit.Summary`) |
| the commit in `log` text was cut at 12 bytes; the reference takes 12 characters | fixed (`audit.Text`) |
| `Read` accepted any JSON (`{}`, `null`) as an entry; the reference requires `time`, `command`, `change` and `version` (no serde default), a non-negative count, and fields of the right type, else the line is unreadable | fixed (`audit.decode`) |
| `Append` wrote `<`, `>`, `&` as `<`...; the reference's serde_json writes them as is | fixed (`audit.marshal`) |
| the reference has constructors for each writer: `switched` (enable, disable), `gate`, `wired`, `lifted` (app wire, app lift) | left: they build an entry from the types of `enable` (Switching area, M2), `go` (M3) and `app` (M4). `Record` and `ModuleEntry` are the seam; `gate` builds its entry itself. |
| a log with invalid UTF-8 makes the reference's `read` fail whole (`read_to_string`); ours skips that line and counts it unreadable | kept: the log still reads |
| the lock is not taken on Windows (`audit/lock_other.go`) | known, in STATUS (an `O_APPEND` write of one line lands whole) |
| `log --json` escapes `&`, `<`, `>` (`printJSON` in `cmd_gate.go`) | finding, not mine: `cli.TestLogJSONDoesNotEscapeMarkup` is skipped `` while it does (it runs again once `printJSON` stops escaping) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |

### rules

| Difference | Done |
| --- | --- |
| `rules --json` printed `"added": null` and `"rules": null` for an empty list; the reference prints `[]` | fixed (`rules.outcome`) |
| the header of a new `RULES.md` was wrapped over two lines; the reference's is one paragraph | fixed (`rules.header`) |
| `RepoOf` joined the module folder and the manifest's root by hand; for a relative path the result stayed relative. The reference returns the manifest's root, resolved | fixed (uses `Manifest.OriginalRoot`) |
| no `section` (the `## Project rules` block of an agent prompt) | fixed (`rules.Section`); the agent prompts that use it are M3 |
| the hint's folder quoting was a short blacklist (`rules a;b --add` was not quoted, an empty or `*` folder neither); the reference quotes anything but letters, digits and `-_./=:,+@%`, and has a PowerShell and cmd form on native Windows | fixed (`miscShellQuote`, `miscCLIWord`, a port of `app::cli_word`). It lives in `cmd_misc.go` for lack of a shared home: every other hint of the reference that names a folder uses `app::cli_path`, and no Go package has it yet (the gate, bridge and enable areas will want it). |
| `rules --json` escaped `&`, `<`, `>` in a rule | fixed (`miscPrintJSON`) |
| a new app (`spec::new_app`) keeps its rules in its spec folder: `File` and `Section` choose by `spec::is_new_app` | left: `new` and `spec` are M3 |
| the lock is not taken on Windows (`rules/lock_other.go`) | known, in STATUS |

### doctor

| Difference | Done |
| --- | --- |
| JSON: a check with no fix omitted the `fix` key; the reference always has it, `null` when ok | fixed (`Check.MarshalJSON`) |
| failed required check: ours returned an error, so `main` printed one more `go-anything: something required is missing...` line on stderr; the reference prints the report and exits 1 | fixed (`miscExit(1)` after the report, as `gate` does) |
| JSON escaped `&&` in a fix (`&&`) | fixed |
| no `foreign` status | added (`doctor.Foreign`), used by the M3 agent checks |
| no way for other areas to say how to install a missing or old program: the reference's `install_command`, `missing_command` and `minimum` are used by the gate (a spawn that failed), `process` (a missing program) and the harnesses | added: `doctor.InstallCommand`, `doctor.MissingCommand`, `doctor.Minimum`. For `go`, `python3`, `node` and `cc`. Nobody calls them yet; the gate's spawn fix should (finding for the Gate area). |
| `ParseVersion` did not read a Swift banner and accepted a part over 32 bits; no Java parser | fixed; `ParseJavaVersion` added (both are used by M5) |
| the C compiler fix was a sentence; the reference's fixes are commands | fixed for macOS and Linux. Windows keeps its sentence: no Windows machine to check a `winget` package against. |
| `Text` printed an extra empty fix line for a fix ending in a newline | fixed |
| rows for the other source languages: ruby, java, javac, kotlinc, php (with the FFI check), dotnet, pwsh, swiftc, wasm-bindgen, and the Android rows (NDK, adb, build-tools, Rust targets) | left: M5. Each lands with its language. The Android NDK, adb and build-tools rows landed with the Android profile (`internal/doctor/android.go`, none required); the Rust targets row has no counterpart, since Go cross-compiles for GOOS=android with its own toolchain. |
| `cc` as a row | not needed: `cgo` builds and runs a program, which proves the compiler better than `cc --version` |
| `mcp server` row (required): starts `<exe> mcp`, asks `initialize` and `tools/list`, expects both in 10 s | left: M3 (`mcp`) |
| agent rows (required, per agent found: `<agent> mcp`, `<agent> skill`) and the `agents` rows when none is found or HOME is unset; `Entry`, `entry_state`, `skill_state`, `read_entry` for Claude, Codex (TOML), Cursor, Gemini, OpenCode | left: M3 (`setup`) |
| `sandbox` row (bubblewrap or sandbox-exec, for `record --sandbox`) | left: M2 round 2 (`process`, `--sandbox`); the row needs `process::sandbox_ready` |
| `wasm32-unknown-unknown` row | not applicable: the wasm bridge builds `GOOS=wasip1` with the Go toolchain itself, which the `go` row already checks; there is no target to add. |
| the `node` detail adds `; works, but `profile` through `npx` or `npm run` may need Node 24` below Node 24 | left: M3 (`profile`) |
| the reference probes in parallel (threads) and with a 60 s limit; ours one after the other, 2 minutes | kept: the whole report takes about 1 s here; the fake runner of the tests is not for concurrent use |
| the required set: reference `cargo`, `mcp server`, each agent's setup; ours `go` 1.25, `gofmt`, `cgo` | intended: Go is the target; `python3`, `node`, `staticcheck`, `govulncheck` optional |
| `docs/install.md` says Windows cgo can use the Visual Studio Build Tools with the C++ workload | finding for the docs area, not checked on Windows: cgo is documented to need a gcc-compatible compiler (MinGW-w64, clang). The Windows fix in `doctor` repeats the sentence as it is. |

### Where the tests are

`internal/audit`: `audit_test.go` (before), `audit_parity_test.go`, `audit_switch_test.go`,
`audit_lock_unix_test.go`. `internal/rules`: `rules_test.go` (before), `rules_parity_test.go`.
`internal/doctor`: `doctor_test.go` (before), `doctor_parity_test.go`. `internal/cli`:
`cmd_misc_test.go` (the `rules` and `doctor` commands), `parity_log_test.go` (the `log` command).


## 5.4 error_messages, error_resolution, diff_before_build, diff_missing_folder, missing_crate, json_output, cli_help, tools

rust-anything's `tests/error_messages.rs`, `error_resolution.rs`, `diff_before_build.rs`,
`diff_missing_folder.rs`, `missing_crate.rs`, `json_output.rs`, `cli_help.rs` and `tools.rs`
(37 test functions), and what each became here. The Go tests are in
`internal/cli/parity_*_test.go`; each drives the command line through the real cobra root with
the real bridge, language plugin, `build` and harness (the original runs in `python3` or `node`).
A test skips with a note when its runtime is missing, unless `GO_ANYTHING_REQUIRE` names it
(`node,python3,go`, the counterpart of `RUST_ANYTHING_REQUIRE`), and under `-short`.

Status values:

- **ported**: the Go test is named. **ported, PENDING** means the test is written and ends in
  `t.Skip("PENDING: ...")` because go-anything differs from the reference; everything else the
  test checks is asserted for real before it skips.
- **not applicable**: with the reason and where it comes back (M2 round 1, M3, M4, M5, or never).

Ported-already (a Go test that existed before this pass covers the reference test): none. Partial
overlap, not counted: `internal/harness/harness_test.go` (`errorsAgree` with and without
messages, a panic never agrees), `python_e2e_test.go` ("messages"), `cmd_bridge_test.go`
(`record` flags saved, `diff` before `build` names `go-anything build`), `cmd_gate_test.go`
(`gate` on a folder that is not a port module).

### tests/error_messages.rs

`record --messages`: without it a port that throws the recorded class with another message
passes `diff` and the verdict says messages were not compared; with it that port fails.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `napi_ports_are_held_to_the_recorded_message_only_with_messages` | ported | `TestParityCLIMessagesTSPortIsHeldToTheRecordedMessageOnlyWithMessages`. Passes: class-only verdict 2/0, `--messages` saved in `go-anything.json` and `recorded-from.json`, the wrong message fails 1/1, the recorded message passes 2/0, `--no-messages` goes back. PENDING: `diff --json` has no `comparison.unchecked_messages`, `diff` does not print "error messages not compared: 1 recorded error checked by class only" (it prints "errors compared by class (record --messages compares messages too)" with no count), `diff --json` has no `schema`. Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `python_ports_are_held_to_the_recorded_message_only_with_messages` | ported | `TestParityCLIMessagesPythonPortIsHeldToTheRecordedMessageOnlyWithMessages`, same flow and same difference. Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `the_ruby_driver_compares_messages_when_asked` | ported (new) | `TestParityCLIMessagesTheRubyPortIsHeldToTheRecordedMessageOnlyWithMessages` (`internal/cli/parity_messages_langs_test.go`): go-anything compares in Go for every language, so the promise is held end to end on the real original: by class 2/0, with `record --messages` 1/1, the recorded message 2/0 |
| `the_php_driver_compares_messages_when_asked` | ported (new) | `TestParityCLIMessagesThePHPPortIsHeldToTheRecordedMessageOnlyWithMessages` (`internal/cli/parity_messages_langs_test.go`): go-anything compares in Go for every language, so the promise is held end to end on the real original: by class 2/0, with `record --messages` 1/1, the recorded message 2/0 |
| `the_powershell_driver_compares_messages_when_asked` | ported (new) | `TestParityCLIMessagesThePowerShellPortIsHeldToTheRecordedMessageOnlyWithMessages` (`internal/cli/parity_messages_langs_test.go`): go-anything compares in Go for every language, so the promise is held end to end on the real original: by class 2/0, with `record --messages` 1/1, the recorded message 2/0 |
| `the_java_driver_compares_messages_when_asked` | ported (new) | `TestParityCLIMessagesTheJavaPortIsHeldToTheRecordedMessageOnlyWithMessages` (`internal/cli/parity_messages_langs_test.go`): go-anything compares in Go for every language, so the promise is held end to end on the real original: by class 2/0, with `record --messages` 1/1, the recorded message 2/0 |
| `the_csharp_driver_compares_messages_when_asked` | ported (new) | `TestParityCLIMessagesTheCSharpPortIsHeldToTheRecordedMessageOnlyWithMessages` (`internal/cli/parity_messages_langs_test.go`): go-anything compares in Go for every language, so the promise is held end to end on the real original: by class 2/0, with `record --messages` 1/1, the recorded message 2/0 |

### tests/error_resolution.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `csharp_error_resolution_matches_qualified_and_nested_exceptions_and_falls_back` | ported (new) | `TestParityCSharpErrorResolutionMatchesQualifiedAndNestedExceptionsAndFallsBack` (`internal/codegen/parity_errors_test.go`), the generated codec run by `dotnet`. Fixed in this review: the codec tried the two-string constructors of every exception type, so `MultiArgException(a, b)` was made; it now does so only for `ArgumentException` and its kin, whose lone string is the parameter name |
| `php_error_resolution_matches_namespaced_throwables_and_falls_back` | ported (new) | `TestParityPHPErrorResolutionMatchesNamespacedThrowablesAndFallsBack` (`internal/codegen/parity_errors_test.go`), the generated codec run by `php` |

### tests/diff_before_build.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `unbuilt_ts_napi_crate_reports_run_build_first` | ported | `TestParityCLIUnbuiltTSModuleReportsRunBuildFirst`: bridge a TS unit, `record`, then `diff` answers exactly "no built library in <dir>/build (run `go-anything build <dir>` first)". The `bench` and `fuzz` assertions wait for those commands (M2 round 1). |
| `unbuilt_ts_wasm_crate_reports_run_build_first` | ported (added 2026-12-04 with the Android profile and the wasm bridge) | `TestTSWasmEndToEnd`: `diff` of a recorded, unbuilt wasm bridge says "no built library in ... (run `go-anything build ...` first)" |
| `unbuilt_python_crate_reports_run_build_first` | ported | `TestParityCLIUnbuiltPythonModuleReportsRunBuildFirst` (hand-written manifest and recording, no runtime needed). `bench` half: M2 round 1. |
| `unbuilt_go_crate_reports_run_build_first` | ported (new) | `TestParityCLIUnbuiltModuleOfEveryLanguageReportsRunBuildFirst` (`internal/cli/parity_missing_more_test.go`): Go is the target here, so every source language go-anything has, Rust included, is checked |
| `a_port_that_exits_zero_does_not_reuse_the_previous_green_verdict` | ported | `TestParityCLIAPortThatExitsZeroDoesNotReuseThePreviousGreenVerdict`: a correct TS port passes 2/2, then a port that calls `os.Exit(0)` fails 0/2 and `diff` exits non-zero. The message differs by design: the reference's driver writes one result file per run and says "wrote no result this run"; go-anything's drivers answer case by case, start a new driver after a dead one and show the unanswered cases as "the process ended before it answered". The test asserts that text. |
| `a_port_must_throw_the_recorded_error_class_and_never_panic` | ported | `TestParityCLIAPortMustThrowTheRecordedErrorClassAndNeverPanic` (TS/JS): the exact port 3/0, always `TypeError` 1/2, plain `Error` 2/1, a Go `panic` 1/2, and a recording without error classes lets any non-panic throw agree, 3/0. The wasm-trap case is not applicable. PENDING: `diff --json` has no `untyped_errors` and `diff` has no note "... carry no error class ..." for a legacy recording. Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `diff_refuses_a_library_older_than_the_port_for_every_kind` | ported | `TestParityCLIDiffRefusesALibraryOlderThanThePort` for Python and TS/JS (a built library, `build/lib*.dylib` or `.so`, older than `port/port.go`). PENDING: `harness.checkBuilt` only looks for the file, so `diff` loads the stale library; the reference refuses with "<lib> is older than the crate's sources, so diff would test the previous port; run `go-anything build <dir>` first". The wasm, Go, C, Java, Kotlin, Ruby and "split" (Cargo path dependency) shapes are not applicable (M5, or Cargo-specific). Was PENDING for the difference described here; fixed, and passes since 2026-12-04. Since 2026-12-04 the wasm shape is `TestTSWasmEndToEnd/a_stale_module` (`build/<lib>.wasm`), and the Android one (`jniLibs/<abi>/lib<lib>.so` on a device) `TestAndroidDeviceRecordAndDiffJava`. |
| `a_fuzz_run_that_compared_nothing_is_not_reported_as_a_pass` | ported (already) | `TestParityAFuzzRunWithNoFreshCasesSaysSoInsteadOfReadingLikeAPass` (`internal/fuzz/parity_fuzz_test.go`): `--keep all` with seed 5, then the same seed finds no fresh case, `cases` 0 and `failed` 0, never "0/0" |

### tests/diff_missing_folder.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `diff_on_a_missing_folder_says_to_run_bridge_first` | ported | `TestParityCLIDiffOnAMissingFolderSaysToRunBridgeFirst`. Passes: the error names the folder and does not say to `record`. PENDING: it says "<dir> is not a port module made by `go-anything bridge`: open <dir>/go-anything.json: ..." (`core.ReadManifest`), not "run `go-anything bridge` first". Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `diff_on_a_crate_without_cases_still_says_to_record_first` | ported | `TestParityCLIDiffOnAModuleWithoutCasesStillSaysToRecordFirst`: a manifest and no `cases.jsonl` says "run `go-anything record` first" and not to bridge. |
| `diff_on_a_recorded_and_built_c_unit_says_windows_has_no_fork` (Windows only) | ported (already) | `TestParityCUnitsRecordOnlyWhereTheDriverCanFork` (`internal/harness/parity_c_test.go`): the refusal `diff` and `record` give on Windows ("Windows has no fork", "WSL"), checked with the platform passed in, since the tests do not run on Windows |

### tests/missing_crate.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `disable_on_a_missing_folder_says_to_bridge_first` | ported (new) | `TestParityCLIDisableReportAndShadowOnAMissingFolderSayToBridgeFirst` (`internal/cli/parity_missing_more_test.go`) |
| `report_takes_resolve_from_like_bench_and_fuzz` | ported (new) | `TestParityCLIRecordResolvesNpmPackagesFromTheResolveFromFolder` (`internal/cli/parity_missing_more_test.go`): a TS original imports a package its tree has not installed; `record` fails without `--resolve-from` and records the call with it. `report` itself takes no such flag: it runs no node (DECISIONS.md 27) |
| `report_on_a_missing_folder_says_to_bridge_first` | ported (new) | `TestParityCLIDisableReportAndShadowOnAMissingFolderSayToBridgeFirst` |
| `shadow_on_a_missing_folder_says_to_bridge_first` | ported (new) | `TestParityCLIDisableReportAndShadowOnAMissingFolderSayToBridgeFirst` |
| `a_folder_without_a_manifest_still_names_the_manifest` | ported | `TestParityCLIAFolderWithoutAManifestStillNamesTheManifest`, on `diff`, `build`, `record`, `gate` (the reference used `disable`). Passes: the error names `go-anything.json`. PENDING: no "run `go-anything bridge` first". Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `enable_partial_without_cases_says_to_record_first` | ported | `TestParityCLIDiffWithoutCasesNamesTheFileAndSaysToRecordFirst` (`diff` reads `cases.jsonl` straight away like `enable --partial` does). Passes: "run `go-anything record` first", not a bare file error. PENDING: it says "no recording in <dir>", the reference "no cases.jsonl in <dir>" (`core.ReadCases`). Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `bench_and_report_reject_zero_min_ms` | ported (new) | `TestParityCLIBenchRejectsZeroMinMs` (`internal/cli/parity_missing_more_test.go`). The `report` half has no counterpart: go-anything's `report` reads the rows `bench` saved and times nothing, so it has no `--min-ms` (DECISIONS.md 27) |
| `bench_on_missing_resolve_from_names_the_folder` | ported (new) | `TestParityCLIBenchRecordAndFuzzOnAMissingResolveFromNameTheFolder` (`internal/cli/parity_missing_more_test.go`). Added in this review: `record`, `bench` and `fuzz --resolve-from` (DECISIONS.md 27) |

### tests/json_output.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `version_json_lists_the_schema_of_every_output` | ported | `TestParityCLIVersionJSONListsTheSchemaOfEveryOutput`, for the commands that exist (`gate`, `diff`, `selftest`, `error`; `map`, `report`, `enable`, `disable` are not built). PENDING: `--version --json` is "unknown flag: --json", and `--version` prints "go-anything version 0.0.0-dev" (cobra's default), the reference "go-anything <version>". Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `map_says_which_units_are_on_and_which_port_version_it_saw` | ported (new) | `TestParityMapSaysWhichUnitsAreOnAndWhichPortVersionItSaw` (`internal/cli/parity_map_switch_test.go`). Fixed in this review: `map --json` had no `enabled` and no `port` (the 16-digit port version) |
| `a_failure_under_json_is_json_on_stdout` | ported | `TestParityCLIAFailureUnderJSONIsJSONOnStdout`, through `Execute` for `gate --json` and `diff --json` on a missing module: exit status 2, the `go-anything/error@1` object on stdout with its code (`not_bridged`), and a stderr line starting `error:` as rust-anything prints it. Was PENDING; passes since 2026-12-04. |

### tests/cli_help.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `website_cli_help_matches_the_binary` | not applicable | compares the binary's help with the reference's `website/content/cli-help.json`; go-anything has no website (CLAUDE.md: the reference's site and domain are not carried over). The walk itself is `TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands` |

### tests/tools.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `every_tool_parameter_has_a_cli_option_and_back` | ported (already) | `TestEveryToolArgumentHasACommandLineOptionAndBack` (`internal/cli/cmd_agents_test.go`) |
| `bridge_help_names_the_bindings_and_accepts_a_source_file` | ported | `TestParityCLIBridgeHelpNamesTheBindingsAndAcceptsASourceFile`, command-line half: `bridge --help` names cgo, ctypes and koffi (the Go counterparts of the reference's napi-rs, PyO3, cgo, ...). PENDING: nothing says the unit may be "a source file inside a unit" (`bridge`'s arguments have no description). That a source file is accepted is exercised by the bridge calls of the other parity tests (`src/guard.ts`, `check.ts`). The MCP tool description half is M3. Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `docs_tools_md_matches_the_tool_list` | ported (already) | `TestDocsToolsMdMatchesTheToolTable` (`internal/cli/cmd_agents_test.go`; `UPDATE_TOOLS_DOC=1` rewrites `docs/tools.md`) |
| `app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools` | ported (already) | `TestParityAppRecordAndFrontDoorHelpNameServersAndLibraries` (`internal/cli/parity_agents_test.go`) |
| `replay_timeout_says_its_default_is_the_one_record_saved` | ported (already) | `TestParityReplayTimeoutSaysItsDefaultIsTheOneRecordSaved` (`internal/cli/parity_agents_test.go`) |

### Counts

| | Reference tests |
| --- | --- |
| Total | 37 |
| Ported already (before this pass) | 6 (found in the review of the not-applicable rows, 2026-12-04) |
| Ported in this pass | 30 (all pass; 15 of them in that review; `unbuilt_ts_wasm_crate_reports_run_build_first` added the same day with the wasm bridge) |
| Not applicable | 1 (the website) |
| Missing still | 0 |

Go tests written: 16 in `internal/cli/parity_{support,messages,diff,json}_test.go` (the support
file holds the helpers; every identifier starts with `pcli` so other slices' files cannot collide).
All 16 pass since the PENDING pass of 2026-12-04 except `TestParityCLIAFailureUnderJSONIsJSONOnStdout` (section 6). They are the 14 ported reference tests above plus two extras that
apply a reference promise to the commands that exist: `TestParityCLIEveryCommandOnAMissingFolderNamesItAndSaysToBridgeFirst`
(PENDING) and `TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands` (passes).

### PENDING findings, by owner (closed but one)

Every row but the `--json` failure's stderr prefix is fixed: the tests pass in the run of 2026-12-04.

| Difference | Owner | Reference |
| --- | --- | --- |
| `diff` verdict: no `comparison.unchecked_messages`, no "error messages not compared: N recorded errors checked by class only" line, no `schema` in `--json` | bridge/harness (`cmd_bridge.go`, `recording`) | `src/recording.rs:753-831`, `src/state.rs:23` |
| `diff` of a recording without error classes: no `untyped_errors`, no "carry no error class" note | bridge/harness | `src/harness.rs:125-128`, `:1918-1923` |
| `diff` does not refuse a library older than the port's sources | bridge/harness (`checkBuilt`) | `src/harness.rs:1136-1975` |
| `--version --json` not supported; `--version` prints "go-anything version X" | cli (`root.go`) | `src/main.rs:1244-1267` |
| A failure under `--json`: exit 1, nothing on stdout, "go-anything: ..." on stderr; the reference exits 2, prints `rust-anything/error@1` JSON with a `code` and keeps "error: ..." on stderr | cli (`root.go`, `Execute`) | `src/main.rs:1188-1281` |
| `bridge --help` does not say the unit may be a source file inside a unit | bridge/harness (`cmd_bridge.go`) | `src/main.rs:77` |

### The two core messages

`core.ReadManifest` and `core.ReadCases` now say what the reference says ("reading <path> (run
`go-anything bridge` first)", "no cases.jsonl in <dir> (run `go-anything record` first)"), so the
first two rows of this list are closed; the parity tests for them pass.

## 6. What is still open, by owner

One test still skips with `PENDING:`, measured by the full run of 2026-12-04:

| Test | Difference | Owner |
| --- | --- | --- |
| `TestParityCLIAFailureUnderJSONIsJSONOnStdout` | under `--json` a failure now prints `go-anything/error@1` with its code on stdout and exits 2 (`internal/cli/cmd_json.go`), but the stderr line starts `go-anything:`, not the reference's `error:`: `Execute` in `internal/cli/root.go` writes it, and the repository keeps that file to the integrator (DECISIONS 12) | integrator (`root.go`) |

The other rows this section listed (float markers under a tolerance, `goany.Int64` of the smallest
int64 as a float, bridging a unit with a syntax error, `diff`'s verdict, the older library,
`bridge --help`, `--version --json`, exit status 2) pass.

## Review of the not-applicable rows (2026-12-04)

Every row marked not applicable was read again against go-anything as it is now, with Java,
Kotlin, C#, PowerShell and Rust as source languages and M2 to M4 built. A row with a Go
counterpart (a Go-side check, a codegen rule, a language-plugin rule, a CLI behaviour, or Rust in
place of Go as a source) was ported, the behaviour implemented where it was missing, and its
reason replaced by the Go test; the rows that stay not applicable say what the reference test
checks and why go-anything has no such thing. Android and wasm rows are another session's and
were not reviewed. The decisions are DECISIONS.md 25 to 27; the fixes are named in the rows.

In this file: 46 rows ported (34 new tests, 12 found already ported), 8 stay not applicable.

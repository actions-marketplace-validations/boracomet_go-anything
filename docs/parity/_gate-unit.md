# Test parity: gate unit tests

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
| ported, added by this slice | 41 (40 pass, 1 skips PENDING) |
| not applicable | 12 |
| missing | 0 |

Two tests skip as PENDING: one is the ported `coverage_..._link_out`, the other a test added beside
`json_numbers_within_tolerance` (whose own port passes). Both are listed at the end.

## src/gate.rs, `mod tests`

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_unit_lifted_into_the_app_is_known_by_its_crate_name` | not applicable | whole-app `lift` (`lifted_into`): M4 |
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
| `the_clippy_detail_starts_at_the_error_not_at_the_build_summary` | not applicable | clippy prints its summary and manifest warnings after the error; `go vet` and `staticcheck` print the findings only (the last 15 lines hold them; the cheat "a finding of go vet" checks `port.go` is named) |
| `size_check_says_1_line_for_singular_source` | ported (already) | `TestSizeSaysOneLineForASingularSource` |
| `a_failed_fmt_check_on_a_lifted_crate_has_its_fix_line` | not applicable | a lifted crate: M4. The Go side of what it guards, a failed `gofmt` has its fix line and the detail does not repeat it: `TestParityAFailedGofmtCheckHasItsFixLine` |
| `a_failed_size_check_gives_its_advice_once_in_the_fix_line` | ported | `TestParityAFailedSizeCheckGivesItsAdviceOnceInTheFixLine` |
| `a_size_decision_lets_a_larger_port_pass_and_says_so` | ported (already) | `TestASizeDecisionLetsALargerPortPassAndSaysSo` |
| `a_port_over_its_size_decision_still_fails` | ported (already) | `TestAPortOverItsSizeDecisionStillFails` |
| `an_oversized_port_fails_when_the_decisions_cannot_be_read` | ported (already) | `TestAnOversizedPortFailsWhenTheDecisionsCannotBeRead` |
| `text_aligns_all_check_details_including_error_cases_and_known_diffs` | ported | `TestParityTextAlignsAllCheckDetails` |
| `text_says_when_error_messages_were_not_compared` | ported | `TestParityTextSaysWhenErrorMessagesWereNotCompared` |
| `text_aligns_continuation_and_fix_lines_with_the_detail` | ported | `TestParityTextAlignsContinuationAndFixLines` |
| `a_port_that_starts_a_process_is_found_unless_marked` | ported | `TestParityAPortThatStartsAProcessIsFoundUnlessMarked` (Go form: `os/exec`; a use is the site, the import alone is one only when unused; a comment, a string, `os.Exit` and a test file are clean). `duct::cmd` (a third-party spawn crate) has no listed Go counterpart |
| `a_spawns_mark_counts_only_where_the_original_spawns_too` | ported (already) | `TestSpawnsMarkExcusesOnlyWhereTheOriginalStartsProcessesToo` |

## src/gate.rs, `mod guard_tests`

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `an_included_table_of_recorded_numbers_fails_the_runtime_check` | ported (already) | `TestRuntimeEmbedOfOriginalSourceOrADataFileFullOfRecordedValuesIsRefused` (`holds N recorded values`; the file holds strings and numbers) |
| `negative_hex_and_split_spellings_of_recorded_values_count` | ported | `TestParityNegativeHexAndSplitSpellingsOfRecordedValuesCount` (negative, hex and negative, split strings; subtraction is not a negative literal) |
| `a_format_string_and_one_long_literal_that_hold_recorded_strings_count` | ported | `TestParityAFormatStringAndOneLongLiteralThatHoldRecordedStringsCount` |
| `a_table_cannot_hide_in_an_ignored_hidden_or_after_a_cfg_test_line` | ported | `TestParityATableCannotHideInAnIgnoredHiddenOrConstrainedFile` (Go form: a `.gitignore` naming it, a hidden folder, a `//go:build` line, a stray file next to `go.mod`; a `_test.go` file is left out) |
| `recorded_literal_markers_excuse_two_values_need_a_reason_and_are_counted` | ported | `TestParityRecordedLiteralMarkersExcuseTwoValuesNeedAReasonAndAreCounted` (two, three, three bare, `markerCounts`) |
| `the_port_may_not_run_the_original_or_include_its_recording` | ported | `TestParityThePortMayNotRunTheOriginalOrIncludeItsRecording` (`exec.Command`, `//go:embed` of the recording, `GO_ANYTHING_REPO`, `runtime.Caller`, `syscall.LoadLibrary`, a copy of the recording read by content, an unrelated data file, a test file). `include_bytes!` outside the crate and `#[path]` have no Go form: `go:embed` cannot leave the package folder |
| `a_build_script_a_proc_macro_and_extra_build_dependencies_are_the_bridges_or_absent` | not applicable | `build.rs`, proc macros and build-dependencies are Cargo's; Go has no build script (cgo and foreign source are refused by `unsafe`: `TestUnsafeRefusesLinknamePluginAndReflectTricks`, the cheat "cgo in the port"). Its path-dependency half: `TestRuntimeReadsAPathDependencyLikeThePort` |
| `a_path_module_of_a_path_dependency_is_found_from_the_file_that_declares_it` | not applicable | `#[path = "..."] mod`: Rust modules; the Go path dependency (`replace x => ../x`) is `TestRuntimeReadsAPathDependencyLikeThePort` |
| `an_include_inside_a_path_dependency_is_judged_from_that_crate_not_the_bridged_one` | ported | `TestParityAnEmbedInsideAPathDependencyIsJudgedFromThatModule` |
| `panics_are_not_hidden_by_a_cfg_test_line_a_string_or_a_helper` | ported | `TestParityPanicsAreNotHiddenByATestFileAStringOrAHelper` (the helper also in `TestPanicsInAHelperAFailingExportCallsAreFoundAndSayWhoCallsIt`) |
| `an_infallible_mark_needs_a_reason_and_is_counted` | ported (already) | `TestInfallibleExcusesAPanicOnlyWithAReasonInARealComment` |
| `known_differences_added_or_beyond_a_tenth_of_the_cases_fail_until_accepted_by_number` | ported | `TestParityKnownDifferencesAddedOrBeyondATenthFailUntilAcceptedByNumber` (also `TestMoreThanATenthOfTheCasesAcceptedIsADifferentPort`) |
| `a_recording_may_not_shrink_since_the_last_passing_gate` | ported (already) | `TestARecordingThatShrankFailsUnlessSaidOutLoud` |
| `coverage_fails_for_an_export_without_a_case_and_names_it` | ported (already) | `TestAnExportWithNoRecordedCaseFailsTheRecording`: the Go `recording` check names the export (`no recorded case for half`); the reference's `export:path#name` ids are the obligations registry: M4 |
| `coverage_passes_when_every_export_has_a_case` | ported (already) | `TestACleanPortPassesEveryCheck` (`recording` passes) |
| `coverage_passes_for_an_export_the_decisions_waive` | not applicable | `obligations waive` and the `[[waive]]` table: M4 (`obligations/*`) |
| `coverage_fails_when_the_decisions_cannot_be_read` | not applicable | the waived obligations: M4. The unreadable decisions file for `size` is `TestAnOversizedPortFailsWhenTheDecisionsCannotBeRead` |
| `coverage_without_any_case_file_fails_every_export` | ported (already) | `TestNothingRecordedFailsBehaviorAndSaysToRecord`, `TestDeletedCasesWithRecordedFromLeftBehindFail`: the gate fails and says to record; it does not list the exports one by one (a difference of wording, not of refusal) |
| `coverage_fails_with_the_reason_when_the_cases_are_a_link_out` | PENDING | `TestParityACasesFileThatIsALinkOutOfTheModuleIsRefused`: a `cases.jsonl` that is a link to a file outside the module is read through the link and the gate passes (reference gate.rs:4919 refuses it, "cases.jsonl is not opened") |
| `coverage_fails_with_the_reason_when_the_cases_are_not_an_ordinary_file` | ported | `TestParityACasesFileThatIsNotAnOrdinaryFileIsRefused` (fails with `is a directory`, not as a missing case; the reference's wording is "cases.jsonl is not opened: <why>") |
| `coverage_ids_match_the_registry_and_waive_for_a_python_unit` | not applicable | the obligations registry: M4 |
| `coverage_ids_match_the_registry_and_waive_for_a_c_unit` | not applicable | the obligations registry; C as a source language: M4 and M5 |
| `a_lifted_flag_is_believed_only_while_the_app_has_no_way_back_to_the_original` | not applicable | whole-app `lift`: M4 |
| `test_ranges_cover_only_the_item_under_the_attribute` | not applicable | `#[cfg(test)]` item ranges; Go test code is a `_test.go` file (`TestLiteralsDoNotCountTestsCommentsOrAMarkerInAString`, `TestPanicsInTestFilesAreLeftOutAndTheRealOneIsStillFound`) |

## src/error_paths.rs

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

## src/tolerance.rs

The float comparison is `internal/mismatch` (`Same`, `CheckTolerance`, `LargeTolerance`); the tests are
in `internal/gate/parity_tolerance_test.go` and drive its exported API, the real harness and `record`/`diff`.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_large_tolerance_needs_to_be_asked_for` | ported | `TestParityALargeToleranceNeedsToBeAskedFor` (`harness.Record` and `diff` refuse 0.5 without `--allow-large-tolerance`; the range check comes first for 2.0). Go has no `check_bounded` function: the check is inline in `harness.Record` and `cli diff` |
| `json_numbers_within_tolerance` | ported | `TestParityJSONNumbersWithinTolerance` (Python keeps `3` and `3.0` apart as `{"$float":"3.0"}`; plain JSON `3` and `3.0` are equal to `jsonv.Equal`, which a recording cannot produce). Floats written as `{"$float"}` markers: PENDING, below |
| `output_lines_within_tolerance` | not applicable | `line_close` is used only by the whole-app replay (`app.rs`): M4 |
| `mismatches_within_tolerance_count_as_passed` | ported | `TestParityMismatchesWithinToleranceAreForgivenOneByOne` (the reference's three mismatches) and `TestParityMismatchesWithinToleranceCountAsPassedWithTheRealHarness` (a real bridge, record, build and `diff`: rounding differences fail exactly, pass under 1e-9, and a port wrong by a tenth still fails). Go has no `apply`: `harness.compare` decides per case with `mismatch.Same` |
| `tolerance_is_checked` | ported | `TestParityToleranceIsChecked` |

## PENDING

| Go test | Difference | Reference |
| --- | --- | --- |
| `TestParityACasesFileThatIsALinkOutOfTheModuleIsRefused` | `cases.jsonl` as a symbolic link to a file outside the module is read through the link; `gate` passes (checked: every check passes) | gate.rs:4919 |
| `TestParityAToleranceAlsoForgivesFloatsWrittenAsMarkers` | `mismatch.Same` compares `{"$float": "<repr>"}` (the Python driver's spelling of an integral float, and of every float from 2^53 up) as an object, so a tolerance cannot forgive `{"$float":"3.0"}` against `3.0000000000000004`, nor 2^53 against `2702159776422297.5`, nor two marked values 1 ulp apart. Seen with the real harness on `def scale(x: float)`: 2 of 25 cases fail under 1e-9 | tolerance.rs:53-64 |

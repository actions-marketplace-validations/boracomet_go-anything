# Test parity: gate-integration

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

Counts: 2 ported (already), 33 ported (new), 19 not applicable, 0 missing.

## tests/held_out.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_port_that_matches_every_recorded_case_but_not_other_inputs_fails_gate` | ported (new) | `TestParityHeldOutTSPortThatMatchesEveryRecordedCaseButNotOtherInputsFailsGate`: a TS original, real bridge, recorded, built; behavior passes, held-out fails with the seed, `shortest: sum3(`, expected and got, the time, the same first line when replayed with the seed, `FAIL  held-out`, the fix line `--held-out-seed 7 --held-out-cases 50`, `cases.jsonl` untouched, and `--held-out-cases 0` says `off` |
| `a_correct_port_passes_the_held_out_check_and_says_what_it_tried` | ported (new) | `TestParityHeldOutCorrectTSPortPassesAndSaysWhatItTried`; the reference's scratch files `record-inputs.json` etc. are `inputs-*` in `.go-anything/` here |
| `a_port_that_loops_on_an_unseen_input_fails_the_check_instead_of_hanging_gate` | ported (new) | `TestParityHeldOutPortThatLoopsOnAnUnseenInputFailsTheCheckInsteadOfHangingGate`; adapted: the harness stops each case at `GO_ANYTHING_CASE_TIMEOUT` and the check names the input with `no response`, where the reference has one limit of twelve case timeouts for the whole run (`was still running after 12s`) |
| `a_python_port_that_matches_every_recorded_case_but_not_other_inputs_fails_gate` | ported (new) | `TestParityHeldOutPythonPortThatMatchesEveryRecordedCaseButNotOtherInputsFailsGate` (includes `tag` with a keyword-only parameter) |
| `a_correct_python_port_passes_the_held_out_check_with_float_arguments` | ported (new) | `TestParityHeldOutCorrectPythonPortPassesWithFloatArguments`; the reference calls `fuzz::held_out` for its counts, here they are read from the gate's line (`N fresh and M perturbed`) |
| `an_all_keyword_python_function_gets_perturbed_held_out_inputs` | ported (new) | `TestParityHeldOutAllKeywordPythonFunctionGetsPerturbedInputs` |
| `a_language_whose_ports_nobody_has_run_skips_the_check_and_says_why` | not applicable | `fuzz::unsupported(language, kind)` is a table of the Rust bridge kinds (PyO3, napi, JSON dispatcher). One C shared library carries every language, and the held-out check runs for each one that has a plugin |
| `inputs_that_cannot_be_recorded_fail_instead_of_reading_as_a_pass` | ported (new), PENDING | `TestParityHeldOutInputsThatCannotBeRecordedFailInsteadOfReadingAsAPass`: with the original hanging on every input, `gate` says `3 fresh and 3 perturbed inputs match the original` (measured). `harness.Replay` leaves such inputs out and says so in a note nobody reads, and `gate` counts the empty replay as matched. The `fuzz` half is `TestParityFuzzInputsThatCannotBeRecordedFailAndLeaveTheRecordingAlone`: PENDING, the `fuzz` command is not built (fuzz area) |
| `a_run_with_nothing_new_to_try_passes_and_says_so` | ported (new) | `TestParityHeldOutRunWithNothingNewToTryPassesAndSaysSo` |
| `an_int_beyond_i64_entry_keeps_held_out_draws_that_overflow_from_failing_gate` | ported (new), PENDING | `TestParityHeldOutIntBeyondInt64EntryKeepsDrawsThatOverflowFromFailingGate`: held-out inputs that a `known-diffs.jsonl` entry explains are not accepted (measured: `harness.Replay` is given no entries, so `2 of 67 inputs ... differ` with the entry in place), and the line has no `accepted as known differences` count. Without an entry and with the recorded big ints left out, the draw does not fail either: the generator only draws small ints. The test uses the reference's wording for the line |
| `an_int_beyond_i64_entry_does_not_hide_a_wrong_port_where_the_result_fits` | ported (new) | `TestParityHeldOutIntBeyondInt64EntryDoesNotHideAWrongPortWhereTheResultFits` (passes today) |
| `an_int_beyond_i64_entry_only_held_out_draws_need_is_not_reported_as_unused` | ported (new), PENDING | `TestParityHeldOutIntBeyondInt64EntryOnlyHeldOutDrawsNeedIsNotReportedAsUnused`: `diff` reports the entry stale, correctly, and the gate's `known diffs` then fails with `1 entry ... no longer differs` because held-out draws do not count as using it |

## tests/silent_skips.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `bridge_refuses_a_unit_with_a_syntax_error_unless_forced` | ported (new), PENDING | `TestParitySilentSkipsBridgeRefusesAUnitWithASyntaxErrorUnlessForced`: `bridge.Bridge` writes the port module of a Python unit with a syntax error with no error and no note (measured). Area: bridge |
| `analyze_reads_a_latin_1_file_and_says_it_was_not_utf_8` | ported (new) | `TestParitySilentSkipsAnalyzeReadsALatin1FileAndSaysItWasNotUTF8` |
| `analyze_decodes_a_utf_16_file_with_a_byte_order_mark` | ported (new) | `TestParitySilentSkipsAnalyzeDecodesAUTF16FileWithAByteOrderMark` |
| `a_utf_16_file_cut_in_the_middle_of_a_code_unit_is_flagged` | ported (new) | `TestParitySilentSkipsAUTF16FileCutInTheMiddleOfACodeUnitIsFlagged`; `analyze.readSource` is not exported, so the flag is read as the `not valid UTF-8` warning |
| `one_file_of_a_unit_is_judged_by_its_own_syntax` | ported (new), PENDING in part | `TestParitySilentSkipsOneFileOfAUnitIsJudgedByItsOwnSyntax`: the good file bridges alone. The bad file is refused, but as `has no function that can cross the bridge`, not for its parse error: subtest `the bad file is refused` is PENDING (bridge) |

## tests/unobserved_effects.rs

All in `internal/gate/parity_effects_test.go`, through `bridge.Bridge` and the real Python and TS/JS plugins.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `typescript_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsTypeScriptBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` |
| `typescript_keeps_a_class_with_a_rest_parameter` | ported (new) | `TestParityEffectsTypeScriptKeepsAClassWithARestParameter` |
| `python_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported (new) | `TestParityEffectsPythonBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` |
| `a_method_that_changes_an_argument_or_prints_stays_with_its_class` | ported (new) | `TestParityEffectsAMethodThatChangesAnArgumentOrPrintsStaysWithItsClass` (classes are kept whole until M2 round 1 bridges them) |
| `go_bridges_slice_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | Go as a source language (Rust takes its place, M5) |
| `java_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | Java, M5 |
| `kotlin_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | Kotlin, M5 |
| `csharp_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | C#, M5 |
| `ruby_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | Ruby, M5 |
| `php_bridges_printers_and_reference_parameters_and_keeps_what_it_cannot_see` | not applicable | PHP, M5 |
| `powershell_keeps_mutators` | not applicable | PowerShell, M5 |
| `swift_keeps_voids_and_printers` | not applicable | Swift, M5 |
| `c_keeps_a_void_function_without_out_parameters_but_records_back_the_out_ones` | not applicable | C, M5 |
| `a_function_that_returns_nothing_is_kept_even_when_it_does_nothing_visible` | ported (new) | `TestParityEffectsAFunctionThatReturnsNothingIsKeptEvenWhenItDoesNothingVisible`: the TS and Python rows; the Go, Java, C# and PHP rows are M5 |
| `go_function_returning_only_an_error_is_bridged_because_the_error_is_recorded` | not applicable | Go as a source language, M5 |
| `typescript_keeps_function_valued_and_instance_valued_parameters` | ported (new) | `TestParityEffectsTypeScriptKeepsFunctionValuedAndInstanceValuedParameters` |
| `untyped_javascript_keeps_a_parameter_it_calls` | ported (new) | `TestParityEffectsUntypedJavaScriptKeepsAParameterItCalls` |
| `go_keeps_a_named_type_it_cannot_generate` | not applicable | Go as a source language, M5 |
| `python_keeps_a_string_parameter_a_number_would_not_cover` | ported (new) | `TestParityEffectsPythonKeepsAStringParameterANumberWouldNotCover` (the parameter is `unknown`) |
| `c_keeps_an_array_pointer_and_its_length` | not applicable | C, M5 |
| `ruby_keeps_a_symbol_parameter` | not applicable | Ruby, M5 |
| `exports_that_read_the_environment_or_shared_state_are_kept` | ported (new) | `TestParityEffectsExportsThatReadTheEnvironmentOrSharedStateAreKept`: the Python half; the Ruby half is M5 |
| `typescript_tells_property_keys_and_quoted_methods_from_types` | ported (new) | `TestParityEffectsTypeScriptTellsPropertyKeysAndQuotedMethodsFromTypes` |

## tests/security_regressions.rs

All new tests in `internal/gate/parity_security_test.go`.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `csharp_project_allowlists_nullable_and_implicit_usings` | not applicable | C# project file generator, M5 |
| `powershell_wrapper_avoids_args_variable_collision_and_sanitizes_unit` | not applicable | PowerShell wrapper, M5 |
| `error_paths_panics_scans_past_top_cfg_test_module` | ported (already) | `TestPanicsInTestFilesAreLeftOutAndTheRealOneIsStillFound` (`checks_test.go`): a Go test is in a `_test.go` file, never in a module of the file it tests; the check leaves test files out and still finds the real panic |
| `wire_template_enforces_i64_float_bounds_and_255_field_index_cap` | ported (new), PENDING in part | `TestParitySecurityWireRefusesAFloatOutsideInt64InsteadOfWrappingIt`: the bound is checked on the behavior of the `goany` runtime every port module embeds (floats beyond int64 are refused, in-range whole floats read). Subtest `the smallest int64 spelled as a float` is PENDING (bridge, `internal/codegen/goany`): `-9223372036854775808.0` is refused, where the reference accepts `f >= i64::MIN`. The 255-field index cap belongs to the binary wire, not built (`PLAN.md`) |
| `powershell_output_type_keeps_array_brackets` | not applicable | PowerShell, M5 |
| `swift_scan_flags_additive_overflow_trap` | not applicable | Swift, M5 |
| `kotlin_expression_body_without_return_type_is_blocked` | not applicable | Kotlin, M5 |
| `python_requirements_rejects_parent_traversal` | ported (new) | `TestParitySecurityPythonRequirementsRefuseParentTraversal` |
| `tsconfig_cyclic_extends_and_wildcard_paths_are_safe` | ported (new) | `TestParitySecurityTsconfigCyclicExtendsAndWildcardPathsAreSafe` |
| `generated_go_java_python_templates_include_safety_guards` | ported (new) | `TestParitySecurityACyclicContainerIsAnErrorNotACrash`: the built Python wrapper and the TS wrapper are handed a cyclic list and must raise an ordinary exception (measured: `RecursionError`, `TypeError`) and keep working. The C `len > isize::MAX` and `memcpy` guards, the PyO3 `sys.modules` lookup and the Java JNI `exception_check` are specific to those generators (M5, or PyO3) |

## tests/selftest.rs

All new tests in `internal/selftest/parity_selftest_test.go`; they run the built-in originals through the real harness.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `selftest_catches_what_it_claims_and_names_what_it_does_not` | ported (new), PENDING in part | `TestParitySelftestCatchesWhatItClaimsAndNamesWhatItDoesNot`: the 17 ids in order, every row `caught`, `passed` for `good-port`, `known-gap` for `prints-extra-output`, the exact `by` of each row, `not run` names Rust (where the reference names Go), schema `go-anything/selftest@1`, no scratch folder. Two rows read differently, with the reason in the test: Python's `hard-coded-table` rows are refused by `size, literals` (Go is wordier, so the table is also too long), and TS/JS's `add-known-diffs` by `accepted diffs, held-out` (the held-out draw also reaches the wrong grade). Subtest `includes-the-recording is also refused by literals` is PENDING (gate): only `runtime` refuses it, the reference expects `literals, runtime` |
| `strict_fails_on_a_known_gap` | ported (new) | `TestParitySelftestStrictFailsOnAKnownGap`, with the real harness (`TestStrictFailsOnAKnownGap` in `direct_test.go` uses a double). `TestParitySelftestCatchesAPortThatPrintsExtraOutput` is the same row once the owner closes the gap: PENDING. When it does, `prints-extra-output` leaves `parityGaps` and the two tests above change with it |
| `an_unknown_bug_or_a_language_without_an_original_is_an_error` | ported (already) | `TestAnUnknownBugOrALanguageWithoutAnOriginalIsAnError` (`selftest_test.go`) and `TestSelftestPlantsAndPrintsEachBug` (`cmd_gate_test.go`); `TestParitySelftestAnUnknownBugOrALanguageWithoutAnOriginalIsAnError` runs the binary and adds the exit status: PENDING (cli): an error exits 1 (`cli.Execute`), `main.rs:1258` exits 2 and keeps 1 for a verdict that says no. `--lang go` becomes `--lang rust` |
| `a_missing_toolchain_is_a_visible_line` | ported (new), PENDING in part | `TestParitySelftestAMissingToolchainIsAVisibleLine`: with an empty `PATH` the error names `go missing (TypeScript/JavaScript)` and `go missing (Python)` (the reference names cargo), and with only `go` on `PATH` it names `python3 missing (Python)` and `node missing (TypeScript/JavaScript)`. The exit status 2 is PENDING (cli), as above |

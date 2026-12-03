## 6. The one-command loop (`go`)

Reference files: `src/go.rs` (the `#[cfg(test)]` module, 21 tests) and `tests/loop.rs` (50 tests).
`tests/loop.rs` is the reference's bridge, record, diff and shadow suite across languages, so most
of its tests land in other areas' packages. Go tests: `internal/loop/unit_test.go` and
`internal/loop/loop_test.go` (already there), `internal/loop/parity_go_test.go` (added), and
`internal/cli/parity_loop_test.go` (added: the `tests/loop.rs` ports, run through the real plugins,
harness, build, gate and MCP server). Tests use the real python3, node, ruby, php (with FFI), cc and
Go toolchains and skip when one is missing. As in the reference, a hand-written JS or Python module
stands in for the built port where only the harness is under test.

| Count | `src/go.rs` | `tests/loop.rs` | Total |
| --- | --- | --- | --- |
| ported, already in the repository | 19 | 10 | 29 |
| ported, added by this slice | 1 (1 pass) | 26 (13 pass, 13 skip PENDING) | 27 (14 pass, 13 skip PENDING) |
| not applicable | 1 | 14 | 15 |
| missing | 0 | 0 | 0 |

### src/go.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_retry_prompt_shows_each_difference_once_with_where_it_starts` | ported (added) | `TestParityTheRetryPromptShowsEachDifferenceOnceWithWhereItStarts` |
| `batch_only_diff_failure_is_classified_as_mismatch` | not applicable | go-anything's `diff` carries no batch results and no hand-written batch test file can collide (the batch check is gate's `batch` check, run in a temporary folder); `go` reports a failing batch as a gate failure |
| `the_outermost_portable_function_with_arguments_wins` | ported (already) | `TestTheOutermostPortableFunctionWithArgumentsWins` |
| `a_loop_the_profile_batches_is_bridged_with_its_batch` | ported (already) | `TestALoopTheProfileBatchesKeepsItsBatchAdvice` (now asserts the reference's "so it is bridged with `--batch levenshtein:b`"), and `TestParityTheTaskNamesTheBatchAndItsIndex` for the task's batch note |
| `a_named_function_must_be_portable` | ported (already) | `TestANamedFunctionMustBePortable` |
| `a_function_that_mostly_waits_on_child_processes_is_passed_over` | ported (already) | `TestAFunctionThatMostlyWaitsOnChildProcessesIsPassedOver` |
| `a_named_function_bridge_keeps_says_so_even_when_it_waits` | ported (already) | `TestANamedFunctionBridgeKeepsSaysSoEvenWhenItWaits` |
| `empty_profile_suggests_a_workload_that_runs_repository_code` | ported (already) | `TestAnEmptyProfileSuggestsAWorkloadThatRunsRepositoryCode` |
| `none_eligible_message_uses_singular_and_plural_count` | ported (already) | `TestNoneEligibleCountsInTheSingularAndPlural` |
| `a_named_function_bridge_keeps_says_why_and_yields_to_one_that_can_cross` | ported (already) | `TestANamedFunctionBridgeKeepsSaysWhyAndYieldsToOneThatCanCross` |
| `functions_bridge_keeps_are_left_to_bridge_for_their_reason` | ported (already) | `TestTheOtherExportsOfTheFileStayInTheOriginal` (the `plug.js` half) |
| `agents_run_headless_and_others_as_given` | ported (already) | `TestAgentsRunHeadlessAndOthersAsGiven` |
| `a_slower_port_stays_off_and_says_where_the_speed_is` | ported (already) | `TestASlowerPortSaysWhereTheSpeedIs` (now asserts the reference's "`ScoreBatch`"); `times` is `harness.SpeedPhrase` |
| `the_other_functions_and_classes_of_the_file_stay_in_the_original` | ported (already) | `TestTheOtherExportsOfTheFileStayInTheOriginal` (the Python plugin keeps `Table` for its own reason, a public attribute, so it is left to `bridge`; a class that can cross is checked instead) |
| `a_crate_of_the_same_name_for_another_file_is_not_kept` | ported (already) | `TestAModuleOfTheSameNameForAnotherFileIsNotKept` |
| `the_diff_line_never_counts_an_accepted_case_as_a_match` | ported (already) | `TestTheDiffLineNeverCountsAnAcceptedCaseAsAMatch` |
| `a_kept_recording_reports_how_many_cases_threw` | ported (already) | `TestAKeptRecordingReportsHowManyCasesThrew` |
| `crate_names_follow_the_function` | ported (already) | `TestModuleNamesFollowTheFunction` |
| `waiting_for_the_port_after_agent_turns_does_not_ask_for_an_agent` | ported (already) | `TestWaitingForThePortAfterAgentTurnsDoesNotAskForAnAgent` |
| `go_refuses_zero_rounds_and_rounds_without_agent` | ported (already) | `TestGoRefusesZeroRoundsAndRoundsWithoutAnAgent` |
| `go_progress_formatting_uses_singular_and_plural_counts` | ported (already) | `TestProgressLinesCountInTheSingularAndPlural` |

### tests/loop.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `refresh_keeps_the_original_name_for_raw_rust_identifiers` | not applicable | Rust raw identifiers (`r#type`); a Go export is capitalised (`codegen.GoExported`) and can never be a keyword |
| `bridge_writes_a_crate_and_never_overwrites_it` | ported (added), PENDING | `TestParityBridgeWritesAModuleAndNeverOverwritesIt`: exports and signatures pass; the refusal's wording and the blocked unit differ (below) |
| `bridge_refuses_a_js_kind_for_a_unit_in_another_language` | not applicable | no `--kind`: one kind, a C shared library (wasm is a later milestone) |
| `diff_rejects_an_empty_recording` | ported (added), PENDING | `TestParityDiffRejectsAnEmptyRecording` |
| `record_rejects_a_device_on_host_before_saving_settings` | not applicable | `--device` / `--profile android`: Android is not in go-anything |
| `record_points_a_decoded_parameter_at_inputs` | ported (added), PENDING | `TestParityRecordPointsADecodedParameterAtInputs` |
| `record_and_diff_catch_a_behavior_change` | ported (added) | `TestParityRecordAndDiffCatchABehaviorChange` (redaction through `diff --json --redact`) |
| `diff_replays_large_strings_with_lone_surrogates` | ported (added) | `TestParityDiffReplaysLargeStringsWithLoneSurrogates` |
| `float_tolerance_preserves_object_key_order_unless_requested` | ported (added) | `TestParityFloatTolerancePreservesObjectKeyOrderUnlessRequested` |
| `shadow_returns_the_original_and_reports_mismatches` | ported (already) | `TestTheShadowReturnsTheOriginalsResultAndReportsPlantedMismatches`, `TestTheModesAndTheUnitSwitchChooseWhichSideAnswers` (internal/shadow, with a real build) |
| `mcp_app_record_refuses_a_string_argument_that_is_not_a_string` | ported (added) | `TestParityMCPAppRecordRefusesAStringArgumentThatIsNotAString` |
| `mcp_app_record_with_no_http_names_ready_in_its_refusal` | ported (added) | `TestParityMCPAppRecordWithNoHTTPNamesReadyInItsRefusal` |
| `mcp_runs_analyze` | ported (already) | `TestReadAndWriteToolsOnARealPortModule` (internal/mcp: `go-anything/analyze@1`, not an error) |
| `record_follows_bundler_style_imports` | ported (added), PENDING | `TestParityRecordFollowsBundlerStyleImports` |
| `record_registers_its_resolver_from_a_path_with_url_delimiters` | ported (added) | `TestParityRecordRegistersItsResolverFromAPathWithURLDelimiters` |
| `async_functions_get_async_bindings` | ported (added) | `TestParityAsyncFunctionsGetAsyncBindings` (Go form: the port is synchronous, the wrapper keeps `async`; napi/wasm features have no counterpart) |
| `benchmark_awaits_async_typescript_calls_and_counts_rejections` | ported (already) | `TestBenchTimesBothSidesAndMarksFunctionsThatDoNotMatch` (internal/harness) |
| `benchmark_marks_functions_whose_cases_do_not_match` | ported (already) | `TestBenchTimesBothSidesAndMarksFunctionsThatDoNotMatch`, `TestTheVerdictLeavesOutFunctionsThatDoNotMatch` |
| `classes_are_bridged_recorded_and_replayed` | ported (already) | `TestTSClassEndToEnd` (internal/harness) |
| `recording_substitutes_typescript_extensions_from_emitted_module_imports` | ported (added), PENDING | `TestParityRecordingSubstitutesTypeScriptExtensionsFromEmittedModuleImports` |
| `tsconfig_aliases_are_followed` | ported (added), PENDING | `TestParityTSConfigAliasesAreFollowed`: the analyze half passes (`src/lib/`, `src/util/`); record does not resolve the aliases |
| `record_prefers_an_exact_tsconfig_alias_to_a_matching_wildcard` | ported (added), PENDING | `TestParityRecordPrefersAnExactTSConfigAliasToAMatchingWildcard` |
| `record_resolves_workspace_packages_to_source` | ported (added), PENDING | `TestParityRecordResolvesWorkspacePackagesToSource` |
| `python_required_optional_port_local_type_compiles` | ported (added), PENDING | `TestParityPythonRequiredOptionalPortLocalTypeCompiles` |
| `python_modules_bridge_record_and_diff` | ported (added) | `TestParityPythonModulesBridgeRecordAndDiff` (gate's `error cases` and `panics`; a pure-Python stand-in; no `build.rs`) |
| `module_is_refused_for_a_python_crate` | not applicable | no `--module` flag: the port side is always the built library |
| `c_bridge_string_helper_does_not_collide_with_source_names` | ported (added) | `TestParityCBridgeStringHelperDoesNotCollideWithSourceNames` |
| `c_units_bridge_record_and_diff` | ported (added), PENDING | `TestParityCUnitsBridgeRecordAndDiff`: kept, signatures, header, record and diff pass; the batch refusal's text differs |
| `go_packages_bridge_record_and_diff` | not applicable | Go is the target; go-anything has Rust as a source instead |
| `go_fixed_size_arrays_bridge_record_and_diff` | not applicable | Go as a source language, as above |
| `ruby_modules_bridge_record_and_diff` | ported (added), PENDING | `TestParityRubyModulesBridgeRecordAndDiff`: kept, signatures, record, error cases, diff and the 10-row exception table pass; Ruby batch classes are missing |
| `ruby_extend_self_module_bridges_records_and_diffs` | ported (added) | `TestParityRubyExtendSelfModuleBridgesRecordsAndDiffs` |
| `java_record_reads_classpath_for_classes_outside_the_tree` | not applicable | Java is being added by another session |
| `java_classes_bridge_record_and_diff` | not applicable | Java, as above |
| `kotlin_functions_bridge_record_and_diff` | not applicable | Kotlin is being added by another session |
| `android_build_installs_a_jni_library` | not applicable | Android is not in go-anything |
| `batches_keep_items_in_rust` | ported (already) | `TestBridgeAndRefreshAddBatchesOrRefuseThem` (internal/bridge), `TestBatchesRefuseWhatTheReferenceRefuses`, `TestEveryKindOfBatchGeneratesCodeThatParses`, `TestFindIndexReadsTheIndexAPortDefines` (internal/codegen), `TestBatchesTSEndToEnd` |
| `custom_batch_index_is_checked_by_diff_and_gate_while_default_index_is_not_checked_twice` | ported (already) | gate half: `TestBatchCheckPassesTheDefaultIndexAndThePortsOwn`, `TestBatchCheckRefusesABatchThatDiffers`, `TestGateRunsTheBatchCheck` (internal/gate). Batch results in `diff` and the MCP `diff` are not built (docs/STATUS.md "Not built yet"); the default index is checked on purpose |
| `custom_batch_check_preserves_handwritten_tests_and_enforces_tolerance_and_rank_edges` | not applicable | the check program is written to a temporary folder (no hand-written file to collide with), and the batch check reads no known-diffs; batch results in `diff` are not built |
| `custom_batch_index_checks_typed_errors_singleton_rank_and_partial_abort` | ported (already) | typed errors: `TestBatchCheckRefusesABatchThatDiffers` ("a wrong error"); known-diffs in the batch check and a per-index report after an abort are not built |
| `diff_compares_own_proto_named_properties_in_arguments_and_results` | ported (added) | `TestParityDiffComparesOwnProtoNamedPropertiesInArgumentsAndResults` |
| `batches_use_the_chosen_allocator` | not applicable | allocator choice is Rust's (PLAN.md: a goroutine pool, no allocator choice) |
| `php_functions_bridge_record_and_diff` | ported (added), PENDING | `TestParityPHPFunctionsBridgeRecordAndDiff`: kept, signatures, wrapper, shadow refusal, `$undefined` default and error types pass; `--batch` is not refused |
| `php_static_methods_bridge_record_and_diff` | ported (added), PENDING | `TestParityPHPStaticMethodsBridgeRecordAndDiff`: five kept reasons, wrapper, `php -l`, record and diff pass; `Voided::size` is bridged |
| `php_static_methods_with_same_name_bridge_record_and_diff` | ported (added) | `TestParityPHPStaticMethodsWithSameNameBridgeRecordAndDiff` |
| `csharp_static_methods_bridge_record_and_diff` | not applicable | C# is being added by another session |
| `python_float_subclass_records_as_its_float_value` | ported (added) | `TestParityPythonFloatSubclassRecordsAsItsFloatValue` |
| `gate_catches_hard_coded_results_edited_recordings_and_removed_tests` | ported (already) | `TestLiteralsNameOneOrTwoRecordedValuesAndPassThemButFailFromThree`, `TestLiteralsAMarkerExcusesAtMostTwoAndNeedsAReason`, `TestAppendedCasesAreFineButARecordedLineEditedIsNot`, `TestADeletedTestFailsTheNextGate` (internal/gate) |
| `go_lets_its_agent_run_diff_while_it_holds_the_recording` | ported (already) | `TestTheAgentCanBuildAndDiffDuringItsTurn` |
| `csharp_value_tuples_bridge_record_and_diff` | not applicable | C#, as above |

### Differences found and fixed

- `internal/loop/pick.go`, `loop.go`, `task.go`: `go` still bridged a function alone when `profile`
  advised a batch (`batchBuilt = false`), though `bridge --batch` is built. Now, as go.rs:180-192,
  415-430, 266-275, 738-750 and 806-818: the pick says "so it is bridged with `--batch <spec>`",
  `bridge` gets the batch, the task names the batch class and the `<Fn>Index` a port may define,
  `check` runs `refresh` before building when the manifest has batches ("refresh failed" stops as a
  gate failure), and the slower advice names `<Fn>Batch` ("build `ScoreBatch` once over the items
  and call it per query ... Then `go-anything enable` and `go-anything report`").
- `internal/cli/cmd_go.go`: `go --help`, `--lang` and its refusal listed only ts and python; the Ruby
  profiler runs Ruby workloads (reference src/main.rs ~321-333). Now ts, python and ruby, with a
  Ruby example; the PENDING skip of the `go` subtest of
  `TestParityProfileAndGoHelpOnlyListTheProfiledLanguages` (internal/cli/parity_profile_test.go) is
  removed and it passes.

### PENDING, by owner

- internal/bridge: a second bridge into an existing module says "is bridged already: pass --force
  ..." where the reference says it never overwrites a module and to run `refresh`, pass `--out` or
  `--name`, or remove the folder; a unit analyze marks blocked (`svelte.ts`) is bridged, not refused
  (`TestParityBridgeWritesAModuleAndNeverOverwritesIt`). `refresh` refuses an optional parameter of
  the port's own type name (`type Settings = goany.Value`, `limits *Settings`)
  (`TestParityPythonRequiredOptionalPortLocalTypeCompiles`). `bridge --batch` and `refresh --batch`
  of a C unit answer "batch items must be strings, numbers or booleans" before codegen's "`--batch`
  is not available for C units yet" (`TestParityCUnitsBridgeRecordAndDiff`).
- internal/harness: `diff` on an empty `cases.jsonl` is not refused with "no recorded cases to
  compare" (`TestParityDiffRejectsAnEmptyRecording`). The node driver does not resolve `./util.js`
  to `util.ts`, `./esm.mjs`/`./common.cjs` to `.mts`/`.cts`, tsconfig aliases (`@demo`, exact over
  wildcard), or workspace packages to their source (`TestParityRecordFollowsBundlerStyleImports`,
  `TestParityRecordingSubstitutesTypeScriptExtensionsFromEmittedModuleImports`,
  `TestParityTSConfigAliasesAreFollowed`, `TestParityRecordPrefersAnExactTSConfigAliasToAMatchingWildcard`,
  `TestParityRecordResolvesWorkspacePackagesToSource`).
- internal/cli `cmd_bridge.go` (`record`): no "Decoded inside: ... Record real payloads with
  `--inputs`." line after the summary (`TestParityRecordPointsADecodedParameterAtInputs`).
- internal/codegen: the Ruby wrapper has no batch classes (`Textkit::Words::SlugifyBatch`,
  `run(sep = "-", max: nil)`, `rank(per_page = 10, min: 0)`) (`TestParityRubyModulesBridgeRecordAndDiff`);
  `--batch` on a PHP unit is accepted instead of "`--batch` is not available for PHP units yet"
  (`TestParityPHPFunctionsBridgeRecordAndDiff`).
- internal/lang/php: `Voided::size` is bridged although `reset` keeps its class in PHP; the reference
  keeps it with "`Voided` has a method that stays in PHP (`reset`: returns nothing ...)"
  (`TestParityPHPStaticMethodsBridgeRecordAndDiff`).

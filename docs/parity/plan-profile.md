## 5. profile, state, library

The slice `profile` of the reference: the `#[cfg(test)]` tests of `src/profile.rs` (40),
`src/state.rs` (4) and `src/library.rs` (6), and the integration files `tests/profile.rs` (7) and
`tests/library.rs` (5). 62 tests. The Go tests are in `internal/profile` (`unit_test.go`,
`integration_test.go`, and the added `parity_profile_test.go`), `internal/state/state_test.go`,
`internal/shadow/shadow_test.go`, and `internal/cli` (`cmd_profile_test.go` and the added
`parity_profile_test.go`). go-anything has no `library.rs` port: `app front-door --library` is not
built yet (`internal/frontdoor/frontdoor.go`, milestone M4), so its tests are not applicable.

| Count | |
| --- | --- |
| ported, already in the repository | 41 |
| ported, added by this slice (7 pass, 0 skip PENDING; the `go` half of one skips PENDING) | 7 |
| not applicable | 14 |
| missing | 0 |

### src/profile.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_file_as_the_root_is_refused_before_the_workload_runs` | ported (already) | `TestAFileAsTheRootIsRefusedBeforeTheWorkloadRuns` |
| `a_missing_folder_is_no_folder_not_an_os_error` | ported (already) | `TestAMissingFolderIsNoFolderNotAnOSError` |
| `compiled_code_changes_the_advice` | ported (already) | `TestCompiledCodeChangesTheAdvice` |
| `functions_bridge_keeps_in_js_are_not_offered_for_porting` | ported (already) | `TestFunctionsBridgeKeepsInJSAreNotOfferedForPorting` |
| `a_python_generator_is_not_offered_for_porting` | ported (already) | `TestAPythonGeneratorIsNotOfferedForPorting` |
| `a_redefined_python_function_is_judged_by_the_definition_that_ran` | ported (already) | `TestARedefinedPythonFunctionIsJudgedByTheDefinitionThatRan` |
| `frames_outside_user_code_are_dropped` | ported (already) | `TestFramesOutsideUserCodeAreDropped` |
| `windows_file_urls_resolve_against_the_project_root` | ported (already) | `TestWindowsFileURLsResolveAgainstTheProjectRoot` |
| `a_unix_root_that_looks_like_a_drive_path_keeps_its_leading_slash` | ported (already) | `TestAUnixRootThatLooksLikeADrivePathKeepsItsLeadingSlash` |
| `a_drive_looking_folder_inside_a_unix_root_stays_in_the_repository` | ported (already) | `TestADriveLookingFolderInsideAUnixRootStaysInTheRepository` |
| `a_relative_script_path_under_the_repository_is_kept` | ported (already) | `TestARelativeScriptPathUnderTheRepositoryIsKept` |
| `node_writes_profile_to_a_temp_path_with_spaces` | ported (already) | `TestNodeWritesProfileToATempPathWithSpaces` (real node) |
| `cpuprofile_times_and_callers` | ported (already) | `TestCPUProfileTimesAndCallers` |
| `cpuprofile_blocking_child_processes_go_to_the_caller` | ported (already) | `TestCPUProfileBlockingChildProcessesGoToTheCaller` |
| `python_waits_on_subprocess_go_to_the_repository_caller` | ported (already) | `TestPythonWaitsOnSubprocessGoToTheRepositoryCaller` |
| `time_waiting_on_child_processes_is_reported_and_not_offered_for_porting` | ported (already) | `TestChildProcessWaitsAreReportedAndNotOfferedForPorting` |
| `runtime_library_paths_are_matched_by_component` | ported (already) | `TestRuntimeLibraryPathsAreMatchedByComponent` |
| `cpuprofile_waits_with_no_user_frame_still_count_for_the_run` | ported (already) | `TestCPUProfileWaitsWithNoUserFrameStillCountForTheRun` |
| `python_waits_come_from_the_standard_library_only` | ported (already) | `TestPythonWaitsComeFromTheStandardLibraryOnly` |
| `shared_helpers_and_recursion_do_not_confirm_a_wait` | ported (already) | `TestSharedHelpersAndRecursionDoNotConfirmAWait` |
| `go_looks_past_the_rows_the_report_shows` | ported (added) | `TestParityGoLooksPastTheRowsTheReportShows` (25 rows in the JSON, `parse` not in the Markdown, and the first row `go` would pick, by the fields `internal/loop`'s `crosses`/`eligible` read, is `parse`; the existing `TestAllHotRowsAreKeptButOnlyShownAreSerialized` had the first two) |
| `a_node_that_refuses_the_option_is_profiled_through_arguments` | ported (already) | `TestANodeThatRefusesTheOptionIsProfiledThroughArguments` |
| `the_node_is_asked_where_the_workload_runs_and_without_node_options` | ported (added) | `TestParityTheNodeIsAskedWhereTheWorkloadRunsAndWithoutNodeOptions` (program, folder, and no `NODE_OPTIONS` in the probe's environment) |
| `a_script_top_level_is_not_offered_for_porting` | ported (already) | `TestAScriptTopLevelIsNotOfferedForPorting` |
| `a_top_level_caller_is_not_offered_for_porting` | ported (already) | `TestATopLevelCallerIsNotOfferedForPorting` |
| `a_sleep_is_waiting_and_a_short_run_is_not_advice_to_port` | ported (already) | `TestASleepIsWaitingAndAShortRunIsNotAdviceToPort` |
| `executable_paths_stay_whole` | ported (already) | `TestExecutablePathsStayWhole` |
| `a_callback_wait_and_a_direct_call_that_disagree_name_no_program` | ported (already) | `TestACallbackWaitAndADirectCallThatDisagreeNameNoProgram` |
| `the_program_in_a_command_line` | ported (already) | `TestTheProgramInACommandLine` |
| `javascript_spawn_calls_and_their_programs` | ported (already) | `TestJavaScriptSpawnCallsAndTheirPrograms` |
| `python_spawn_calls_and_their_programs` | ported (already) | `TestPythonSpawnCallsAndTheirPrograms` |
| `the_site_of_a_functions_child_process` | ported (already) | `TestTheSiteOfAFunctionsChildProcess` |
| `cpuprofile_recognizes_encoded_paths_in_the_repository` | ported (already) | `TestEncodedPathsInTheRepository` |
| `each_call_profiles_in_a_folder_of_its_own` | ported (added) | `TestParityEachCallProfilesInAFolderOfItsOwn` (two calls, two folders; the first is gone once its call is done) |
| `finds_the_argument_that_varies_per_item` | ported (already) | `TestFindsTheArgumentThatVariesPerItem` |
| `go_names_and_pprof` | not applicable | profiling Go originals with pprof: Go is go-anything's target language, not a source |
| `java_declarations` | not applicable | Java workloads (JFR): Java is a later M5 language; `profile` answers with JFR advice |
| `loop_variables_in_go_java_ruby` | ported (already) | `TestLoopVariablesInGoJavaRuby` |
| `repo_pct_is_never_negative_zero` | ported (already) | `TestRepoPctIsNeverNegativeZero` |
| `empty_hot_markdown_omits_empty_table_and_what_to_port` | ported (already) | `TestEmptyHotMarkdownOmitsEmptyTableAndWhatToPort` |

### src/state.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `port_version_follows_the_port_and_its_cases_only` | ported (already) | `TestPortVersionFollowsThePortAndItsCasesOnly` (`port/port.go`, `build/` and the last gate are not the port) |
| `renaming_a_module_folder_a_link_points_at_is_another_version` | ported (already) | `TestRenamingAFolderALinkPointsAtIsAnotherVersion` |
| `port_version_follows_a_symlinked_source` | ported (already) | `TestPortVersionFollowsASymlinkedSource` |
| `repository_paths_become_relative` | ported (already) | `TestRepositoryPathsBecomeRelative` (the `/private` case included) |

### src/library.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `module_names_stay_unique_when_a_unit_is_named_like_a_suffixed_one` | not applicable | library front door (`app front-door --library`, `library.rs`) not built: M4 |
| `every_export_is_pending_until_its_unit_is_wired` | not applicable | library front door not built: M4 |
| `a_wired_unit_is_pending_only_for_the_exports_it_kept` | not applicable | library front door not built: M4 |
| `nothing_is_pending_once_every_unit_is_wired_and_keeps_nothing` | not applicable | library front door not built: M4 |
| `a_unit_is_found_with_or_without_a_trailing_slash` | not applicable | library front door not built: M4 |
| `an_unknown_unit_names_itself_and_the_units_that_exist` | not applicable | library front door not built: M4 |

### tests/profile.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `profile_python_workload_finds_hot_function` | ported (added) | `TestParityProfilePythonWorkloadFindsHotFunction` (real python3: `lev` in `lib.py`, at least 3000 calls, the bridge command in the Markdown) |
| `profile_node_workload_finds_hot_function` | ported (added) | `TestParityProfileNodeWorkloadFindsHotFunction` (real node: `lev` in `$lib.js`, the bridge command quotes `'$lib.js'`). The reference returns early below node 24; go-anything passes `--cpu-prof` as arguments to older nodes, so it runs on any node |
| `profile_java_workload_whose_child_jvm_prints_to_a_pipe` | not applicable | Java workloads: later M5 language |
| `profile_java_keeps_the_samples_of_a_child_jvm` | not applicable | Java workloads: later M5 language |
| `profile_and_go_help_only_list_the_five_profiled_languages` | ported (added) | `TestParityProfileAndGoHelpOnlyListTheProfiledLanguages` (the languages go-anything profiles: ts, python, ruby; none of csharp, php, kotlin, powershell, swift). `profile` passes; `go` skips PENDING |
| `go_names_itself_when_the_language_is_not_profiled` | ported (added) | `TestParityGoNamesItselfWhenTheLanguageIsNotProfiled` |
| `profile_lang_php_still_names_the_profiler_to_use` | ported (already) | `TestProfileLangPHPStillNamesTheProfilerToUse` (internal/cli) |

### tests/library.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_public_api_is_found_in_every_language` | not applicable | library front door not built: M4 |
| `shadows_honor_the_unit_kill_switch` | ported (already) | `TestTheModesAndTheUnitSwitchChooseWhichSideAnswers` (internal/shadow: the unit's switch sends the unit back to the original, for each shadowed language; the reference's go and java fixtures do not apply) |
| `a_ts_library_moves_unit_by_unit` | not applicable | library front door and `app wire` of a library: M4 |
| `a_python_library_keeps_what_cannot_move` | not applicable | library front door: M4 |
| `a_c_library_lifts_to_one_pure_rust_crate` | not applicable | library lift: M4 |

### Differences found and fixed

- `internal/cli/cmd_profile.go`: `profile --help` and `--lang` said "ts or python" although
  `internal/profile/ruby.go` registers a Ruby profiler; it now names ruby, with a `ruby bench.rb`
  example (reference `src/main.rs` lines 321-333 list every profiled language).
- `internal/profile/node.go`, `profile.go` (no change in behavior, to make the reference's test
  possible): `cpuProfProbe` now builds the probe command itself (program, the workload's folder,
  the environment without `NODE_OPTIONS`) as the reference's `cpu_prof_probe` does, and `output`
  runs a prepared command; the scratch folder of a call comes from `workDir` (reference
  `work_dir`). `TestTheNodeIsAskedForItsVersionAndFlags` follows the new signature.

### PENDING, by owner

- `internal/cli/cmd_go.go` (owner of `go`): `go --help` says `--lang` takes "ts or python"; with
  the Ruby profiler registered, the reference's promise is that it lists every profiled language
  (ruby). Test: the `go` subtest of `TestParityProfileAndGoHelpOnlyListTheProfiledLanguages`.

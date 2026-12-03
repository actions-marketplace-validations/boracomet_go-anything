## 7. Agents: setup, MCP, spec, new app and packaging

The reference files are `src/setup.rs`, `src/mcp.rs`, `src/mcp_prompts.rs`, `src/spec.rs`,
`src/package.rs`, `src/package/cli.rs` (their `#[cfg(test)]` modules) and `tests/spec.rs`,
`tests/package.rs`, `tests/tools.rs`, `tests/skill.rs`, `tests/plugin.rs`, `tests/cli_help.rs`: 116
tests. The Go tests are in `internal/setup` (`setup_test.go`, `parity_setup_test.go`), `internal/mcp`
(`mcp_test.go`, `newapp_test.go`, `parity_mcp_test.go`), `internal/newapp/newapp_test.go`,
`internal/pack` (`pack_test.go`, `parity_pack_test.go`) and `internal/cli` (`cmd_agents_test.go`,
`cmd_newapp_test.go`, `parity_agents_test.go`). `tests/tools.rs` and `tests/cli_help.rs` are also
mapped in gate.md 5.4; each row was checked again here, and three of gate.md's `tools.rs` rows are out
of date (the MCP server and `app` exist now): the rows below replace them. rust-anything's whole-app
guide is a file of its own (`whole-app.md`); go-anything keeps it in SKILL.md ("A whole app" and
"Rules for a whole app"), so the checks of `whole-app.md` read that part of SKILL.md. Rust's `crate`
argument is Go's `module`.

| Count | |
| --- | --- |
| ported, already in the repository | 33 |
| ported, added by this slice | 68 (64 pass; 2 skip PENDING; 2 pass with a PENDING half in a separate skipping test) |
| not applicable | 15 |
| missing | 0 |

### src/setup.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `every_file_of_the_skill_folder_is_installed` | ported (already) | `TestTheBinaryCarriesEveryFileOfTheSkillFolder` (cli) and `TestEveryAgentIsAddedKeptIdempotentAndRemoved` (every embedded file installed per agent) |
| `an_agent_named_twice_is_set_up_once_in_the_order_it_first_appears` | ported (added) | `TestParityAnAgentNamedTwiceChangesWhatNamingItOnceDoes`; the order: `TestAnAgentNamedTwiceIsSetUpOnce` |
| `the_backup_keeps_the_file_as_it_was_before_the_first_change` | ported (already) | `TestTheBackupKeepsTheFileAsItWasBeforeTheFirstChange` |
| `no_backup_changes_the_file_without_a_copy` | ported (added) | `TestParityNoBackupChangesTheFileWithoutACopy` |
| `adds_keeps_and_removes_entries` | ported (already) | `TestEveryAgentIsAddedKeptIdempotentAndRemoved` (the whole-app guide is in SKILL.md, the language files are checked through `skills.Files()`) |
| `reinstall_preserves_custom_options_for_the_same_server` | ported (already) | `TestACustomEntryKeepsItsOtherOptions` |
| `reinstall_keeps_an_inline_codex_entry` | ported (added) | `TestParityReinstallKeepsAnInlineCodexEntry` (read back as TOML); also `TestCodexEditsAnInlineEntryAndKeepsTheRest` |
| `opencode_gets_a_local_server_and_the_skill` | ported (added) | `TestParityOpenCodeGetsALocalServerAndTheSkill` with `TestOpenCodeGetsALocalServerAndKeepsItsShape` |
| `keeps_a_symlinked_settings_file_and_its_permissions` | ported (already) | `TestASymlinkedFileKeepsItsLinkAndPermissions` |
| `finds_agents_and_never_breaks_a_bad_file` | ported (already) | `TestAgentsAreFoundByTheirFolder`, `TestAMalformedConfigIsLeftAloneWithAnError`, `TestADryRunWritesNothing` |
| `a_copy_run_by_npx_is_set_up_to_start_through_npx` | ported (added) | `TestParityACopyRunByNpxIsSetUpToStartThroughNpx` (fixed: see below) |
| `a_setup_that_changed_nothing_says_so_and_does_not_ask_for_a_restart` | ported (added) | `TestParityASetupThatChangedNothingSaysSoAndDoesNotAskForARestart` |
| `removal_reports_say_removed_and_line_up` | ported (added) | `TestParityReportsSaySetUpOrRemovedAndWould`; the alignment: `TestTextAlignsTheFileColumnAndNamesRemovals` |

### src/mcp.rs

Go's server checks every argument with one encoder driven by the tool table (`internal/spec`), so the
reference's per-reader tests (`opt_string`, `opt_u64`, `kind_arg`, ...) become calls through a real
server, and, when the arguments pass, the real command as a child process.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_verdict_that_says_no_is_an_error_result` | ported (added) | `TestParityAVerdictThatSaysNoIsAnErrorResult` (fixed) |
| `initialize_instructions_name_every_language_not_only_ts_js` | ported (added) | `TestParityInitializeInstructionsNameEveryLanguage` (fixed): every language with a harness driver, and `shadow (skip for ...)` for the ones `shadow` refuses |
| `a_string_argument_is_none_when_it_is_absent_or_null` | ported (added) | `TestParityAStringArgumentIsNotGivenWhenAbsentOrNull` |
| `an_optional_path_that_is_not_a_string_is_refused_not_dropped` | ported (added) | `TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns` |
| `a_required_path_that_is_not_a_string_is_named_not_reported_missing` | ported (added) | same test |
| `a_wrong_type_argument_is_classified_as_invalid_arguments_through_handle` | ported (added) | `TestParityABadArgumentIsInvalidArguments` |
| `a_bad_enum_value_lang_or_timeout_is_classified_as_invalid_arguments` | ported (added) | same test (`kind`, `allocator`, `end_state` and `record`'s `profile` are not arguments in Go and are refused as such) |
| `a_list_that_is_not_an_array_of_strings_is_classified_as_invalid_arguments` | ported (added) | `TestParityABadArgumentIsInvalidArguments`, exact message |
| `record_reads_node_args_before_it_runs_the_test_command` | ported (added) | `TestParityRecordReadsNodeArgsBeforeItRunsTheTestCommand` |
| `bridge_and_app_wire_refuse_a_unit_or_name_that_is_not_a_string` | ported (added) | `TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns` (nothing written) |
| `package_refuses_a_string_argument_that_is_not_a_string` | ported (added) | same test (`name`, `version`, `fallback`; Go's `package` has no `original`) |
| `app_replay_and_app_drift_refuse_a_build_or_case_that_is_not_a_string` | ported (added) | same test |
| `a_fuzz_time_too_large_for_a_duration_is_an_error_not_a_panic` | ported (added), PENDING | `TestParityAFuzzTimeTooLargeForADurationIsAnErrorNotAPanic`: an error, no panic; the wording is wrong (below) |
| `go_refuses_zero_rounds_and_rounds_without_agent` | ported (added) | `TestParityGoRefusesZeroRoundsAndRoundsWithoutAgent` |
| `a_negative_fuzz_time_names_the_range_and_the_value` | ported (added) | `TestParityNumericArgumentsRejectWrongTypesNegativesAndOverflow` |
| `end_state_is_one_of_three_names_or_none` | not applicable | Go's `bridge` has no end state; an `end_state` argument is refused in `TestParityABadArgumentIsInvalidArguments` |
| `allocator_defaults_only_when_omitted` | not applicable | no allocator choice: a port uses Go's runtime |
| `bridge_refuses_a_bad_allocator_before_writing_anything` | ported (added) | `TestParityBridgeRefusesABadArgumentBeforeWritingAnything` (Go form: `allocator`, `kind` and a bad `lang` refused, no module written) |
| `kind_profile_and_keep_reject_unknown_or_non_string_values` | ported (added) | `keep`: `TestParityABadArgumentIsInvalidArguments`; Go has one bridge kind and no android profile |
| `bridge_refuses_a_bad_kind_before_writing_anything` | ported (added) | `TestParityBridgeRefusesABadArgumentBeforeWritingAnything` |
| `speaks_mcp` | ported (already) | `TestInitializeAndToolList`, `TestBadArgumentsAreRefusedByName` |
| `initialize_negotiates_protocol_version` | ported (added) | `TestParityInitializeNegotiatesProtocolVersion` |
| `tools_carry_annotations` | ported (added) | `TestParityToolsCarryAnnotations` (fixed) |
| `no_tool_waives_or_attests_and_the_names_are_unknown` | ported (added) | `TestParityNoToolWaivesOrAttestsAndTheNamesAreUnknown` |
| `clear_needs_nothing_blocking_and_no_blocker_line` | ported (added) | `TestParityClearNeedsNothingBlockingAndNoBlockerLine` (`isClear`) |
| `obligations_check_reports_an_open_registry_without_an_error_and_never_clear` | ported (added) | `TestParityObligationsCheckLinesAreTheLiftBlockers`, with `TestObligationsToolsOnARealRepository` |
| `obligations_check_fails_when_the_standing_cannot_be_computed` | ported (added) | `TestParityObligationsCheckFailsWhenTheStandingCannotBeComputed` |
| `obligations_returns_the_ledger_or_the_evidence_and_writes_nothing` | ported (added) | `TestParityObligationsReturnsTheLedgerOrTheEvidenceAndWritesNothing` |
| `obligations_fallbacks_needs_a_journal_and_reads_it` | ported (added) | `TestParityObligationsFallbacksNeedsAJournalAndReadsIt`; no journal, `[]`, `["a",3]`: `TestParityABadArgumentIsInvalidArguments` (fixed) |
| `a_lift_refused_for_the_obligations_is_an_error_with_its_own_code` | ported (added) | `TestParityALiftRefusedForTheObligationsIsAnErrorWithItsOwnCode` (fixed) |
| `a_lift_that_could_not_read_the_obligations_is_obligations_open_too` | ported (added) | `TestParityALiftThatCouldNotReadTheObligationsIsObligationsOpenToo` (fixed) |
| `failures_are_structured` | ported (added) | `TestParityFailuresAreStructured` (fixed), with `TestFailuresAreStructured` |
| `serves_the_skill_over_the_skills_extension` | ported (added) | `TestParityServesTheSkillOverTheSkillsExtension` |
| `skill_digests_are_sha256` | ported (added) | `TestParitySkillDigestsAreSHA256` |
| `serves_prompts` | ported (added) | `TestParityServesPrompts` (fixed: `port_whole_app`) |
| `a_cancelled_call_has_its_child_killed_and_is_waited_for_at_the_end_of_input` | ported (already) | `TestACancelledCallIsKilledAndAnswersNothing` |
| `a_record_waits_for_the_recording_before_it_changes_the_settings` | not applicable | a tool runs the command line as a child, so the wait is `record`'s, not the server's; Go's `record` takes no recording lock (only `fuzz`'s put-back does): listed for internal/harness below |
| `a_cancelled_call_lets_go_of_the_recording_lock` | ported (already) | `TestACancelledCallIsKilledAndAnswersNothing`: the process group is killed, and Go's lock is a `flock` the system releases with the process |
| `a_bad_timeout_effect_response_or_selftest_lang_is_invalid_arguments` | ported (added) | `TestParityABadArgumentIsInvalidArguments`; the `selftest` `["klingon"]` half is PENDING in `TestParityTheCommandsRefuseABadLanguageOrToleranceFirst` |
| `answers_ping_during_a_slow_call_and_honors_cancel` | ported (added) | `TestParityAnswersPingDuringASlowCallAndHonorsCancel` (fixed: a `null` token) |
| `app_record_rejects_non_string_array_effect_response` | ported (added) | `TestParityABadArgumentIsInvalidArguments` |
| `app_record_rejects_non_string_array_args_and_fresh` | ported (added) | same test; `null` is not given: `TestParityAStringArgumentIsNotGivenWhenAbsentOrNull` |
| `record_reads_device_before_it_runs_the_test_command` | not applicable | no android profile, no `device` |
| `a_string_argument_of_the_wrong_type_is_refused_by_go_record_and_diff` | ported (added) | `go`'s `agent` and `function`: `TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns`; `device`, `jni_libs`: no android profile |
| `a_list_argument_that_is_not_an_array_of_strings_is_refused_not_dropped` | ported (added) | `TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns` (nothing written) |
| `app_record_and_app_replay_reject_zero_or_negative_timeout` | ported (added) | `TestParityAppRecordAndAppReplayRejectZeroOrNegativeTimeout` (fixed: "1 second") |
| `numeric_args_reject_wrong_types_negatives_and_overflow` | ported (added) | `TestParityNumericArgumentsRejectWrongTypesNegativesAndOverflow`, `TestParityABadArgumentIsInvalidArguments`; the `record` `float_tolerance: -1` half is PENDING in `TestParityTheCommandsRefuseABadLanguageOrToleranceFirst`; `lang: ["go"]`: Go is the target, not a source |
| `boolean_args_reject_non_boolean_values` | ported (added) | `TestParityABadArgumentIsInvalidArguments` |

### src/mcp_prompts.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `port_unit_adds_the_language_file_it_is_given` | ported (added) | `TestParityPortUnitAddsTheLanguageFileItIsGiven` |
| `list_offers_every_language_file` | ported (added) | `TestParityListOffersEveryLanguageFile` |
| `an_unknown_prompt_is_reported_before_its_arguments` | ported (added) | `TestParityAnUnknownPromptIsReportedBeforeItsArguments` |
| `both_prompts_carry_the_project_rules` | ported (added) | `TestParityBothPromptsCarryTheProjectRules` |
| `strips_lf_front_matter` | ported (added) | `TestParityBodyStripsFrontMatterAndLeavesTheRest` |
| `strips_crlf_front_matter` | ported (added) | same test |
| `leaves_text_without_front_matter_unchanged` | ported (added) | same test |
| `leaves_opening_delimiter_without_closing_delimiter_unchanged` | ported (added) | same test |

### src/spec.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `an_edited_input_folder_named_by_fs_base_needs_a_new_approval` | ported (already) | `TestAnEditedInputFolderNamedByFsBaseNeedsANewApproval` (internal/newapp; `internal/spec` is the tool table, not this workflow) |

### src/package.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_run_that_stops_halfway_leaves_a_folder_the_next_run_takes_over` | ported (already) | `TestWriteTakesOverAHalfWrittenFolder` |
| `relative_paths` | not applicable | a Rust path helper; Go uses `filepath.Rel` |
| `npm_names` | ported (already) | `TestNames` |
| `package_versions` | ported (already) | `TestVersions` |
| `every_platform_has_a_unique_key` | ported (added) | `TestParityEveryPlatformHasAUniqueKey` |
| `stamp_paths_stay_inside` | ported (already) | `TestSafeRelative` |

### src/package/cli.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `reads_the_original_from_run` | not applicable | packaging a CLI front door is not built: `package` covers unit ports only |
| `reads_the_original_from_a_run_list_rustfmt_wrapped` | not applicable | same; and gofmt does not wrap a slice literal |

### tests/spec.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_new_app_is_done_only_when_every_approved_case_passes_unchanged` | ported (already) | `TestANewAppIsDoneOnlyWhenEveryApprovedCasePassesUnchanged` |
| `the_cli_starts_an_app_once_and_check_fails_until_done` | ported (already) | `TestTheCLIStartsAnAppOnceAndCheckFailsUntilDone` (cli) |
| `a_name_cargo_would_refuse_is_refused_before_any_file_is_written` | ported (already) | `TestANameGoWouldRefuseIsRefusedBeforeAnyFileIsWritten` |

### tests/package.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `napi_package_installs_from_tarballs_and_falls_back_to_the_original` | ported (already) | `TestNPMPackageOfTheTypeScriptDemo` (tarballs installed, the Go backend, the original when no library fits, `=new` refuses); a stray file kept and "not empty": `TestWriteTakesOverAHalfWrittenFolder` |
| `package_refuses_a_crate_that_is_still_a_stub` | ported (already) | `TestRefusals` ("is not a port yet", a dry run allowed) |
| `package_dry_run_names_what_it_counts` | ported (added) | `TestParityPackageDryRunNamesWhatItCounts` (cli) |
| `napi_package_without_a_fallback_says_so` | ported (added) | `TestParityAnNPMPackageWithoutAFallbackSaysSo` |
| `python_package_is_a_maturin_project_named_like_the_original` | ported (already) | `TestWheelOfThePythonDemo` (Go form: a wheel built by `build_wheel.py`, not maturin), `TestOriginalVersion`, `TestPythonModuleNames` |
| `wasm_package_needs_a_build` | not applicable | `package` covers the C shared library bridge only; a wasm bridge is refused (`TestRefusals`) |
| `cli_package_runs_the_front_door_and_falls_back_to_the_pinned_original` | not applicable | packaging a CLI front door is not built |
| `cli_package_refuses_a_binary_older_than_the_wired_crates` | not applicable | same |
| `cli_package_refuses_an_original_that_is_not_the_recorded_one` | not applicable | same |
| `cli_package_replays_the_binary_it_ships` | not applicable | same |
| `package_refuses_invalid_version_in_dry_run` | ported (added) | `TestParityPackageRefusesAnInvalidVersionInADryRun` |
| `package_refuses_non_packaged_crate_kinds_with_language_and_dispatcher` | ported (already) | `TestRefusals` (a Ruby port, a wasm bridge) |
| `package_refuses_cli_flags_on_unit_crates` | not applicable | no `--bin` or `--original` |
| `package_refuses_fallback_on_wasm_and_pyo3_crates` | ported (already) | `TestRefusals` ("--fallback for Python") |

### tests/tools.rs (mapped in gate.md 5.4, rechecked)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `every_tool_parameter_has_a_cli_option_and_back` | ported (already) | `TestEveryToolArgumentHasACommandLineOptionAndBack` (gate.md's "M3" row is out of date) |
| `bridge_help_names_the_bindings_and_accepts_a_source_file` | ported, PENDING | mapped in gate.md 5.4: `TestParityCLIBridgeHelpNamesTheBindingsAndAcceptsASourceFile` |
| `docs_tools_md_matches_the_tool_list` | ported (already) | `TestDocsToolsMdMatchesTheToolTable` (gate.md's row is out of date) |
| `app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools` | ported (added), PENDING | `TestParityAppRecordAndFrontDoorHelpNameServersAndLibraries` |
| `replay_timeout_says_its_default_is_the_one_record_saved` | ported (added) | `TestParityReplayTimeoutSaysItsDefaultIsTheOneRecordSaved` |

### tests/skill.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `contributing_lists_every_integration_test_suite` | not applicable | Go has no `tests/` folder: tests sit beside their package |
| `skill_front_matter_names_the_folder_and_describes_when_to_use_it` | ported (already) | `TestTheSkillFrontMatterNamesTheFolderAndSaysWhenToUseIt` |
| `every_command_the_skill_names_exists` | ported (already) | `TestEveryCommandAndOptionTheSkillNamesExists` |
| `links_between_skill_files_resolve` | ported (already) | `TestLinksBetweenSkillFilesResolve` |
| `the_skill_names_every_tool_the_mcp_server_lists` | ported (already) | `TestTheSkillNamesEveryToolTheServerOffers`, `TestMCPServesTheTableThroughTheRealCommand` |
| `the_languages_shadow_refuses_are_named_where_the_docs_tell_you_to_run_it` | ported (added) | `TestParityTheLanguagesShadowRefusesAreNamedInStepFour` (fixed SKILL.md) |
| `the_skill_names_every_language_profile_refuses` | ported (added) | `TestParityTheSkillNamesEveryLanguageProfileRefuses` (fixed SKILL.md; runs the real refusal) |
| `the_docs_name_every_language_bridge_refuses_batches_for` | ported (added) | `TestParityTheSkillNamesTheLanguageBridgeRefusesBatchesFor` (fixed SKILL.md) |

### tests/plugin.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_plugin_ships_the_same_skill_and_mcp_server` | ported (already) | `TestThePluginShipsTheSameSkillAndMCPServer` (go-anything has no `directory/` copy) |
| `every_command_and_option_the_skill_cites_exists_as_a_whole_word_in_the_binarys_help` | ported (already) | `TestEveryCommandAndOptionTheSkillNamesExists`: cobra's `Lookup` by exact name, which is the whole-word check |
| `an_option_renamed_to_a_longer_one_is_not_found_by_the_whole_word_check` | ported (already) | same: `Lookup("repo")` does not find `--repository` or `--no-repo` |
| `the_skill_names_the_registry_commands_files_variable_and_tools_of_the_binary` | ported (added) | `TestParityTheSkillNamesTheRegistryCommandsFilesVariableAndTools` (fixed SKILL.md) |
| `each_of_the_four_rules_is_pinned_on_the_sentence_that_forbids` | ported (added) | `TestParityEachOfTheFourRulesIsPinnedOnTheSentenceThatForbids` (fixed SKILL.md) |
| `the_skill_description_names_every_language_the_crate_does` | ported (added) | `TestParityTheSkillDescriptionNamesEveryLanguageTheBinaryRecords` (fixed SKILL.md; the languages are those with a harness driver) |
| `the_plugin_version_is_the_crate_version` | ported (already) | `TestThePluginVersionIsTheToolVersion` |

### tests/cli_help.rs (mapped in gate.md 5.4)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `website_cli_help_matches_the_binary` | not applicable | mapped in gate.md 5.4: no website; the walk is `TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands` |

### Differences found and fixed

| File | What | Reference |
| --- | --- | --- |
| `internal/setup/setup.go`, `internal/cli/cmd_agents.go` | a binary in npm's `_npx` cache is set up as `npx -y go-anything@<version> mcp` (`cmd /c npx ...` on Windows); `Options.Version` | setup.rs:200-224 |
| `internal/mcp/tools.go` | the verdict also covers failing diff batches, `app_replay` failures, a refused `app_lift`, `app_drift`, and `go`'s stages, with `pending` for `waiting_for_port` | mcp.rs:270-323 |
| `internal/mcp/server.go` | `initialize` instructions name every language with a driver and the ones to skip `shadow` for | mcp.rs (`initialize`) |
| `internal/mcp/server.go` | a `null` progress token is no token | mcp.rs:326-329 |
| `internal/mcp/failure.go`, `internal/mcp/tools.go` | `obligations_open` (a refused `app_lift` with a registry sentence becomes an error listing every blocker), and `no_recording` for `app record` with its next step | mcp.rs:480-510, 1235-1250 |
| `internal/mcp/tools.go`, `internal/spec/spec.go` | `timeout` must be "an integer of at least 1 second" (`Param.Unit`); an empty required list is "must be a non-empty array of strings" (classified `invalid_arguments`) | mcp.rs tests 46, 29 |
| `internal/spec/spec.go` | `profile` is not read-only; `go` is destructive (it runs `enable`); docs/tools.md regenerated | mcp.rs `tools_carry_annotations` |
| `internal/mcp/prompts.go` | the `port_whole_app` prompt | mcp_prompts.rs |
| `internal/mcp/obligations.go` | `isClear`, the one place that decides `clear` | mcp.rs:1255 |
| `skills/go-anything/SKILL.md` (and `plugin/` copy) | the description names every recorded language; step 4 names the languages with no shadow module; the profile paragraph names the refused languages; a batch bullet replaces "batches are not built yet"; "Rules for a whole app" with the `[[bind]]` keys | tests/plugin.rs, tests/skill.rs |

### PENDING, by owner

| Owner | Go test | Difference |
| --- | --- | --- |
| internal/cli `cmd_fuzz.go` | `TestParityAFuzzTimeTooLargeForADurationIsAnErrorNotAPanic` | `--time=1e+30` is refused as "must be 0 or more seconds", the reference says it is too large |
| internal/cli `selftest` | `TestParityTheCommandsRefuseABadLanguageOrToleranceFirst` | an unknown `--lang` is "nothing ran: no built-in original for klingon yet" (code `failed`), not an argument refusal |
| internal/cli `record` | same test | a negative `--float-tolerance` is reported after the manifest is read, the reference refuses it first |
| internal/cli `cmd_app.go`, internal/frontdoor | `TestParityAppRecordAndFrontDoorHelpNameServersAndLibraries` | `app record`'s help does not say "CLI or server" nor where HTTP cases go; `front-door` covers no library (`--library` not built) |
| internal/harness (no test) | none | `record` takes no recording lock, so `a_record_waits_for_the_recording_before_it_changes_the_settings` has nothing to wait on |
| gate.md 5.4 owner | `TestParityCLIBridgeHelpNamesTheBindingsAndAcceptsASourceFile` | unchanged, as gate.md says |

# Parity with rust-anything: whole-app migration (the app area)

The reference is rust-anything 5.1.1: `src/app.rs`, `app_shadow.rs`, `http.rs`, `mime.rs`,
`path_params.rs`, `effects.rs`, `front_door.rs`, `front_door_http.rs`, `front_door_journal.rs.in`,
`wire.rs`, `lift.rs`, `drift.rs`, and every file in `tests/` whose subject is one of them
(`app.rs`, `app_fresh.rs`, `app_stale.rs`, `http.rs`, `mime.rs`, `effects.rs`,
`unobserved_effects.rs`, `obligations_fallbacks_door.rs`, and the `app` tests of `float_files.rs`,
`sandbox.rs`, `tools.rs`, `analyze.rs`). The Go packages: `internal/app`, `internal/apphttp`,
`internal/appshadow`, `internal/effects`, `internal/frontdoor`, `internal/lift`, `internal/drift`,
and the `app` command files of `internal/cli`. The shape is [gate.md](gate.md)'s section 5.

Status values: **ported** (an existing Go test covers it; named), **ported, added** (a test added
in this pass, named `TestParity...` in a `parity_<slice>_*_test.go` file), **PENDING** (added in
full; it ends in `t.Skip("PENDING (<owner>): ...")` because go-anything differs, named in the row
and in section 4), **not applicable** (with the reason). The pass was done in six slices; each
section below is one slice, with its counts, its fixes and its PENDING tests.

Not here: `src/error_paths.rs` is in [gate.md](gate.md) 5.1 (all of its tests, including those
that serve apps). `tests/end_state.rs` has no app half: both its tests are about
`bridge --end-state`, which go-anything does not have (bridge area; nothing in the reference's app
code reads the end state).

## 1. `app shadow`, built in this pass

`app shadow` did not exist in go-anything; it is now a 1:1 port of rust-anything's
`src/app_shadow.rs` and its `AppCmd::Shadow` wiring in `src/main.rs`.

- `internal/appshadow/shadow.go`: `Shadow(Options) (*Outcome, error)`: proxy on
  127.0.0.1, original started from the saved command (or `--upstream`), build started on a free
  port with both sinks on and no `--db-reset`/`--db-dump` (`sinksFor`), the `--fresh` paths
  copied into a scratch folder that is removed when the shadow ends. The original answers each
  request; the build then gets the same one; status, headers (noisy ones for presence only) and
  body are compared as shapes with the saved normalizers (`compare`, `shape`). A request the
  original did not answer gets a 502 and an `original (no response)` mismatch. Mismatches go to
  `go/app-cases/shadow/mismatches.jsonl` named `METHOD <fnv-1a hash of the path>`; with `--keep`
  the request goes to `go/app-cases/shadow/inputs.jsonl` without host, auth, cookie, token,
  secret, key, session, csrf or password headers.
- `internal/appshadow/http.go`: `exchange` (send a request keeping the client's Host and return
  the parsed answer plus its raw bytes) and `readRequest` (one client request; Content-Length,
  chunked, `Expect: 100-continue`), the Go counterparts of `http::exchange`/`http::read_request`.
- `internal/cli/cmd_appshadow.go`: registers `app shadow` under `app`, as cmd_drift.go does.
  Flags: `--build` (required), `--listen PORT`, `--upstream HOST:PORT`, `--requests N`,
  `--timeout`, `--keep`, `--json`; positional `[repo]` (default `.`). Output as main.rs:
  `Shadowing on http://ADDR: ...`, `- <case>: <places>` per mismatch, `M/N responses matched (...)`,
  the group lines, `Log: ...`, `Kept: ... (`go-anything app record --inputs ...` makes them
  cases)`; exits 1 when any request mismatched.
- Additive exports: `internal/apphttp/shadow_export.go` (`LoadConfig`, `Config.Ready`,
  `IsSkippedHeader`, `NoisyHeaders`, `Req.BodyBytes`, `ReqBody`, `Launch`, `Start`, `Running`
  with `Addr`/`Stop`/`DrainEffects`) and `internal/app/shadow_export.go` (`ReplayGroups`, the
  existing `groupsOf`).

Differences from the reference:
- Ctrl-C (SIGINT) closes the proxy and the command stops both servers and prints the report.
  Without this the servers would be left running, because they run in their own process groups.
  The reference has no signal handler here; the other long-running go-anything commands use
  `signal.NotifyContext`.
- `sweep_temp_dirs` has no Go counterpart in `internal/app`, so it is a private helper in
  appshadow (same rule: remove `go-anything-app-shadow-<pid>-*` folders whose pid is gone, using
  `ps -p`; skipped on Windows).
- A failed command exits through `Verdict` and prints `go-anything: N mismatches across M compared responses` on
  stderr, as `app replay` does in Go. The reference returns exit code 1 without that line.

## 2. A port module older than the current `bridge`

When a port module's generated files (`main.go`, `wire.go`, `goany/*.go`) are older than the
current `bridge` (bridged before the binary wire, say), go-anything's `gate` reads the old
`main.go` as the port's own code: `unsafe` and `size` name it, and the `generated` check says the
files "were changed" with the fix `bridge --force`. rust-anything knows the bindings `bridge`
writes by where they are (`is_generated`, `src/gate.rs:296-302`), never by their contents, so stale
bindings are never the port's code; it has no "run refresh" hint either (a stale binding that no
longer compiles fails `build`). The difference is in `internal/gate` (`portsrc.go`, `loadGoFiles`),
not in an app package: `TestParityAppAStaleGeneratedMainIsNotThePortsOwnCode`
(`internal/gate/parity_app_stalegen_test.go`) reproduced it and skipped as PENDING (gate) until the pass of 2026-12-04, which made the fix
that matches the reference (DECISIONS 16): mark generated files by path (the keys of
`codegen.GeneratedGoFiles`); when their contents differ from what this `bridge` writes, say once
"`go-anything refresh <module>` writes them again" instead of reading them as port code.

## 3. Test parity

### 3.1 src/app.rs (slice `app-unit`, `internal/app`)

#### src/app.rs

Unit tests (`#[cfg(test)] mod tests`, 52 `#[test]`s). Go package: `internal/app` (internal tests).
"T" = `internal/app/parity_appunit_text_test.go`, "R" = `internal/app/parity_appunit_run_test.go` (unix), "A" = `internal/app/app_test.go`.

| Reference test | Status | Go test or reason |
|---|---|---|
| recording_lock_repairs_missing_ignore_rules_on_retry | ported, added | TestParityRecordingLockRepairsMissingIgnoreRulesOnRetry (T) |
| recording_lock_leaves_a_symlinked_ignore_file_alone | ported, added | TestParityRecordingLockLeavesASymlinkedIgnoreFileAlone (T) |
| a_snapshot_that_cannot_be_put_in_place_keeps_the_last_one | ported, added | TestParityASnapshotThatCannotBePutInPlaceKeepsTheLastOne (T) |
| a_byte_order_mark_at_the_start_of_an_inputs_file_is_skipped | ported | TestAByteOrderMarkAtTheStartOfAnInputsFileIsSkipped (A) |
| removed_paths_are_written_with_forward_slashes | ported | TestRemovedPathsAreWrittenWithForwardSlashes (A) |
| shell_quote_leaves_plain_words_and_quotes_the_rest | ported, added | TestParityShellQuoteLeavesPlainWordsAndQuotesTheRest (T); the older TestShellQuoteLeavesPlainWordsAndQuotesTheRest (A) covers part |
| the_case_folder_is_redacted_where_a_program_escapes_its_backslashes | ported, added | TestParityTheCaseFolderIsRedactedWhereAProgramEscapesItsBackslashes (T) |
| a_case_folder_with_a_backslash_is_redacted_plain_and_doubled | ported, added | TestParityACaseFolderWithABackslashIsRedactedPlainAndDoubled (T) |
| given_names_keep_their_tail | ported, added | TestParityGivenNamesKeepTheirTail (T) |
| a_path_in_a_hint_survives_being_pasted | ported, added | quoting half: TestMiscCLIWordQuotesForEachShell (internal/cli/cmd_misc_test.go); split half: TestParityAPathInAHintSurvivesBeingPasted (T) |
| reports_do_not_carry_sandbox_paths | ported, added | TestParityReportsDoNotCarrySandboxPaths (T) |
| unordered_lines_pair_up_by_value_within_the_tolerance | ported, added | TestParityUnorderedLinesPairUpByValueWithinTheTolerance (T) |
| unordered_lines_pair_up_around_a_wildcard | ported, added | TestParityUnorderedLinesPairUpAroundAWildcard (T) |
| unordered_lines_keep_a_plain_permutation_matching | ported, added | TestParityUnorderedLinesKeepAPlainPermutationMatching (T) |
| unordered_lines_without_a_tolerance_still_compare_as_text | ported, added | TestParityUnorderedLinesWithoutAToleranceStillCompareAsText (T) |
| a_cancelled_call_stops_its_cases_on_every_worker | ported, added | TestParityACancelledCallStopsItsCasesOnEveryWorker (R): the cases' descendants outlive a cancelled MCP call (internal/mcp) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| a_cancelled_call_does_not_wait_for_a_detached_child_holding_stdout | ported, added | TestParityACancelledCallDoesNotWaitForADetachedChildHoldingStdout (R) |
| replay_deadline_covers_descendants_that_keep_pipes_open | ported, added | TestParityReplayDeadlineCoversDescendantsThatKeepPipesOpen (R) |
| a_descendant_closing_stdout_after_the_child_is_captured | ported, added | TestParityADescendantClosingStdoutAfterTheChildIsCaptured (R) |
| replay_deadline_covers_a_daemon_that_left_the_process_group | ported, added | TestParityReplayDeadlineCoversADaemonThatLeftTheProcessGroup (R) |
| temp_folders_of_runs_that_are_gone_are_swept | ported, added | TestParityTempFoldersOfRunsThatAreGoneAreSwept (R) |
| matching_follows_trycmd | ported | TestMatchingFollowsTrycmd (A) |
| text_the_original_printed_is_not_a_wildcard | ported | TestTextTheOriginalPrintedIsNotAWildcard (A) |
| a_line_with_another_number_of_tokens_keeps_what_it_shares | ported | TestALineWithAnotherNumberOfTokensKeepsWhatItShares (A) |
| numbers_match_within_the_tolerance | ported | TestNumbersMatchWithinTheTolerance (A) |
| binary_capture_replays_its_text_companion_byte_for_byte | ported, added | TestParityBinaryCaptureReplaysItsTextCompanionByteForByte (R) |
| noise_is_classified | ported | TestNoiseIsClassified (A) |
| unordered_output_matches_in_any_order_but_not_other_lines | ported | TestUnorderedOutputMatchesInAnyOrderButNotOtherLines (A) |
| the_wildcard_definition_agrees_with_what_compare_does | ported | TestTheWildcardDefinitionAgreesWithWhatCompareDoes (A); `reads_line_wildcards` is in internal/obligations/standing (wildcard.go) |
| timestamps_cover_javascript_date_strings | ported | TestTimestampsCoverJavaScriptDateStrings (A) |
| noise_becomes_wildcards | ported | TestNoiseBecomesWildcards (A) |
| normalizers_by_name | ported | TestNormalizersByName (A); its `cases_with_normalized_file_names` half does not apply: go-anything generates no trycmd test, so there is no skip list for it |
| record_refuses_a_normalizer_that_would_match_everywhere | ported | TestRecordRefusesANormalizerThatWouldMatchEverywhere (A) |
| a_normalizer_across_lines_leaves_its_cases_to_replay | ported | TestANormalizerAcrossLines (A), `spans_lines`; its `cases_normalized_across_lines` half does not apply (no trycmd test, as above) |
| a_match_that_holds_a_line_break_is_tracked_per_output | ported, added | TestParityAMatchThatHoldsALineBreakIsTrackedPerOutput (T) |
| a_written_file_that_is_binary_in_one_run_is_not_tracked_across_lines | ported, added | TestParityAWrittenFileThatIsBinaryInOneRunIsNotTrackedAcrossLines (T) |
| a_partial_recording_keeps_the_list_of_the_cases_it_kept | ported, added | TestParityAPartialRecordingKeepsTheListOfTheCasesItKept (T) |
| examples_become_cases | ported | TestExamplesBecomeCases (A) |
| examples_continued_with_a_backslash_are_joined | ported | TestExamplesContinuedWithABackslashAreJoined (A) |
| traps_keep_the_shape_of_the_case | ported | TestTrapsKeepTheShapeOfTheCase (A) |
| traps_spread_round_robin_deduplicate_before_truncating_and_count_dropped | ported | TestTrapsSpreadRoundRobinDeduplicateBeforeTruncatingAndCountDropped (A) |
| recording_keeps_all_cases_when_a_generated_name_is_already_used | ported, added | TestParityRecordingKeepsAllCasesWhenAGeneratedNameIsAlreadyUsed (R) |
| a_new_run_command_renames_an_inferred_name_but_keeps_a_given_one | ported, added | TestParityANewRunCommandRenamesAnInferredNameButKeepsAGivenOne (R) |
| names_come_from_the_run_command_and_manifests | ported, added | TestParityNamesComeFromTheRunCommandAndManifestsJava (T); the older TestNamesComeFromTheRunCommandAndManifests (A) covers other manifests |
| python_program_names_are_case_insensitive | not applicable | Windows only: the reference sets PYTHONIOENCODING for a `python.exe` program name under `#[cfg(windows)]`; go-anything's `app record` sets no Windows Python encoding, and its tests do not run on Windows |
| shell_words | ported | TestShellWords (A); its three `#[cfg(windows)]` asserts are Windows-only |
| record_and_replay_reject_zero_timeout_and_leave_cases_untouched | ported, added | TestParityRecordAndReplayRejectZeroTimeoutAndLeaveCasesUntouched (T); the older TestZeroTimeoutIsRefusedBeforeAnythingRuns (A) covers part |
| float_width_knows_f32le_and_f64le | ported, added | TestParityFloatWidthKnowsF32leAndF64le (T) |
| compare_floats_matches_equal_values_and_nan | ported, added | TestParityCompareFloatsMatchesEqualValuesAndNaN (T) |
| compare_floats_names_the_first_difference_unless_the_tolerance_covers_it | ported, added | TestParityCompareFloatsNamesTheFirstDifferenceUnlessTheToleranceCoversIt (T) |
| compare_floats_reads_f32le | ported, added | TestParityCompareFloatsReadsF32le (T) |
| compare_floats_reports_a_length_mismatch | ported, added | TestParityCompareFloatsReportsALengthMismatch (T) |

##### Counts (app-unit)

| Ported already | Added (pass) | Added (PENDING) | Not applicable | Missing |
|---|---|---|---|---|
| 19 | 32 | 0 | 1 | 0 |

No `src/app.rs` unit test is about HTTP servers, so none belongs to internal/apphttp.

##### Fixes

- `internal/app/record.go`, `takeRecordLock` (and new `ignoreRecordFiles`, `recordIgnoreRules`, `ignoreSeq`): the ignore file in `go/.app-record/` now lists the staged-repair pattern `/.gitignore.go-anything.[0-9]*.[0-9]*.tmp` too, missing rules are appended (CRLF lines and a missing final newline handled) after the lock is taken, the repair is staged beside the file and renamed in, and an ignore file that is not a regular file (a symlink) is refused untouched. The folder itself must be a real directory. Before, it wrote two rules only when the file was missing and never repaired. Found by TestParityRecordingLockRepairsMissingIgnoreRulesOnRetry and TestParityRecordingLockLeavesASymlinkedIgnoreFileAlone.
- `internal/app/normalize.go`, `compareFloats` (and new `lowerExp`): `max abs diff` / `max rel diff` are written as Rust's `{:e}` (`5e-1`), not Go's `%e` (`5.000000e-01`). Found by TestParityCompareFloatsNamesTheFirstDifferenceUnlessTheToleranceCoversIt.
- `internal/app/sweep.go` (new): `SweepTempDirs(tag)`, rust-anything's `sweep_temp_dirs`. Found by TestParityTempFoldersOfRunsThatAreGoneAreSwept. Note for the integrator: `internal/appshadow/shadow.go` (another slice, new) has its own unexported `sweepTempDirs`; one of the two can go.

##### PENDING

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

- TestParityACancelledCallStopsItsCasesOnEveryWorker (`internal/app/parity_appunit_run_test.go`), owner internal/mcp (with internal/app): an MCP call runs `go-anything` in its own process group and a cancellation SIGKILLs that group (`internal/mcp/proc_unix.go`, `prepare`), but `runCase` starts each case in a process group of its own (`ownGroup`, Setpgid), so the case and its descendants are not in the killed group and keep running (seen here: `sleep 30` still alive 3 s after the cancellation). The reference cancels in-process and kills each case's group. The test emulates the MCP side by running the test binary as the child in its own group and killing it; it skips only while a descendant survives.

### 3.2 app-e2e: whole-app tests end to end (tests/app.rs, app_fresh.rs, app_stale.rs, and the `app` tests of float_files.rs, sandbox.rs, tools.rs, analyze.rs)

New Go tests (all named `TestParityAppE2E...`, helpers prefixed `pae`):
`internal/app/parity_appe2e_langs_test.go`, `internal/app/parity_appe2e_record_test.go`,
`internal/apphttp/parity_appe2e_partial_test.go`, `internal/cli/parity_appe2e_lift_test.go`,
`internal/cli/parity_appe2e_cmd_test.go`. New fixtures: `testdata/fixtures/app/{c,go,java,csharp,ruby,php}`
(rust-anything's `tests/fixtures/cli/<lang>`, the README's command renamed to go-anything).
Java tests skip on a machine whose `javac` is macOS's stub (this one); every other language ran.

#### tests/app.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `ts_cli_records_and_replays` | ported | `TestTSCLIRecordsAndReplays` (internal/app/e2e_test.go); its `front_door_then_wire` half, added: `TestParityAppE2EFrontDoorThenWire/ts` (internal/cli/parity_appe2e_lift_test.go) |
| `python_cli_records_and_replays` | ported | `TestPythonCLIRecordsAndReplays` (internal/app/e2e_test.go); front door half added: `TestParityAppE2EFrontDoorThenWire/python` |
| `c_cli_records_and_replays` | ported, added | `TestParityAppE2ECCLIRecordsAndReplays` (internal/app/parity_appe2e_langs_test.go) + `TestParityAppE2EFrontDoorThenWire/c` |
| `go_cli_records_and_replays` | ported, added | `TestParityAppE2EGoCLIRecordsAndReplays` + `TestParityAppE2EFrontDoorThenWire/go` |
| `ruby_cli_records_and_replays` | ported, added | `TestParityAppE2ERubyCLIRecordsAndReplays` + `TestParityAppE2EFrontDoorThenWire/ruby` |
| `php_cli_records_and_replays` | ported, added | `TestParityAppE2EPHPCLIRecordsAndReplays` + `TestParityAppE2EFrontDoorThenWire/php` |
| `java_cli_records_and_replays` | ported, added | `TestParityAppE2EJavaCLIRecordsAndReplays` + `TestParityAppE2EFrontDoorThenWire/java` (skip here: no JDK, `javac` is the macOS stub; not run in this session) |
| `csharp_cli_records_and_replays` | ported, added | `TestParityAppE2ECSharpCLIRecordsAndReplays` + `TestParityAppE2EFrontDoorThenWire/csharp` |
| `the_command_exits_non_zero_on_a_mismatch` | ported | `TestAppReplayExitsOneOnAMismatch` (internal/cli/cmd_app_test.go) |
| `ts_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/ts` (passes since the lift fix below) |
| `python_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/python` (passes since the lift fix below) |
| `c_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/c` (passes since the lift fix below) |
| `go_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/go` (passes since the lift fix below) |
| `php_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/php` (passes since the lift fix below) |
| `ruby_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/ruby` (passes since the lift fix below) |
| `java_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/java` (passes since the lift fix below; skips here, no JDK) |
| `csharp_cli_lifts_to_pure_rust` | ported, added | `TestParityAppE2ECLILiftsToPureGo/csharp` (passes since the lift fix below) |
| `lift_refuses_a_front_door_that_shells_out_to_the_original` | ported, added | `TestParityAppE2ELiftRefusesAFrontDoorThatShellsOutToTheOriginal` (passes since the lift fix below) |
| `lift_replays_with_the_original_hidden` | ported, added | `TestParityAppE2ELiftReplaysWithTheOriginalHidden` (passes since the lift fix below) |
| `lift_strips_bridge_bindings_in_every_language` | ported, added | `TestParityAppE2ELiftStripsBridgeBindingsInEveryLanguage` (internal/cli/parity_appe2e_cmd_test.go): ts, python, c, ruby bridged, stripped, no binding or cgo left, `go vet` with CGO_ENABLED=0 passes. The reference's `go` and `java` units have no go-anything bridge (Go is the target; Java is M5) |
| `replay_fails_on_every_planted_difference` | ported | `TestReplayFailsOnEveryPlantedDifference` (internal/app/e2e_test.go) |
| `app_record_refuses_to_write_a_secret_from_the_environment` | ported | `TestRecordRefusesToWriteASecretFromTheEnvironment` (internal/app/e2e_test.go) |
| `app_record_prints_one_case_in_the_singular` | ported | `TestAppRecordPrintsOneCaseInTheSingularAndTheNoArgumentsRun` (internal/cli/cmd_app_test.go) |
| `app_record_without_examples_names_the_no_arguments_run` | ported | `TestAppRecordPrintsOneCaseInTheSingularAndTheNoArgumentsRun` (text and `--json`); `TestRecordWithoutExamplesNamesTheNoArgumentsRunAndATimeoutWritesNoCase` (no-args.toml) |
| `app_record_without_examples_and_a_timeout_fails_and_writes_no_case` | ported | `TestRecordWithoutExamplesNamesTheNoArgumentsRunAndATimeoutWritesNoCase` (internal/app/e2e_test.go) |
| `app_replay_counts_a_case_with_two_differences_once` | ported | `TestReplayCountsACaseWithTwoDifferencesOnce` (internal/app) and its printed form in `TestAppRecordPrintsOneCaseInTheSingularAndTheNoArgumentsRun` |
| `a_written_file_named_by_a_normalized_value_replays` | ported | `TestAWrittenFileNamedByANormalizedValueReplays` (internal/app/e2e_test.go) |
| `a_library_front_door_names_the_folder_when_no_exports_are_read` | ported, added | `TestParityAppE2EALibraryFrontDoorNamesTheFolderWhenNoExportsAreRead`: go-anything says `no recorded cases in <dir>: run go-anything app record first`, without `as a library`, the command with the folder's path, or `check that this folder is its root`. Owner: frontdoor Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `a_library_front_door_prints_one_export_in_the_singular` | ported, added | `TestParityAppE2EALibraryFrontDoorPrintsOneExportInTheSingular`: library front doors are not built (`--library` says so). Owner: frontdoor Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `app_record_and_replay_cli_reject_zero_timeout_without_touching_cases` | ported | `TestAppRecordAndReplayRefuseBadSettingsWithoutTouchingTheCases` (internal/cli/cmd_app_test.go) |
| `app_replay_with_a_port_on_a_cli_recording_fails_before_running` | ported | `TestAppRecordAndReplayRefuseBadSettingsWithoutTouchingTheCases` |
| `drift_finds_upstream_changes_and_new_examples` | ported | `TestCLIDriftFindsAChangedCommandAndANewExample` (internal/drift/drift_test.go) and `TestAppDriftPrintsAndExits` (internal/cli/cmd_drift_test.go), on the drift fixture instead of tcli |
| `drift_prints_singular_case_for_one_case_recording` | ported | `TestAppDriftPrintsOneCaseInTheSingularAndFailsWithoutARecording` (internal/cli/cmd_drift_test.go) |
| `record_names_input_lines_that_repeat_an_earlier_case` | ported | `TestRecordNamesInputLinesThatRepeatAnEarlierCase` (internal/app/e2e_test.go) |
| `record_warns_when_every_case_fails_the_same_way` | ported | `TestRecordWarnsWhenEveryCaseFailsTheSameWay` (internal/app/e2e_test.go) |
| `app_record_takes_a_float_tolerance_above_one_in_a_million_only_when_asked` | ported, added | `TestParityAppE2EAppRecordTakesAFloatToleranceAboveOneInAMillionOnlyWhenAsked` (command line and the `app_record` MCP tool against a built binary; refused saves nothing, allowed and 1e-9 are saved) |
| `a_line_spanning_normalizer_skips_only_the_cases_it_folded_across_lines` | ported, added | `TestParityAppE2EALineSpanningNormalizerSkipsOnlyTheCasesItFoldedAcrossLines` (internal/app/parity_appe2e_record_test.go): the three outputs and `across_lines`. The lifted app's hand-edited `tests/app_cases.rs` and the `trycmd_test` note have no counterpart: go-anything's lifted app has no generated test of the cases |

#### tests/app_fresh.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `cli_cases_start_from_the_fresh_snapshot` | ported | `TestCLICasesStartFromTheFreshSnapshot` (internal/app/e2e_test.go) |
| `a_failed_record_keeps_the_last_snapshot` | ported | `TestCLICasesStartFromTheFreshSnapshot` ("A failed record keeps the last snapshot") |
| `replay_needs_the_snapshot` | ported | `TestCLICasesStartFromTheFreshSnapshot` ("Replay needs the snapshot") |
| `a_front_door_in_a_symlinked_rust_dir_finds_the_original` | ported, added | `TestParityAppE2EAFrontDoorInASymlinkedGoDirFindsTheOriginal` (internal/cli): passes since the reserved-module-name fix below |
| `a_case_that_reads_the_folder_keeps_the_snapshot_when_the_list_is_cleared` | ported | `TestACaseThatReadsTheFolderKeepsTheSnapshotWhenTheListIsCleared` (internal/app/stale_fresh_test.go) |
| `concurrent_fresh_records_of_one_repo_succeed_and_leave_no_pending_folder` | ported, added | `TestConcurrentFreshRecordsOfOneRepoSucceedAndLeaveNoPendingFolder` (internal/app, in one process) and `TestParityAppE2EConcurrentFreshRecordsOfOneRepoTakeTurns` (internal/cli: two processes with their own TMPDIR, runs take turns, nothing built, the half-written lock .gitignore completed with the user's bytes kept, git sees only the cases and the user's file, nothing staged left) |

#### tests/app_stale.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_cli_case_dropped_from_the_inputs_is_removed_on_rerecord` | ported | `TestACLICaseDroppedFromTheInputsIsRemovedOnRerecord` (internal/app/e2e_test.go) |
| `a_kept_case_based_on_the_case_folder_does_not_keep_a_removed_case` | ported | `TestAKeptCaseBasedOnTheCaseFolderDoesNotKeepARemovedCase` (internal/app/stale_fresh_test.go) |
| `an_http_case_dropped_from_the_inputs_is_removed_on_rerecord` | ported | `TestAnHTTPCaseDroppedFromTheInputsIsRemovedOnRerecord` (internal/apphttp/stale_test.go) |
| `a_hand_written_case_named_like_an_input_that_times_out_is_kept` | ported | `TestAHandWrittenCaseNamedLikeAnInputThatTimesOutIsKept` (internal/app/e2e_test.go) |
| `files_a_kept_case_reads_stay_when_the_case_that_wrote_them_goes` | ported | `TestFilesAKeptCaseReadsStayWhenTheCaseThatWroteThemGoes` (internal/app/e2e_test.go) |
| `names_a_cli_recording_wrote_are_not_removed_from_http_cases` | ported | `TestNamesACLIRecordingWroteAreNotRemovedFromHTTPCases` (internal/apphttp/stale_test.go) |
| `a_recorded_case_whose_input_times_out_now_fails_the_recording_and_stays` | ported | `TestARecordedCaseWhoseInputTimesOutNowFailsTheRecordingAndStays` (internal/app/e2e_test.go) |
| `recorded_cases` | not applicable | not a test: a function inside the trycmd test text the reference writes into a lifted Rust app |
| `a_partial_recording_cannot_turn_a_manual_skip_into_a_generated_skip` | ported, added | `TestParityAppE2EAPartialRecordingKeepsTheUnorderedSettingOfAKeptCase` (internal/app): the setting the skip comes from is kept; the lifted app's test file has no go-anything counterpart |
| `a_partial_recording_cannot_leave_the_trycmd_binary_under_its_old_name` | ported, added | `TestParityAppE2EAPartialRecordingSavesTheNewName` (internal/app): the partial recording saves the new name (the binary name in a lifted test file: no counterpart) |
| `a_partial_cli_record_keeps_retained_order_metadata_and_reports_test_guidance` | ported, added | `TestParityAppE2EAPartialCLIRecordKeepsTheOrderSettingsOfTheCasesItKept` (internal/app); the guidance half (`required trycmd skips`) has no counterpart |
| `a_partial_http_record_keeps_retained_order_metadata_and_reports_test_guidance` | ported, added | `TestParityAppE2EAPartialHTTPRecordKeepsTheOrderSettingsOfTheCasesItKept` (internal/apphttp/parity_appe2e_partial_test.go), including the CLI-settings-then-HTTP half; guidance half as above |
| `a_folder_inside_a_removed_case_s_files_that_a_kept_case_reads_stays` | ported | `TestAFolderInsideARemovedCasesFilesThatAKeptCaseReadsStays` (internal/app/stale_fresh_test.go) |
| `a_base_spelled_through_the_parent_folder_is_resolved` | ported | `TestABaseSpelledThroughTheParentFolderIsResolved` (internal/app/stale_fresh_test.go) |
| `a_removed_case_s_folder_that_a_kept_base_passes_through_stays` | ported | `TestAKeptBaseThatPassesThroughARemovedCasesFolderStillReplays` (internal/app/stale_fresh_test.go): Go resolves `fs.base` lexically in record and replay alike, so `two.in/../shared` never needs `two.in`; what is checked is that the kept case replays (the reference also requires `two.in` to stay) |

#### tests/float_files.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `float_files_match_within_the_tolerance_and_report_real_differences` | ported | `TestFloatFilesMatchWithinTheToleranceAndReportRealDifferences` (internal/app/e2e_test.go, through the API; the flags through the command line in `TestParityAppE2EAppRecordTakesAFloatTolerance...`) |
| `negative_float_tolerance_after_a_space_gets_the_range_message` | ported | its `app record --float-tolerance -0.5` line: `TestAppRecordAndReplayRefuseBadSettingsWithoutTouchingTheCases` (internal/cli); its `diff`/`record` lines belong to the unit commands' slice |

#### tests/sandbox.rs, tests/tools.rs, tests/analyze.rs (the `app` and whole-app tests)

Not this area: sandbox.rs `a_sandboxed_unit_recording_has_no_network_and_cannot_write_the_source`,
`a_sandboxed_fuzz_run_cannot_write_the_source`, `a_sandboxed_server_still_answers_on_loopback_or_says_why_not`
(server sandbox: the http slice); tools.rs `every_tool_parameter_has_a_cli_option_and_back`,
`bridge_help_names_the_bindings_and_accepts_a_source_file`, `docs_tools_md_matches_the_tool_list`;
analyze.rs `platform_specific_c_stays_in_c_and_compiled_apps_are_refused` (unit statuses and
`analyze <file.apk>`) and `the_plugin_and_whole_app_read_a_manifest_the_same_way` (the language
plugins' Ruby Gemfile and Java pom discovery against `whole_app::declared`), which are the analyze
and language slices', and every other analyze.rs test.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| sandbox.rs `a_sandboxed_app_recording_has_no_network_and_cannot_write_the_source` | ported, added | `TestParityAppE2EASandboxedAppRecordingHasNoNetworkAndCannotWriteTheSource` (internal/cli): the unsandboxed half passes; `app record --sandbox` is not built (`record --sandbox` for units is). Owner: app (and cli/cmd_app.go) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| tools.rs `app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools` | ported, added | `TestParityAppE2EAppRecordAndFrontDoorHelpNameServersAndLibraries`: `app record --help` now says `CLI or server` and `HTTP cases in http/` (fixed); `app front-door --help` names no library (library front doors are not built). Owner: cli/cmd_frontdoor.go Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| tools.rs `replay_timeout_says_its_default_is_the_one_record_saved` | ported, added | `TestParityAppE2EReplayTimeoutSaysItsDefaultIsTheOneRecordSaved` (pflag eats back quotes in a flag's usage, so the command line says `saved by app record`; the MCP description says it with back quotes) |
| analyze.rs `whole_app_finds_the_shape_and_entry_points_in_every_language` | ported | `TestWholeAppFindsTheShapeAndEntryPoints` (internal/analyze/wholeapp_test.go); `analyze --whole-app` is built, `TestAnalyzeWholeAppPrintsThePlanAndItsJSONParses` (internal/cli) |
| analyze.rs `whole_app_lists_declared_dependencies_keeps_and_decisions` | ported | `TestWholeAppListsDeclaredDependenciesKeepsAndDecisions` (internal/analyze/wholeapp_test.go) |
| analyze.rs `whole_app_ports_units_that_import_each_other_as_one_piece` | ported | `TestWholeAppPortsUnitsThatImportEachOtherAsOnePiece` (internal/analyze/wholeapp_test.go) |
| analyze.rs `electron_apps_get_a_main_process_decision` | ported | `TestElectronAppsGetAMainProcessDecision` (internal/analyze/wholeapp_test.go) |

(Those four analyze ports were found by name and a read of the first; their contents were not
compared line by line with the reference.)

#### Counts (app-e2e)

| Count | |
| --- | --- |
| ported, already in the repository | 36 |
| ported, added | 30 (all pass; the Java ones skip here, no JDK; 4 of them were PENDING until 2026-12-04) |
| PENDING (added, skip) | 0 |
| total | 67 (37 + 6 + 15 + 2 + 1 + 2 + 4) |
| not applicable | 1 (`recorded_cases`, not a test) |
| missing | 0 |

#### Fixes

- `internal/cli/cmd_app.go`: `app record`'s help (Short and Long) says it records a CLI or a
  server, and that a server's cases are HTTP cases in `http/`. Found by
  `TestParityAppE2EAppRecordAndFrontDoorHelpNameServersAndLibraries`.
- `internal/lift/run.go` (with the new additive `internal/gate/unit_checks.go`,
  `gate.UnitChecksFailed`): a wired unit without a `go-anything.json` (written by hand) is held to
  gofmt, vet, its tests and the ported check, as rust-anything's lift holds such a crate to
  fmt, clippy, test and `ported_check` (src/lift.rs:1761-1767); before, it got the whole gate and
  failed `size, build, behavior` for want of a recording. `internal/frontdoor/frontdoor.go`
  `findUnit` takes any Go module folder, as the reference's `find_unit` takes any crate. Found by
  the 8 `TestParityAppE2ECLILiftsToPureGo` subtests and the two lift-refusal tests (the test's
  stand-in manifest was removed).
- `paeDecideObligations` (the test helper) waives the uncovered, wildcard and fallback ids and
  attests the families `standing` reports, then checks nothing blocks, as rust-anything's
  `common::decide_obligations` does; it attested a fixed list before, which left `export`
  unattested for the C, PHP, Ruby and C# fixtures once the lift got that far.
- `internal/frontdoor/state.go` `moduleName`, `frontdoor.go`: an app whose name is a package
  pattern the go command reserves (`all`, `cmd`, `std`, `tool`, `work`) gets the module path
  `frontdoor/<name>`; the binary keeps the name. Before, an app named `tool` never built. Found by
  `TestParityAppE2EAFrontDoorInASymlinkedGoDirFindsTheOriginal`.
- `testdata/fixtures/app/{c,go,java,csharp,ruby,php}` added, and listed in
  `testdata/fixtures/app/README.md`.

#### PENDING

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

| Test | Difference | Owner |
| --- | --- | --- |
| `TestParityAppE2EALibraryFrontDoorNamesTheFolderWhenNoExportsAreRead` | no library reading when nothing is recorded: the error lacks `as a library`, the `app record <path> -- <command>` suggestion and `check that this folder is its root` | frontdoor |
| `TestParityAppE2EALibraryFrontDoorPrintsOneExportInTheSingular` | library front doors are not built | frontdoor |
| `TestParityAppE2EAppRecordAndFrontDoorHelpNameServersAndLibraries` | `app front-door --help` names no library | cli/cmd_frontdoor.go |
| `TestParityAppE2EASandboxedAppRecordingHasNoNetworkAndCannotWriteTheSource` | `app record --sandbox` is not built | app, cli/cmd_app.go |

### 3.3 http (slice `http`, Go package `internal/apphttp`)

The `#[cfg(test)]` tests of `src/http.rs` (37, from line 2524), `src/path_params.rs` (no tests) and
`tests/http.rs` (34). Added tests are in `internal/apphttp/parity_http_unit_test.go` (package
`apphttp`), `internal/apphttp/parity_http_e2e_test.go` and
`internal/apphttp/parity_http_interrupt_unix_test.go` (package `apphttp_test`); existing ones in
`apphttp_test.go` and `e2e_test.go`. The reference reads HTTP with a parser of its own;
go-anything's `send` uses `net/http`, so the response-framing tests send the reference's raw bytes
from a real socket to `send`.

#### src/http.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `replay_reads_exactly_the_text_fields_the_shared_list_names` | ported, added | `TestParityReplayReadsExactlyTheTextFieldsTheSharedListNames` (the list is obligations/standing's unexported `httpTextFields`, restated: `body`, `effects`) |
| `ready_request_needs_an_uppercase_method_and_a_path_from_root` | ported | `TestReadyRequestNeedsAnUppercaseMethodAndAPathFromRoot` (apphttp_test.go) |
| `a_ready_timeout_is_saved_kept_and_reset` | ported, added | `TestAReadyTimeoutIsSavedKeptAndReset` (apphttp_test.go) for saved/kept/reset; `TestParityAReadyTimeoutDefaultsToAMinuteAndLeavesNoKeyOnceReset` for the one-minute default and no `ready` key once reset |
| `no_http_with_a_ready_request_names_ready` | ported, added | `TestParityNoHTTPWithAServerOptionIsRefusedAndNamesIt` (the check is in internal/app's `Record`) |
| `the_tree_of_a_server_is_found_and_zombies_are_not_alive` | not applicable | the reference finds a server's process tree in a `ps` listing; go-anything starts the server as a process-group leader (`Setpgid`) and signals the group, with no listing |
| `a_failed_listing_after_term_still_ends_in_kill` | not applicable | a `ps` listing that fails or misses a child; go-anything sends TERM and KILL to the process group, with no listing |
| `a_process_forked_while_stopping_gets_the_signal_too` | not applicable | a fork stays in the process group and gets its signals; end to end: `TestParityAServerStartedThroughAShellIsGoneAfterRecord`, `TestParityAServerStartedThroughAWrapperIsStoppedWithIt` |
| `a_pid_reused_while_stopping_gets_no_kill` | not applicable | signals go to the group id, never to pids read from a listing, so a reused pid cannot be hit |
| `a_process_the_listing_before_kill_missed_gets_kill_once_a_listing_shows_it` | not applicable | a `ps` listing that fails or misses a child; go-anything sends TERM and KILL to the process group, with no listing |
| `stopping_waits_after_kill_until_the_tree_is_gone` | not applicable | no listing to fake; the wait is `waitGroupGone`, checked end to end by `TestParityAServerStartedThroughAWrapperIsStoppedWithIt` |
| `curl_lines_become_requests` | ported | `TestCurlLinesBecomeRequests` (apphttp_test.go) |
| `a_curl_example_wrapped_over_lines_is_one_request` | ported | `TestACurlExampleWrappedOverLinesIsOneRequest` (apphttp_test.go) |
| `curl_data_and_binary_file_inputs_match_curl_file_semantics` | ported, added | `TestParityCurlDataAndBinaryFileInputsMatchCurlFileSemantics` |
| `informational_responses_do_not_replace_the_final_response` | ported, added | `TestParityInformationalResponsesDoNotReplaceTheFinalResponse` (100 and 103 then 201; a 101 alone) |
| `responses_parse_with_length_chunks_or_close` | ported, added | `TestParityResponsesParseWithLengthChunksOrClose` |
| `requests_parse_with_length_chunks_or_no_body` | not applicable | `read_request` is the request reader of the reference's app shadow relay; go-anything's `app shadow` uses net/http's server, which parses requests (internal/appshadow) |
| `an_exchange_keeps_the_raw_response_and_the_client_host` | not applicable | `exchange` is the reference's raw relay; go-anything's apphttp `send` always sends the server's address as `Host`, as the reference's `send` does, and app shadow proxies through net/http |
| `malformed_http_chunks_are_errors` | ported, added | `TestParityMalformedHTTPChunksAreErrors` |
| `fixed_body_rejects_malformed_lengths_and_accepts_equal_duplicates` | ported, added | `TestParityFixedBodyRejectsMalformedLengths`: an invalid length and `3`/`4` are refused, `3`/`3` is read. One difference kept, see below: `3`/`03` is refused by net/http |
| `interrupted_reads_are_retried_not_a_missing_response` | not applicable | EINTR on a raw socket read; Go's runtime retries EINTR inside `net`, and apphttp has no read loop of its own |
| `interrupted_read_uses_the_smaller_of_probe_cap_and_remaining_deadline` | not applicable | a per-read timeout of the reference's raw reader; one request-context deadline covers the whole exchange in Go (`TestParityAStreamingAnswerEndsAtTheTimeoutForTheWholeExchange`) |
| `an_interrupted_read_past_its_deadline_is_a_timeout_not_a_retry_forever` | not applicable | a per-read timeout of the reference's raw reader; one request-context deadline covers the whole exchange in Go (`TestParityAStreamingAnswerEndsAtTheTimeoutForTheWholeExchange`) |
| `recurring_chunks_tighten_the_timeout_before_every_read_and_stop_at_the_deadline` | not applicable | a per-read timeout of the reference's raw reader; one request-context deadline covers the whole exchange in Go (`TestParityAStreamingAnswerEndsAtTheTimeoutForTheWholeExchange`) |
| `interrupted_close_delimited_body_is_an_error` | ported, added | `TestParityAnInterruptedCloseDelimitedBodyIsAnError` (the read stops at the timeout: an error, not the part that arrived) |
| `traps_change_path_segments_queries_and_bodies` | ported | `TestTrapsChangePathSegmentsQueriesAndBodies` (apphttp_test.go) |
| `http_traps_spread_across_all_endpoints_keep_unknown_route_and_deduplicate` | ported | `TestTrapsSpreadAcrossAllEndpointsKeepTheUnknownRouteAndDeduplicate` (apphttp_test.go) |
| `parse_curl_supports_binary_files_and_multipart_forms` | ported, added | `TestParityParseCurlSupportsBinaryFilesAndMultipartForms` (fix 1) |
| `binary_request_bodies_round_trip_through_inputs_and_toml` | ported, added | `TestParityBinaryRequestBodiesRoundTripThroughInputsAndTOML` (fixes 1 and 2) |
| `merge_config_drops_http_and_clears_saved_lists` | ported, added | clear and keep: `TestMergeClearsSavedLists` (apphttp_test.go); `--no-http` with `--port`, `--arg`, `--pace` refused: `TestParityNoHTTPWithAServerOptionIsRefusedAndNamesIt`; clearing lists on a CLI keeps it a CLI: `TestParityClearingServerListsOnACLIRecordingKeepsItACLI`; `--no-http` dropping the server: step 3 of `TestParityAServerRecordingCanClearArgsFreshAndReturnToCLI` |
| `start_ephemeral_retries_when_an_auto_picked_port_is_snatched` | ported, added | `TestParityStartEphemeralRetriesWhenAnAutoPickedPortIsSnatched` (needs the picker as a parameter: `startPicking`, fix 5) |
| `a_server_that_does_not_listen_in_time_is_stopped_with_its_children` | ported, added | `TestParityAServerThatDoesNotListenInTimeIsStoppedWithItsChildren` |
| `a_streaming_answer_ends_at_the_timeout_for_the_whole_exchange` | ported, added | `TestParityAStreamingAnswerEndsAtTheTimeoutForTheWholeExchange` (`send`; the `exchange` half is app shadow's) |
| `percent_encode_keeps_unreserved_bytes_and_escapes_the_rest` | ported | `TestPercentEncodeKeepsUnreservedBytesAndEscapesTheRest` (apphttp_test.go) |
| `infer_mime_reads_the_extension_in_any_case` | ported, added | `TestParityInferMimeReadsTheExtensionInAnyCase` (fix 1) |
| `escape_param_drops_line_breaks_and_escapes_quotes_and_backslashes` | ported, added | `TestParityEscapeParamDropsLineBreaksAndEscapesQuotesAndBackslashes` (fix 1) |
| `split_form_segments_splits_outside_quotes` | ported, added | `TestParitySplitFormSegmentsSplitsOutsideQuotes` (fix 1) |
| `unquote_form_value_unescapes_a_whole_quoted_value` | ported, added | `TestParityUnquoteFormValueUnescapesAWholeQuotedValue` (fix 1) |

#### src/path_params.rs

No tests. It is the path-parameter reader the reference's generated HTTP front door includes
(`path_params(route, path)`: `{name}`, a literal prefix and suffix around it, `{*rest}`, `{{`/`}}`,
percent-decoding with non-UTF-8 kept as sent). go-anything has it as `pathParams` in the router
the front door generates: the `routerGo` template in `internal/frontdoor/http.go` (with
`paramStart`, `literal`, `unescape`). One difference, for internal/frontdoor (not a test of this
slice): the Go form takes the rest of the segment after `{name}`, so a literal suffix
(`/users/{id}.json`) is not supported there.

#### tests/http.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_server_started_for_replay_is_gone_after_it` | ported | `TestServersAreStoppedAfterRecordAndReplay` (e2e_test.go) |
| `the_second_recording_gets_a_fresh_server_process` | ported, added | `TestParityTheSecondRecordingGetsAFreshServerProcess` |
| `a_server_started_through_a_shell_is_gone_after_record` | ported, added | `TestParityAServerStartedThroughAShellIsGoneAfterRecord` |
| `http_record_keeps_a_named_input_that_repeats_an_earlier_request` | ported | `TestRecordKeepsANamedInputThatRepeatsAnEarlierRequest` (e2e_test.go) |
| `http_replay_compares_the_headers_the_original_sent_and_those_it_did_not` | ported | `TestReplayComparesTheHeadersTheOriginalSentAndThoseItDidNot` (e2e_test.go) |
| `curl_examples_the_recorder_cannot_read_are_listed` | ported | `TestCurlExamplesTheRecorderCannotReadAreListed` (e2e_test.go) |
| `http_replay_sends_cases_in_the_order_they_were_recorded` | ported | `TestReplaySendsCasesInTheOrderTheyWereRecorded` (e2e_test.go) |
| `a_ready_request_waits_until_the_routes_answer` | ported | `TestAReadyRequestWaitsUntilTheRoutesAnswer` (e2e_test.go) |
| `a_ready_request_that_never_answers_2xx_fails_and_stops_the_server` | ported | `TestAReadyRequestThatNeverAnswers2xxFailsAndStopsTheServer` (e2e_test.go; skips on GitHub's macOS runners, see docs/STATUS.md) |
| `a_port_that_is_taken_is_named_before_the_build_runs` | ported | `TestAPortThatIsTakenIsNamedBeforeTheBuildRuns` (e2e_test.go) |
| `a_ready_timeout_shortens_the_wait_for_a_server_that_never_listens` | ported | `TestAReadyTimeoutShortensTheWaitForAServerThatNeverListens` (e2e_test.go) |
| `a_build_that_exits_before_listening_says_so` | ported | `TestABuildThatExitsBeforeListeningSaysSo` (e2e_test.go) |
| `http_record_keeps_distinct_requests_with_the_same_name` | ported | `TestRecordKeepsDistinctRequestsWithTheSameName` (e2e_test.go) |
| `http_fresh_files_and_arguments_reach_every_start` | ported | `TestFreshFilesAndArgumentsReachEveryStart` (e2e_test.go) |
| `http_rerecord_uses_the_existing_fixed_port` | ported | `TestARecordingAgainUsesTheSavedFixedPort` (e2e_test.go) |
| `ts_server` | ported | record and replay: `TestTServeRecordsAndReplaysItselfAndCatchesAChangedMessage/ts` (e2e_test.go); the front door, wire and lift half (language-independent: the front door proxies the original's port) runs on a node server in internal/frontdoor `TestNodeServerFrontDoorAndWire` and internal/lift `TestAServerLiftsOnceEveryRouteIsInGo` |
| `python_server` | ported | record and replay: `TestTServeRecordsAndReplaysItselfAndCatchesAChangedMessage/python`; front door, wire and lift half: as for `ts_server` |
| `php_server` | ported, added | `TestParityTServeInEveryLanguageRecordsAndReplays/php` (fixture `testdata/fixtures/app/parity-http-php`); front door, wire and lift half: as for `ts_server` |
| `ruby_server` | ported, added | `TestParityTServeInEveryLanguageRecordsAndReplays/ruby` (`parity-http-ruby`); front door half as for `ts_server` |
| `c_server` | ported, added | `TestParityTServeInEveryLanguageRecordsAndReplays/c` (`parity-http-c`, built with `cc`); front door half as for `ts_server` |
| `go_server` | ported, added | `TestParityTServeInEveryLanguageRecordsAndReplays/go` (`parity-http-go`, `go build`); front door half as for `ts_server` |
| `java_server` | ported, added | `TestParityTServeInEveryLanguageRecordsAndReplays/java` (`parity-http-java`, `javac`; skips on this machine: no Java runtime, as the reference skips); front door half as for `ts_server` |
| `csharp_server` | ported, added | `TestParityTServeInEveryLanguageRecordsAndReplays/csharp` (`parity-http-csharp`, `dotnet build`); front door half as for `ts_server` |
| `http_fixed_port_rejects_existing_listener_and_early_exit` | ported, added | `TestParityAFixedPortRejectsAnExistingListenerAndAnEarlyExit` |
| `a_server_listening_only_on_ipv6_loopback_is_recorded_and_replayed` | ported, added | `TestParityAServerListeningOnlyOnIPv6LoopbackIsRecordedAndReplayed` |
| `a_server_started_through_a_wrapper_is_stopped_with_it` | ported, added | `TestParityAServerStartedThroughAWrapperIsStoppedWithIt` (fix 3) |
| `an_interrupted_record_leaves_no_server_listening` | ported, added | `TestParityAnInterruptedRecordLeavesNoServerListening` (unix; fix 4). The interrupted program is this test binary run again (`TestParityHTTPInterruptChild` calls `app.Record`), not `cmd/go-anything`; the server is asked about by pid, since a single-threaded server busy with `/slow` stops accepting once its backlog fills |
| `binary_and_multipart_uploads_record_and_replay` | ported, added | `TestParityBinaryAndMultipartUploadsRecordAndReplay` (fix 1) |
| `server_recording_can_clear_args_fresh_and_return_to_cli` | ported, added | `TestParityAServerRecordingCanClearArgsFreshAndReturnToCLI` (steps 2 to 5 use the options `--no-args`, `--no-fresh`, `--port 0`, `--no-http` set, not the CLI) |
| `drift_on_a_server_finds_a_port_regression_and_a_new_curl_example` | ported | internal/drift `TestServerDriftFindsAChangedStatusAPortRegressionAndANewCurlExample` (drift_test.go) |
| `shadow_answers_with_the_original_and_logs_the_build_mismatch_as_a_shape` | ported | see app-shadow slice: internal/appshadow `TestParityShadowAnswersWithTheOriginalAndLogsTheBuildMismatchAsAShape` (parity_shadow_e2e_test.go) |
| `a_record_that_fails_on_a_later_case_keeps_the_last_recording_and_snapshot` | ported, added | `TestParityARecordThatFailsOnALaterCaseKeepsTheLastRecordingAndSnapshot` (through `app.Record` with `effects.FromArgs`, not the CLI) |
| `an_http_recording_that_would_hold_a_secret_is_refused` | ported | `TestARecordingThatWouldHoldASecretIsRefused` (e2e_test.go; the error of `app.Record`, not the CLI's stderr) |
| `shadow_names_a_request_the_original_did_not_answer` | ported | see app-shadow slice: internal/appshadow `TestParityShadowNamesARequestTheOriginalDidNotAnswer` (parity_shadow_e2e_test.go) |

#### Counts (slice `http`)

| Count | src/http.rs | tests/http.rs | total |
| --- | --- | --- | --- |
| ported, already in the repository | 6 | 19 (2 of them by the app-shadow slice) | 25 |
| ported, added by this slice | 19 (19 pass, 0 PENDING) | 15 (15 pass, 0 PENDING; the `java` subtest skips here, no Java runtime) | 34 |
| not applicable | 12 | 0 | 12 |
| missing | 0 | 0 | 0 |

#### Fixes

1. `internal/apphttp/cases.go`, new `internal/apphttp/multipart.go`: `parseCurl` reads `-F`/`--form`,
   `-F<spec>` and `--form-string` as a multipart body (`@file` an upload with its file name and a
   type from the extension, `<file` a file's contents, `;type=` with its parameters, `;filename=`,
   quoted values, a `Content-Type` the line gives keeps its parameters and gets the boundary;
   `;headers=`, `;encoder=` and `-d` with `-F` are refused). Before, any `-F` line was skipped.
   Found by `TestParityParseCurlSupportsBinaryFilesAndMultipartForms`,
   `TestParityBinaryRequestBodiesRoundTripThroughInputsAndTOML`,
   `TestParityBinaryAndMultipartUploadsRecordAndReplay` and the four helper tests.
2. `internal/apphttp/replay.go` (`readBodyFile`): a case's `body_file` that resolves out of http/
   through a symbolic link is refused, and so is one that is not a regular file. Before, the link
   was followed. Found by `TestParityBinaryRequestBodiesRoundTripThroughInputsAndTOML`.
3. `internal/apphttp/server.go`, `group_unix.go`, `group_other.go` (`waitGroupGone`): stopping a
   server waits, up to 5 s, until its process group is gone after KILL. Before, `stop` returned once
   the leader exited, and a wrapped server could still accept on its port right after `app record`
   returned. Found by `TestParityAServerStartedThroughAWrapperIsStoppedWithIt`.
4. `internal/apphttp/server.go` (`track`, `untrack`, `interrupted`; `stop` made idempotent with a
   `sync.Once`): while a server runs, SIGINT or SIGTERM stops every running server and exits 130 or
   143. Servers run in a process group of their own, so the Ctrl-C a terminal sends to
   go-anything's group never reached them and an interrupted record left them running. Found by
   `TestParityAnInterruptedRecordLeavesNoServerListening` (it fails with the tracking switched off).
5. `internal/apphttp/server.go`: `startEphemeral` calls `startPicking` with `freePort`; the picker
   is a parameter for `TestParityStartEphemeralRetriesWhenAnAutoPickedPortIsSnatched`. No
   behavior change.

Difference kept (in this slice's package, not fixed): a response with `Content-Length: 3` and
`Content-Length: 03` is read by the reference as one length; `net/http` compares the values as
written and refuses it. `TestParityFixedBodyRejectsMalformedLengths` asserts the refusal, so a
change in `net/http` shows. Fixing it would mean replacing `net/http`'s response reader.

#### PENDING

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

None.

### 3.4 Slice `effects`: src/effects.rs, src/mime.rs, tests/effects.rs, tests/unobserved_effects.rs, tests/mime.rs

The unit tests of `src/effects.rs` and `src/mime.rs` and the ports of `tests/mime.rs` are in
`internal/effects/parity_effects_unit_test.go` and `internal/effects/parity_effects_mime_test.go`
(package `effects`); the ports of `tests/effects.rs` record and replay real Python apps through
`app.Record` and `app.Replay` in `internal/effects/parity_effects_app_test.go`; the Ruby, PHP,
Swift and C tests of `tests/unobserved_effects.rs` are in `internal/gate/parity_effects_langs_test.go`,
next to the TS and Python ones an earlier slice put in `internal/gate/parity_effects_test.go`.

#### src/effects.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_binary_body_counts_its_bytes_in_the_singular_for_one` | ported, added | `TestParityABinaryBodyCountsItsBytesInTheSingularForOne` (`TestDumpFailure` had all but the empty body) |
| `db_dump_lines_end_with_a_newline_on_every_os` | ported, added | `TestParityDBDumpLinesEndWithANewlineOnEveryOS` |
| `base64_matches_the_rfc_4648_vectors` | ported, added | `TestParityBase64MatchesTheRFC4648Vectors` (Go encodes with `encoding/base64`, decodes with its own lenient `decodeBase64`; both checked) |
| `base64_round_trips_every_byte_value` | ported, added | `TestParityBase64RoundTripsEveryByteValue` |
| `base64_decoding_skips_line_breaks` | ported, added | `TestParityBase64DecodingSkipsLineBreaks` |
| `only_scripts_of_the_repository_are_pointed_at_it` | ported, added | `TestParityOnlyScriptsOfTheRepositoryArePointedAtIt` (`TestOnlyScriptsOfTheRepositoryArePointedAtIt` lacked `sh scripts/seed.sh && ...`) |
| `script_words_are_read_as_the_shell_reads_them` | ported, added | `TestParityScriptWordsAreReadAsTheShellReadsThem` |
| `sh_continuations_escapes_and_parentheses_are_read_as_sh_reads_them` | ported, added | `TestParityShContinuationsEscapesAndParenthesesAreReadAsShReadsThem` |
| `cmd_blocks_and_carets_are_read_as_cmd_reads_them` | ported, added | `TestParityCmdBlocksAndCaretsAreReadAsCmdReadsThem` |
| `sh_comments_give_no_words` | ported, added | `TestParityShCommentsGiveNoWords` |
| `redirects_and_here_documents_are_read_as_the_shell_reads_them` | ported, added | `TestParityRedirectsAndHereDocumentsAreReadAsTheShellReadsThem` |
| `http_requests_and_mail_become_effects` | ported, added | `TestParityHTTPRequestsAndMailBecomeEffects` (raw TCP to the real sinks) |
| `smtp_raw_records_unparsed_mime_data` | ported, added | `TestParitySMTPRawRecordsUnparsedMIMEData` |
| `a_config_saved_before_smtp_parts_keeps_recording_raw_mail` | ported, added | `TestParityAConfigSavedBeforeSMTPPartsKeepsRecordingRawMail` (the JSON round trip leaves out `NamedKinds`, which is not saved) |
| `effect_arguments_are_checked` | ported, added | `TestParityEffectArgumentsAreChecked` |
| `http_effect_responses_match_method_wildcards_fixtures_and_fallback` | ported, added | `TestParityHTTPEffectResponsesMatchMethodWildcardsFixturesAndFallback` |
| `http_effect_responses_follow_rfc_matching_and_body_rules` | ported, added | `TestParityHTTPEffectResponsesFollowRFCMatchingAndBodyRules` |
| `a_second_record_with_one_flag_keeps_the_saved_effects` | ported, added | `TestParityASecondRecordWithOneFlagKeepsTheSavedEffects` |
| `a_given_kind_list_replaces_the_saved_kinds` | ported, added | `TestParityAGivenKindListReplacesTheSavedKinds` |
| `an_environment_only_update_keeps_both_sinks_and_the_mail_mode` | ported, added | `TestParityAnEnvironmentOnlyUpdateKeepsBothSinksAndTheMailMode` |
| `effect_responses_replace_the_saved_rules_and_survive_other_flags` | ported, added | `TestParityEffectResponsesReplaceTheSavedRulesAndSurviveOtherFlags` |
| `an_environment_update_turns_on_the_sink_it_needs` | ported, added | `TestParityAnEnvironmentUpdateTurnsOnTheSinkItNeeds` |
| `an_effect_env_replaces_one_variable_and_keeps_the_others` | ported, added | `TestParityAnEffectEnvReplacesOneVariableAndKeepsTheOthers` |
| `nothing_given_keeps_everything_saved` | ported, added | `TestParityNothingGivenKeepsEverythingSaved` |
| `strip_http_scheme_drops_http_or_https_in_any_case` | ported, added | `TestParityStripHTTPSchemeDropsHTTPOrHTTPSInAnyCase` (`stripScheme`) |
| `request_path_is_the_path_and_query_of_a_target` | ported, added | `TestParityRequestPathIsThePathAndQueryOfATarget` |
| `glob_match_star_matches_any_run_and_the_rest_matches_itself` | ported, added | `TestParityGlobMatchStarMatchesAnyRunAndTheRestMatchesItself` |

#### src/mime.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `an_attachment_of_one_byte_reads_one_byte` | ported, added | `TestParityAnAttachmentOfOneByteReadsOneByte` |
| `a_multipart_body_without_its_closing_boundary_keeps_its_last_part` | ported, added | `TestParityAMultipartBodyWithoutItsClosingBoundaryKeepsItsLastPart` |
| `sha256_matches_standard_vectors` | ported, added | `TestParitySHA256MatchesStandardVectors` (Go uses `crypto/sha256`; the vectors are checked on the attachment line that prints the digest) |
| `lettre_and_python_mime_produce_identical_output` | ported, added | `TestParityLettreAndPythonMIMEProduceIdenticalOutput` |
| `rfc2047_split_multibyte_and_latin1_decode` | ported, added | `TestParityRFC2047SplitMultibyteAndLatin1Decode` |
| `iso_2022_jp_encoded_words_keep_their_boundaries` | ported, added | `TestParityISO2022JPEncodedWordsKeepTheirBoundaries` (failed before fix 2) |
| `windows_1252_decodes_its_printable_punctuation` | ported, added | `TestParityWindows1252DecodesItsPrintablePunctuation` |
| `other_charsets_decode_and_keep_unknown_bytes_readable` | ported, added | `TestParityOtherCharsetsDecodeAndKeepUnknownBytesReadable` (failed before fix 1) |
| `generic_utf_16_reads_the_bom` | ported, added | `TestParityGenericUTF16ReadsTheBOM` (failed before fix 1) |

#### tests/effects.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_second_email_fails_replay_even_when_the_output_matches` | ported, added | `TestParityASecondEmailFailsReplayEvenWhenTheOutputMatches` |
| `an_https_request_reaches_the_sink_and_not_the_network` | ported, added | `TestParityAnHTTPSRequestReachesTheSinkAndNotTheNetwork` |
| `a_db_dump_that_fails_is_an_error_and_not_the_state_to_match` | ported | `TestADumpThatFailsIsAnError` (`internal/effects/e2e_test.go`: a dump that exits 4 is an error naming `--db-dump failed while recording`) |
| `a_server_that_mails_twice_fails_only_on_that_request` | ported, added | `TestParityAServerThatMailsTwiceFailsOnlyOnThatRequest` |
| `rows_written_differently_fail_replay_through_the_db_dump` | ported, added | `TestParityRowsWrittenDifferentlyFailReplayThroughTheDBDump` |
| `same_mail_with_different_mime_framing_matches_unless_smtp_raw` | ported, added | `TestParitySameMailWithDifferentMIMEFramingMatchesUnlessSMTPRaw` |
| `db_reset_and_dump_run_where_the_case_runs` | ported, added | `TestParityDBResetAndDumpRunWhereTheCaseRuns` |
| `http_effect_responses_are_saved_and_replayed` | ported, added | `TestParityHTTPEffectResponsesAreSavedAndReplayed` |
| `shadow_lets_the_original_mail_once_and_sends_the_build_mail_to_a_sink` | ported | `TestParityShadowLetsTheOriginalMailOnceAndSendsTheBuildMailToASink` (`app shadow` was built after this row was written) |

#### tests/unobserved_effects.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `typescript_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported | `TestParityEffectsTypeScriptBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_test.go`) |
| `typescript_keeps_a_class_with_a_rest_parameter` | ported | `TestParityEffectsTypeScriptKeepsAClassWithARestParameter` (same file) |
| `python_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported | `TestParityEffectsPythonBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` (same file) |
| `a_method_that_changes_an_argument_or_prints_stays_with_its_class` | ported | `TestParityEffectsAMethodThatChangesAnArgumentOrPrintsStaysWithItsClass` (same file) |
| `go_bridges_slice_mutators_and_printers_and_keeps_what_it_cannot_see` | not applicable | Go as a source language. Its Rust counterpart is half ported: `TestParityEffectsRustKeepsAStandardErrorPrinterAndBridgesItsPureNeighbour` (`internal/gate/parity_effects_more_test.go`; the Rust plugin now keeps `eprintln!`/`dbg!` writers, fixed in this review). The other half does not hold for Rust: a `&mut` parameter and `println!` stay in Rust because the Rust driver records neither the arguments after the call nor standard output (`internal/lang/rust/exports.go`) |
| `java_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | ported, added | `TestParityEffectsJavaBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_more_test.go`) |
| `kotlin_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | ported, added | `TestParityEffectsKotlinBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_more_test.go`) |
| `csharp_bridges_collection_mutators_and_printers_and_keeps_what_it_cannot_see` | ported, added | `TestParityEffectsCSharpBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee` (`internal/gate/parity_effects_more_test.go`) |
| `ruby_bridges_mutators_and_printers_and_keeps_what_it_cannot_see` | ported, added | `TestParityEffectsRubyBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee`: `warns` is kept, but its reason says `writes to standard error or STDOUT`, not `prints` (internal/lang/ruby) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `php_bridges_printers_and_reference_parameters_and_keeps_what_it_cannot_see` | ported, added | `TestParityEffectsPHPBridgesPrintersAndReferenceParametersAndKeepsWhatItCannotSee`: `log_it` (`error_log(`) is bridged, the reference keeps it (internal/lang/php) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `powershell_keeps_mutators` | ported, added | `TestParityEffectsPowerShellKeepsMutators` (`internal/gate/parity_effects_more_test.go`) |
| `swift_keeps_voids_and_printers` | ported, added | `TestParityEffectsSwiftKeepsVoidsAndPrinters` |
| `c_keeps_a_void_function_without_out_parameters_but_records_back_the_out_ones` | ported, added | `TestParityEffectsCKeepsAVoidFunctionWithoutOutParametersButRecordsBackTheOutOnes`: `void nothing(int n)` is bridged, the reference keeps it as returning nothing (internal/lang/c) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `a_function_that_returns_nothing_is_kept_even_when_it_does_nothing_visible` | ported | `TestParityEffectsAFunctionThatReturnsNothingIsKeptEvenWhenItDoesNothingVisible` (TS and Python rows, `parity_effects_test.go`); the PHP row added as `TestParityEffectsAPHPFunctionThatReturnsNothingIsKept` (passes); the Go row is Go as a source, the Java and C# rows M5 |
| `go_function_returning_only_an_error_is_bridged_because_the_error_is_recorded` | ported, added | `TestParityEffectsRustFunctionReturningOnlyAnErrorIsBridged` (`internal/gate/parity_effects_more_test.go`), with Rust, go-anything's counterpart of a Go source: `Result<(), String>` is bridged |
| `typescript_keeps_function_valued_and_instance_valued_parameters` | ported | `TestParityEffectsTypeScriptKeepsFunctionValuedAndInstanceValuedParameters` (`parity_effects_test.go`) |
| `untyped_javascript_keeps_a_parameter_it_calls` | ported | `TestParityEffectsUntypedJavaScriptKeepsAParameterItCalls` (same file) |
| `go_keeps_a_named_type_it_cannot_generate` | ported, added | `TestParityEffectsRustKeepsANamedTypeItCannotGenerate` (`internal/gate/parity_effects_more_test.go`), with Rust as the source: a function taking the crate's enum or struct is kept, the type named in its reason |
| `python_keeps_a_string_parameter_a_number_would_not_cover` | ported | `TestParityEffectsPythonKeepsAStringParameterANumberWouldNotCover` (same file) |
| `c_keeps_an_array_pointer_and_its_length` | ported, added | `TestParityEffectsCKeepsAnArrayPointerAndItsLength` |
| `ruby_keeps_a_symbol_parameter` | ported, added | `TestParityEffectsRubyKeepsASymbolParameter` |
| `exports_that_read_the_environment_or_shared_state_are_kept` | ported, added | Python half ported (`TestParityEffectsExportsThatReadTheEnvironmentOrSharedStateAreKept`); Ruby half added as `TestParityEffectsRubyExportsThatReadTheEnvironmentOrSharedStateAreKept`: `env_name` is kept for `reads app state (ENV.)`, not `reads the environment` (internal/lang/ruby) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `typescript_tells_property_keys_and_quoted_methods_from_types` | ported | `TestParityEffectsTypeScriptTellsPropertyKeysAndQuotedMethodsFromTypes` (`parity_effects_test.go`) |

#### tests/mime.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `windows_1252_header_and_quoted_printable_body_decode` | ported, added | `TestParityWindows1252HeaderAndQuotedPrintableBodyDecode` |
| `latin1_header_decodes_byte_for_byte` | ported, added | `TestParityLatin1HeaderDecodesByteForByte` |
| `iso_2022_jp_encoded_words_stay_separate_in_a_header` | ported, added | `TestParityISO2022JPEncodedWordsStaySeparateInAHeader` (failed before fixes 1 and 2) |
| `utf_16_body_reads_the_bom` | ported, added | `TestParityUTF16BodyReadsTheBOM` (failed before fix 1) |
| `headers_with_multibyte_text_around_encoded_words_decode` | ported, added | `TestParityHeadersWithMultibyteTextAroundEncodedWordsDecode` |
| `common_charsets_decode_in_headers_and_bodies` | ported, added | `TestParityCommonCharsetsDecodeInHeadersAndBodies` (failed before fix 1) |
| `windows_1251_texts_decode_and_stay_distinct` | ported, added | `TestParityWindows1251TextsDecodeAndStayDistinct` (failed before fix 1) |
| `two_different_texts_in_an_unknown_charset_do_not_read_as_the_same` | ported, added | `TestParityTwoDifferentTextsInAnUnknownCharsetDoNotReadAsTheSame` |
| `bytes_that_are_not_utf8_are_kept_not_replaced` | ported, added | `TestParityBytesThatAreNotUTF8AreKeptNotReplaced` |
| `the_headers_a_reply_or_a_reader_goes_by_are_part_of_the_message` | ported, added | `TestParityTheHeadersAReplyOrAReaderGoesByArePartOfTheMessage` |

#### Counts (slice `effects`, 78 reference tests)

| Count | |
| --- | --- |
| ported, already in the repository | 11 (`shadow_lets_the_original_mail_once...` found ported by the app-shadow slice) |
| ported, added by this slice | 66 (60 pass; 4 were PENDING until 2026-12-04; 6 added in the review of the not-applicable rows, 2026-12-04) |
| not applicable | 1 (Go as a source: half its Rust counterpart is ported) |
| missing | 0 |

#### Fixes

1. `internal/effects/mime.go`, `decodeCharset`: a charset other than windows-1252, Latin-1 and
   UTF-8 was always kept as its bytes. It now decodes every WHATWG label (as the reference's
   `encoding_rs::Encoding::for_label_no_replacement`) through `golang.org/x/text/encoding/htmlindex`,
   leaving out the replacement encoding; a `utf-16` label takes its byte order from a UTF-16 BOM
   only; malformed input (an odd UTF-16 length, a decoder that gives U+FFFD) and an unknown label
   stay `[<charset> bytes: <hex>]`. Found by `TestParityOtherCharsetsDecodeAndKeepUnknownBytesReadable`,
   `TestParityGenericUTF16ReadsTheBOM`, `TestParityUTF16BodyReadsTheBOM`,
   `TestParityCommonCharsetsDecodeInHeadersAndBodies`, `TestParityWindows1251TextsDecodeAndStayDistinct`.
   This adds `golang.org/x/text v0.21.0` to `go.mod`/`go.sum` (v0.21.0 is the newest cached
   version whose own requirements are all older than this module's, so no other dependency moves;
   it declares `go 1.18`).
2. `internal/effects/mime.go`, `decodeHeaderValue`: ISO-2022-JP encoded words are decoded one by
   one instead of joined (`isISO2022JP`), as the reference does. Found by
   `TestParityISO2022JPEncodedWordsKeepTheirBoundaries` and `TestParityISO2022JPEncodedWordsStaySeparateInAHeader`.
3. `internal/effects/effects_test.go`, `TestFormatEmail` (a test this slice did not create, and
   wrong against the reference): it required Shift_JIS bytes `82 a0` to stay undecoded; the
   reference decodes Shift_JIS. The line now checks an unknown label (`x-no-such-charset`).

#### PENDING

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

| Test | Difference | Owner |
| --- | --- | --- |
| `TestParityEffectsRubyBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee` | `warns` (`warn s`) is kept for "writes to standard error or `STDOUT` (`warn`), which the recording does not see"; the reference's reason is "prints (`warn`): the recording only compares return values, not output" | internal/lang/ruby |
| `TestParityEffectsRubyExportsThatReadTheEnvironmentOrSharedStateAreKept` | `env_name` (`ENV.fetch`) is kept for "reads app state (`ENV.`)"; the reference's reason is "reads the environment (`ENV.`): ..." | internal/lang/ruby |
| `TestParityEffectsPHPBridgesPrintersAndReferenceParametersAndKeepsWhatItCannotSee` | `log_it`, which calls `error_log(`, is bridged; the reference keeps it ("prints (`error_log(`)") | internal/lang/php |
| `TestParityEffectsCKeepsAVoidFunctionWithoutOutParametersButRecordsBackTheOutOnes` | `void nothing(int n) { (void)n; }` is bridged; the reference keeps it as returning nothing | internal/lang/c |

### 3.5 Slice `door`: front door, wire, lift, drift

Reference: the `#[cfg(test)]` modules of `src/front_door.rs`, `src/front_door_http.rs`, `src/wire.rs`,
`src/lift.rs`, `src/drift.rs`, and `tests/obligations_fallbacks_door.rs`. New tests are in
`internal/frontdoor/parity_door_*_test.go`, `internal/lift/parity_door_lift_test.go` and
`internal/codegen/parity_door_wire_test.go`.

`src/front_door_journal.rs.in` has no tests. Its Go counterpart is `internal/frontdoor/journal.go`.
The constant `journalGo` is written into every front door as `original/journal.go`. Its bounds are
exported as `JournalMaxFile`, `JournalMaxLine` and `JournalHTTPStatusMin/Max` for the reader of
`obligations fallbacks`. The journal tests below exercise it in built front doors.

`src/lift.rs` has 27 `#[test]` attributes, but only 25 tests. The other two (lines 689 and 707) are
inside format strings of generated code (`recorded_cases`).

#### src/front_door.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `helper_modules_are_read_the_way_rust_reads_them` | not applicable | Rust `mod x;` declarations decide which helper files a lifted crate keeps; a Go package is its folder, so nothing is parsed |
| `helper_modules_beside_the_glue_survive_a_rewrite_of_units_mod` | ported, added | `TestParityHelperFilesBesideTheGlueSurviveARewriteOfUnitsGo` (parity_door_wire_test.go): a helper in `units/`, one in a glue package and the glue itself survive the next wires |
| `a_unit_with_a_python_module_is_linked_without_it` | ported | `TestPythonCLIFrontDoorAndWire` (e2e_test.go): the glue imports `textops_go/port` only, so the module's cgo `main` package with the Python binding is never linked; Go needs no `default-features = false` |
| `commands_and_flags_come_from_successful_cases` | ported, added | `TestParityCommandsAndFlagsComeFromSuccessfulCases` (parity_door_cli_test.go) |
| `a_free_text_first_argument_is_not_a_command` | ported, added | `TestParityAFreeTextFirstArgumentIsNotACommand` |
| `explicit_commands_keep_subcommands_and_root_flags` | ported, added | `TestParityExplicitCommandsKeepSubcommandsAndRootFlags` (checks the generated `cli/cli.go`) |
| `free_first_argument_note_names_dropped_words` | ported, added | `TestParityFreeFirstArgumentNoteNamesDroppedWords` (both notes byte for byte) |
| `a_wire_before_the_front_door_exists_still_waits_for_the_lock` | ported, added | `TestParityAWireBeforeTheFrontDoorExistsStillWaitsForTheLock` (parity_door_wire_test.go) |
| `the_wire_lock_survives_a_cleaned_build_folder` | ported, added | `TestParityTheWireLockSurvivesACleanedBuildFolder` (`go/app/bin` removed while the lock is held) |
| `a_lift_waits_for_a_running_wire` | ported, added | `TestParityALiftWaitsForARunningWire` (internal/lift/parity_door_lift_test.go) |
| `wires_running_at_once_all_land` | ported, added | `TestParityWiresRunningAtOnceAllLand` (6 wires at once: state, go.mod `replace`, units.go imports) |
| `two_crates_that_would_share_a_unit_name_are_refused` | ported, added | `TestParityTwoModulesThatWouldShareAUnitNameAreRefused` (`x`/`x-go`, `foo-bar`/`foo_bar`) |
| `names_are_valid_rust` | ported, added | `TestParityNamesAreValidGo` (`My Tool`, `7zip`, `text-kit`, a Go keyword) |
| `generated_fallback_matches_python_stems_case_insensitively` | ported, added | `TestParityGeneratedFallbackMatchesPythonStemsCaseInsensitively`: the generated `original` package is built for the host and Windows, and a test runs its `isPython` (fix 1) |
| `units_route_commands_behind_kill_switches` | ported, added | `TestParityUnitsRouteCommandsBehindKillSwitches` |
| `front_door_saves_explicit_commands_and_emits_free_first_note` | ported, added | `TestParityFrontDoorSavesExplicitCommandsAndEmitsFreeFirstNote` (real `FrontDoor` on written cases) |

#### src/front_door_http.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_front_door_requires_a_reqwest_with_read_timeout` | ported, added | `TestParityTheFrontDoorProxiesWithAReadTimeout` (parity_door_http_test.go): each read from the original is bounded, the whole request is not; built for the host and Windows (fix 2). The reqwest version half is not applicable: Go uses only the standard library |
| `generated_servers_send_without_nagle_delays` | ported, added | `TestParityGeneratedServersSendWithoutNagleDelays`: both mains use `net.Listen`, and a connection accepted that way has `TCP_NODELAY` (read with getsockopt). The half about an older generated main is not applicable: go-anything has generated only one version |
| `shutdown_stops_the_original_after_a_bounded_drain` | ported, added | `TestParityShutdownStopsTheOriginalAfterABoundedDrain` (10 s drain, then `orig.Stop()`; the older-version half is not applicable, as above) |
| `a_signal_while_the_original_starts_reaches_it_and_stops_the_start` | ported, added | `TestParityASignalWhileTheOriginalStartsReachesItAndStopsTheStart` |
| `the_original_waits_for_the_saved_ready_request` | ported, added | `TestParityTheOriginalWaitsForTheSavedReadyRequest` |
| `the_original_is_stopped_with_its_tree_on_every_exit_and_streams_through` | ported, added | `TestParityTheOriginalIsStoppedWithItsTreeOnEveryExitAndStreamsThrough` (fix 3) |
| `routes_parse_and_overlaps_are_refused` | ported | `TestRoutesParseAndOverlapsAreRefused` (frontdoor_test.go) |
| `parameters_are_read_after_a_static_prefix_and_escaped_braces_are_not_parameters` | ported, added | `TestParityParametersAreReadAfterAStaticPrefixAndEscapedBracesAreNotParameters`: runs the generated `pathParams` with `go run` |
| `a_parameter_named_differently_at_the_same_place_is_refused` | ported, added | `TestParityAParameterNamedDifferentlyAtTheSamePlaceIsRefused` (Go error text: "cannot be routed apart" instead of "axum refuses") |
| `units_route_with_kill_switches_and_fallback` | ported, added | `TestParityUnitsRouteWithKillSwitchesAndFallback`: the generated units.go, lifted and not, is also built |

#### src/wire.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `reads_fit_the_port_types` | ported, added | `TestParityDoorReadsFitThePortTypes` (internal/codegen/parity_door_wire_test.go): `goRead` for `[]string`, `*int64` and a JSON value, and a goany round trip. The mismatched-port-type case is not applicable: a Go port's types come from the same declaration (`GoType`) |
| `a_scalar_float_under_an_untyped_declaration_keeps_nan_and_infinities` | ported, added | `TestParityDoorAFloatUnderAnUntypedDeclarationKeepsNaNAndInfinities`: an untyped value is `goany.Value`, written with `w.Value`; NaN and ±Inf come back as floats, never null |
| `writes_fit_the_port_types` | ported, added | `TestParityDoorWritesFitThePortTypes` (`schema_expr` is not applicable: goany reads a value by its tags and has no schema) |

#### src/lift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `re_recording_a_lifted_app_refreshes_its_trycmd_skips` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `a_failed_lifted_test_refresh_restores_the_exact_config` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `retry_after_a_failed_refresh_preserves_a_hand_added_skip` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `refreshed_skips_survive_stale_metadata_without_becoming_manual` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `a_recording_that_resets_state_gets_an_ignored_cases_test` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `cases_a_normalizer_rewrote_across_lines_stay_out_of_trycmd` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `a_read_of_a_system_path_is_not_an_asset` | ported | `TestAReadOfASystemPathIsNotAnAsset` (lift_test.go) |
| `stripped_lib_rs_lists_modules_as_rustfmt_orders_them` | not applicable | a stripped Rust unit's `lib.rs` module list; a stripped Go unit keeps its packages, and `StripUnit` removes only the binding files |
| `path_dependencies_are_found_transitively_under_rust` | ported, added | `TestParityPathDependenciesAreFoundTransitivelyUnderGo` (go.mod `replace` folders under go/, followed transitively; fix 4) |
| `a_glue_that_runs_the_original_is_not_pure` | ported, added | `TestAGlueThatRunsTheOriginalIsNotPure` (lift_test.go), plus `TestParityAGlueThatCallsTheFrontDoorsOriginalIsNotPure` for the "still calls `original::`" case (fix 5) |
| `a_comment_or_an_unrelated_tool_is_not_an_escape` | ported | `TestACommentOrAnUnrelatedToolIsNotAnEscape` (lift_test.go); the `"see original::run"` string is in `TestParityAMentionOfTheOriginalInACommentOrAStringIsNotACall` |
| `the_checks_trycmd_does_not_run_are_named` | not applicable | the reference's lift writes a `trycmd` cases test into the lifted Rust crate and keeps its skips; Go has no trycmd, and a lifted go-anything app is replayed by `app replay`, which the lift checklist names |
| `the_original_is_moved_away_and_always_put_back` | ported | `TestTheOriginalIsMovedAwayAndAlwaysPutBack` (lift_test.go) |
| `a_stopped_lift_is_refused_by_the_next` | ported | `TestAStoppedLiftIsRefusedByTheNextAndTwoLiftsDoNotReplayTogether` (lift_test.go) |
| `a_second_lift_does_not_replay_while_the_first_has_the_original_hidden` | ported | `TestAStoppedLiftIsRefusedByTheNextAndTwoLiftsDoNotReplayTogether` |
| `a_commit_stopped_part_way_is_finished_by_the_next_lift` | ported, added | `TestParityACommitStoppedPartWayIsFinishedByTheNextLift` (fix 6) |
| `a_missing_staged_crate_stops_the_commit_before_a_file_goes` | ported, added | `TestParityAMissingStagedModuleStopsTheCommitBeforeAFileGoes` |
| `a_retried_commit_builds_what_is_there_without_copying_again` | ported, added | `TestParityARetriedCommitBuildsWhatIsThereWithoutCopyingAgain` |
| `a_lift_the_audit_log_missed_stays_pending` | ported, added | `TestParityALiftTheAuditLogMissedStaysPending` (real `Lift` and `go build`) |
| `a_commit_whose_copy_is_gone_says_how_to_recover` | ported, added | `TestParityACommitWhoseCopyIsGoneSaysHowToRecover` |
| `a_quote_char_literal_or_a_raw_string_does_not_hide_code` | ported, added | `TestParityAQuoteRuneLiteralOrARawStringDoesNotHideCode` (in Go's lexical forms: rune literals, escapes, backquoted raw strings across lines) |
| `port_modules_follow_crate_paths` | not applicable | Rust module paths (`use crate::x`) of a port; a Go port module's packages are its folders, kept whole |
| `a_front_door_main_from_before_the_mode_guard_is_still_generated` | ported, added | `TestParityAFrontDoorMainWithOtherSpacingIsStillGenerated` and `TestParityTheLiftReplacesARespacedGeneratedMain` (internal/frontdoor/parity_door_lift_test.go; fix 7). Go front doors had the mode guard from the start, so there is no earlier form to accept |
| `lifted_routing_has_no_kill_switch` | ported, added | `TestParityLiftedRoutingHasNoKillSwitch` (internal/frontdoor/parity_door_lift_test.go) |
| `what_blocks_is_one_line_per_group_and_an_unread_file_is_a_blocker_not_silence` | ported, added | `TestParityWhatBlocksIsOneLinePerGroupAndAnUnreadFileIsABlockerNotSilence` (fixture obligations/ts-cli; the test registers the TS obligations as the binary does) |

#### src/drift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `no_drift_and_no_build` | ported | `TestNoDriftAndNoBuild` (internal/drift/report_test.go) |
| `a_build_reports_its_command_and_matches` | ported | `TestABuildReportsItsCommandAndMatches` |
| `a_changed_case_lists_its_arguments_and_diff` | ported | `TestAChangedCaseListsItsArgumentsAndDiff` |
| `port_failures_use_the_builds_replay` | ported | `TestPortFailuresUseTheBuildsReplay` |
| `new_examples_get_one_line_each` | ported | `TestNewExamplesGetOneLineEach` |
| `triple_backticks_in_a_diff_cannot_close_the_fence` | ported | `TestTripleBackticksInADiffCannotCloseTheFence` |

#### tests/obligations_fallbacks_door.rs

These are the front-door halves. Each is a real built front door: Python `py-cli` for a CLI, Node
`node-server` for a server. The tests are in `internal/frontdoor/parity_door_journal_test.go`
(build tag unix).

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_cli_front_door_journals_its_fallbacks_without_changing_anything_it_prints` | ported, added | `TestParityDoorACLIFrontDoorJournalsItsFallbacksWithoutChangingAnythingItPrints` (escaping, the first line byte for byte, statuses, bad journal paths, the original never sees the variable) |
| `a_journal_that_reached_a_mebibyte_gets_nothing_more_and_the_front_door_still_answers` | ported, added | `TestParityDoorAJournalThatReachedAMebibyteGetsNothingMoreAndTheFrontDoorStillAnswers` |
| `an_http_front_door_journals_the_request_and_its_status_and_never_a_header_or_a_body` | ported, added | `TestParityDoorAnHTTPFrontDoorJournalsTheRequestAndItsStatusAndNeverAHeaderOrABody` |
| `app_replay_does_not_hand_the_journal_variable_to_the_http_front_door_it_launches` | ported, added | `TestParityDoorAppReplayDoesNotHandTheJournalVariableToTheHTTPFrontDoorItLaunches` (`app.Replay`, which `app replay` calls) |
| `app_replay_does_not_hand_the_journal_variable_to_the_cli_front_door_it_launches` | ported, added | `TestParityDoorAppReplayDoesNotHandTheJournalVariableToTheCLIFrontDoorItLaunches` |
| `a_journal_that_is_a_pipe_is_never_opened_so_the_front_door_never_waits_for_it` | ported, added | `TestParityDoorAJournalThatIsAPipeIsNeverOpenedSoTheFrontDoorNeverWaitsForIt` |
| `a_journal_that_is_the_stream_the_front_door_prints_on_gets_nothing_added` | ported, added | `TestParityDoorAJournalThatIsTheStreamTheFrontDoorPrintsOnGetsNothingAdded` |
| `the_journal_is_created_readable_by_its_owner_only` | ported, added | `TestParityDoorTheJournalIsCreatedReadableByItsOwnerOnly` |
| `glue_that_hands_a_case_back_after_reading_stdin_journals_its_length_and_digest` | ported, added | `TestParityDoorGlueThatHandsACaseBackAfterReadingStdinJournalsItsLengthAndDigest` (Go glue calling `original.RunWithStdin`) |

The obligations half of the same file is not this area. These parts read the journal back with
`obligations fallbacks --json`:

- `a_cli_front_door_journals_...`: the reader's counts (`lines`, `distinct`, `refused`, `kind`, and one distinct entry for a repeated fallback).
- `an_http_front_door_journals_...`: the reader's `kind`, `lines` and `refused`.
- `glue_that_hands_a_case_back_...`: the reader's `lines` and `recorded`, for a line with a stdin.

#### Counts (slice `door`)

| | |
| --- | --- |
| ported, already in the repository | 13 |
| ported, added by this slice | 46 (46 pass, 0 PENDING) |
| not applicable | 10 |
| missing | 0 |

69 tests in all: front_door 16, front_door_http 10, wire 3, lift 25, drift 6, obligations_fallbacks_door 9.

#### Fixes

1. `internal/frontdoor/cli.go` (generated `original/original.go` of a CLI): on Windows, when
   `PYTHONIOENCODING` is unset and the program's name is `python`, `python3` or `py` in any case,
   the fallback sets `PYTHONIOENCODING=utf-8`. Found by
   `TestParityGeneratedFallbackMatchesPythonStemsCaseInsensitively`.
2. `internal/frontdoor/http.go` (generated server `original/original.go`): connections to the
   original are wrapped so that each read gives up after 60 s (`idleConn`, `readTimeout`). Before,
   only the response headers were bounded, so a body that stalled hung the proxy. Found by
   `TestParityTheFrontDoorProxiesWithAReadTimeout`.
3. `internal/frontdoor/http.go`: when the original exits during the start, its process group is
   killed before the retry or the failure. Before, this was the only way out of the start that left
   children running. Found by
   `TestParityTheOriginalIsStoppedWithItsTreeOnEveryExitAndStreamsThrough`.
4. `internal/lift/commit.go` (`localReplaces`, `pathDependencies`) and `internal/lift/run.go`: the
   lift stages, strips and commits the modules that the units and the app require from a folder
   under go/ through `replace`, followed transitively. Before, a unit with such a dependency could
   not build in the stage. Found by `TestParityPathDependenciesAreFoundTransitivelyUnderGo`.
5. `internal/lift/escape.go`: the scan fails a file that calls the front door's `original` package,
   under whatever name the file imports it ("still calls `original.`: answer the case in Go"). A
   comment or a string that mentions it does not fail. Found by
   `TestParityAGlueThatCallsTheFrontDoorsOriginalIsNotPure`.
6. `internal/lift/commit.go` (new) and `internal/lift/run.go`: the lift commits through a journal,
   `go/lift-commit.json`, as the reference does. It checks that every checked copy exists before it
   removes anything, saves the removed files first, marks the copy done, then builds. The journal
   and the stage are removed only once the audit log has the lift; otherwise the next `app lift`
   finishes the commit. Before, a lift that stopped part way left go/ half copied. Found by the five
   commit tests listed above.
7. `internal/frontdoor/lifted.go` (`IsGeneratedMain`, used by `LiftApp` and `internal/lift/run.go`):
   main.go counts as generated when it matches the generated one ignoring spacing, as the
   reference's `same_code` does. Before, the match was exact. Found by
   `TestParityTheLiftReplacesARespacedGeneratedMain`.

#### PENDING

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

None.

#### Note for the docs

`docs/whole-apps.md` ("Not built yet") still says no `app lift` command is registered, but
`internal/cli/cmd_lift.go` registers one. Nothing in this slice changed that; it is for whoever
owns the docs.

### 3.6 app shadow (slice `shadow`, `internal/appshadow`)

#### src/app_shadow.rs

| Reference test | Status | Go test or reason |
|---|---|---|
| answers_compare_by_status_headers_and_body_as_shapes | ported, added | TestParityShadowAnswersCompareByStatusHeadersAndBodyAsShapes (internal/appshadow/parity_shadow_unit_test.go) |
| a_header_the_original_varied_on_is_checked_for_presence_only | ported, added | TestParityShadowAHeaderTheOriginalVariedOnIsCheckedForPresenceOnly (internal/appshadow/parity_shadow_unit_test.go) |
| the_build_gets_both_sinks_and_no_database_commands | ported, added | TestParityShadowTheBuildGetsBothSinksAndNoDatabaseCommands (internal/appshadow/parity_shadow_unit_test.go) |
| kept_inputs_carry_no_credentials | ported, added | TestParityShadowKeptInputsCarryNoCredentials (internal/appshadow/parity_shadow_unit_test.go) |
| a_build_that_does_not_start_leaves_no_scratch_folder | ported, added | TestParityShadowABuildThatDoesNotStartLeavesNoScratchFolder (internal/appshadow/parity_shadow_unit_test.go) |
| a_mismatch_names_the_request_by_method_and_path_hash | ported, added | TestParityShadowAMismatchNamesTheRequestByMethodAndPathHash (internal/appshadow/parity_shadow_unit_test.go) |

#### tests/http.rs

| Reference test | Status | Go test or reason |
|---|---|---|
| shadow_answers_with_the_original_and_logs_the_build_mismatch_as_a_shape | ported, added | TestParityShadowAnswersWithTheOriginalAndLogsTheBuildMismatchAsAShape (internal/appshadow/parity_shadow_e2e_test.go; node, testdata/fixtures/app/http/ts) |
| shadow_names_a_request_the_original_did_not_answer | ported, added | TestParityShadowNamesARequestTheOriginalDidNotAnswer (internal/appshadow/parity_shadow_e2e_test.go; python3) |

#### tests/effects.rs

| Reference test | Status | Go test or reason |
|---|---|---|
| shadow_lets_the_original_mail_once_and_sends_the_build_mail_to_a_sink | ported, added | TestParityShadowLetsTheOriginalMailOnceAndSendsTheBuildMailToASink (internal/appshadow/parity_shadow_e2e_test.go; python3, a counting SMTP server) |

`tests/tools.rs` and `tests/cli_help.rs` have no assertion about `app shadow`, so there is
nothing to port from them. To check the wiring, two CLI tests were added that port no reference
test: TestParityShadowCLIHelpAndRefusals and
TestParityShadowCLIPrintsTheMismatchAsAShapeAndExitsOne (internal/cli/parity_shadow_cli_test.go).
They cover the help text, the missing `--build`, a missing recording, `--requests 0`, and one
shadowed request with the output that main.rs prints and exit code 1.

#### Counts

| Ported already | Added (pass) | Added (PENDING) | Not applicable | Missing |
|---|---|---|---|---|
| 0 | 9 | 0 | 0 | 0 |

(Plus 2 CLI tests that have no reference test.)

#### Fixes

There are no fixes to existing code: the command is new. New code: internal/appshadow
(shadow.go, http.go), internal/cli/cmd_appshadow.go, and the additive exports
internal/apphttp/shadow_export.go and internal/app/shadow_export.go.

#### PENDING

Closed by the PENDING pass of 2026-12-04: every test below now passes. Kept as the record of what differed.

None.

## 4. What is still open, by owner

Nothing. The pass of 2026-12-04 built library front doors (`app front-door --library`,
DECISIONS 17), `app record --sandbox`, the reaper that stops a cancelled call's cases
(DECISIONS 14), gate's knowledge of generated files by location (DECISIONS 16) and the Ruby, PHP
and C kept reasons; the nine tests this section listed, and the stale-generated-files test, pass.

## 5. Counts

Every reference test of the modules above, once. The three `app shadow` end-to-end tests of
`tests/http.rs` and `tests/effects.rs` are counted under 3.6 only.

| Slice | Reference tests | Ported, already | Ported, added (pass) | PENDING | Not applicable | Missing |
| --- | --- | --- | --- | --- | --- | --- |
| 3.1 `src/app.rs` | 52 | 19 | 32 | 0 | 1 | 0 |
| 3.2 app end to end | 67 | 36 | 30 | 0 | 1 | 0 |
| 3.3 http | 69 | 23 | 34 | 0 | 12 | 0 |
| 3.4 effects and mime | 77 | 10 | 66 | 0 | 1 | 0 |
| 3.5 front door, wire, lift, drift | 69 | 13 | 46 | 0 | 10 | 0 |
| 3.6 app shadow | 9 | 0 | 9 | 0 | 0 | 0 |
| **All** | **343** | **101** | **217** | **0** | **25** | **0** |

Plus one test that ports no reference test: the stale-generated-files test of section 2 (passes since 2026-12-04; was PENDING,
gate), and two `app shadow` command tests (`internal/cli/parity_shadow_cli_test.go`).

Tests that skip on a machine without the tool: the Java subtests (no JDK here), and every
end-to-end test without `python3`, `node`, `sh` or the language's toolchain.

## Review of the not-applicable rows (2026-12-04)

Every row marked not applicable was read again against go-anything as it is now, with Java,
Kotlin, C#, PowerShell and Rust as source languages and M2 to M4 built. A row with a Go
counterpart (a Go-side check, a codegen rule, a language-plugin rule, a CLI behaviour, or Rust in
place of Go as a source) was ported, the behaviour implemented where it was missing, and its
reason replaced by the Go test; the rows that stay not applicable say what the reference test
checks and why go-anything has no such thing. Android and wasm rows are another session's and
were not reviewed. The decisions are DECISIONS.md 25 to 27; the fixes are named in the rows.

In this file: 7 rows ported (6 new tests, 1 found already ported), 25 stay not applicable.

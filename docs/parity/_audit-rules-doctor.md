# Parity: audit, rules, doctor

Slice `audit-rules-doctor`: the reference tests of `src/audit.rs`, `src/rules.rs` (their
`#[cfg(test)]` modules), `tests/audit.rs`, `tests/rules.rs` and `tests/doctor.rs`, and a comparison
of the three modules as a whole. The reference is rust-anything 5.1.1 (`.ref/rust-anything`), read
and never run. Every "ported" Go test below was run on 2026-12-02/03 (macOS arm64, Go 1.27.4).

Status words: **ported-already** (a Go test existed before this pass), **ported** (written in this
pass), **n/a** (Rust-specific, or a later milestone: the reason is given), **PENDING** (the
behavior lives in another area; the Go test is skipped with a `PENDING:` line).

Count: 44 reference tests. 3 ported-already, 24 ported, 16 n/a, 1 PENDING (plus 2 more `PENDING`
Go tests for the halves of ported tests, see below).

## src/audit.rs (7 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `utc_is_iso_8601_to_the_second` | ported-already | `audit.TestUTCIsISO8601ToTheSecond` |
| `a_torn_line_is_closed_before_the_next_entry_and_read_skips_it` | ported | `audit.TestATornLineIsClosedAndEverythingBeforeItStaysAsWritten` (bytes before the torn line kept, both entries read, one unreadable); the older `TestATornLastLine...` stays |
| `a_commit_that_is_not_ascii_is_shown_without_a_panic` | ported | `audit.TestACommitThatIsNotASCIIIsShownWhole`. It failed first: the commit was cut at 12 bytes, in the middle of a character. Fixed in `audit.Text`. |
| `an_entry_waits_for_a_writer_holding_the_log` | ported | `audit.TestAnEntryWaitsForAWriterHoldingTheLog` (unix; `flock` held by the test, a half line written, `Append` must wait). Checked by turning the lock off: the test then fails. |
| `gate_entries_name_the_failed_checks_and_count_cases` | ported | `audit.TestGateEntriesNameTheFailedChecksAndCountCases` (summary text and the JSON shape: `gate.failed`, `cases`, no `forced` key) |
| `a_forced_switch_says_so_and_the_map_skips_gates` | ported | `audit.TestAForcedSwitchSaysSoAndTheMapSkipsGates` (forced, already on, `--only`, off, wire, `LastSwitch` by directory and by unit) |
| `lift_summary_uses_singular_for_one_unit` | ported | `audit.TestLiftSummaryUsesSingularForOneUnit`. It failed first: `(1 unit(s))`. Fixed in `audit.Summary`. |

## tests/audit.rs (4 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `enable_and_disable_append_one_entry_each_and_never_rewrite_the_log` | PENDING | `cli.TestEnableAndDisableAppendOneEntryEachAndNeverRewriteTheLog` is skipped: `enable` and `disable` are not registered (Switching area, M2). What the test pins about the entries (fields and names, omitted when empty, time to the second in UTC, version, commit, earlier lines kept, no user name, email or absolute path) is ported against the audit package: `audit.TestSwitchEntriesHaveTheReferencesFieldsAndNoPersonalData`. |
| `log_reads_an_empty_repository_without_writing_anything` | ported | `cli.TestLogReadsAnEmptyRepositoryWithoutWritingAnything` (through the cobra root: `--json` has `entries: []` and `unreadable: 0`, the text, nothing written, a missing folder is an error) and `audit.TestReadOfARepositoryWithoutALogWritesNothing` |
| `log_shows_forced_switches_and_map_shows_the_last_switch_per_port` | ported (the `log` half) | `cli.TestLogShowsForcedSwitchesAndSkipsATornLine` (FORCED, module dir, functions, a module folder reads its repository's log with the same text, a torn last line is skipped and counted and the next entry stays whole). The `map` half: `cli.TestMapShowsTheLastSwitchPerPort` is skipped, PENDING: `map` and `internal/portmap` do not exist (Fuzz, report, map area, M2); `audit.LastSwitch`, which it calls, is tested. |
| `the_log_tool_reads_the_same_entries` | n/a | MCP `log` tool: M3 (`mcp`) |

## src/rules.rs (5 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `rules_are_bullets_and_anything_else_is_kept_as_written` | ported-already | `rules.TestParseBulletsAndAnythingElseIsKeptAsWritten` + `TestAddAppendsAndCollapsesWhitespace`; also `rules.TestLoadReadsBulletsAndAnAddKeepsTheRestOfTheFile`, which does it through `Load` as the reference does |
| `a_rule_written_by_hand_is_read_whole` | ported | `rules.TestAHandWrittenRuleIsReadWholeAndAddSkipsIt` (the old `TestParseReadsAWrappedRuleWhole` covered the parse half only) |
| `rules_added_at_once_are_all_kept` | ported-already | `rules.TestRulesAddedAtOnceAreAllKept` (50 rounds, two goroutines) |
| `a_new_apps_section_names_its_own_rules_file` | n/a | a new app keeps its rules with its spec (`spec::is_new_app`, `spec::RULES`): `new` and `spec` are M3 |
| `no_rules_no_section` | ported | `rules.TestNoRulesNoSection`. `Section` did not exist; added (see Differences). `rules.TestSectionCarriesTheRulesAsBullets` pins its text. |

## tests/rules.rs (5 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `rules_are_added_once_and_listed` | ported | `rules.TestARuleGivenTwiceIsAddedOnce` and, through the command line, `cli.TestRulesCommandAddsOnceAndListsAsJSON` (`added`, `rules`, `skipped`, header, the rule once, listing) |
| `a_missing_folder_is_named_and_nothing_is_created` | ported | `rules.TestAMissingFolderIsNamedAndNothingIsCreated` and `cli.TestRulesCommandNamesAMissingFolderAndCreatesNothing` (`no folder <path>`, for a listing and for an add, nothing created) |
| `a_crate_folder_adds_to_its_repository_and_task_md_carries_the_rules` | ported (the rules half) | `rules.TestAPortModuleAddsToItsRepositoryAndReadsItsRules` (adds to the repository, none in the module folder, `Load` equal for both, same `Section`). The half about `go::task` writing the section before `## Loop` is n/a: the `go` command and its agent prompt are M3. |
| `empty_rules_hint_includes_passed_folder_unless_dot` | ported | `cli.TestRulesCommandHintNamesTheFolderUnlessDot` (a folder with a space is quoted; `.` prints only `rules --add`) and `cli.TestRulesEmptyHintOmitsDotAndQuotesSpaces` (the reference's `src/main.rs` unit test of the same text) |
| `a_native_shell_can_run_the_printed_rule_command` | n/a | runs `cmd.exe` and `powershell.exe`: Windows only, and this pass had no Windows machine. The words it prints are ported and checked as strings: `cli.TestMiscCLIWordForTheFoldersOfTheWindowsShellTest`, `cli.TestMiscCLIWordQuotesForEachShell` (the cases of `app.rs` `a_path_in_a_hint_survives_being_pasted`). Not run in a Windows shell. |

## src/doctor.rs (20 tests)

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
| `adb_is_a_row_of_its_own_and_never_required` | n/a | Android: M5 (`android*`) |
| `missing_build_tools_name_the_sdkmanager_fix` | n/a | Android: M5 |
| `php_requires_the_ffi_extension_and_stays_optional` | n/a | PHP is a source language: M5. What it says about any optional runtime (outdated, names the minimum, has a fix, stays optional) is ported: `doctor.TestAnOldOptionalRuntimeIsOutdatedAndStaysOptional`. |
| `install_md_names_the_runtime_minimums_doctor_checks` | ported | `doctor.TestInstallMdNamesTheRuntimeMinimumsDoctorChecks` (reads `docs/install.md`: Go, python3 and node minimums as `doctor` has them; a runtime added to `doctor` without the doc fails it) |

## tests/doctor.rs (3 tests)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `doctor_json_lists_every_check_with_a_fix_for_each_problem` | ported | `cli.TestDoctorJSONListsEveryCheckWithAFixForEachProblem` (JSON shape: status set, `fix` a string exactly when the status is not `ok`, otherwise `null`; `&&` not escaped), `cli.TestDoctorOnThisMachine` (the real checks through the cobra root: every check named, exit code 1 exactly when a required check is not ok) and `cli.TestDoctorCommandExitCodeForARequiredProblem`. Without `mcp server`/`sandbox`/the runtimes of other languages: see Differences. |
| `doctor_reports_whether_php_has_the_ffi_extension` | n/a | PHP: M5. The shape of the test (scripts standing in for the programs, the real binary, the real runner) is ported for the runtimes `doctor` has: `doctor.TestTheRealRunnerAgainstScriptsOnPath` (an outdated optional python3 does not fail the report and is marked `(optional)`; without `go` the report fails and `cgo` says to install Go first). |
| `the_faq_covers_swift_in_its_runtime_and_error_tables` | n/a | Swift, and `docs/faq.md`: M5 |

## Differences found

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
| `log --json` escapes `&`, `<`, `>` (`printJSON` in `cmd_gate.go`) | finding, not mine: `cli.TestLogJSONDoesNotEscapeMarkup` is skipped `PENDING` while it does (it runs again once `printJSON` stops escaping) |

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
| rows for the other source languages: ruby, java, javac, kotlinc, php (with the FFI check), dotnet, pwsh, swiftc, wasm-bindgen, and the Android rows (NDK, adb, build-tools, Rust targets) | left: M5. Each lands with its language. |
| `cc` as a row | not needed: `cgo` builds and runs a program, which proves the compiler better than `cc --version` |
| `mcp server` row (required): starts `<exe> mcp`, asks `initialize` and `tools/list`, expects both in 10 s | left: M3 (`mcp`) |
| agent rows (required, per agent found: `<agent> mcp`, `<agent> skill`) and the `agents` rows when none is found or HOME is unset; `Entry`, `entry_state`, `skill_state`, `read_entry` for Claude, Codex (TOML), Cursor, Gemini, OpenCode | left: M3 (`setup`) |
| `sandbox` row (bubblewrap or sandbox-exec, for `record --sandbox`) | left: M2 round 2 (`process`, `--sandbox`); the row needs `process::sandbox_ready` |
| `wasm32-unknown-unknown` row | left: the wasm bridge milestone. Go builds `GOOS=wasip1` with the toolchain, so the row may need no counterpart. |
| the `node` detail adds `; works, but `profile` through `npx` or `npm run` may need Node 24` below Node 24 | left: M3 (`profile`) |
| the reference probes in parallel (threads) and with a 60 s limit; ours one after the other, 2 minutes | kept: the whole report takes about 1 s here; the fake runner of the tests is not for concurrent use |
| the required set: reference `cargo`, `mcp server`, each agent's setup; ours `go` 1.25, `gofmt`, `cgo` | intended: Go is the target; `python3`, `node`, `staticcheck`, `govulncheck` optional |
| `docs/install.md` says Windows cgo can use the Visual Studio Build Tools with the C++ workload | finding for the docs area, not checked on Windows: cgo is documented to need a gcc-compatible compiler (MinGW-w64, clang). The Windows fix in `doctor` repeats the sentence as it is. |

## Where the tests are

`internal/audit`: `audit_test.go` (before), `audit_parity_test.go`, `audit_switch_test.go`,
`audit_lock_unix_test.go`. `internal/rules`: `rules_test.go` (before), `rules_parity_test.go`.
`internal/doctor`: `doctor_test.go` (before), `doctor_parity_test.go`. `internal/cli`:
`cmd_misc_test.go` (the `rules` and `doctor` commands), `parity_log_test.go` (the `log` command).

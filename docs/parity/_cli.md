# Test parity: the `cli` slice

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

## tests/error_messages.rs

`record --messages`: without it a port that throws the recorded class with another message
passes `diff` and the verdict says messages were not compared; with it that port fails.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `napi_ports_are_held_to_the_recorded_message_only_with_messages` | ported, PENDING | `TestParityCLIMessagesTSPortIsHeldToTheRecordedMessageOnlyWithMessages`. Passes: class-only verdict 2/0, `--messages` saved in `go-anything.json` and `recorded-from.json`, the wrong message fails 1/1, the recorded message passes 2/0, `--no-messages` goes back. PENDING: `diff --json` has no `comparison.unchecked_messages`, `diff` does not print "error messages not compared: 1 recorded error checked by class only" (it prints "errors compared by class (record --messages compares messages too)" with no count), `diff --json` has no `schema`. |
| `python_ports_are_held_to_the_recorded_message_only_with_messages` | ported, PENDING | `TestParityCLIMessagesPythonPortIsHeldToTheRecordedMessageOnlyWithMessages`, same flow and same difference. |
| `the_ruby_driver_compares_messages_when_asked` | not applicable | Ruby is a source language of M5. |
| `the_php_driver_compares_messages_when_asked` | not applicable | PHP, M5. |
| `the_powershell_driver_compares_messages_when_asked` | not applicable | PowerShell, M5. |
| `the_java_driver_compares_messages_when_asked` | not applicable | Java, M5. |
| `the_csharp_driver_compares_messages_when_asked` | not applicable | C#, M5. |

## tests/error_resolution.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `csharp_error_resolution_matches_qualified_and_nested_exceptions_and_falls_back` | not applicable | C# driver (`DriverCodec.Error`), M5. |
| `php_error_resolution_matches_namespaced_throwables_and_falls_back` | not applicable | PHP wrapper (`Codec::error`), M5. Python and TS/JS rebuild the error class from its name in the generated wrapper; `internal/codegen` and `internal/harness` tests cover that. |

## tests/diff_before_build.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `unbuilt_ts_napi_crate_reports_run_build_first` | ported | `TestParityCLIUnbuiltTSModuleReportsRunBuildFirst`: bridge a TS unit, `record`, then `diff` answers exactly "no built library in <dir>/build (run `go-anything build <dir>` first)". The `bench` and `fuzz` assertions wait for those commands (M2 round 1). |
| `unbuilt_ts_wasm_crate_reports_run_build_first` | not applicable | The wasm bridge (`GOOS=wasip1`) is a later milestone; `kind` is `cshared` only. |
| `unbuilt_python_crate_reports_run_build_first` | ported | `TestParityCLIUnbuiltPythonModuleReportsRunBuildFirst` (hand-written manifest and recording, no runtime needed). `bench` half: M2 round 1. |
| `unbuilt_go_crate_reports_run_build_first` | not applicable | Go is not a source language here (the last milestone has Rust as one, M5). |
| `a_port_that_exits_zero_does_not_reuse_the_previous_green_verdict` | ported | `TestParityCLIAPortThatExitsZeroDoesNotReuseThePreviousGreenVerdict`: a correct TS port passes 2/2, then a port that calls `os.Exit(0)` fails 0/2 and `diff` exits non-zero. The message differs by design: the reference's driver writes one result file per run and says "wrote no result this run"; go-anything's drivers answer case by case, start a new driver after a dead one and show the unanswered cases as "the process ended before it answered". The test asserts that text. |
| `a_port_must_throw_the_recorded_error_class_and_never_panic` | ported, PENDING | `TestParityCLIAPortMustThrowTheRecordedErrorClassAndNeverPanic` (TS/JS): the exact port 3/0, always `TypeError` 1/2, plain `Error` 2/1, a Go `panic` 1/2, and a recording without error classes lets any non-panic throw agree, 3/0. The wasm-trap case is not applicable. PENDING: `diff --json` has no `untyped_errors` and `diff` has no note "... carry no error class ..." for a legacy recording. |
| `diff_refuses_a_library_older_than_the_port_for_every_kind` | ported, PENDING | `TestParityCLIDiffRefusesALibraryOlderThanThePort` for Python and TS/JS (a built library, `build/lib*.dylib` or `.so`, older than `port/port.go`). PENDING: `harness.checkBuilt` only looks for the file, so `diff` loads the stale library; the reference refuses with "<lib> is older than the crate's sources, so diff would test the previous port; run `go-anything build <dir>` first". The wasm, Go, C, Java, Kotlin, Ruby and "split" (Cargo path dependency) shapes are not applicable (M5, or Cargo-specific). |
| `a_fuzz_run_that_compared_nothing_is_not_reported_as_a_pass` | not applicable | `fuzz`, M2 round 1. |

## tests/diff_missing_folder.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `diff_on_a_missing_folder_says_to_run_bridge_first` | ported, PENDING | `TestParityCLIDiffOnAMissingFolderSaysToRunBridgeFirst`. Passes: the error names the folder and does not say to `record`. PENDING: it says "<dir> is not a port module made by `go-anything bridge`: open <dir>/go-anything.json: ..." (`core.ReadManifest`), not "run `go-anything bridge` first". |
| `diff_on_a_crate_without_cases_still_says_to_record_first` | ported | `TestParityCLIDiffOnAModuleWithoutCasesStillSaysToRecordFirst`: a manifest and no `cases.jsonl` says "run `go-anything record` first" and not to bridge. |
| `diff_on_a_recorded_and_built_c_unit_says_windows_has_no_fork` (Windows only) | not applicable | C is a source language of M5; the C driver forks per case. |

## tests/missing_crate.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `disable_on_a_missing_folder_says_to_bridge_first` | not applicable | `enable`/`disable`, M2 round 1 (switching). The same promise on the commands that exist: `TestParityCLIEveryCommandOnAMissingFolderNamesItAndSaysToBridgeFirst` (`diff`, `build`, `record`, `gate`; PENDING, same difference as above). |
| `report_takes_resolve_from_like_bench_and_fuzz` | not applicable | `report`, `bench`, `fuzz` and `--resolve-from`, M2 round 1. |
| `report_on_a_missing_folder_says_to_bridge_first` | not applicable | `report`, M2 round 1. |
| `shadow_on_a_missing_folder_says_to_bridge_first` | not applicable | `shadow`, M2 round 1. |
| `a_folder_without_a_manifest_still_names_the_manifest` | ported, PENDING | `TestParityCLIAFolderWithoutAManifestStillNamesTheManifest`, on `diff`, `build`, `record`, `gate` (the reference used `disable`). Passes: the error names `go-anything.json`. PENDING: no "run `go-anything bridge` first". |
| `enable_partial_without_cases_says_to_record_first` | ported, PENDING | `TestParityCLIDiffWithoutCasesNamesTheFileAndSaysToRecordFirst` (`diff` reads `cases.jsonl` straight away like `enable --partial` does). Passes: "run `go-anything record` first", not a bare file error. PENDING: it says "no recording in <dir>", the reference "no cases.jsonl in <dir>" (`core.ReadCases`). |
| `bench_and_report_reject_zero_min_ms` | not applicable | `bench`, `report`, M2 round 1. |
| `bench_on_missing_resolve_from_names_the_folder` | not applicable | `bench` and `--resolve-from`, M2 round 1. |

## tests/json_output.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `version_json_lists_the_schema_of_every_output` | ported, PENDING | `TestParityCLIVersionJSONListsTheSchemaOfEveryOutput`, for the commands that exist (`gate`, `diff`, `selftest`, `error`; `map`, `report`, `enable`, `disable` are not built). PENDING: `--version --json` is "unknown flag: --json", and `--version` prints "go-anything version 0.0.0-dev" (cobra's default), the reference "go-anything <version>". |
| `map_says_which_units_are_on_and_which_port_version_it_saw` | not applicable | `map`, `enable`, `disable`: M2 round 1. |
| `a_failure_under_json_is_json_on_stdout` | ported, PENDING | `TestParityCLIAFailureUnderJSONIsJSONOnStdout`, through `Execute` (the exit status a shell sees) for `gate --json` and `diff --json` on a missing module. Passes: stderr holds the error, a plain `gate` leaves stdout empty. PENDING: the status is 1 (reference 2), stdout is empty (reference: `{"schema": "go-anything/error@1", "error": {"code": "not_bridged", "message": ...}}`), stderr starts with "go-anything: " (reference "error: "). |

## tests/cli_help.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `website_cli_help_matches_the_binary` | not applicable | Compares the binary's help with `website/content/cli-help.json`; the website is not carried over. What carries over, the walk, is `TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands` (passes): every command's `--help` works, names the command, and lists exactly the subcommands the command has (cobra's own `completion` and `help` left out, as the reference leaves out `help`). |

## tests/tools.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `every_tool_parameter_has_a_cli_option_and_back` | not applicable | The MCP server, M3 (`mcp`). |
| `bridge_help_names_the_bindings_and_accepts_a_source_file` | ported, PENDING | `TestParityCLIBridgeHelpNamesTheBindingsAndAcceptsASourceFile`, command-line half: `bridge --help` names cgo, ctypes and koffi (the Go counterparts of the reference's napi-rs, PyO3, cgo, ...). PENDING: nothing says the unit may be "a source file inside a unit" (`bridge`'s arguments have no description). That a source file is accepted is exercised by the bridge calls of the other parity tests (`src/guard.ts`, `check.ts`). The MCP tool description half is M3. |
| `docs_tools_md_matches_the_tool_list` | not applicable | `docs/tools.md` is generated from the MCP tool list, M3. |
| `app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools` | not applicable | `app`, M4. |
| `replay_timeout_says_its_default_is_the_one_record_saved` | not applicable | `app replay`, M4. |

## Counts

| | Reference tests |
| --- | --- |
| Total | 37 |
| Ported already (before this pass) | 0 |
| Ported in this pass | 14 (4 pass, 10 end in PENDING) |
| Not applicable | 23 (M5 source languages and Windows C: 9; the wasm bridge: 1; `bench`, `fuzz`, `report`, `shadow`, `enable`, `disable`, `map`, `--resolve-from`: 8; MCP, M3: 2; `app`, M4: 2; the website: 1) |
| Missing still | 0 |

Go tests written: 16 in `internal/cli/parity_{support,messages,diff,json}_test.go` (the support
file holds the helpers; every identifier starts with `pcli` so other slices' files cannot collide).
5 pass and 11 skip as PENDING. They are the 14 ported reference tests above plus two extras that
apply a reference promise to the commands that exist: `TestParityCLIEveryCommandOnAMissingFolderNamesItAndSaysToBridgeFirst`
(PENDING) and `TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands` (passes).

## PENDING findings, by owner

| Difference | Owner | Reference |
| --- | --- | --- |
| A folder with no manifest: "is not a port module made by `go-anything bridge`: open ..." instead of "run `go-anything bridge` first" (`diff`, `build`, `record`, `gate`) | core (`ReadManifest`) | `src/enable.rs:144`, `src/bridge.rs:757`, `src/card.rs:111`, `src/shadow.rs:25` |
| A module with no `cases.jsonl`: "no recording in <dir>" instead of "no cases.jsonl in <dir>" | core (`ReadCases`) | `tests/missing_crate.rs` `enable_partial_without_cases_says_to_record_first` |
| `diff` verdict: no `comparison.unchecked_messages`, no "error messages not compared: N recorded errors checked by class only" line, no `schema` in `--json` | bridge/harness (`cmd_bridge.go`, `recording`) | `src/recording.rs:753-831`, `src/state.rs:23` |
| `diff` of a recording without error classes: no `untyped_errors`, no "carry no error class" note | bridge/harness | `src/harness.rs:125-128`, `:1918-1923` |
| `diff` does not refuse a library older than the port's sources | bridge/harness (`checkBuilt`) | `src/harness.rs:1136-1975` |
| `--version --json` not supported; `--version` prints "go-anything version X" | cli (`root.go`) | `src/main.rs:1244-1267` |
| A failure under `--json`: exit 1, nothing on stdout, "go-anything: ..." on stderr; the reference exits 2, prints `rust-anything/error@1` JSON with a `code` and keeps "error: ..." on stderr | cli (`root.go`, `Execute`) | `src/main.rs:1188-1281` |
| `bridge --help` does not say the unit may be a source file inside a unit | bridge/harness (`cmd_bridge.go`) | `src/main.rs:77` |

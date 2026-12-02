# Parity with rust-anything: obligations, the core

The reference is `src/obligations/` (42,000 lines in rust-anything 5.1.1). This file is for the
sessions that build the rest: it says what the first session ported, what each reference test
became, and what is left, with the reference files. The Go tests are in `internal/obligations/`
(`ledger_test.go`, `registry_test.go`, `closure_test.go`, `seam_test.go`, `env_test.go`) and
`internal/cli/cmd_obligations_test.go`.

## What is built

| Reference | go-anything | Notes |
| --- | --- | --- |
| `mod.rs`: families, states, `Obligation`, `Ledger`, ids, dedupe, `~2`, `assemble`, the completeness rule, `text`, `write` | `obligations.go`, `ledger.go` | the rule is a pure function (`completeness`), tested without a file |
| `facts.rs` | `facts.go` | `FileFacts` |
| `surface.rs` | `surface.go` | `Surface`, `Found`, `UnresolvedInFile`, and the **detector interface** (below) |
| `ts_file.rs` | `readts.go` | tree-sitter instead of oxc; the exported functions still come from `lang/ts` |
| `py_file.rs` | `readpy.go` | `__all__` is read here (`lang/python`'s reader is not exported) |
| `closure.rs` | `closure.go` | imports followed through `lang.Analyzer.Scan`; aliases through `lang/ts.NearestAliases` |
| `gaps.rs` | `gaps.go` | UI files, files of another language, skipped folders, symlinked folders and files, Cython |
| `ts/env.rs`, `python/env.rs` | `ts/env.go`, `python/env.go` | the worked examples: literal names, aliases, destructuring, `os.getenv`, writes, launched processes |

## Differences from the reference, on purpose

- A family is covered per detector: `Detector.Families()`. The reference has one detector per
  language that covers all four surface families, so "no detector" meant "the language has none".
  Here a family no registered detector lists is `unknown` ("no <family> detector for <language>
  yet"), also in Python and TS/JS, and `detectors` lists the detectors that cover it by name, then
  the libraries they recognised.
- `shape` is `cli` when a `package.json` declares `bin` or a Python manifest declares scripts or a
  package has a `__main__.py`, else `library`. The reference takes it from `whole_app` (M4), which
  also knows `server`; `has_server` is never true yet, so a route family reads `none-found` only
  because no route detector is registered (then it reads `unknown`).
- `go/OBLIGATIONS.json`, schema `go-anything/obligations@1`, `go/` as the folder.

## Left for the next sessions

Each with its reference files (`src/obligations/` unless said):

1. **TS detectors**, one file each under `internal/obligations/ts/`: commander and the other
   argument parsers (`ts/cli.rs`, `ts/manual.rs`), routes (`ts/routes.rs`, `ts/mounts.rs`), the
   rest of `ts/env.rs` (`require("process")`, dynamic imports, `hono/adapter`), packages the
   detectors do not know (`ts/packages.rs`, `ts/imports.rs`: they fill `Surface.UnknownPackages`),
   process/argv leaks (`ts/leaks.rs`), constants and strings (`ts/constants.rs`, `ts/strings.rs`),
   tests in `ts/tests.rs`, `ts/leak_tests.rs`.
2. **Python detectors**, under `internal/obligations/python/`: click, argparse, typer
   (`python/click.rs`, `argparse.rs`, `typer.rs`, `argv.rs`), routes and mounts (`python/routes.rs`,
   `mounts.rs`), `BaseSettings` classes (the rest of `python/env.rs`), packages (`python/packages.rs`,
   `libs.rs`), scope and expansion (`scope.rs`, `expand.rs`, `hand.rs`, `leak.rs`), manifest entry
   points and scripts (`python/manifest.rs`: only a yes/no `has_cli` is read here), config
   (`python/config.rs`), tests in `python/tests.rs`.
3. `obligations --evidence` (`evidence/`: `bindings.rs`, `cli.rs`, `lens.rs`, `mod.rs`, `routes.rs`,
   `sources.rs`, `unit.rs`), `obligations --check`, `waive`, `attest`, `fallbacks`
   (`standing/`: `act.rs`, `adr.rs`, `decisions.rs`, `mod.rs`, `wildcard.rs`), and the MCP tools
   `obligations_check` and `obligations_fallbacks` (`src/mcp.rs`). The reading of ADRs and size
   decisions that `gate` needs is in `internal/gate/decisions.go` and may move to
   `internal/obligations/standing` when this lands.
4. `manifest_targets` of `gaps.rs` (a `package.json` target that no source backs) and
   `importable_tests` (a Python `test/` subpackage that is importable): not ported.
5. `whole_app` (M4) for `shape` and `has_server`; `python/manifest.rs` for CLI entry points.
6. Languages other than Python and TS/JS: `lang/*` (M5). The registry answers `unknown` for them
   (`no error-path detector for Ruby yet`, `the Ruby scan lists exported functions only...`).

## The tests of the reference

`ported`: the Go test. `later`: belongs to a detector or to `evidence`/`standing` and goes to the
session that builds it. `n/a`: needs a language or milestone that is not there.

### tests/obligations.rs

| Reference test | Status | Go test |
| --- | --- | --- |
| `exports_are_listed_with_stable_ids_sites_and_units` | ported | `TestExportsAreListedWithStableIDsSitesAndUnits`, `TestAnIDHoldsNoLineNumber` |
| `class_methods_are_exports_and_a_class_without_methods_is_one_itself` | ported | `TestClassMethodsAreExportsAndAClassWithoutMethodsIsOneItself` |
| `every_raise_site_of_an_export_is_an_error_path` | ported | `TestEveryRaiseSiteOfAnExportIsAnErrorPath`, `TestAnAnonymousFunctionAddsNoOwner...` |
| `python_error_paths_are_listed_with_the_class_method_name` | ported | the Python half of the same test |
| `a_language_without_detectors_is_unknown_not_empty` | ported | `TestAFamilyWithoutADetectorIsUnknownNotEmpty`, `TestALanguageWithoutADetectorIsUnknownNeverNoneFound` (Ruby has no plugin: the rule is tested on the pure function) |
| `exports_the_helpers_cannot_list_are_reported_not_dropped` | ported | `TestExportsTheScanCannotListAreReportedNotDropped` |
| `a_file_with_syntax_errors_makes_the_exports_partial` | ported | `TestAFileWithSyntaxErrorsLowersEveryFamily` |
| `write_stores_the_same_bytes_every_time_and_no_absolute_path` | ported | `TestWriteStoresTheSameBytesEveryTime...`, `TestTheLedgerIsTheSameOnTwoRuns...` |
| `the_command_prints_text_and_json` | ported | `TestObligationsPrintsTheLedgerForAPythonAndATSRepository` |
| `the_command_writes_the_file_and_refuses_write_with_json` | ported | `TestObligationsWritesTheFileAndRefusesWriteWithJSON` |
| `a_missing_folder_is_an_error` | ported | `TestObligationsOnAMissingFolderIsAnError`, `TestAMissingFolderAndAFolderWithoutSourceAreErrors` |

### tests/obligations_surface.rs

| Reference test | Status | Go test |
| --- | --- | --- |
| `the_environment_is_read_through_every_way_of_reaching_process_env` | ported | `TestTheEnvironmentIsReadThroughEveryWayOfReachingProcessEnv`, `TestThePythonEnvironmentIsRead...` |
| `a_python_environment_library_names_its_variables` | later | `BaseSettings` (`python/env.rs`) |
| `an_environment_library_without_a_detector_keeps_the_family_from_complete` | later | the libraries list of `ts.rs` (`ENV_LIBRARIES`) |
| the 13 others (argv by hand, routes, click, UI components) | later | `ts/cli.rs`, `ts/routes.rs`, `python/click.rs`, `python/argparse.rs`, `python/routes.rs` |

### tests/obligations_core_closure.rs

| Reference test | Status | Go test |
| --- | --- | --- |
| `a_tsconfig_alias_brings_the_aliased_file_into_the_closure` | ported | `TestATsconfigAliasBringsTheAliasedFileIntoTheClosure` |
| `a_config_file_nothing_imports_is_read_for_its_surface_only` | ported | `TestAConfigFileNothingImportsIsReadForItsSurfaceOnly` |
| `a_config_file_that_reads_nothing_adds_nothing` | ported | `TestAConfigFileThatReadsNothingAddsNothing` |
| `an_import_nothing_resolves_is_a_site_when_the_repository_declares_packages` | ported | `TestAnImportNothingResolvesIsASiteWhenTheRepositoryDeclaresPackages` |
| `declared_packages_subpaths_and_workspace_packages_are_not_sites` | ported | `TestDeclaredPackagesSubpathsAndWorkspacePackagesAreNotSites` |
| `a_type_only_import_never_makes_a_site` | ported | `TestATypeOnlyImportNeverMakesASite` |
| `an_ordinary_fixture_produces_no_site_of_this_kind` | ported | the fixtures in `TestNoFixtureHasASurfaceFamily...` and `TestAnUnenumeratedSite...` |
| `a_python_module_of_another_package_of_the_repository_is_read` | ported | `TestAPythonModuleOfAnotherPackageOfTheRepositoryIsReadThroughTheClosure` |
| `a_recognised_parser_proves_nothing_while_another_file_has_a_command_site` | ported | `TestARecognisedParserProvesNothingWhileAnotherFileHasACommandSite` (with a stand-in detector) |
| `a_require_of_a_computed_name_is_a_site_even_when_it_is_not_relative` | ported | `TestARequireOfAComputedNameIsASite...` |
| `a_relative_import_of_a_file_the_scan_skips_or_cannot_find_is_a_site` | ported | `TestARelativeImportOfAFileNobodyBacksIsASite` |
| `a_python_module_loaded_by_name_is_a_site` | ported | `TestAPythonModuleLoadedByNameIsASite` |
| `python_starred_targets_and_decorated_nested_classes_are_exports` | ported | `TestPythonModuleLevelFormsAreReadAsExportsOrAsSites` |
| `a_relative_python_import_no_file_backs_is_a_site_unless_it_is_a_namespace_folder` | ported | `TestARelativePythonImportNoFileBacksIsASiteUnlessItIsANamespaceFolder` |

### tests/obligations_core_packages.rs

| Reference test | Status | Go test |
| --- | --- | --- |
| `an_unknown_package_is_a_site_on_the_four_surface_families` | ported | `TestAnUnknownPackageIsASiteOnTheFourSurfaceFamilies...` (stand-in detector: the real classifier is `ts/packages.rs`, later) |
| `an_unknown_package_beats_the_proof_that_no_entry_point_exists` | ported | same test |
| `one_package_in_three_files_is_one_site_per_family_at_the_first_import` | ported | `TestOnePackageInThreeFilesIsOneSitePerFamilyAtTheFirstImport` |
| `packages_of_the_repository_are_not_sites` | ported | `TestPackagesOfTheRepositoryAreNotSites` |
| `a_package_the_closure_already_reports_is_not_reported_twice` | ported | `TestAPackageTheClosureAlreadyReportsIsNotReportedTwice` |
| `two_runs_give_the_same_ledger` | ported | `TestTwoRunsGiveTheSameLedgerWithADetectorThatFindsEverything` |

### tests/obligations_core_stack.rs

| Reference test | Status | Go test |
| --- | --- | --- |
| `nested_calls_do_not_crash_the_command`, `nested_arrow_functions_...`, `long_prefix_attribute_and_sum_chains_...` | ported | `TestDeepCallsAndArrowFunctionsDoNotCrashTheRegistry` (Go grows its stack; the guard that stays is the bracket nesting one) |
| `nested_brackets_do_not_crash_the_command` | ported | `TestAFileNestedPastTheGuardIsUnreadableNotParsed`, `TestNestingJustUnderTheGuardIsReadWithoutACrash` |
| `deep_python_does_not_crash_the_command`, `a_python_file_too_deep_to_read_says_so_and_not_that_all_is_built` | ported in part | `TestAPythonFileTooDeepToReadSaysSo...`: tree-sitter reads what the Rust parser could not; the 256-level site fires from `maxDepth` |
| `the_error_path_reason_is_the_exact_sentence` | ported | `TestOnlyTheExportFamilyCanBeComplete` (`errorPathLimit`) |

### tests/obligations_fail_closed.rs, obligations_reach.rs

| Reference test | Status | Go test |
| --- | --- | --- |
| `a_ts_file_is_enumerated_in_full` | ported | `TestATSFileIsEnumeratedInFull` |
| `commonjs_keeps_the_last_assignment_and_reports_what_it_cannot_follow` | ported | `TestCommonJSKeepsTheLastAssignment...` |
| `relative_star_reexports_are_resolved_against_the_inventory` | ported | `TestRelativeStarReexportsAreResolvedAgainstTheInventory` |
| `python_lists_dunder_all_values_and_package_reexports`, `a_built_dunder_all_is_reported` | ported | `TestPythonListsDunderAllValuesAndPackageReexports`, `TestABuiltDunderAllIsReported` |
| `ui_files_lower_every_family` | ported | `TestUIFilesLowerEveryFamily` |
| `files_of_another_language_and_skipped_folders_below_source_are_gaps` | ported | `TestFilesOfAnotherLanguageAndSkippedFoldersBelowSourceAreGaps` |
| `a_file_that_does_not_parse_lowers_every_family_in_python_too`, `a_parse_failure_in_one_file_does_not_hide_what_a_detector_found_elsewhere` | ported | `TestAFileWithSyntaxErrorsLowersEveryFamily`, `TestAParseFailureInOneFileDoesNotHideWhatADetectorFoundElsewhere` |
| `nothing_found_is_none_found_only_without_the_entry_point` | ported | `TestNothingFoundIsNoneFoundOnlyWithoutTheEntryPointEndToEnd` and the pure-rule tests |
| `surface_ids_name_the_file_that_declares_them_and_no_package`, `two_declarations_of_one_name_in_a_file_are_two_obligations`, `two_binaries_two_scripts_and_two_routers_stay_distinct` | ported | `TestADetectorsFindingsBecomeObligationsWhoseIDsNameTheFile...`, `TestTwoDeclarationsOfOneNameInAFileAreTwoObligations` |
| `the_same_repository_under_two_folder_names_gives_the_same_ledger`, `adding_a_package_or_a_binary_renames_no_existing_obligation` | ported | `TestTheLedgerIsTheSameOnTwoRunsAndUnderAnotherFolderName`, `TestAddingAPackageRenamesNoExistingObligation` |
| `every_throw_of_every_file_is_an_error_path_with_its_owner`, `every_raise_of_every_python_file_...` | ported | `TestEveryRaiseSiteOfAnExportIsAnErrorPath` |
| `explicit_exits_are_error_paths_and_the_family_is_never_complete` | ported | `TestExplicitExitsAreErrorPathsAndTheFamilyIsNeverComplete` |
| `no_fixture_has_a_surface_family_the_ledger_calls_complete` | ported | `TestNoFixtureHasASurfaceFamilyTheLedgerCallsComplete`, `TestNoEvidenceMakesASurfaceFamilyComplete` |
| `a_symlinked_directory_is_a_site`, `a_cython_file_is_a_site` | ported | `TestASymlinkedDirectoryAndACythonFileAreSites` |
| `a_config_file_a_read_file_imports_is_read_whole_and_one_nothing_imports_for_its_surface`, `a_non_literal_relative_import_stays_a_site`, `a_python_module_imported_by_a_read_file_is_read_through_the_closure` | ported | `TestAFileDiscoverySkipsButAReadFileImportsIsReadWhole`, `TestARequireOfAComputedNameIsASite...`, `TestAPythonModule...` |
| `a_manifest_target_that_no_source_backs_lowers_the_families_it_can_hide`, `a_source_backing_the_compiled_bin_target_is_no_gap`, `a_build_output_name_is_skipped_only_at_the_root_or_beside_a_manifest`, `a_target_folder_that_discovery_reads_is_walked_and_followed`, `an_unread_importable_testing_subpackage_is_a_site_unless_it_holds_tests` | later | `manifest_targets` and `importable_tests` of `gaps.rs` are not ported |
| `the_languages_read_without_a_tree_are_partial_for_error_paths_and_exports` | n/a | no other language is built (M5); the rule is tested on the pure function |
| `a_click_command_...`, `a_path_matched_by_hand_...` (obligations_surface, reach) | later | detectors |

### tests/obligations_undocumented.rs

All seven (`recorded_from_the_documentation_alone_...`, `the_real_lift_and_app_lift_refuse_...`, ...)
are about `--evidence`, `--check`, `waive`, bindings and `app lift`: later (`evidence/`, `standing/`,
`lift.rs`).

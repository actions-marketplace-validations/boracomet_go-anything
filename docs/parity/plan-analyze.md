## 1. analyze

The reference files are `src/analyze.rs` (17 unit tests), `src/risks.rs` (5), `src/walk.rs` (4),
`src/crates.rs` (12), `src/whole_app.rs` (6), `tests/analyze.rs` (51) and `tests/risks_doc.rs` (1):
96 tests. The Go tests are in `internal/analyze` (`analyze_test.go`, `analyze_unit_test.go`,
`wholeapp_test.go`, and the added `parity_analyze_test.go`), `internal/risks` (`risks_test.go`,
`doc_test.go`, added `parity_risks_test.go`), `internal/walk` (`walk_test.go`, added
`parity_walk_test.go`), `internal/modules` (`table_test.go`, added `parity_modules_test.go`) and
`internal/cli` (`cmd_analyze_test.go`, added `parity_analyze_test.go`). A few already-ported tests
live in the packages that own the function: `internal/lang` (`UnitID`, `Normalize`),
`internal/lang/ts` (`resolveBase`) and `internal/profile` (`resolveWorkloadRoot`). `whole_app.rs` is
ported by `internal/analyze/wholeapp.go`, so its tests are here too.

The tests of `tests/analyze.rs` that need C, Ruby, PHP or Swift are in
`internal/cli/parity_analyze_test.go`, because only there is every language plugin linked in (as in
the binary); the analyze package's own test binary links Python and TS/JS only, and its tests
count on that (`no source files of a supported language (TS/JS, Python)`). Their fixtures were
copied from the reference into `testdata/fixtures/analyze/` (`c`, `cli/{c,ruby,php}`,
`http/{c,ruby,php}`, `php`, `php-namespace`, `ruby-gems`; source files only, no READMEs).

| Count | |
| --- | --- |
| ported, already in the repository | 51 |
| ported, added by this slice | 31 (24 pass, 7 skip PENDING) |
| not applicable | 14 |
| missing | 0 |

Status: **ported** (already: the Go test that covers it), **ported** (added: a `TestParity...`
test), **not applicable** (with the reason), **PENDING** (added, and skipped because another area's
package behaves differently; the skip message says how).

### src/analyze.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_root_below_a_skipped_name_is_still_counted` | ported (added) | `TestParityARootBelowASkippedNameIsStillCounted` |
| `a_virtual_environment_is_not_counted_as_python_sources` | ported (added) | `TestParityAVirtualEnvironmentIsNotCountedAsPythonSources` |
| `a_directory_named_like_a_source_file_is_not_counted` | ported (added) | `TestParityADirectoryNamedLikeASourceFileIsNotCounted` |
| `a_folder_of_another_language_says_so` | ported (added) | `TestParityAFolderOfAnotherLanguageSaysSo` |
| `a_unit_is_its_folder_under_the_source_root` | ported (already) | `internal/lang` `TestAUnitIsItsFolderUnderTheSourceRoot` |
| `a_unit_falls_back_to_the_package_folder` | ported (already) | `internal/lang` `TestAUnitFallsBackToThePackageFolder` |
| `priority_keeps_the_size_bands_and_the_test_bonus` | ported (already) | `TestPriorityKeepsTheSizeBandsAndTheTestBonus` |
| `priority_scores_tests_and_compute_density` | ported (already) | `TestPriorityScoresTestsAndComputeDensity` |
| `status_labels_match_analyze` | ported (already) | `TestStatusLabelsMatchAnalyze` |
| `resolves_sibling_file_before_directory_index` | ported (already) | `internal/lang/ts` `TestResolvesSiblingFileBeforeDirectoryIndex` |
| `normalizes_paths` | ported (already) | `internal/lang` `TestNormalizesPaths` (and `internal/lang/ts` `TestNormalizesPaths`) |
| `orders_waves_and_cycles` | ported (already) | `TestOrdersWavesAndCycles` |
| `only_the_verdict_notes_are_reasons` | ported (already) | `TestOnlyTheVerdictNotesAreReasons` |
| `a_unit_that_imports_a_sibling_says_which_one` | ported (already) | `TestAUnitThatImportsASiblingSaysWhich` |
| `sorts_packages_topologically` | ported (already) | `TestSortsPackagesTopologically` |
| `unit_notes_use_singular_for_one_parse_error_unknown_dep_or_unresolved_import` | ported (already) | `TestUnitNotesUseSingularForOneParseErrorUnknownDepOrUnresolvedImport` (`module table` for `crate table`) |
| `a_csharp_record_parameter_counts_as_bridgeable_as_bridge_sees_it` | not applicable | the C# plugin is being added by another session |

### src/risks.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `detects_case_folds_rust_widens` | ported (already) | `TestDetectsCaseFoldsGoWidens` |
| `finds_regex_use` | ported (added) | TS/JS and Python in `TestFindsRegexUse`; Ruby, Java, C, and Rust in Go's place, in `TestParityFindsRegexUseInEveryLanguage` |
| `finds_compiled_python` | ported (already) | `TestFindsCompiledPython` |
| `detects_classes_that_differ_between_engines` | ported (already) | `TestClassesThatDifferBetweenEngines` |
| `detects_unsupported_regex_features` | ported (already) | `TestUnsupportedRegexFeatures` |

### src/walk.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_workload_root_that_is_a_file_is_refused_by_name` | ported (already) | `internal/profile` `TestAFileAsTheRootIsRefusedBeforeTheWorkloadRuns` (`resolveWorkloadRoot` lives in `internal/profile`) |
| `a_missing_root_is_no_folder_not_an_os_error` | ported (added) | `TestParityAMissingRootIsNoFolderNotAnOSError` (the exact words, and the canonical path of a folder) |
| `ignore_files_above_the_repository_are_not_read` | ported (added) | `TestParityIgnoreFilesAboveTheRepositoryAreNotRead` (also `TestIgnoreRulesAboveTheRepositoryAreSkipped`) |
| `bridge_crates_inside_the_project_are_not_source` | ported (added) | `TestParityPortModulesInsideTheProjectAreNotSource` (`go/x-go/go-anything.json`) |

### src/crates.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_good_fit_does_not_hedge_and_no_row_names_a_deprecated_crate` | ported (already) | `TestAGoodFitDoesNotHedgeAndNoRowNamesADeprecatedModule` |
| `the_table_parses_and_every_entry_names_something` | ported (already) | `TestTheTableParsesAndEveryEntryNamesSomething` (now six languages, see the fixes) |
| `the_first_match_wins` | ported (already) | `TestTheFirstMatchWins` (the `java` line: no Java table, the plugin is another session's) |
| `ffmpeg_bindings_map_in_every_language` | ported (added) | `TestParityFfmpegBindingsMapInEveryLanguage` (ts, python, c; no Go or Java table) |
| `ruby_require_names_map_to_the_gem_that_serves_them` | ported (added) | `TestParityRubyRequireNamesMapToTheGemThatServesThem` |
| `csharp_libraries_a_project_references_map_or_are_kept` | not applicable | no C# table: the C# plugin is another session's |
| `a_go_subpackage_import_maps_to_the_module_row` | not applicable | Go is the target language, not a source |
| `go_and_java_libraries_a_module_imports_map_or_are_kept` | not applicable | Go is the target; no Java table (another session's plugin) |
| `ts_libraries_a_node_service_imports_map_or_are_kept` | ported (added) | `TestParityTSLibrariesANodeServiceImportsMapOrAreKept` (this table's Go answers) |
| `c_headers_map_by_library_not_by_the_one_header_a_file_includes` | ported (added) | `TestParityCHeadersMapByLibraryNotByTheOneHeaderAFileIncludes` |
| `kotlin_libraries_a_gradle_module_imports_map_or_are_kept` | not applicable | no Kotlin table: the Kotlin plugin is another session's |
| `python_service_libraries_map_or_are_kept` | ported (added) | `TestParityPythonServiceLibrariesMapOrAreKept` (this table's Go answers) |

### src/whole_app.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_composer_bin_may_be_a_string_or_an_array` | ported (added) | `TestParityAComposerBinMayBeAStringOrAnArray` |
| `a_manifest_with_a_byte_order_mark_still_names_its_entry_points` | ported (already) | `TestAManifestWithAByteOrderMarkStillNamesItsEntryPoints` |
| `a_csproj_output_type_is_read_without_case_and_without_comments` | ported (added) | `TestParityACsprojOutputTypeIsReadWithoutCaseAndWithoutComments` (reads the project file; needs no C# plugin) |
| `manifests_declare_dependencies_in_every_language` | ported (added) | `TestParityManifestsDeclareDependenciesInEveryLanguage` (TS/JS, Python) and `internal/cli` `TestParityManifestsDeclareDependenciesInRuby`; the Go, Java and Kotlin cases have no plugin |
| `manifests_name_entry_points` | ported (already) | `TestManifestsNameEntryPoints` |
| `a_glob_in_a_gradle_string_does_not_open_a_comment` | not applicable | Gradle is read by the Kotlin plugin, another session's |

### tests/analyze.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `detects_manifestless_typescript_modules_and_defaults_to_typescript_when_empty` | ported (already) | `TestDetectsManifestlessTypeScriptModulesAndDefaultsToTypeScriptWhenEmpty` (`Detect` answers "none" and `Run` falls back to TS/JS) |
| `groups_files_into_units_and_skips_fixtures` | ported (already) | `TestGroupsFilesIntoUnitsAndSkipsFixtures` |
| `resolves_imports_into_waves_and_credits_tests` | ported (already) | `TestResolvesImportsIntoWavesAndCreditsTests` |
| `finds_risks_with_locations` | ported (already) | `TestFindsRisksWithLocations` |
| `risk_samples_are_distinct_lines` | ported (already) | `TestRiskSamplesAreDistinctLines` |
| `runtime_apis_a_port_must_reproduce_are_risks` | ported (already) | `TestRuntimeAPIsAPortMustReproduceAreRisks` |
| `a_parameter_decoded_inside_is_listed_per_function` | ported (already) | `TestAParameterDecodedInsideIsListedPerFunction` |
| `a_unit_that_stays_in_the_original_still_counts_its_exports` | ported (already) | `TestAUnitThatStaysInTheOriginalStillCountsItsExports` |
| `the_exports_of_a_component_are_counted_from_its_script` | ported (already) | `TestTheExportsOfAComponentAreCountedFromItsScript` |
| `picks_status_and_bridge` | ported (already) | `TestPicksStatusAndBridge` (`cshared` for napi-rs, `wasm` for wasm-bindgen) |
| `python_packages_match_dependencies_by_normalized_name` | ported (already) | `TestPythonPackagesMatchDependenciesByNormalizedName` |
| `numpy_array_parameters_are_flagged` | ported (already) | `TestNumpyArrayParametersAreFlagged` |
| `a_c_unit_depends_on_what_its_own_header_includes` | PENDING | `TestParityACUnitDependsOnWhatItsOwnHeaderIncludes` |
| `a_language_the_folder_lacks_is_an_error_not_an_empty_plan` | ported (already) | `TestALanguageTheFolderLacksIsAnErrorNotAnEmptyPlan` (the `go.mod` detection line: Go is not a source) |
| `analyze_on_an_empty_folder_warns_and_omits_language_and_order_by_package` | ported (already) | `TestAnalyzeOnAnEmptyFolderWarnsAndOmitsLanguageAndOrderByPackage` |
| `json_output_is_versioned` | ported (already) | `TestJSONOutputIsVersioned` (`go-anything/analyze@1`, `cshared`) |
| `whole_app_finds_the_shape_and_entry_points_in_every_language` | PENDING | `TestParityWholeAppFindsTheShapeAndEntryPointsInEveryLanguage` (TS/JS, Python, C, Ruby, PHP; also `TestWholeAppFindsTheShapeAndEntryPoints`); the Go, Java and C# cases have no plugin |
| `php_units_resolve_psr4_imports_and_map_composer_packages` | ported (added) | `TestParityPHPUnitsResolvePSR4ImportsAndMapComposerPackages` |
| `whole_app_lists_declared_dependencies_keeps_and_decisions` | ported (already) | `TestWholeAppListsDeclaredDependenciesKeepsAndDecisions` |
| `whole_app_ports_units_that_import_each_other_as_one_piece` | ported (already) | `TestWholeAppPortsUnitsThatImportEachOtherAsOnePiece` |
| `ignore_rules_above_the_repository_are_skipped_and_hiding_everything_warns` | ported (already) | `TestIgnoreRulesAboveTheRepositoryAreSkippedAndHidingEverythingWarns` |
| `platform_specific_c_stays_in_c_and_compiled_apps_are_refused` | PENDING | `TestParityPlatformSpecificCStaysInCAndCompiledAppsAreRefused` (the `.apk` refusal and the portable unit pass) |
| `a_c_library_folder_reads_like_ffmpegs_libavutil` | PENDING | `TestParityACLibraryFolderReadsLikeFfmpegsLibavutil` (`goto` and the bridgeable count pass) |
| `electron_apps_get_a_main_process_decision` | ported (already) | `TestElectronAppsGetAMainProcessDecision` |
| `csharp_units_resolve_namespaces_and_map_nuget_packages` | not applicable | the C# plugin is another session's |
| `kotlin_units_export_jvm_statics_and_map_gradle_packages` | not applicable | the Kotlin plugin is another session's |
| `a_comment_inside_a_require_block_is_not_a_module` | not applicable | `go.mod`: Go is the target, not a source |
| `a_gem_group_ends_at_its_own_end` | ported (added) | `TestParityAGemGroupEndsAtItsOwnEnd` |
| `a_commented_out_maven_dependency_is_not_declared` | not applicable | the Java plugin is another session's |
| `a_commented_out_test_package_does_not_hide_a_csharp_project` | not applicable | the C# plugin is another session's |
| `a_requirements_file_names_packages_not_urls` | ported (already) | `TestARequirementsFileNamesPackagesNotURLs` |
| `a_requirements_include_is_followed_once` | ported (already) | `TestARequirementsIncludeIsFollowedOnce` |
| `a_java_import_names_the_library_the_table_knows` | not applicable | the Java plugin is another session's |
| `a_function_import_does_not_name_a_composer_package` | ported (added) | `TestParityAFunctionImportDoesNotNameAComposerPackage` |
| `the_plugin_and_whole_app_read_a_manifest_the_same_way` | ported (added) | `TestParityThePluginAndWholeAppReadAManifestTheSameWay` (Ruby and Python; the Java half waits for its plugin) |
| `a_python_library_imported_as_yaml_and_declared_as_pyyaml_is_one_dependency` | ported (already) | `TestAPythonLibraryImportedAsYamlAndDeclaredAsPyYAMLIsOneDependency` |
| `python_scripts_importing_modules_from_their_own_folders_have_no_dependencies` | ported (already) | `TestPythonScriptsImportingModulesFromTheirOwnFoldersHaveNoDependencies` and `TestPythonScriptsImportingModulesFromTheirOwnFoldersAreNoDependencies` |
| `a_kotlin_import_and_its_gradle_coordinates_are_one_dependency` | not applicable | the Kotlin plugin is another session's |
| `a_unit_importing_another_workspace_package_is_not_a_leaf` | ported (already) | `TestAUnitImportingAnotherWorkspacePackageIsNotALeaf` |
| `map_names_a_path_that_does_not_exist` | PENDING | `TestParityMapNamesAPathThatDoesNotExist` |
| `map_refuses_write_and_json_together` | PENDING | `TestParityMapRefusesWriteAndJSONTogether` (refused, nothing written; the wording differs) |
| `bridgeable_exports_are_counted_as_bridge_judges_them` | ported (already) | `TestBridgeableExportsAreCountedAsBridgeJudgesThem` |
| `powershell_modules_get_their_bridge_notes_and_import_order` | not applicable | the PowerShell plugin is another session's |
| `analyze_refuses_a_folder_that_does_not_exist_in_every_language` | ported (added) | `TestParityAnalyzeRefusesAFolderThatDoesNotExistInEveryLanguage` (every `core.Langs`; TS/JS and Python also in `TestACompiledFileIsRefusedAndAFolderThatDoesNotExistIsNamed`) |
| `analyze_cli_names_a_missing_folder_once_and_fails` | ported (already) | `internal/cli` `TestAnalyzeNamesAMissingFolderOnceAndFails` |
| `analyze_reports_an_unreadable_parent_instead_of_a_missing_folder` | ported (added) | `TestParityAnalyzeReportsAnUnreadableParentInsteadOfAMissingFolder` |
| `swift_packages_are_detected_with_their_targets_risks_and_packages` | ported (added) | `TestParitySwiftPackagesAreDetectedWithTheirTargetsRisksAndPackages` (`swift-algorithms` maps to `slices, iter`) |
| `the_plan_of_a_ruby_gem_with_dynamic_regex_and_eval_does_not_talk_about_javascript` | PENDING | `TestParityThePlanOfARubyGemWithDynamicRegexAndEvalDoesNotTalkAboutJavaScript` (eval and the no-JS wording pass) |
| `a_ruby_unit_is_bridged_with_magnus_and_json_keeps_its_old_value` | ported (added) | `TestParityARubyUnitIsBridgedWithTheCSharedLibrary`: one C shared library is every language's bridge, so the promise is the label in the plan and `"bridge": "cshared"` in `--json`; the old `fiddle` JSON value has no Go history to keep |
| `unused_dev_tools_in_requirements_ask_no_decision` | ported (already) | `TestUnusedDevToolsInRequirementsAskNoDecision` |
| `the_port_folder_is_not_part_of_the_original` | ported (already) | `TestThePortFolderIsNotPartOfTheOriginal` and `TestThePortFolderIsNotTheAppsEntryPointsOrDependencies` |

### tests/risks_doc.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_risk_table_and_src_risks_agree_on_titles_and_severities` | ported (already) | `TestTheRiskTableAndTheCodeAgreeOnTitlesAndSeverities` |

### Differences found and fixed

- `internal/analyze/wholeapp.go`, the entry points of every language: the main pattern existed for
  TS/JS and Python only, so a C, Ruby or PHP command-line app came out as a `library`. Now
  `mainPatterns` has the reference's line for each language (`src/whole_app.rs:89-103`), with Rust
  (`fn main()`) in the place of the reference's Go.
- `internal/analyze/wholeapp.go`, `manifestEntries` takes the language and reads composer.json
  `bin` (a string or an array) and a PHP front controller (`public/index.php`, `web/index.php`,
  `index.php`), a gemspec's `executables`, and a `.csproj`'s web SDK or `<OutputType>Exe` read
  without case and without XML comments (`src/whole_app.rs:122-286`).
- `internal/modules/modules.toml`, the tables of Ruby (19 rows), C (25), PHP (24) and Swift (9):
  rust-anything's rows, in its order, judged again for Go (`src/crates.toml`). The PHP and Swift
  plugins already looked their dependencies up in them and found nothing, so every Composer and
  Swift package was `unknown` (`nesbot/carbon` is `good` in the reference; it maps to `time`). The
  Ruby and C rows are there for the plugins to read: `internal/lang/ruby` and `internal/lang/c`
  `Lookup` still answer nothing. `TestTheTableParsesAndEveryEntryNamesSomething` now expects these
  six languages, and the `Find` comment names them.

### PENDING, by owner

- `internal/lang/c`: a unit does not follow the `#include`s of its own header
  (`a_c_unit_depends_on_what_its_own_header_includes`); bit fields, a fixed address and inline
  assembly do not make a unit platform-specific and `keep`
  (`platform_specific_c_stays_in_c_and_compiled_apps_are_refused`); a test that includes
  `libavutil/base64.h` from inside `libavutil/` is not credited, and an `x86/` folder is not kept in
  C (`a_c_library_folder_reads_like_ffmpegs_libavutil`).
- `internal/lang/ruby`: `Regexp.new(pattern)` is not a regex built at runtime
  (`the_plan_of_a_ruby_gem_with_dynamic_regex_and_eval_does_not_talk_about_javascript`);
  `require 'socket'` (the standard library) is an external dependency, and a gem's package is
  named after its folder, not the gemspec's `name`
  (`whole_app_finds_the_shape_and_entry_points_in_every_language`).
- `internal/cli` `cmd_measure.go` / `internal/portmap` (the `map` command): a missing path is
  reported as `mapping : lstat /no: ...` without the path (`map_names_a_path_that_does_not_exist`);
  `--write --json` is refused with cobra's mutually-exclusive wording, not `cannot be used with`
  (`map_refuses_write_and_json_together`).

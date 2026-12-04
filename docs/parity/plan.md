# Parity with rust-anything: planning, the languages, the loop and the agents

The reference is rust-anything 5.1.1. This file says, for every reference test of the modules
below, what it became in go-anything: the Go test that ports it, or why it does not apply. It has
the shape of `gate.md` section 5.

| Section | Reference modules | Go packages |
| --- | --- | --- |
| 1. analyze | `analyze.rs`, `risks.rs`, `walk.rs`, `crates.rs` (`crates.toml`), `whole_app.rs`; `tests/analyze.rs`, `tests/risks_doc.rs` | `internal/analyze`, `internal/risks`, `internal/walk`, `internal/modules`, `internal/cli` (`analyze`) |
| 2. language readers | `lang/mod.rs`, `lang/syntax.rs`, `lang/effects.rs`, `lang/python.rs`, `ts/*` | `internal/lang`, `internal/syntax`, `internal/lang/python`, `internal/lang/ts` |
| 3. Ruby and PHP | `lang/ruby.rs`, `lang/php.rs`, `codegen_ruby.rs`, `codegen_php.rs`, `harness_ruby.rs`, `harness_php.rs`; `tests/ruby_*.rs` | `internal/lang/ruby`, `internal/lang/php`, the Ruby and PHP files of `internal/codegen` and `internal/harness` |
| 4. C, Swift, Rust as source | `lang/c.rs`, `lang/swift.rs`, `lang/go.rs` with their `codegen_*.rs` and `harness_*.rs`; `tests/c_*.rs`, `tests/swift.rs`, `tests/go_*.rs` | `internal/lang/c`, `internal/lang/swift`, `internal/lang/rust`, the C, Swift and Rust files of `internal/codegen` and `internal/harness` |
| 5. profile, state, library | `profile.rs`, `state.rs`, `library.rs`; `tests/profile.rs`, `tests/library.rs` | `internal/profile`, `internal/state`, `internal/cli` (`profile`) |
| 6. the one-command loop | `go.rs`; `tests/loop.rs` | `internal/loop`, `internal/cli` (`go`) |
| 7. agents | `setup.rs`, `mcp.rs`, `mcp_prompts.rs`, `spec.rs`, `package.rs`, `package/cli.rs`; `tests/spec.rs`, `tests/package.rs`, `tests/tools.rs`, `tests/skill.rs`, `tests/plugin.rs`, `tests/cli_help.rs` | `internal/setup`, `internal/mcp`, `internal/spec`, `internal/newapp`, `internal/pack`, `internal/cli` (`agents`, `new`, `package`), `skills/`, `plugin/` |

Rust has go-anything's place of Go as a source language: `lang/go.rs`, `codegen_go.rs`,
`harness_go.rs` and `tests/go_*.rs` are ported to Rust as a source where the promise carries over.

Status: **ported** (an existing Go test covers it, or one added here, named `TestParity...`, in a
`parity_<topic>_test.go` file of the package), **not applicable** (Rust-specific, a language another
session is adding, Go as a source, or a feature of a later milestone; the reason is given),
**PENDING** (ported, and skipped because another area's package behaves differently; the skip
message names the package and the difference; section 8 lists them).

Tests in mixed integration files (`tests/app.rs`, `tests/recording.rs`, `tests/native.rs`,
`tests/overloads.rs`, `tests/types_doc.rs`, `tests/untyped_js_types.rs`, `tests/effects.rs`,
`tests/post_call_state.rs`, ...) whose subject is `bridge`, `record`, `diff` or `app` belong to
the other parity areas and are not counted here, even when they use Ruby, PHP, C or Swift.

## Counts

| Section | Reference tests | Ported, already | Ported, added | Not applicable | Missing |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1. analyze | 96 | 51 | 43 | 2 | 0 |
| 2. language readers | 86 | 62 | 24 | 0 | 0 |
| 3. Ruby and PHP | 70 | 2 | 60 | 8 | 0 |
| 4. C, Swift, Rust as source | 56 | 17 | 16 | 23 | 0 |
| 5. profile, state, library | 62 | 42 | 16 | 4 | 0 |
| 6. the one-command loop | 71 | 33 | 29 | 9 | 0 |
| 7. agents | 116 | 33 | 68 | 15 | 0 |
| **Total** | **557** | **240** | **254** | **63** | **0** |

The pass/PENDING split inside each section's own count is the one its slice measured when it
finished. Fixes made later by another slice (the C, Ruby, PHP and Swift readers, `go --help`)
turned several of those skips into passing tests; section 8 is the list of what still skips.

Of the 59 not applicable left after the review of 2026-12-04 (below) and the Android profile and
wasm bridge of the same day, most are: Go as a source
language (Go is the target; where Rust, its counterpart here, has the behavior, the row is ported
with Rust), Rust-only details (raw identifiers, the allocator, clippy, rb-sys, the
generated Rust extension), and three features that are not
built: packaging a CLI front door, wiring a library's units through its front door, and `bench`
for Swift.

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
| ported, added by this slice | 43 (31 pass; 7 were PENDING until 2026-12-04; 12 added in the review of the not-applicable rows, 2026-12-04) |
| not applicable | 2 |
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
| `a_csharp_record_parameter_counts_as_bridgeable_as_bridge_sees_it` | ported, added | `TestParityACSharpRecordParameterCountsAsBridgeableAsBridgeSeesIt` (`internal/cli/parity_analyze_jvm_test.go`) |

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
| `csharp_libraries_a_project_references_map_or_are_kept` | ported, added | `TestParityCSharpLibrariesAProjectReferencesMapOrAreKept` (`internal/modules/parity_modules_test.go`). Added in this review: the reference's 26 C# rows in `modules.toml`, judged again for Go |
| `a_go_subpackage_import_maps_to_the_module_row` | not applicable | the Go rows of the reference's crate table: Go is go-anything's target, so no Go source imports a module that needs a counterpart |
| `go_and_java_libraries_a_module_imports_map_or_are_kept` | ported, added | `TestParityJavaLibrariesAModuleImportsMapOrAreKept` (`internal/modules/parity_modules_test.go`), the Java half, with the reference's 18 Java rows added to `modules.toml`; the Go half has no counterpart (Go is the target) |
| `ts_libraries_a_node_service_imports_map_or_are_kept` | ported (added) | `TestParityTSLibrariesANodeServiceImportsMapOrAreKept` (this table's Go answers) |
| `c_headers_map_by_library_not_by_the_one_header_a_file_includes` | ported (added) | `TestParityCHeadersMapByLibraryNotByTheOneHeaderAFileIncludes` |
| `kotlin_libraries_a_gradle_module_imports_map_or_are_kept` | ported, added | `TestParityKotlinLibrariesAGradleModuleImportsMapOrAreKept` (`internal/modules/parity_modules_test.go`), with the reference's 13 Kotlin rows added |
| `python_service_libraries_map_or_are_kept` | ported (added) | `TestParityPythonServiceLibrariesMapOrAreKept` (this table's Go answers) |

### src/whole_app.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_composer_bin_may_be_a_string_or_an_array` | ported (added) | `TestParityAComposerBinMayBeAStringOrAnArray` |
| `a_manifest_with_a_byte_order_mark_still_names_its_entry_points` | ported (already) | `TestAManifestWithAByteOrderMarkStillNamesItsEntryPoints` |
| `a_csproj_output_type_is_read_without_case_and_without_comments` | ported (added) | `TestParityACsprojOutputTypeIsReadWithoutCaseAndWithoutComments` (reads the project file; needs no C# plugin) |
| `manifests_declare_dependencies_in_every_language` | ported (added) | `TestParityManifestsDeclareDependenciesInEveryLanguage` (TS/JS, Python) and `internal/cli` `TestParityManifestsDeclareDependenciesInRuby`; the Go, Java and Kotlin cases have no plugin |
| `manifests_name_entry_points` | ported (already) | `TestManifestsNameEntryPoints` |
| `a_glob_in_a_gradle_string_does_not_open_a_comment` | ported, added | `TestParityAGlobInAGradleStringDoesNotOpenAComment` (`internal/cli/parity_analyze_jvm_test.go`) |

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
| `a_c_unit_depends_on_what_its_own_header_includes` | ported (added) | `TestParityACUnitDependsOnWhatItsOwnHeaderIncludes` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `a_language_the_folder_lacks_is_an_error_not_an_empty_plan` | ported (already) | `TestALanguageTheFolderLacksIsAnErrorNotAnEmptyPlan` (the `go.mod` detection line: Go is not a source) |
| `analyze_on_an_empty_folder_warns_and_omits_language_and_order_by_package` | ported (already) | `TestAnalyzeOnAnEmptyFolderWarnsAndOmitsLanguageAndOrderByPackage` |
| `json_output_is_versioned` | ported (already) | `TestJSONOutputIsVersioned` (`go-anything/analyze@1`, `cshared`) |
| `whole_app_finds_the_shape_and_entry_points_in_every_language` | ported (added) | `TestParityWholeAppFindsTheShapeAndEntryPointsInEveryLanguage` (TS/JS, Python, C, Ruby, PHP; also `TestWholeAppFindsTheShapeAndEntryPoints`); the Go, Java and C# cases have no plugin Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `php_units_resolve_psr4_imports_and_map_composer_packages` | ported (added) | `TestParityPHPUnitsResolvePSR4ImportsAndMapComposerPackages` |
| `whole_app_lists_declared_dependencies_keeps_and_decisions` | ported (already) | `TestWholeAppListsDeclaredDependenciesKeepsAndDecisions` |
| `whole_app_ports_units_that_import_each_other_as_one_piece` | ported (already) | `TestWholeAppPortsUnitsThatImportEachOtherAsOnePiece` |
| `ignore_rules_above_the_repository_are_skipped_and_hiding_everything_warns` | ported (already) | `TestIgnoreRulesAboveTheRepositoryAreSkippedAndHidingEverythingWarns` |
| `platform_specific_c_stays_in_c_and_compiled_apps_are_refused` | ported (added) | `TestParityPlatformSpecificCStaysInCAndCompiledAppsAreRefused` (the `.apk` refusal and the portable unit pass) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `a_c_library_folder_reads_like_ffmpegs_libavutil` | ported (added) | `TestParityACLibraryFolderReadsLikeFfmpegsLibavutil` (`goto` and the bridgeable count pass) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `electron_apps_get_a_main_process_decision` | ported (already) | `TestElectronAppsGetAMainProcessDecision` |
| `csharp_units_resolve_namespaces_and_map_nuget_packages` | ported, added | `TestParityCSharpUnitsResolveNamespacesAndMapNugetPackages` (`internal/cli/parity_analyze_jvm_test.go`) |
| `kotlin_units_export_jvm_statics_and_map_gradle_packages` | ported, added | `TestParityKotlinUnitsExportJvmStaticsAndMapGradlePackages` (`internal/cli/parity_analyze_jvm_test.go`; the receivers are `internal/lang/kotlin`'s own tests) |
| `a_comment_inside_a_require_block_is_not_a_module` | not applicable | reads a Go source's `go.mod`: Go is the target, not a source language |
| `a_gem_group_ends_at_its_own_end` | ported (added) | `TestParityAGemGroupEndsAtItsOwnEnd` |
| `a_commented_out_maven_dependency_is_not_declared` | ported, added | `TestParityACommentedOutMavenDependencyIsNotDeclared` (`internal/cli/parity_analyze_jvm_test.go`) |
| `a_commented_out_test_package_does_not_hide_a_csharp_project` | ported, added | `TestParityACommentedOutTestPackageDoesNotHideACSharpProject` (`internal/cli/parity_analyze_jvm_test.go`) |
| `a_requirements_file_names_packages_not_urls` | ported (already) | `TestARequirementsFileNamesPackagesNotURLs` |
| `a_requirements_include_is_followed_once` | ported (already) | `TestARequirementsIncludeIsFollowedOnce` |
| `a_java_import_names_the_library_the_table_knows` | ported, added | `TestParityAJavaImportNamesTheLibraryTheTableKnows` (`internal/cli/parity_analyze_jvm_test.go`) |
| `a_function_import_does_not_name_a_composer_package` | ported (added) | `TestParityAFunctionImportDoesNotNameAComposerPackage` |
| `the_plugin_and_whole_app_read_a_manifest_the_same_way` | ported (added) | `TestParityThePluginAndWholeAppReadAManifestTheSameWay` (Ruby and Python; the Java half waits for its plugin) |
| `a_python_library_imported_as_yaml_and_declared_as_pyyaml_is_one_dependency` | ported (already) | `TestAPythonLibraryImportedAsYamlAndDeclaredAsPyYAMLIsOneDependency` |
| `python_scripts_importing_modules_from_their_own_folders_have_no_dependencies` | ported (already) | `TestPythonScriptsImportingModulesFromTheirOwnFoldersHaveNoDependencies` and `TestPythonScriptsImportingModulesFromTheirOwnFoldersAreNoDependencies` |
| `a_kotlin_import_and_its_gradle_coordinates_are_one_dependency` | ported, added | `TestParityAKotlinImportAndItsGradleCoordinatesAreOneDependency` (`internal/cli/parity_analyze_jvm_test.go`). Fixed in this review: a Gradle dependency written on the line of its `dependencies {` block was not read |
| `a_unit_importing_another_workspace_package_is_not_a_leaf` | ported (already) | `TestAUnitImportingAnotherWorkspacePackageIsNotALeaf` |
| `map_names_a_path_that_does_not_exist` | ported (added) | `TestParityMapNamesAPathThatDoesNotExist` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `map_refuses_write_and_json_together` | ported (added) | `TestParityMapRefusesWriteAndJSONTogether` (refused, nothing written; the wording differs) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `bridgeable_exports_are_counted_as_bridge_judges_them` | ported (already) | `TestBridgeableExportsAreCountedAsBridgeJudgesThem` |
| `powershell_modules_get_their_bridge_notes_and_import_order` | ported, added | `TestParityPowerShellModulesGetTheirBridgeNotesAndImportOrder` (`internal/cli/parity_analyze_jvm_test.go`) |
| `analyze_refuses_a_folder_that_does_not_exist_in_every_language` | ported (added) | `TestParityAnalyzeRefusesAFolderThatDoesNotExistInEveryLanguage` (every `core.Langs`; TS/JS and Python also in `TestACompiledFileIsRefusedAndAFolderThatDoesNotExistIsNamed`) |
| `analyze_cli_names_a_missing_folder_once_and_fails` | ported (already) | `internal/cli` `TestAnalyzeNamesAMissingFolderOnceAndFails` |
| `analyze_reports_an_unreadable_parent_instead_of_a_missing_folder` | ported (added) | `TestParityAnalyzeReportsAnUnreadableParentInsteadOfAMissingFolder` |
| `swift_packages_are_detected_with_their_targets_risks_and_packages` | ported (added) | `TestParitySwiftPackagesAreDetectedWithTheirTargetsRisksAndPackages` (`swift-algorithms` maps to `slices, iter`) |
| `the_plan_of_a_ruby_gem_with_dynamic_regex_and_eval_does_not_talk_about_javascript` | ported (added) | `TestParityThePlanOfARubyGemWithDynamicRegexAndEvalDoesNotTalkAboutJavaScript` (eval and the no-JS wording pass) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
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

### PENDING

See section 8: the open ones, after every slice had landed.


## 2. Language readers (`lang`)

The `#[cfg(test)]` tests of rust-anything's `src/lang/mod.rs`, `src/lang/syntax.rs`,
`src/lang/effects.rs`, `src/lang/python.rs` and `src/ts/{deps,discover,exports,jsdoc,mod,scan,shape,tsconfig}.rs`:
86 tests. No integration file in `tests/` has the Python or TS/JS readers as its subject:
`tests/untyped_js_types.rs` and `tests/types_doc.rs` check `bridge`'s type mapping and belong to
the bridge slice. rust-anything keeps one effects reader for every language (`lang/effects.rs`);
go-anything gives each plugin its own, so the TS and Python halves of those tests live in
`internal/lang/ts/effects_test.go` and `internal/lang/python/effects_test.go`, and the Ruby, PHP,
Swift and C halves were added in `internal/lang/parity_effects_test.go` (an external test package
that reads each plugin through its exported reader). Go tests: `internal/lang/python/*_test.go`,
`internal/lang/ts/*_test.go`, and the files this slice added, `internal/syntax/parity_syntax_test.go`,
`internal/lang/ts/parity_lang_test.go`, `internal/lang/parity_effects_test.go` and
`internal/lang/parity_syntax_test.go`.

| Count | |
| --- | --- |
| ported, already in the repository | 62 |
| ported, added by this slice | 24 (18 Go tests, all pass since 2026-12-04; 10 added in the review of the not-applicable rows, 2026-12-04) |
| not applicable | 0 |
| missing | 0 |

Per reference file: `lang/mod.rs` 0 / 0 / 4, `lang/syntax.rs` 0 / 6 / 6, `lang/effects.rs` 5 / 7 / 0,
`lang/python.rs` 24 / 0 / 0, `ts/deps.rs` 1 / 1 / 0, `ts/discover.rs` 5, `ts/exports.rs` 10,
`ts/jsdoc.rs` 2, `ts/mod.rs` 3, `ts/scan.rs` 9, `ts/shape.rs` 2, `ts/tsconfig.rs` 1 (already / added /
not applicable).

### src/lang/mod.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `kotlin_dsl_with_only_kotlin_sources_is_kotlin` | ported, added | `TestParityKotlinOrJavaProjectDetection` (`internal/cli/parity_analyze_jvm_test.go`), subtest named after it. Fixed in this review: a Maven module with Kotlin sources was Kotlin, and a build script without sources was no language |
| `a_mixed_module_stays_java` | ported, added | `TestParityKotlinOrJavaProjectDetection` (`internal/cli/parity_analyze_jvm_test.go`), subtest named after it. Fixed in this review: a Maven module with Kotlin sources was Kotlin, and a build script without sources was no language |
| `a_build_script_alone_does_not_make_a_kotlin_project` | ported, added | `TestParityKotlinOrJavaProjectDetection` (`internal/cli/parity_analyze_jvm_test.go`), subtest named after it. Fixed in this review: a Maven module with Kotlin sources was Kotlin, and a build script without sources was no language |
| `maven_with_kotlin_sources_stays_java_until_overridden` | ported, added | `TestParityKotlinOrJavaProjectDetection` (`internal/cli/parity_analyze_jvm_test.go`), subtest named after it. Fixed in this review: a Maven module with Kotlin sources was Kotlin, and a build script without sources was no language |

### src/lang/syntax.rs

The reference counts lines with `code_lines(text, Lang::X.comment_prefixes())`; the Go
counterpart is `syntax.CodeLines(text, prefixes)`, which this slice made a full port (see the
fixes). TS/JS counts with its own `loc`, also checked against the `/* */` cases.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_line_starting_with_a_dereference_is_code` | ported (added) | `TestParityALineStartingWithADereferenceIsCode` (`syntax.CodeLines`), `TestParityALineStartingWithADereferenceIsCodeInC` (`c.CodeLines` and the C plugin's LOC), and a case of `TestParityTSCountsBlockCommentsLikeTheReference` |
| `powershell_block_comment_help_is_not_code` | ported, added | `TestParityPowerShellBlockCommentHelpIsNotCode` (`internal/syntax/parity_powershell_test.go`). Fixed in this review: `<# ... #>` help counted as code (`syntax.PowerShellOutside`) |
| `powershell_delimiters_after_a_comment_or_in_a_string_open_no_block` | ported, added | `TestParityPowerShellDelimitersAfterACommentOrInAStringOpenNoBlock` (`internal/syntax/parity_powershell_test.go`) |
| `powershell_stop_parsing_tail_is_literal_and_leaves_no_state` | ported, added | `TestParityPowerShellStopParsingTailIsLiteralAndLeavesNoState` (`internal/syntax/parity_powershell_test.go`) |
| `a_block_comment_marker_inside_a_line_comment_does_not_swallow_the_next_lines` | ported, added | `TestParityABlockCommentMarkerInsideALineCommentDoesNotSwallowTheNextLines` (`internal/lang/parity_slashcomments_test.go`). Added in this review: `lang.WithoutSlashComments`, used by the Java and Kotlin Gradle readers |
| `slash_comments_are_removed_and_block_comments_still_are` | ported, added | `TestParitySlashCommentsAreRemovedAndBlockCommentsStillAre` (`internal/lang/parity_slashcomments_test.go`) |
| `a_block_comment_without_leading_stars_is_not_code` | ported (added) | `TestParityABlockCommentWithoutLeadingStarsIsNotCode` (the reference's Go file is a source language there; the prefixes are every `/* */` language's) and a TS case |
| `code_after_the_end_of_a_block_comment_still_counts` | ported (added) | `TestParityCodeAfterTheEndOfABlockCommentStillCounts` and TS cases |
| `a_block_comment_opens_only_at_the_start_of_a_line` | ported (added) | `TestParityABlockCommentOpensOnlyAtTheStartOfALine` and TS cases |
| `the_star_style_block_comment_is_still_not_code` | ported (added) | `TestParityTheStarStyleBlockCommentIsStillNotCode` and a TS case |
| `a_slash_pair_inside_a_string_stays` | ported, added | `TestParityASlashPairInsideAStringStays` (`internal/lang/parity_slashcomments_test.go`) |
| `ruby_begin_end_block_comment_is_not_code` | ported (added) | `TestParityRubyBeginEndBlockCommentIsNotCode` (passes: `syntax.CodeLines` with the reference's Ruby prefixes); the Ruby plugin's half, `TestParityRubyScanCountsBeginEndBlocksAsComments`, skips Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |

### src/lang/effects.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `code_inside_an_interpolation_stays_visible_and_the_text_around_it_does_not` | ported (added) | TS and Python: `TestCodeInsideAnInterpolationStaysVisibleAndTheTextAroundItDoesNot` in both packages; Ruby, PHP, Swift: `TestParityAnEnvironmentReadInAnInterpolationIsSeen` (Ruby passes, PHP and Swift). Kotlin, C#, PowerShell lines: those sessions Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `only_languages_with_a_post_call_test_are_observed` | ported (added) | `TestParityOnlyLanguagesWithAPostCallTestAreObserved`: Ruby and PHP see a changed argument and printed text, Swift and C keep such an export. Go, Java, Kotlin, C#, PowerShell lines: not source languages here, or other sessions |
| `a_top_level_function_of_an_observed_language_is_kept_only_for_what_is_not_seen` | ported (already) | `TestATopLevelFunctionIsKeptOnlyForWhatIsNotSeen` (python and ts) |
| `void_returns_are_nothing` | ported (added) | `TestParityVoidReturnsAreNothing` (`lang.ReturnsNothing`) |
| `mutation_spellings` | ported (added) | TS and Python: `TestMutationSpellings` in both packages; Ruby, PHP: `TestParityMutationSpellings` (Ruby passes, PHP `$o->x = 1`). Java, Go, PowerShell lines: other sessions or not a source language Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `pure_code_has_no_effect` | ported (already) | `TestPureCodeHasNoEffect` (ts and python); the Java line: the Java session |
| `prints_are_found_but_not_look_alikes` | ported (added) | TS and Python: `TestPrintsAreFoundButNotLookAlikes` in both; Ruby, PHP: `TestParityPrintsAreFound`. Java, Go, PowerShell lines: other sessions or not a source language |
| `environment_clock_and_state_are_found` | ported (added) | Python: `TestEnvironmentClockAndStateAreFound`; TS: `TestParityEnvironmentIsFound`; Ruby, PHP: `TestParityEnvironmentAndStateAreFound` (Ruby state passes; Ruby wording and PHP) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `scans_list_environment_clock_and_hash_order_in_every_spelling` | ported (added) | `TestParityScansListEnvironmentAndClockInEverySpelling`: Swift and the Ruby instance-variable case pass, Ruby and PHP risks. Go, Java, C#, Kotlin, PowerShell lines: not a source language or other sessions Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `value_returns` | ported (already) | `TestValueReturns` (ts and python) |
| `a_regex_literal_does_not_open_a_comment_or_a_string` | ported (already) | `TestARegexLiteralDoesNotOpenACommentOrAString` (ts) |
| `deleting_from_another_name_is_not_a_mutation` | ported (already) | `TestDeletingFromAnotherNameIsNotAMutation` (ts); the Python line in python `TestPureCodeHasNoEffect` |

### src/lang/python.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `maps_type_hints` | ported (already) | `TestMapsTypeHints` |
| `requirement_name_reads_the_package_of_a_requirements_line` | ported (already) | `TestRequirementNameReadsThePackageOfARequirementsLine` |
| `normalized_name_is_the_pep_503_form` | ported (already) | `TestNormalizedNameIsThePEP503Form` |
| `unix_stdlib_is_not_external` | ported (already) | `TestUnixStdlibIsNotExternal` |
| `standard_library_imports_resolve_without_dependencies` | ported (already) | `TestStandardLibraryImportsResolveWithoutDependencies` |
| `a_module_beside_the_script_or_on_its_own_sys_path_is_local` | ported (already) | `TestAModuleBesideTheScriptOrOnItsOwnSysPathIsLocal` |
| `the_path_index_answers_like_the_scans_it_replaces` | ported (already) | `TestThePathIndexAnswersLikeTheScansItReplaces` |
| `resolving_many_imports_of_a_big_workspace_stays_fast` | ported (already) | `TestResolvingManyImportsOfABigWorkspaceStaysFast` |
| `a_dotted_import_the_table_knows_keeps_its_dotted_name` | ported (already) | `TestADottedImportTheTableKnowsKeepsItsDottedName` |
| `reads_exports` | ported (already) | `TestReadsExports` |
| `reads_all_after_a_docstring_and_imports` | ported (already) | `TestReadsAllAfterADocstringAndImports` |
| `later_changes_to_all_are_followed` | ported (already) | `TestLaterChangesToAllAreFollowed` |
| `annotated_prefixed_and_commented_all_is_read` | ported (already) | `TestAnnotatedPrefixedAndCommentedAllIsRead` |
| `an_all_built_any_other_way_falls_back_to_public_names` | ported (already) | `TestAnAllBuiltAnyOtherWayFallsBackToPublicNames` |
| `another_module_all_and_reads_in_functions_keep_the_list` | ported (already) | `TestAnotherModulesAllAndReadsInFunctionsKeepTheList` |
| `scans_risks_and_imports` | ported (already) | `TestScansRisksAndImports` |
| `percent_formatting_of_a_string_literal_is_not_modulo` | ported (already) | `TestPercentFormattingOfAStringLiteralIsNotModulo` |
| `infers_numbers_from_arithmetic` | ported (already) | `TestInfersNumbersFromArithmetic` |
| `risks_are_found_however_the_module_was_imported` | ported (already) | `TestRisksAreFoundHoweverTheModuleWasImported` |
| `a_format_string_is_not_typed_as_a_number` | ported (already) | `TestAFormatStringIsNotTypedAsANumber` |
| `a_parameter_that_may_be_a_string_is_not_typed_as_a_number` | ported (already) | `TestAParameterThatMayBeAStringIsNotTypedAsANumber` |
| `maps_bytes_hints_to_bytes_dialect_type` | ported (already) | the bytes and path rows of `TestMapsTypeHints` (every case of the reference) |
| `reads_install_requires_from_setup_cfg` | ported (already) | `TestReadsInstallRequiresFromSetupCfg` |
| `reads_install_requires_from_setup_py` | ported (already) | `TestReadsInstallRequiresFromSetupPy` |

### src/ts/deps.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `splits_package_names` | ported (already) | `TestSplitsPackageNames` |
| `knows_common_packages` | ported (added) | `TestParityKnowsCommonPackages` (the Go table maps `json5` to `hujson`, a partial fit where the Rust crate is good: a different target library, so the test checks that it is known; `jiti` none, an unknown package not guessed) |

### src/ts/discover.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `classifies_files` | ported (already) | `TestClassifiesFiles` |
| `reads_package_json_with_utf8_bom` | ported (already) | `TestReadsPackageJSONWithUTF8BOM` |
| `a_template_package_json_does_not_stop_the_walk` | ported (already) | `TestATemplatePackageJSONDoesNotStopTheWalk` |
| `an_unreadable_folder_does_not_stop_the_walk` | ported (already) | `TestAnUnreadableFolderDoesNotStopTheWalk` |
| `build_output_names_are_skipped_only_beside_a_package_json` | ported (already) | `TestBuildOutputNamesAreSkippedOnlyBesideAPackageJSON` |

### src/ts/exports.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `reads_function_and_arrow_exports` | ported (already) | `TestReadsFunctionAndArrowExports` |
| `a_function_that_changes_an_argument_or_prints_is_observed_and_one_that_does_nothing_is_not` | ported (already) | `TestAFunctionThatChangesAnArgumentOrPrintsIsObservedAndOneThatDoesNothingIsNot` |
| `an_arrow_parameter_default_does_not_decide_the_body` | ported (already) | `TestAnArrowParameterDefaultDoesNotDecideTheBody` |
| `a_class_with_a_rest_parameter_or_a_mutating_method_is_kept` | ported (already) | `TestAClassWithARestParameterOrAMutatingMethodIsKept` |
| `reads_jsdoc_types_of_untyped_parameters` | ported (already) | `TestReadsJSDocTypesOfUntypedParameters` |
| `reads_classes` | ported (already) | `TestReadsClasses` |
| `notices_instanceof` | ported (already) | `TestNoticesInstanceof` |
| `reads_local_types` | ported (already) | `TestReadsLocalTypes` |
| `reads_export_lists` | ported (already) | `TestReadsExportLists` |
| `reads_commonjs_exports` | ported (already) | `TestReadsCommonJSExports` |

### src/ts/jsdoc.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `maps_jsdoc_types` | ported (already) | `TestMapsJSDocTypes` |
| `reads_param_and_return_tags` | ported (already) | `TestReadsParamAndReturnTags` |

### src/ts/mod.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `keeps_only_scripts_with_line_numbers` | ported (already) | `TestKeepsOnlyScriptsWithLineNumbers` |
| `a_second_block_stays_on_its_own_lines` | ported (already) | `TestASecondBlockStaysOnItsOwnLines` |
| `two_blocks_on_one_line_do_not_glue_their_bodies` | ported (already) | `TestTwoBlocksOnOneLineDoNotGlueTheirBodies` |

### src/ts/scan.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `comment_lines_are_not_lines_of_code` | ported (already) | `TestCommentLinesAreNotLinesOfCode` |
| `collects_imports_platforms_and_risks` | ported (already) | `TestCollectsImportsPlatformsAndRisks` |
| `flags_runtime_apis_a_port_must_reproduce` | ported (already) | `TestFlagsRuntimeAPIsAPortMustReproduce` |
| `flags_rounding_and_ascii_case_folds` | ported (already) | `TestFlagsRoundingAndASCIICaseFolds` |
| `the_common_js_traps_each_raise_a_risk` | ported (already) | `TestTheCommonJSTrapsEachRaiseARisk` |
| `a_parameter_decoded_inside_is_named_with_the_call` | ported (already) | `TestAParameterDecodedInsideIsNamedWithTheCall` |
| `each_decoder_counts_directly_and_through_one_local` | ported (already) | `TestEachDecoderCountsDirectlyAndThroughOneLocal` |
| `building_json_or_decoding_something_else_is_not_a_decoded_parameter` | ported (already) | `TestBuildingJSONOrDecodingSomethingElseIsNotADecodedParameter` |
| `a_subpath_names_the_same_builtin` | ported (already) | `TestASubpathNamesTheSameBuiltin` |

### src/ts/shape.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `parses_shapes` | ported (already) | `TestParsesShapes` |
| `resolves_named_types` | ported (already) | `TestResolvesNamedTypes` |

### src/ts/tsconfig.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `matches_like_typescript` | ported (already) | `TestMatchesLikeTypeScript` |

### Differences found and fixed

- `internal/syntax/nodes.go`, `CodeLines`: it counted only the plain case of the reference's
  `syntax::code_lines` (rust-anything `src/lang/syntax.rs:49`). It now dispatches like the
  reference: a `/*` among the prefixes counts `/* */` blocks that open at the start of a line
  (`c_style_code_lines`, line 120), and a `=begin` among them counts Ruby `=begin`/`=end` blocks
  at column 0 (`ruby_code_lines`, line 90). The PowerShell `<#` branch is left to the PowerShell
  plugin. The PHP plugin and `gate`'s PHP size already pass `/*`, so a PHP block comment without
  leading stars no longer counts as code there, as in the reference.

### PENDING

See section 8: the open ones, after every slice had landed.


## 3. Ruby and PHP

The slice `ruby-php`: the `#[cfg(test)]` tests of rust-anything's `src/lang/ruby.rs`,
`src/codegen_ruby.rs`, `src/harness_ruby.rs`, `src/lang/php.rs`, `src/codegen_php.rs` and
`src/harness_php.rs`, and the integration files `tests/ruby_recording.rs` and
`tests/ruby_unsigned.rs`. No file of `tests/` is about PHP alone; the PHP and Ruby tests inside
mixed files (`tests/loop.rs`, `tests/app.rs` and others) are listed at the end and belong to the
slice of their file. 70 tests. The Go tests are in `internal/lang/ruby/parity_ruby_test.go`,
`internal/lang/php/parity_php_test.go` (and the older `php_test.go`),
`internal/codegen/parity_ruby_test.go`, `internal/codegen/parity_php_test.go`,
`internal/harness/parity_ruby_test.go` (package `harness_test`: the record, diff and shadow runs)
and `internal/harness/parity_php_test.go` (package `harness`: `phpProjectTypes` and a diff run).
Every test added is named `TestParity...`.

| Count | |
| --- | --- |
| ported, already in the repository | 2 |
| ported, added by this slice | 60 (60 pass; 2 were PENDING until 2026-12-04, and the shared-stdout test was ported then) |
| not applicable | 9 |
| missing | 0 |

Two Go tests were added beside the reference's (`TestParityDiscoverSortsTheGemfilesGroupsIntoDevDeps`,
`TestParityTheRubyWrapperKeepsADefaultInParentheses`); they are not counted above. `src/codegen_ruby.rs` has 7 tests (`value_to_rb` there is a
helper, not a test).

### src/lang/ruby.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `grouped_gems_in_parenthesized_group_go_to_dev_deps` | ported | `TestParityGroupedGemsInParenthesizedGroupGoToDevDeps` (after the fix below) |
| `inline_group_options_go_to_dev_deps` | ported | `TestParityInlineGroupOptionsGoToDevDeps` |
| `grouped_gems_in_brace_group_go_to_dev_deps` | ported | `TestParityGroupedGemsInBraceGroupGoToDevDeps` |
| `inline_group_body_stops_at_its_brace_and_later_statements_are_runtime` | ported | `TestParityInlineGroupBodyStopsAtItsBraceAndLaterStatementsAreRuntime` |
| `yard_takes_the_name_and_the_type_in_either_order` | ported | `TestParityYardTakesTheNameAndTheTypeInEitherOrder` |
| `maps_yard_types` | ported | `TestParityMapsYardTypes` |
| `finds_module_functions` | ported | `TestParityFindsModuleFunctions` (receivers from `Receivers`; the signature from each parameter's default and keyword mark, written by the wrapper in `TestParityTheRubyWrapperKeepsADefaultInParentheses`) |
| `module_function_with_names_and_inferred_numbers` | ported | `TestParityModuleFunctionWithNamesAndInferredNumbers` |
| `extend_self_exports_the_public_methods` | ported | `TestParityExtendSelfExportsThePublicMethods` |
| `extend_of_another_module_exports_nothing` | ported | `TestParityExtendOfAnotherModuleExportsNothing` |
| `a_default_in_parentheses_keeps_its_parentheses` | ported | `TestParityADefaultInParenthesesKeepsItsParentheses`; the wrapper half in `TestParityTheRubyWrapperKeepsADefaultInParentheses` (internal/codegen) |
| `gemfile_blocks_that_open_and_close_on_one_line_or_with_begin_keep_the_group` | ported | `TestParityGemfileBlocksThatOpenAndCloseOnOneLineOrWithBeginKeepTheGroup` |
| `private_with_a_name_hides_it_and_public_ends_a_private_section` | ported | `TestParityPrivateWithANameHidesItAndPublicEndsAPrivateSection` |
| `a_format_string_is_not_typed_as_a_number` | ported | `TestParityAFormatStringIsNotTypedAsANumber` |
| `scans_division_and_integer_operator_assignments` | ported | `TestParityScansDivisionAndIntegerOperatorAssignments` |

### src/codegen_ruby.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_second_shadow_loaded_during_a_call_keeps_the_shared_stdout` | ported (added) | `TestParityASecondShadowLoadedDuringACallKeepsTheSharedStdout` (internal/shadow): the Ruby shadow keeps the reference's thread-aware `$stdout` proxy since 2026-12-04 (DECISIONS 15) |
| `lib_rs_resolves_namespaced_ruby_exceptions` | ported | `TestParityLibRsResolvesNamespacedRubyExceptions` (internal/codegen): the wrapper's `error` raises `Textkit::Nums::ParseError` through its `::` path, run with ruby; an unknown class or plain text is a `RuntimeError` |
| `the_shadow_module_indents_each_prepend_block_with_two_spaces` | not applicable | the layout of the reference's Ruby shadow, one `singleton_class.prepend` block per function; go-anything's Ruby shadow is a fixed template that redefines each target with `define_singleton_method` (DECISIONS.md 15) |
| `the_shadow_hands_back_a_binary_result` | ported | `TestParityTheShadowHandsBackABinaryResult` (internal/harness; a plain-Ruby wrapper stands in for the library as the reference's native module does) |
| `shadow_calls_on_two_threads_leave_stdout_to_the_app` | ported (added) | `TestParityShadowCallsOnTwoThreadsLeaveStdoutToTheApp` (internal/harness): got 1 mismatch, `$stdout` not restored, the app's text `a\n` only Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `rbconv_keeps_unsigned_results_above_i64_max_integers` | not applicable | reads the Rust conversion code of the reference's magnus extension; the promise (a u64 above i64 max comes back an Integer) is `tests/ruby_unsigned.rs`, ported in this file |
| `lib_rs_avoids_redundant_closure_for_zero_arg_fallible_functions` | not applicable | a clippy lint on Rust the reference generates; go-anything generates Go (and, for Rust originals, a wrapper crate the gate does not lint) |

### src/harness_ruby.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_ruby_below_the_minimum_gets_the_cause_and_the_fix` | not applicable | explain rb-sys failures while cargo builds a magnus extension; go-anything's library is built by `go build` without Ruby, and the Ruby version is `doctor`'s check |
| `a_newer_or_unknown_ruby_keeps_rb_sys_error` | not applicable | explain rb-sys failures while cargo builds a magnus extension; go-anything's library is built by `go build` without Ruby, and the Ruby version is `doctor`'s check |
| `a_ruby_chosen_through_ruby_var_says_to_change_it` | not applicable | explain rb-sys failures while cargo builds a magnus extension; go-anything's library is built by `go build` without Ruby, and the Ruby version is `doctor`'s check |
| `the_version_probe_drops_rubyopt_as_rb_sys_does` | not applicable | explain rb-sys failures while cargo builds a magnus extension; go-anything's library is built by `go build` without Ruby, and the Ruby version is `doctor`'s check |
| `other_build_failures_are_left_alone` | not applicable | explain rb-sys failures while cargo builds a magnus extension; go-anything's library is built by `go build` without Ruby, and the Ruby version is `doctor`'s check |

### tests/ruby_recording.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `ruby_recording_fails_on_unencodable_results_and_preserves_cases` | ported (added) | `TestParityRubyRecordingFailsOnUnencodableResultsAndPreservesCases`: record fails and the earlier cases.jsonl is kept (checked), but the error does not say the result cannot be encoded Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `ruby_diff_reports_missing_wrapper_target_even_if_the_error_type_matches` | ported | `TestParityRubyDiffReportsMissingWrapperTargetEvenIfTheErrorTypeMatches` (after the driver fix below): fails, `missing` in the actual, named in `Missing` |

### tests/ruby_unsigned.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_ruby_port_returns_u64_above_i64_max_as_an_integer` | ported | `TestParityARubyPortReturnsU64AboveI64MaxAsAnInteger` (the port returns `goany.Number("18446744073709551615")`: the type dialect has no u64; every case matches) |

### src/lang/php.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_phpdoc_type_with_a_space_keeps_its_arguments` | ported | `TestParityAPhpdocTypeWithASpaceKeepsItsArguments` (all five tag bodies; `TestAPhpdocTypeWithASpaceKeepsItsArguments` had the first) |
| `a_composer_json_with_a_byte_order_mark_is_read` | ported | `TestParityAComposerJSONWithAByteOrderMarkIsRead` (with the PSR-4 namespaces, which `TestAComposerJSONWithAByteOrderMarkIsRead` left out) |
| `a_phpdoc_param_or_return_with_a_space_in_its_type_is_read_whole` | ported (already) | `TestAPhpdocTypeWithASpaceKeepsItsArguments` (its `double_counts` half) |
| `maps_php_types` | ported (already) | `TestPHPTypesMapIntoTheDialect` (the same six types) |
| `finds_functions_and_static_methods` | ported | `TestParityFindsFunctionsAndStaticMethods` (the reference's source with its phpdoc; prototypes as `Decl.Target()` and `Decl.Params`) |
| `a_class_is_bridged_only_when_its_public_members_are_static_methods` | ported | `TestParityAClassIsBridgedOnlyWhenItsPublicMembersAreStaticMethods` (after the fix below, for `f`) |
| `a_class_with_a_non_public_constructor_stays` | ported | `TestParityAClassWithANonPublicConstructorStays` |
| `mixed_case_modifiers_are_read_like_their_lowercase_spelling` | ported | `TestParityMixedCaseModifiersAreReadLikeTheirLowercaseSpelling` |
| `a_reference_returning_method_keeps_the_class` | ported | `TestParityAReferenceReturningMethodKeepsTheClass` |
| `a_default_that_creates_an_object_keeps_the_class` | ported | `TestParityADefaultThatCreatesAnObjectKeepsTheClass` (after the fix below) |
| `a_default_that_depends_on_the_file_or_line_keeps_the_class` | ported | `TestParityADefaultThatDependsOnTheFileOrLineKeepsTheClass` (after the fix below) |
| `a_default_that_names_a_class_constant_keeps_the_class` | ported | `TestParityADefaultThatNamesAClassConstantKeepsTheClass` (after the fix below) |
| `a_default_that_names_an_imported_constant_keeps_the_class` | ported | `TestParityADefaultThatNamesAnImportedConstantKeepsTheClass` (after the fix below) |
| `a_class_file_must_be_replaceable_as_a_whole` | ported | `TestParityAClassFileMustBeReplaceableAsAWhole` |
| `a_default_that_ends_in_a_parenthesis_keeps_the_outer_parenthesis` | ported | `TestParityADefaultThatEndsInAParenthesisKeepsTheOuterParenthesis` |
| `resolves_import_names_from_a_group_use` | ported | `TestParityResolvesImportNamesFromAGroupUse` |
| `scans_imports_and_risks` | ported | `TestParityScansImportsAndRisks` (imports, seven risks, `packageOf`, `pcreBody`) |
| `reads_composer` | ported | `TestParityReadsComposer` (through `discover`: name, deps, dev deps, source root, own namespaces) |
| `a_builtin_type_survives_a_nullable_mark_and_a_union_or_intersection` | ported | `TestParityABuiltinTypeSurvivesANullableMarkAndAUnionOrIntersection` |
| `a_bare_array_is_array_iterable_or_null_and_nothing_else` | ported | `TestParityABareArrayIsArrayIterableOrNullAndNothingElse` |
| `a_literal_default_names_its_dialect_type` | ported | `TestParityALiteralDefaultNamesItsDialectType` |
| `a_default_in_parentheses_keeps_its_parentheses` | ported | `TestParityADefaultInParenthesesKeepsItsParentheses` |
| `unique_static_method_keeps_bare_name_while_clashes_qualify` | ported | `TestParityUniqueStaticMethodKeepsBareNameWhileClashesQualify` (`QualifyClashing`) |

### src/codegen_php.rs

The Go wrapper reads where each export is declared from the original's files (`php.Decl`) where the
reference keeps a `prototype` string; each test writes the files the reference's prototypes describe.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `qualified_splits_namespaces_and_falls_back_to_name` | ported | `TestParityQualifiedSplitsNamespacesAndFallsBackToName` (`PHPTargets`: no namespace, one level, several, a space before `(`, a static method). The "no prototype" fallback has no Go counterpart: a Decl always comes from the file |
| `static_methods_are_written_as_a_class` | ported | `TestParityStaticMethodsAreWrittenAsAClass` |
| `a_parameter_named_answer_cannot_shadow_the_response` | ported | `TestParityAParameterNamedAnswerCannotShadowTheResponse` (Go writes back by name: `$__response['args_after']['answer']`) |
| `the_response_variable_avoids_every_parameter_name` | ported | `TestParityTheResponseVariableAvoidsEveryParameterName` |
| `a_default_that_ends_in_a_parenthesis_is_written_whole` | ported | `TestParityADefaultThatEndsInAParenthesisIsWrittenWhole` |
| `a_multiline_string_default_keeps_its_bytes` | ported | `TestParityAMultilineStringDefaultKeepsItsBytes` |
| `a_static_method_target_is_its_qualified_callable` | ported | `TestParityAStaticMethodTargetIsItsQualifiedCallable` |
| `diff_counts_a_case_whose_function_is_gone_as_missing` | ported | `TestParityDiffCountsACaseWhoseFunctionIsGoneAsMissing` (internal/harness: the unit itself as the wrapper, through `Diff`; total 2, passed 1, failed 1, missing `gone`) |
| `changed_arguments_are_read_by_the_ports_mut_parameters` | ported | `TestParityChangedArgumentsAreReadByThePortsMutParameters`: `$a` and `$c` are written back, `$b` not, and the port's pointer parameters are the same two (`Plan`). Go writes back by name, so there is no positional list to mismatch |
| `the_wrapper_names_ffi_enable_when_ffi_is_refused` | ported | `TestParityTheWrapperNamesFFIEnableWhenFFIIsRefused` (with `php -l`) |
| `clashing_static_methods_keep_bare_php_names_and_write_back_right_by_ref_param` | ported | `TestParityClashingStaticMethodsKeepBarePHPNamesAndWriteBackRightByRefParam` |

### src/harness_php.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `names_are_lower_cased_and_the_ported_file_is_left_out` | ported | `TestParityNamesAreLowerCasedAndThePortedFileIsLeftOut` (`phpProjectTypes`; the ported file is the manifest's) |
| `nothing_ported_keeps_every_file` | ported | `TestParityNothingPortedKeepsEveryFile` |
| `namespaced_names_are_kept_whole_and_lower_cased` | ported | `TestParityNamespacedNamesAreKeptWholeAndLowerCased` |
| `the_first_file_wins_when_two_declare_the_same_name` | ported | `TestParityTheFirstFileWinsWhenTwoDeclareTheSameName` |
| `test_files_and_non_php_files_are_skipped` | ported | `TestParityTestFilesAndNonPHPFilesAreSkipped` |
| `an_empty_project_has_no_types` | ported | `TestParityAnEmptyProjectHasNoTypes` |

### Ruby and PHP tests in mixed files of tests/ (not counted here)

These belong to the slice that ports their file: `tests/analyze.rs`
(`php_units_resolve_psr4_imports_and_map_composer_packages`,
`the_plan_of_a_ruby_gem_with_dynamic_regex_and_eval_does_not_talk_about_javascript`,
`a_ruby_unit_is_bridged_with_magnus_and_json_keeps_its_old_value`), `tests/app.rs`
(`php_cli_records_and_replays`, `php_cli_lifts_to_pure_rust`, `ruby_cli_records_and_replays`,
`ruby_cli_lifts_to_pure_rust`), `tests/error_messages.rs`
(`the_php_driver_compares_messages_when_asked`, `the_ruby_driver_compares_messages_when_asked`),
`tests/http.rs` (`php_server`, `ruby_server`), `tests/doctor.rs`
(`doctor_reports_whether_php_has_the_ffi_extension`), `tests/native.rs`
(`php_ffi_library_changes_the_callers_reference_and_prints_through_the_caller`,
`unported_stubs_never_match_a_ruby_runtime_error`), `tests/error_resolution.rs`
(`php_error_resolution_matches_namespaced_throwables_and_falls_back`), `tests/loop.rs`
(`php_functions_bridge_record_and_diff`, `php_static_methods_bridge_record_and_diff`,
`php_static_methods_with_same_name_bridge_record_and_diff`, `ruby_modules_bridge_record_and_diff`,
`ruby_extend_self_module_bridges_records_and_diffs`), `tests/profile.rs`
(`profile_lang_php_still_names_the_profiler_to_use`), `tests/unobserved_effects.rs`
(`php_bridges_printers_and_reference_parameters_and_keeps_what_it_cannot_see`,
`ruby_bridges_mutators_and_printers_and_keeps_what_it_cannot_see`, `ruby_keeps_a_symbol_parameter`),
`tests/post_call_state.rs` (`ruby_record_keeps_the_arguments_after_the_call_and_what_it_printed`,
`ruby_a_no_op_port_of_a_mutator_and_a_printer_fails_diff`), `tests/switch.rs`
(`a_ruby_shadow_written_elsewhere_still_finds_the_built_extension`) and `tests/recording.rs`
(`record_inputs_rejects_non_object_kwargs_on_python_and_ruby`).

### Differences found and fixed

- **Gemfile groups** (`internal/lang/ruby/gemfile.go`, new; `plugin.go` `gems`): the Go plugin read
  every `gem "x"` line of the Gemfile as a runtime dependency and never read a gemspec. Ported
  `gem_names` with `opens_a_block`, `block_balance`, `has_inline_group`, `brace_events`,
  `inline_gems`, `code_before_comment` and `is_group_opener` (lang/ruby.rs:33-388): gems in a
  `group` block (`do`/`end` or braces, nested blocks counted) or with a `group:` option are
  development dependencies (`Package.DevDeps`), and the root's gemspecs are read too
  (`add_dependency`, `add_development_dependency`).
- **Division and integer risks** (`internal/lang/ruby/exports.go`, `scanFile`): `binary` and
  `operator_assignment` nodes with `/ % /= %=` add DivisionSemantics, `** << **= <<=` add
  IntegerSemantics (lang/ruby.rs:621-630).
- **Export order** (`exports.go`, `namespaceInto`): a nested module's functions came before the
  enclosing module's own; they now come where the module is, in source order (lang/ruby.rs
  `finds_module_functions`).
- **`public :name`** (`exports.go`, `namespaceInto`): `public :helper` (and
  `public_class_method`) after `private :helper` makes it public again.
- **PHP defaults that keep a class** (`internal/lang/php/exports.go`, `defaultReason`,
  `publicStaticDefaults`, `mentionsIdentifier`, `importedConstants`): a default of a public static
  method that names a class constant (`::` outside strings), names an imported constant (`use
  const`), uses `__LINE__`/`__FILE__`/`__DIR__` (any case), or creates an object (`new`) keeps the
  class in PHP, checked after the class reasons and before a method's own blocker, as
  lang/php.rs:1198-1264.
- **Ruby driver, a recorded function the manifest no longer has**
  (`internal/harness/driver.rb`): a case with no module file made `File.realpath("")` raise, and a
  manifest with no exports sent `"sources": null` (`.uniq` on nil); both ended the driver before
  the first case. Such a case now has no target and answers `missing`, as the reference's driver
  reports it (tests/ruby_recording.rs).

- **Findings of the analyze slice in internal/lang/ruby** (its tests in
  `internal/cli/parity_analyze_test.go` skipped as PENDING (internal/lang/ruby); the skips are
  removed and they now pass):
  - `Regexp.new(pattern)` adds DynamicRegex (`exports.go`, `scanFile`; lang/ruby.rs:586-592).
  - `require 'socket'` and the rest of the reference's `STDLIB` list (`net/http`, `optparse`,
    `timeout`, `io/console`, `openssl` and others, by first path segment) resolve to the platform,
    not an external dependency (`plugin.go`, `stdlib`; lang/ruby.rs:635-685).
  - A gem's package is named after its gemspec (`textkit.gemspec` gives `textkit`), not its
    folder (`plugin.go`, `Discover`; lang/ruby.rs `discover`).
  - `Lookup` reads the Ruby rows of `internal/modules/modules.toml` (`modules.Find("ruby", gem)`)
    instead of answering nothing (lang/ruby.rs `lookup`).
  - The Gemfile group tests (`TestParityAGemGroupEndsAtItsOwnEnd`,
    `TestParityThePluginAndWholeAppReadAManifestTheSameWay`,
    `TestParityManifestsDeclareDependenciesInRuby`) pass with the Gemfile fix above.

- **Findings of the lang slice** (`internal/lang/parity_effects_test.go`,
  `internal/lang/parity_syntax_test.go`; their PENDING (internal/lang/ruby|php) skips are now
  errors, and the tests pass):
  - Ruby lines of code count `=begin` blocks as comments (`scanFile` passes `"#", "=begin"`;
    src/lang/mod.rs:273).
  - A Ruby `ENV`/`Dir.pwd`/`Etc.` read is kept as "reads the environment (`ENV`): the recording
    would hold this machine's value" instead of "reads app state" (effects.rs:897).
  - The Ruby scan lists SharedState for the environment reads and ClockAndRandom for the clock
    names, line by line outside comments; the PHP scan lists `getenv(`, `$_ENV`, `$_SERVER`,
    `getcwd(`, `gethostname(` as SharedState and `time(`, `date(`, `rand(`, `mt_rand(`,
    `microtime(`, `random_int(`, `uniqid(` as ClockAndRandom, a call name only where an
    identifier starts (effects.rs `scan_risks`, lines 145-245, 941-985).
  - A PHP function that reads the environment (`getenv`, `$_SERVER` even inside a string's
    interpolation, ...) stays in PHP with the reference's reason (effects.rs `environment`).
  - A PHP parameter passed by value whose property the body sets (`$o->x = 1`) keeps the
    function: "mutates its argument `o` in place" (effects.rs `mutated_param`).
- **Findings of the loop slice** (`internal/cli/parity_loop_test.go`):
  - A PHP class with a method that returns nothing (`Voided::reset`) keeps its other static
    methods in PHP (the wrapper replaces the whole class); the void method keeps its own
    "returns nothing" reason (`php/exports.go`, `Read`, through `lang.KeptReason`).
  - `bridge --batch` and `refresh --batch` of a PHP unit are refused with "`--batch` is not
    available for PHP units yet", and a refused refresh leaves the manifest as it was
    (`codegen/php.go`, `Files`; bridge.rs `ensure_batch_support`).
  - `TestParityPHPFunctionsBridgeRecordAndDiff` and `TestParityPHPStaticMethodsBridgeRecordAndDiff`
    now pass.

### PENDING

See section 8: the open ones, after every slice had landed.


## 4. C, Swift and Rust as source languages

The reference files of this slice are C's `src/lang/c.rs`, `src/codegen_c.rs`, `src/harness_c.rs`,
`tests/c_pointers.rs` and `tests/c_structs.rs`; Swift's `src/lang/swift.rs`, `src/codegen_swift.rs`,
`src/harness_swift.rs` and `tests/swift.rs`; and Go as a source language: `src/lang/go.rs`,
`src/codegen_go.rs`, `src/harness_go.rs` and `tests/go_*.rs` (six files). go-anything mirrors Go as a
source language with Rust as a source language (`internal/lang/rust`, `internal/codegen/rust.go`,
`internal/harness/rust.go`), so each Go test is ported to its Rust counterpart where the promise
carries over. The Go tests are in `internal/lang/c/c_test.go` and `parity_c_test.go`,
`internal/lang/swift/swift_test.go`, `internal/lang/rust/rust_test.go` and `parity_rust_test.go`,
`internal/codegen/swift_test.go`, `parity_c_test.go` and `parity_swift_test.go`, and
`internal/harness/c_test.go`, `swift_test.go`, `swift_e2e_test.go`, `rust_test.go`,
`parity_c_test.go`, `parity_swift_test.go` (package-internal) and `parity_rust_test.go`.

| Count | |
| --- | --- |
| ported, already in the repository | 17 |
| ported, added by this slice | 16 (16 pass; 3 were PENDING until 2026-12-04) |
| not applicable | 23 |
| missing | 0 |

By language: C 18 tests (6 already, 4 added, 8 not applicable); Swift 16 (11 already, 4 added of
which 2 PENDING, 1 not applicable); Go as source, ported to Rust 22 (8 added of which 1 PENDING, 14
not applicable).

### src/lang/c.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_volatile_byte_buffer_is_still_a_buffer` | ported (already) | `TestAVolatileByteBufferIsStillABuffer` |
| `specifiers_may_come_in_any_order_and_int_is_implied` | ported (already) | `TestSpecifiersMayComeInAnyOrderAndIntIsImplied` |
| `reads_drop_in_candidates` | ported (already) | `TestReadsDropInCandidates` (`checksum(const char *, size_t)` is a string with a separate length, kept in C, as the reference's next test says; `main` is never a prototype) |
| `an_array_pointer_and_a_string_with_a_length_stay_in_c` | ported (already) | `TestAnArrayPointerAndAStringWithALengthStayInC` |
| `pairs_pointers_with_lengths_and_resolves_typedefs` | ported (added) | `TestParityPairsPointersWithLengthsAndResolvesTypedefChains` (a typedef of a typedef, an enum typedef, arch folders through `InArchDir` and `Scan`'s `PlatformSpecific` risk). The reference's `ptr:N` returns (`encode`, `find`) are kept in C by design (docs/languages.md, "Kept in C: a returned pointer"); the test asserts that |
| `passes_structs_of_scalars_by_value_and_char_pointer_pointers` | not applicable | structs by value and `char **` outs cross the reference's C bridge; go-anything keeps them in C (docs/languages.md, "Kept in C"; `classify` in internal/lang/c), so there is no such crossing to test |
| `counts_the_implementations_ported_functions_call` | ported (added) | `TestParityCountsTheImplementationsPortedFunctionsCall` (new `CalledImplementations`) |
| `scans_c_risks` | ported (already) | `TestScansCRisks` |

### src/codegen_c.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_shadow_gives_the_port_a_cursor_into_its_own_copy` | not applicable | the cursor is a `char **` argument, which stays in C in go-anything |
| `test_pointee` | not applicable | helpers that peel `*` off `**` types for the reference's Rust ABI layer; go-anything's C bridge carries one-star pointers only (`pointee` in internal/lang/c, `TestAVolatileByteBufferIsStillABuffer`) |
| `test_inner` | not applicable | helpers that peel `*` off `**` types for the reference's Rust ABI layer; go-anything's C bridge carries one-star pointers only (`pointee` in internal/lang/c, `TestAVolatileByteBufferIsStillABuffer`) |
| `test_c_decl` | ported (added) | `TestParityCDecl` (every reference case, `const char *const *argv` included, and the prototype spellings) |

### src/harness_c.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `c_units_record_only_where_the_driver_can_fork` | ported (added) | `TestParityCUnitsRecordOnlyWhereTheDriverCanFork` (new `cForking`, called by the C driver's `Command`) |
| `c_literal_escapes_quotes_question_marks_and_non_ascii_bytes` | not applicable | the reference compiles recorded cases into a C driver as literals; go-anything's C driver reads the cases at run time and writes no C literal |
| `a_second_driver_run_in_the_crate_waits_for_the_first` | not applicable | nothing shared to lock: the C driver compiles `original.so` under a per-process name and renames it into place, and writes its signatures atomically |
| `timings_from_an_earlier_run_are_not_read_as_this_ones` | not applicable | the reference reads bench timings from a file a previous run could leave; go-anything's driver sends them on its own pipe (fd 3) |

### tests/c_pointers.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `pointer_arguments_cross_the_c_bridge` | ported (already) | `TestCEndToEnd` (bytes with a length, a written buffer, out scalars, strings, typedef'd scalars, a project `time.h`; record, build, diff, wrong ports refused). Differences by design: `find_byte` returns a pointer and is kept in C; `refresh` of a module with out arguments is refused (`bridge --force`) rather than read as `CChars`; bench and gate are not run there |

### tests/c_structs.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `structs_by_value_and_pointers_into_strings_cross_the_c_bridge` | not applicable | structs by value and `char **` outs cross the reference's C bridge; go-anything keeps them in C (docs/languages.md, "Kept in C"; `classify` in internal/lang/c), so there is no such crossing to test |

### src/lang/swift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `types_map_to_the_dialect_or_a_reason` | ported (already) | `TestTypesMapToTheDialectOrAReason` |
| `a_prototype_reads_back_with_labels_and_defaults` | ported (already) | `TestAPrototypeReadsBackWithLabelsAndDefaults` |
| `exports_are_top_level_and_visible` | ported (already) | `TestExportsAreTopLevelAndVisible` |
| `scans_imports_and_swift_risks` | ported (already) | `TestScansImportsAndSwiftRisks` |
| `package_dependencies_are_named_from_the_manifest` | ported (already) | `TestPackageDependenciesAreNamedFromTheManifest` |

### src/codegen_swift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `an_array_of_unsigned_integers_keeps_its_range_too` | ported (added) | `TestParityAnArrayOfUnsignedSwiftIntegersKeepsItsRangeToo`: `[UInt64]`, `UInt64?`, `[[UInt]]` give the port `int64`, not `uint64` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `the_generated_file_imports_what_its_error_messages_need` | ported (already) | `TestTheSwiftCodecCarriesUnsignedIntegersAndImportsFoundation` (the import, before the first declaration) |
| `the_codec_carries_an_unsigned_case_and_its_conformances` | ported (already) | `TestTheSwiftCodecCarriesUnsignedIntegersAndImportsFoundation` |
| `the_wrapper_keeps_labels_defaults_and_throws` | ported (already) | `TestTheSwiftWrapperKeepsLabelsDefaultsAndThrows` and `TestTheSwiftDriverDecodesCallsAndNamesTheErrorOfThePort` |

### src/harness_swift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_target_is_its_sources_folder` | ported (added) | `TestParityASwiftTargetIsItsSourcesFolder` |
| `traps_match_traps_and_errors_match_type_and_message` | ported (already) | `TestSwiftErrorsAgreeOnTypeAndText` (ok values are compared by the shared diff) |
| `a_case_that_answered_before_the_kill_is_not_timed_out` | ported (added) | `TestParityASwiftCaseThatAnsweredBeforeTheKillIsNotTimedOut` (a Swift original whose `atexit` outlasts the per-case limit: its answered case is recorded as timed out) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `two_runs_of_one_driver_keep_their_own_answers` | ported (added) | `TestParityTwoRunsOfOneSwiftDriverKeepTheirOwnAnswers` (one compiled driver, two concurrent runs, real swiftc) |

### tests/swift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_target_is_bridged_with_its_labels_and_throws` | ported (already) | `TestSwiftPortedMatchesAndWrongPortsFail` (stubs, wrapper with labels and throws, the C module) and `TestTheFixtureTargetIsReadThroughThePlugin` (`applyTwice` kept as a closure). The `--batch` and shadow refusals are the bridge's and shadow's |
| `a_target_records_diffs_and_gates` | ported (already) | `TestSwiftPortedMatchesAndWrongPortsFail` (record with traps, diff of a correct port, five wrong ports refused); gate is not run there |
| `a_swift_crate_is_benched_with_a_row_per_function` | not applicable | `bench` is not built for Swift (docs/languages.md, Swift: no `shadow`, `--batch`, `bench` or `profile` yet). A real gap, listed as a follow-up in docs/STATUS.md |

### src/lang/go.rs, ported to Rust as a source language

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `maps_types` | ported (added) | `TestParityMapsTypes` (`Vec<String>`, `HashMap<String, Vec<i64>>`; a struct and integer keys refused) |
| `a_fixed_size_array_is_a_list_only_as_a_whole_parameter_or_result` | not applicable | Go as a source language (Go arrays, structs and local types of the original package); Go is the target, and the Rust counterpart keeps arrays and structs in Rust (docs/languages.md) |
| `a_struct_with_a_fixed_size_array_field_is_not_a_plain_struct` | not applicable | Go as a source language (Go arrays, structs and local types of the original package); Go is the target, and the Rust counterpart keeps arrays and structs in Rust (docs/languages.md) |
| `hidden_nested_struct_does_not_add_phantom_fields` | not applicable | Go as a source language (Go arrays, structs and local types of the original package); Go is the target, and the Rust counterpart keeps arrays and structs in Rust (docs/languages.md) |
| `finds_exports` | ported (added) | `TestParityFindsExports` (public functions in order; a method and a private function left out; a generic one kept; a struct parameter kept). Go's variadic has no Rust counterpart |
| `collects_exported_sentinel_errors` | not applicable | Go sentinel errors (`var ErrX = errors.New(...)`) of a Go original; Go is the target. A Rust error is a value of a type, rebuilt as `Err: <message>` (internal/lang/rust) |
| `unquotes_errors_new_literals` | not applicable | Go sentinel errors (`var ErrX = errors.New(...)`) of a Go original; Go is the target. A Rust error is a value of a type, rebuilt as `Err: <message>` (internal/lang/rust) |

### src/codegen_go.rs, ported to Rust as a source language

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `reads_a_fixed_size_array` | not applicable | Go as a source language (Go arrays, structs and local types of the original package); Go is the target, and the Rust counterpart keeps arrays and structs in Rust (docs/languages.md) |
| `go_codegen_reserves_its_own_bindings` | ported (added) | `TestParityRustWrapperAndDriverReserveTheirOwnBindings` (parameters `answer`, `e`, `v`, `args`, `a0` and a function `goany`; record, build, diff all match with real cargo) |
| `qualifies_local_types` | not applicable | Go as a source language (Go arrays, structs and local types of the original package); Go is the target, and the Rust counterpart keeps arrays and structs in Rust (docs/languages.md) |
| `maps_sentinel_errors_in_wrapper_driver_and_shadow` | not applicable | Go sentinel errors (`var ErrX = errors.New(...)`) of a Go original; Go is the target. A Rust error is a value of a type, rebuilt as `Err: <message>` (internal/lang/rust) |
| `diff_handles_legacy_cases_without_sentinel_and_rejects_plain_error` | not applicable | Go sentinel errors (`var ErrX = errors.New(...)`) of a Go original; Go is the target. A Rust error is a value of a type, rebuilt as `Err: <message>` (internal/lang/rust) |
| `typed_rs_avoids_redundant_closure_for_zero_arg_fallible_functions` | not applicable | a clippy lint on Rust the reference generates; go-anything generates Go (and, for Rust originals, a wrapper crate the gate does not lint) |
| `record_keeps_nested_non_finite_floats_and_invalid_utf8` | ported (added) | `TestParityRustRecordKeepsNestedNonFiniteFloats` (NaN and infinities inside lists and f32, as arguments and results, recorded with markers; a port matches). A Rust `String` cannot hold invalid UTF-8 |

### src/harness_go.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `local_module_version_follows_the_major_version_in_the_path` | not applicable | Go's module major-version rule for a Go original; Go is the target, and the Rust wrapper depends on the original by path, with no version |
| `a_rebuild_relinks_the_driver_and_drops_foreign_static_libraries` | not applicable | a Go original linked statically into the driver; the Rust driver of go-anything loads `build/lib<unit>` with `dlopen` at run time, so no static library can go stale |

### tests/go_*.rs, ported to Rust as a source language

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `records_go_internal_packages` (go_internal_packages.rs) | not applicable | a Go `internal/` package of a Go original; the Rust counterpart, a private module, cannot be called from outside the crate and stays in Rust with its reason (`TestAPrivateModuleKeepsItsFunctionsInRust`) |
| `record_reads_tabbed_go_mod_directives_with_comments` (go_mod_directives.rs) | ported (added) | `TestParityRustRecordReadsACargoTomlWithTabsAndComments` (records) and `TestParityCargoTomlWithTabsAndCommentsNamesTheCrate` (internal/lang/rust) |
| `record_resolves_versioned_go_modules_in_directories_with_spaces` (go_module_paths.rs) | ported (added) | `TestParityRustRecordsCratesInFoldersWithSpaces` (a dashed package name, a `[lib] name`) |
| `record_uses_cgo_when_available_for_the_original_module` (go_record_cgo.rs) | ported (added) | `TestParityRustRecordsAnOriginalThatCallsC` (`extern "C"` `labs`) |
| `go_ports_run_once_per_call_and_the_shadow_leaves_stdout_alone` (go_shadow.rs) | not applicable | the shadow of a Go original; Rust originals have no shadow in go-anything (docs/languages.md: "`enable` and `shadow` do nothing else") |
| `unsigned_64_bit_go_integers_keep_their_range_in_the_port` (go_unsigned.rs) | ported (added) | `TestParityUnsigned64BitRustIntegersKeepTheirRangeInThePort`: the recording holds `11400714819323198485`, but the stubs take `int64` for `u64`/`usize` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |

### Differences found and fixed

- `internal/lang/c/c.go` `resolveType`: follows a typedef of a typedef (`typedef Checksum Alias;`);
  before, `Alias` stayed unresolved and the function was kept in C (lang/c.rs:1293).
- `internal/lang/c/c.go` `Scan`: a file under an architecture folder (`x86/`, `arm/`, ...) gets the
  `PlatformSpecific` risk; new `InArchDir` (lang/c.rs:311, used by analyze.rs:712).
- `internal/lang/c/c.go`: new `CalledImplementations` (lang/c.rs:1096).
- `internal/codegen/c.go` `cDecl`: keeps the pointer part from the first `*` as written, so
  `const char *const *` declares `const char *const *argv` (codegen_c.rs:1036).
- `internal/harness/c.go`: the C driver refuses to run on Windows with the reference's message
  (`cForking`, harness_c.rs:161).
- `internal/lang/rust/exports.go` `readCargo`: a comment after a section header (`[package] # x`)
  hid the package, and a `'literal'` value was not read (go_mod_directives.rs).

Findings of other slices in these packages, fixed here (their tests' PENDING skips removed):

- `internal/lang/c/c.go` `Discover`/`Scan`: a `.c` file's imports include those of its own header
  (`a.h` beside it, or `include/a.h`), so a unit depends on what its header includes
  (analyze.rs:464 `own_header`). Test: `TestParityACUnitDependsOnWhatItsOwnHeaderIncludes`
  (internal/cli/parity_analyze_test.go).
- `internal/lang/c/c.go` `Scan`: a number cast to a pointer (a fixed address), inline assembly,
  bit fields, `__declspec`, `volatile`, `packed`/`aligned`/`section`/`interrupt`/`naked` attributes
  and `#pragma pack` are `PlatformSpecific` (lang/c.rs `scan`), so such a unit is kept in C. Test:
  `TestParityPlatformSpecificCStaysInCAndCompiledAppsAreRefused`.
- `internal/lang/c/c.go` `Resolve`: also tries `include/<spec>` and `src/<spec>`, and drops the
  first folder of `"libavutil/base64.h"` when no project file is under it (the analyzed folder is
  libavutil itself), so the test that includes it is credited (lang/c.rs `resolve`); with the arch
  folder risk above, `x86/` is kept in C. Test: `TestParityACLibraryFolderReadsLikeFfmpegsLibavutil`.
- `internal/lang/c/c.go` `Lookup`: reads the `[[c]]` rows of internal/modules/modules.toml
  (lang/c.rs:356); it returned nothing.
- `internal/lang/swift/effects.go` `blank`: the code of a `\(...)` interpolation stays visible
  (its own strings and nesting comments blanked), so an environment read in it keeps the export
  in Swift (effects.rs `interpolation_end`). Test: `TestParityAnEnvironmentReadInAnInterpolationIsSeen`
  (internal/lang/parity_effects_test.go).

### PENDING

See section 8: the open ones, after every slice had landed.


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
| ported, already in the repository | 42 (`java_declarations` found in the review of the not-applicable rows, 2026-12-04) |
| ported, added (14 pass: 7 by this slice, 7 `library.rs` tests on 2026-12-04; 2 in that review) | 16 |
| not applicable | 4 |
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
| `go_names_and_pprof` | not applicable | profiling a Go original with pprof; Go is the target, not a source |
| `java_declarations` | ported, already | `TestJavaDeclarations` (`internal/profile/java_test.go`) |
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
| `module_names_stay_unique_when_a_unit_is_named_like_a_suffixed_one` | ported (added) | `TestParityModuleNamesStayUniqueWhenAUnitIsNamedLikeASuffixedOne` (internal/frontdoor; library front doors built 2026-12-04) |
| `every_export_is_pending_until_its_unit_is_wired` | ported (added) | `TestParityEveryExportIsPendingUntilItsUnitIsWired` (internal/frontdoor) |
| `a_wired_unit_is_pending_only_for_the_exports_it_kept` | ported (added) | `TestParityAWiredUnitIsPendingOnlyForTheExportsItKept` (internal/frontdoor) |
| `nothing_is_pending_once_every_unit_is_wired_and_keeps_nothing` | ported (added) | `TestParityNothingIsPendingOnceEveryUnitIsWiredAndKeepsNothing` (internal/frontdoor) |
| `a_unit_is_found_with_or_without_a_trailing_slash` | ported (added) | `TestParityAUnitIsFoundWithOrWithoutATrailingSlash` (internal/frontdoor) |
| `an_unknown_unit_names_itself_and_the_units_that_exist` | ported (added) | `TestParityAnUnknownUnitNamesItselfAndTheUnitsThatExist` (internal/frontdoor) |

### tests/profile.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `profile_python_workload_finds_hot_function` | ported (added) | `TestParityProfilePythonWorkloadFindsHotFunction` (real python3: `lev` in `lib.py`, at least 3000 calls, the bridge command in the Markdown) |
| `profile_node_workload_finds_hot_function` | ported (added) | `TestParityProfileNodeWorkloadFindsHotFunction` (real node: `lev` in `$lib.js`, the bridge command quotes `'$lib.js'`). The reference returns early below node 24; go-anything passes `--cpu-prof` as arguments to older nodes, so it runs on any node |
| `profile_java_workload_whose_child_jvm_prints_to_a_pipe` | ported, added | `TestParityProfileJavaWorkloadWhoseChildJVMPrintsToAPipe` (`internal/profile/parity_java_test.go`) |
| `profile_java_keeps_the_samples_of_a_child_jvm` | ported, added | `TestParityProfileJavaKeepsTheSamplesOfAChildJVM` (`internal/profile/parity_java_test.go`) |
| `profile_and_go_help_only_list_the_five_profiled_languages` | ported (added) | `TestParityProfileAndGoHelpOnlyListTheProfiledLanguages` (the languages go-anything profiles: ts, python, ruby; none of csharp, php, kotlin, powershell, swift). `profile` passes; `go` skips Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `go_names_itself_when_the_language_is_not_profiled` | ported (added) | `TestParityGoNamesItselfWhenTheLanguageIsNotProfiled` |
| `profile_lang_php_still_names_the_profiler_to_use` | ported (already) | `TestProfileLangPHPStillNamesTheProfilerToUse` (internal/cli) |

### tests/library.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_public_api_is_found_in_every_language` | ported (added) | `TestParityThePublicAPIIsFoundInEveryLanguage` (internal/frontdoor), for the source languages go-anything has |
| `shadows_honor_the_unit_kill_switch` | ported (already) | `TestTheModesAndTheUnitSwitchChooseWhichSideAnswers` (internal/shadow: the unit's switch sends the unit back to the original, for each shadowed language; the reference's go and java fixtures do not apply) |
| `a_ts_library_moves_unit_by_unit` | not applicable | wiring a library's units through its front door is not built: `app front-door --library` writes the Go module of the public API, and `app wire` wires CLI and server units only. A real gap, listed as a follow-up in docs/STATUS.md |
| `a_python_library_keeps_what_cannot_move` | not applicable | wiring a library's units through its front door is not built: `app front-door --library` writes the Go module of the public API, and `app wire` wires CLI and server units only. A real gap, listed as a follow-up in docs/STATUS.md |
| `a_c_library_lifts_to_one_pure_rust_crate` | not applicable | lifting a library front door into one pure Go module is not built (it needs the library wiring above). Follow-up in docs/STATUS.md |

### Differences found and fixed

- `internal/cli/cmd_profile.go`: `profile --help` and `--lang` said "ts or python" although
  `internal/profile/ruby.go` registers a Ruby profiler; it now names ruby, with a `ruby bench.rb`
  example (reference `src/main.rs` lines 321-333 list every profiled language).
- `internal/profile/node.go`, `profile.go` (no change in behavior, to make the reference's test
  possible): `cpuProfProbe` now builds the probe command itself (program, the workload's folder,
  the environment without `NODE_OPTIONS`) as the reference's `cpu_prof_probe` does, and `output`
  runs a prepared command; the scratch folder of a call comes from `workDir` (reference
  `work_dir`). `TestTheNodeIsAskedForItsVersionAndFlags` follows the new signature.

### PENDING

See section 8: the open ones, after every slice had landed.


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
| ported, already in the repository | 19 | 14 | 33 |
| ported, added by this slice | 1 (1 pass) | 31 (29 pass; 13 were PENDING until 2026-12-04; 2 added and 4 found already ported in the review of the not-applicable rows, 2026-12-04; 3 added that day with the Android profile and the wasm bridge) | 32 (32 pass) |
| not applicable | 1 | 5 | 6 |
| missing | 0 | 0 | 0 |

### src/go.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_retry_prompt_shows_each_difference_once_with_where_it_starts` | ported (added) | `TestParityTheRetryPromptShowsEachDifferenceOnceWithWhereItStarts` |
| `batch_only_diff_failure_is_classified_as_mismatch` | not applicable | a hand-written batch test file colliding with diff's; go-anything's `diff` carries no batch results, and gate's `batch` check runs in a temporary folder |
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
| `bridge_writes_a_crate_and_never_overwrites_it` | ported (added) | `TestParityBridgeWritesAModuleAndNeverOverwritesIt`: exports and signatures pass; the refusal's wording and the blocked unit differ (below) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `bridge_refuses_a_js_kind_for_a_unit_in_another_language` | ported (added) | `TestWasmKindIsForTSUnits` (internal/harness) (added 2026-12-04 with the Android profile and the wasm bridge) |
| `diff_rejects_an_empty_recording` | ported (added) | `TestParityDiffRejectsAnEmptyRecording` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `record_rejects_a_device_on_host_before_saving_settings` | ported (added) | `TestAndroidFlagsNeedTheAndroidProfile` (internal/cli) (added 2026-12-04 with the Android profile and the wasm bridge) |
| `record_points_a_decoded_parameter_at_inputs` | ported (added) | `TestParityRecordPointsADecodedParameterAtInputs` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `record_and_diff_catch_a_behavior_change` | ported (added) | `TestParityRecordAndDiffCatchABehaviorChange` (redaction through `diff --json --redact`) |
| `diff_replays_large_strings_with_lone_surrogates` | ported (added) | `TestParityDiffReplaysLargeStringsWithLoneSurrogates` |
| `float_tolerance_preserves_object_key_order_unless_requested` | ported (added) | `TestParityFloatTolerancePreservesObjectKeyOrderUnlessRequested` |
| `shadow_returns_the_original_and_reports_mismatches` | ported (already) | `TestTheShadowReturnsTheOriginalsResultAndReportsPlantedMismatches`, `TestTheModesAndTheUnitSwitchChooseWhichSideAnswers` (internal/shadow, with a real build) |
| `mcp_app_record_refuses_a_string_argument_that_is_not_a_string` | ported (added) | `TestParityMCPAppRecordRefusesAStringArgumentThatIsNotAString` |
| `mcp_app_record_with_no_http_names_ready_in_its_refusal` | ported (added) | `TestParityMCPAppRecordWithNoHTTPNamesReadyInItsRefusal` |
| `mcp_runs_analyze` | ported (already) | `TestReadAndWriteToolsOnARealPortModule` (internal/mcp: `go-anything/analyze@1`, not an error) |
| `record_follows_bundler_style_imports` | ported (added) | `TestParityRecordFollowsBundlerStyleImports` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `record_registers_its_resolver_from_a_path_with_url_delimiters` | ported (added) | `TestParityRecordRegistersItsResolverFromAPathWithURLDelimiters` |
| `async_functions_get_async_bindings` | ported (added) | `TestParityAsyncFunctionsGetAsyncBindings` (Go form: the port is synchronous, the wrapper keeps `async`; napi/wasm features have no counterpart) |
| `benchmark_awaits_async_typescript_calls_and_counts_rejections` | ported (already) | `TestBenchTimesBothSidesAndMarksFunctionsThatDoNotMatch` (internal/harness) |
| `benchmark_marks_functions_whose_cases_do_not_match` | ported (already) | `TestBenchTimesBothSidesAndMarksFunctionsThatDoNotMatch`, `TestTheVerdictLeavesOutFunctionsThatDoNotMatch` |
| `classes_are_bridged_recorded_and_replayed` | ported (already) | `TestTSClassEndToEnd` (internal/harness) |
| `recording_substitutes_typescript_extensions_from_emitted_module_imports` | ported (added) | `TestParityRecordingSubstitutesTypeScriptExtensionsFromEmittedModuleImports` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `tsconfig_aliases_are_followed` | ported (added) | `TestParityTSConfigAliasesAreFollowed`: the analyze half passes (`src/lib/`, `src/util/`); record does not resolve the aliases Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `record_prefers_an_exact_tsconfig_alias_to_a_matching_wildcard` | ported (added) | `TestParityRecordPrefersAnExactTSConfigAliasToAMatchingWildcard` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `record_resolves_workspace_packages_to_source` | ported (added) | `TestParityRecordResolvesWorkspacePackagesToSource` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `python_required_optional_port_local_type_compiles` | ported (added) | `TestParityPythonRequiredOptionalPortLocalTypeCompiles` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `python_modules_bridge_record_and_diff` | ported (added) | `TestParityPythonModulesBridgeRecordAndDiff` (gate's `error cases` and `panics`; a pure-Python stand-in; no `build.rs`) |
| `module_is_refused_for_a_python_crate` | not applicable | the reference's `--module` replays a different JS module of a TS crate; go-anything's record and diff always load the built library through the generated wrapper, so there is no `--module` |
| `c_bridge_string_helper_does_not_collide_with_source_names` | ported (added) | `TestParityCBridgeStringHelperDoesNotCollideWithSourceNames` |
| `c_units_bridge_record_and_diff` | ported (added) | `TestParityCUnitsBridgeRecordAndDiff`: kept, signatures, header, record and diff pass; the batch refusal's text differs Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `go_packages_bridge_record_and_diff` | ported, already | `TestRustEndToEnd` (`internal/harness/rust_test.go`), with Rust, go-anything's counterpart of a Go source: bridge a crate, record, port, build and diff |
| `go_fixed_size_arrays_bridge_record_and_diff` | not applicable | Go as a source language (Go arrays end to end); its Rust counterpart keeps `[T; N]` in Rust (docs/languages.md), so there is nothing to bridge |
| `ruby_modules_bridge_record_and_diff` | ported (added) | `TestParityRubyModulesBridgeRecordAndDiff`: kept, signatures, record, error cases, diff and the 10-row exception table pass; Ruby batch classes are missing Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `ruby_extend_self_module_bridges_records_and_diffs` | ported (added) | `TestParityRubyExtendSelfModuleBridgesRecordsAndDiffs` |
| `java_record_reads_classpath_for_classes_outside_the_tree` | ported, added | `TestParityLoopJavaRecordReadsClasspathForClassesOutsideTheTree` (`internal/harness/parity_loop_jvm_test.go`) |
| `java_classes_bridge_record_and_diff` | ported, already | `TestJavaEndToEnd` (`internal/harness/java_test.go`): the fixture bridged, recorded with the real JDK, a correct port matching every case, wrong ports refused. Its batch half differs by decision: Java units refuse `--batch` (DECISIONS.md 25) |
| `kotlin_functions_bridge_record_and_diff` | ported, already | `TestKotlinPortedMatchesAndWrongPortsFail` (`internal/harness/kotlin_test.go`) |
| `android_build_installs_a_jni_library` | ported (added) | `TestAndroidBuildJavaForEveryKindOfABI`, `TestAndroidBuildKotlin` (internal/harness; skip without an NDK) (added 2026-12-04 with the Android profile and the wasm bridge) |
| `batches_keep_items_in_rust` | ported (already) | `TestBridgeAndRefreshAddBatchesOrRefuseThem` (internal/bridge), `TestBatchesRefuseWhatTheReferenceRefuses`, `TestEveryKindOfBatchGeneratesCodeThatParses`, `TestFindIndexReadsTheIndexAPortDefines` (internal/codegen), `TestBatchesTSEndToEnd` |
| `custom_batch_index_is_checked_by_diff_and_gate_while_default_index_is_not_checked_twice` | ported (already) | gate half: `TestBatchCheckPassesTheDefaultIndexAndThePortsOwn`, `TestBatchCheckRefusesABatchThatDiffers`, `TestGateRunsTheBatchCheck` (internal/gate). Batch results in `diff` and the MCP `diff` are not built (docs/STATUS.md "Not built yet"); the default index is checked on purpose |
| `custom_batch_check_preserves_handwritten_tests_and_enforces_tolerance_and_rank_edges` | not applicable | the batch check program is written to a temporary folder (no hand-written file to collide with), and it compares with the recorded tolerance and ranks as `TestParityBatchCheck...` in internal/gate do |
| `custom_batch_index_checks_typed_errors_singleton_rank_and_partial_abort` | ported (already) | typed errors: `TestBatchCheckRefusesABatchThatDiffers` ("a wrong error"); known-diffs in the batch check and a per-index report after an abort are not built |
| `diff_compares_own_proto_named_properties_in_arguments_and_results` | ported (added) | `TestParityDiffComparesOwnProtoNamedPropertiesInArgumentsAndResults` |
| `batches_use_the_chosen_allocator` | not applicable | the reference chooses a Rust allocator (mimalloc, rusty_alloc) for batches; Go has its own runtime allocator and no choice (PLAN.md term table) |
| `php_functions_bridge_record_and_diff` | ported (added) | `TestParityPHPFunctionsBridgeRecordAndDiff`: kept, signatures, wrapper, shadow refusal, `$undefined` default and error types pass; `--batch` is not refused Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `php_static_methods_bridge_record_and_diff` | ported (added) | `TestParityPHPStaticMethodsBridgeRecordAndDiff`: five kept reasons, wrapper, `php -l`, record and diff pass; `Voided::size` is bridged Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `php_static_methods_with_same_name_bridge_record_and_diff` | ported (added) | `TestParityPHPStaticMethodsWithSameNameBridgeRecordAndDiff` |
| `csharp_static_methods_bridge_record_and_diff` | ported, already | `TestCSharpPortedMatchesAndWrongPortsFail` (`internal/harness/csharp_e2e_test.go`); `--batch` is refused for C# as the reference does (DECISIONS.md 25) |
| `python_float_subclass_records_as_its_float_value` | ported (added) | `TestParityPythonFloatSubclassRecordsAsItsFloatValue` |
| `gate_catches_hard_coded_results_edited_recordings_and_removed_tests` | ported (already) | `TestLiteralsNameOneOrTwoRecordedValuesAndPassThemButFailFromThree`, `TestLiteralsAMarkerExcusesAtMostTwoAndNeedsAReason`, `TestAppendedCasesAreFineButARecordedLineEditedIsNot`, `TestADeletedTestFailsTheNextGate` (internal/gate) |
| `go_lets_its_agent_run_diff_while_it_holds_the_recording` | ported (already) | `TestTheAgentCanBuildAndDiffDuringItsTurn` |
| `csharp_value_tuples_bridge_record_and_diff` | ported, added | `TestParityLoopCSharpValueTuplesBridgeRecordAndDiff` (`internal/harness/parity_loop_jvm_test.go`) |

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

### PENDING

See section 8: the open ones, after every slice had landed.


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
| ported, added by this slice | 69 (69 pass since 2026-12-04; one added that day with the Android profile) |
| not applicable | 14 |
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
| `a_fuzz_time_too_large_for_a_duration_is_an_error_not_a_panic` | ported (added) | `TestParityAFuzzTimeTooLargeForADurationIsAnErrorNotAPanic`: an error, no panic; the wording is wrong (below) Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `go_refuses_zero_rounds_and_rounds_without_agent` | ported (added) | `TestParityGoRefusesZeroRoundsAndRoundsWithoutAgent` |
| `a_negative_fuzz_time_names_the_range_and_the_value` | ported (added) | `TestParityNumericArgumentsRejectWrongTypesNegativesAndOverflow` |
| `end_state_is_one_of_three_names_or_none` | not applicable | an MCP `end_state` argument; go-anything's `bridge` tool has no end state, and the argument is refused as unknown (`TestParityABadArgumentIsInvalidArguments`) |
| `allocator_defaults_only_when_omitted` | not applicable | the reference chooses a Rust allocator (mimalloc, rusty_alloc) for batches; Go has its own runtime allocator and no choice (PLAN.md term table) |
| `bridge_refuses_a_bad_allocator_before_writing_anything` | ported (added) | `TestParityBridgeRefusesABadArgumentBeforeWritingAnything` (Go form: `allocator`, `kind` and a bad `lang` refused, no module written) |
| `kind_profile_and_keep_reject_unknown_or_non_string_values` | ported (added) | `keep`: `TestParityABadArgumentIsInvalidArguments`; `kind` (`cshared`/`wasm`), `profile` (`host`/`android`), `abi` and `api`: `TestParityKindAndProfileRejectUnknownOrNonStringValues` (added 2026-12-04 with the Android profile and the wasm bridge) |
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
| `a_record_waits_for_the_recording_before_it_changes_the_settings` | not applicable | the reference's MCP server takes a recording lock itself; go-anything's tools run the command line as a child, so the wait is `record`'s own, and Go's `record` takes no recording lock (only `fuzz`'s put-back does) |
| `a_cancelled_call_lets_go_of_the_recording_lock` | ported (already) | `TestACancelledCallIsKilledAndAnswersNothing`: the process group is killed, and Go's lock is a `flock` the system releases with the process |
| `a_bad_timeout_effect_response_or_selftest_lang_is_invalid_arguments` | ported (added) | `TestParityABadArgumentIsInvalidArguments`; the `selftest` `["klingon"]` half is in `TestParityTheCommandsRefuseABadLanguageOrToleranceFirst` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `answers_ping_during_a_slow_call_and_honors_cancel` | ported (added) | `TestParityAnswersPingDuringASlowCallAndHonorsCancel` (fixed: a `null` token) |
| `app_record_rejects_non_string_array_effect_response` | ported (added) | `TestParityABadArgumentIsInvalidArguments` |
| `app_record_rejects_non_string_array_args_and_fresh` | ported (added) | same test; `null` is not given: `TestParityAStringArgumentIsNotGivenWhenAbsentOrNull` |
| `record_reads_device_before_it_runs_the_test_command` | ported (added) | `TestParityRecordReadsDeviceBeforeItRunsTheTestCommand` (added 2026-12-04 with the Android profile and the wasm bridge) |
| `a_string_argument_of_the_wrong_type_is_refused_by_go_record_and_diff` | ported (added) | `go`'s `agent` and `function`: `TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns`; `device`, `jni_libs`: no android profile |
| `a_list_argument_that_is_not_an_array_of_strings_is_refused_not_dropped` | ported (added) | `TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns` (nothing written) |
| `app_record_and_app_replay_reject_zero_or_negative_timeout` | ported (added) | `TestParityAppRecordAndAppReplayRejectZeroOrNegativeTimeout` (fixed: "1 second") |
| `numeric_args_reject_wrong_types_negatives_and_overflow` | ported (added) | `TestParityNumericArgumentsRejectWrongTypesNegativesAndOverflow`, `TestParityABadArgumentIsInvalidArguments`; the `record` `float_tolerance: -1` half is in `TestParityTheCommandsRefuseABadLanguageOrToleranceFirst`; `lang: ["go"]`: Go is the target, not a source Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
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
| `relative_paths` | not applicable | a Rust path helper of the reference; Go uses `filepath.Rel` |
| `npm_names` | ported (already) | `TestNames` |
| `package_versions` | ported (already) | `TestVersions` |
| `every_platform_has_a_unique_key` | ported (added) | `TestParityEveryPlatformHasAUniqueKey` |
| `stamp_paths_stay_inside` | ported (already) | `TestSafeRelative` |

### src/package/cli.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `reads_the_original_from_run` | not applicable | packaging a CLI front door (`package --bin`) is not built: `package` packs unit port modules only. A real gap, listed as a follow-up in docs/STATUS.md |
| `reads_the_original_from_a_run_list_rustfmt_wrapped` | not applicable | packaging a CLI front door (`package --bin`) is not built: `package` packs unit port modules only. A real gap, listed as a follow-up in docs/STATUS.md |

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
| `wasm_package_needs_a_build` | not applicable | `package` covers the C shared library bridge only; a wasm bridge (which `bridge --kind wasm` makes since 2026-12-04) is refused (`TestRefusals`) |
| `cli_package_runs_the_front_door_and_falls_back_to_the_pinned_original` | not applicable | packaging a CLI front door (`package --bin`) is not built: `package` packs unit port modules only. A real gap, listed as a follow-up in docs/STATUS.md |
| `cli_package_refuses_a_binary_older_than_the_wired_crates` | not applicable | packaging a CLI front door (`package --bin`) is not built: `package` packs unit port modules only. A real gap, listed as a follow-up in docs/STATUS.md |
| `cli_package_refuses_an_original_that_is_not_the_recorded_one` | not applicable | packaging a CLI front door (`package --bin`) is not built: `package` packs unit port modules only. A real gap, listed as a follow-up in docs/STATUS.md |
| `cli_package_replays_the_binary_it_ships` | not applicable | packaging a CLI front door (`package --bin`) is not built: `package` packs unit port modules only. A real gap, listed as a follow-up in docs/STATUS.md |
| `package_refuses_invalid_version_in_dry_run` | ported (added) | `TestParityPackageRefusesAnInvalidVersionInADryRun` |
| `package_refuses_non_packaged_crate_kinds_with_language_and_dispatcher` | ported (already) | `TestRefusals` (a Ruby port, a wasm bridge) |
| `package_refuses_cli_flags_on_unit_crates` | not applicable | go-anything's `package` has no `--bin` or `--original` flags to refuse, since CLI front-door packaging is not built (follow-up in docs/STATUS.md) |
| `package_refuses_fallback_on_wasm_and_pyo3_crates` | ported (already) | `TestRefusals` ("--fallback for Python") |

### tests/tools.rs (mapped in gate.md 5.4, rechecked)

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `every_tool_parameter_has_a_cli_option_and_back` | ported (already) | `TestEveryToolArgumentHasACommandLineOptionAndBack` (gate.md's "M3" row is out of date) |
| `bridge_help_names_the_bindings_and_accepts_a_source_file` | ported | mapped in gate.md 5.4: `TestParityCLIBridgeHelpNamesTheBindingsAndAcceptsASourceFile` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `docs_tools_md_matches_the_tool_list` | ported (already) | `TestDocsToolsMdMatchesTheToolTable` (gate.md's row is out of date) |
| `app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools` | ported (added) | `TestParityAppRecordAndFrontDoorHelpNameServersAndLibraries` Was PENDING for the difference described here; fixed, and passes since 2026-12-04. |
| `replay_timeout_says_its_default_is_the_one_record_saved` | ported (added) | `TestParityReplayTimeoutSaysItsDefaultIsTheOneRecordSaved` |

### tests/skill.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `contributing_lists_every_integration_test_suite` | not applicable | checks that CONTRIBUTING.md names every file of `tests/`; Go has no `tests/` folder: tests sit beside their package |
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
| `website_cli_help_matches_the_binary` | not applicable | compares the binary's help with the reference's `website/content/cli-help.json`; go-anything has no website (CLAUDE.md: the reference's site and domain are not carried over). The walk itself is `TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands` |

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

### PENDING

See section 8: the open ones, after every slice had landed.


## 8. What still skips PENDING, by owner

Nothing in this file's rows. The PENDING pass of 2026-12-04 closed every test this section
listed (the bridge's refusals, Python port-local types, C batches, Ruby batch classes, unsigned
Swift and Rust integers, empty recordings, the record-time resolver for TS/JS imports, the Swift
kill, the Ruby encoding error, the Ruby shadow's stdout, record's decoded-parameter line, the
`selftest`, `fuzz --time`, `app` help and `map` wording); the rows say "Was PENDING ...; fixed,
and passes since 2026-12-04". It also ported eight rows that were not applicable before: the
Ruby shadow's shared stdout (DECISIONS 15) and the seven `library.rs` tests (library front doors,
DECISIONS 17). `bridge_help_names_the_bindings_and_accepts_a_source_file` passes too (gate.md
5.4). The one test still PENDING in the whole parity set is gate.md section 6's.

## Review of the not-applicable rows (2026-12-04)

Every row marked not applicable was read again against go-anything as it is now, with Java,
Kotlin, C#, PowerShell and Rust as source languages and M2 to M4 built. A row with a Go
counterpart (a Go-side check, a codegen rule, a language-plugin rule, a CLI behaviour, or Rust in
place of Go as a source) was ported, the behaviour implemented where it was missing, and its
reason replaced by the Go test; the rows that stay not applicable say what the reference test
checks and why go-anything has no such thing. Android and wasm rows are another session's and
were not reviewed. The decisions are DECISIONS.md 25 to 27; the fixes are named in the rows.

In this file: 31 rows ported (26 new tests, 5 found already ported), 63 stay not applicable.

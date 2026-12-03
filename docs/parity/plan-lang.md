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
| ported, added by this slice | 14 (18 Go tests: 17 pass, 4 of them with PENDING subtests; 1 skips PENDING) |
| not applicable | 10 |
| missing | 0 |

Per reference file: `lang/mod.rs` 0 / 0 / 4, `lang/syntax.rs` 0 / 6 / 6, `lang/effects.rs` 5 / 7 / 0,
`lang/python.rs` 24 / 0 / 0, `ts/deps.rs` 1 / 1 / 0, `ts/discover.rs` 5, `ts/exports.rs` 10,
`ts/jsdoc.rs` 2, `ts/mod.rs` 3, `ts/scan.rs` 9, `ts/shape.rs` 2, `ts/tsconfig.rs` 1 (already / added /
not applicable).

### src/lang/mod.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `kotlin_dsl_with_only_kotlin_sources_is_kotlin` | not applicable | Kotlin-or-Java project detection: the Java and Kotlin sessions own those languages |
| `a_mixed_module_stays_java` | not applicable | the same: Java/Kotlin detection |
| `a_build_script_alone_does_not_make_a_kotlin_project` | not applicable | the same: Java/Kotlin detection |
| `maven_with_kotlin_sources_stays_java_until_overridden` | not applicable | the same: Java/Kotlin detection |

### src/lang/syntax.rs

The reference counts lines with `code_lines(text, Lang::X.comment_prefixes())`; the Go
counterpart is `syntax.CodeLines(text, prefixes)`, which this slice made a full port (see the
fixes). TS/JS counts with its own `loc`, also checked against the `/* */` cases.

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_line_starting_with_a_dereference_is_code` | ported (added) | `TestParityALineStartingWithADereferenceIsCode` (`syntax.CodeLines`), `TestParityALineStartingWithADereferenceIsCodeInC` (`c.CodeLines` and the C plugin's LOC), and a case of `TestParityTSCountsBlockCommentsLikeTheReference` |
| `powershell_block_comment_help_is_not_code` | not applicable | PowerShell `<#` blocks: the PowerShell session is adding that language |
| `powershell_delimiters_after_a_comment_or_in_a_string_open_no_block` | not applicable | the same: PowerShell |
| `powershell_stop_parsing_tail_is_literal_and_leaves_no_state` | not applicable | the same: PowerShell (`powershell_outside`) |
| `a_block_comment_marker_inside_a_line_comment_does_not_swallow_the_next_lines` | not applicable | `without_slash_comments` reads Gradle build files for Java/Kotlin dependencies: the Java and Kotlin sessions |
| `slash_comments_are_removed_and_block_comments_still_are` | not applicable | the same: `without_slash_comments` (Gradle) |
| `a_block_comment_without_leading_stars_is_not_code` | ported (added) | `TestParityABlockCommentWithoutLeadingStarsIsNotCode` (the reference's Go file is a source language there; the prefixes are every `/* */` language's) and a TS case |
| `code_after_the_end_of_a_block_comment_still_counts` | ported (added) | `TestParityCodeAfterTheEndOfABlockCommentStillCounts` and TS cases |
| `a_block_comment_opens_only_at_the_start_of_a_line` | ported (added) | `TestParityABlockCommentOpensOnlyAtTheStartOfALine` and TS cases |
| `the_star_style_block_comment_is_still_not_code` | ported (added) | `TestParityTheStarStyleBlockCommentIsStillNotCode` and a TS case |
| `a_slash_pair_inside_a_string_stays` | not applicable | the same: `without_slash_comments` (Gradle) |
| `ruby_begin_end_block_comment_is_not_code` | ported (added) | `TestParityRubyBeginEndBlockCommentIsNotCode` (passes: `syntax.CodeLines` with the reference's Ruby prefixes); the Ruby plugin's half, `TestParityRubyScanCountsBeginEndBlocksAsComments`, skips PENDING |

### src/lang/effects.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `code_inside_an_interpolation_stays_visible_and_the_text_around_it_does_not` | ported (added) | TS and Python: `TestCodeInsideAnInterpolationStaysVisibleAndTheTextAroundItDoesNot` in both packages; Ruby, PHP, Swift: `TestParityAnEnvironmentReadInAnInterpolationIsSeen` (Ruby passes, PHP and Swift PENDING). Kotlin, C#, PowerShell lines: those sessions |
| `only_languages_with_a_post_call_test_are_observed` | ported (added) | `TestParityOnlyLanguagesWithAPostCallTestAreObserved`: Ruby and PHP see a changed argument and printed text, Swift and C keep such an export. Go, Java, Kotlin, C#, PowerShell lines: not source languages here, or other sessions |
| `a_top_level_function_of_an_observed_language_is_kept_only_for_what_is_not_seen` | ported (already) | `TestATopLevelFunctionIsKeptOnlyForWhatIsNotSeen` (python and ts) |
| `void_returns_are_nothing` | ported (added) | `TestParityVoidReturnsAreNothing` (`lang.ReturnsNothing`) |
| `mutation_spellings` | ported (added) | TS and Python: `TestMutationSpellings` in both packages; Ruby, PHP: `TestParityMutationSpellings` (Ruby passes, PHP `$o->x = 1` PENDING). Java, Go, PowerShell lines: other sessions or not a source language |
| `pure_code_has_no_effect` | ported (already) | `TestPureCodeHasNoEffect` (ts and python); the Java line: the Java session |
| `prints_are_found_but_not_look_alikes` | ported (added) | TS and Python: `TestPrintsAreFoundButNotLookAlikes` in both; Ruby, PHP: `TestParityPrintsAreFound`. Java, Go, PowerShell lines: other sessions or not a source language |
| `environment_clock_and_state_are_found` | ported (added) | Python: `TestEnvironmentClockAndStateAreFound`; TS: `TestParityEnvironmentIsFound`; Ruby, PHP: `TestParityEnvironmentAndStateAreFound` (Ruby state passes; Ruby wording and PHP PENDING) |
| `scans_list_environment_clock_and_hash_order_in_every_spelling` | ported (added) | `TestParityScansListEnvironmentAndClockInEverySpelling`: Swift and the Ruby instance-variable case pass, Ruby and PHP risks PENDING. Go, Java, C#, Kotlin, PowerShell lines: not a source language or other sessions |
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

### PENDING, by owner

- `internal/lang/ruby`: the scan counts lines with `syntax.CodeLines(source, []string{"#"})`;
  the reference's Ruby prefixes are `["#", "=begin"]` (`src/lang/mod.rs:273`), so a `=begin`
  block counts as code (`TestParityRubyScanCountsBeginEndBlocksAsComments`). `gate`'s own
  `rubyLanguage.CodeLines` opens a block on `=begin_not_comment` too (owner `internal/gate`, not
  tested here).
- `internal/lang/ruby`: an `ENV` read is kept as "reads app state (`ENV.`)", where the reference
  says it reads the environment (`TestParityEnvironmentAndStateAreFound/ruby`); the scan lists no
  shared-state risk for `ENV['A']` and no clock risk for `Time.now`
  (`TestParityScansListEnvironmentAndClockInEverySpelling`).
- `internal/lang/php`: no environment reads (`getenv`, `$_SERVER`), so such an export crosses
  (`TestParityAnEnvironmentReadInAnInterpolationIsSeen/php`, `TestParityEnvironmentAndStateAreFound/php`);
  only a by-reference parameter counts as changed, so `$o->x = 1` on an object is not seen
  (`TestParityMutationSpellings`); the scan lists no shared-state risk for `getenv` and no clock
  risk for `date` (`TestParityScansListEnvironmentAndClockInEverySpelling`).
- `internal/lang/swift`: `blank` blanks a `\(...)` interpolation with its string, so an
  environment read inside one is not seen (`TestParityAnEnvironmentReadInAnInterpolationIsSeen/swift`).

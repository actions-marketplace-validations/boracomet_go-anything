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
| ported, added by this slice | 59 (57 pass, 2 skip PENDING) |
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
| `a_second_shadow_loaded_during_a_call_keeps_the_shared_stdout` | not applicable | tests the reference's shared `$stdout` proxy (`STDOUT_RB`), which the Go shadow does not have: it swaps `$stdout` per call. What the proxy protects is ported in `shadow_calls_on_two_threads_...` (PENDING) |
| `lib_rs_resolves_namespaced_ruby_exceptions` | ported | `TestParityLibRsResolvesNamespacedRubyExceptions` (internal/codegen): the wrapper's `error` raises `Textkit::Nums::ParseError` through its `::` path, run with ruby; an unknown class or plain text is a `RuntimeError` |
| `the_shadow_module_indents_each_prepend_block_with_two_spaces` | not applicable | the Go shadow is a fixed template that redefines each target with `define_singleton_method`; it writes no `singleton_class.prepend` block per function |
| `the_shadow_hands_back_a_binary_result` | ported | `TestParityTheShadowHandsBackABinaryResult` (internal/harness; a plain-Ruby wrapper stands in for the library as the reference's native module does) |
| `shadow_calls_on_two_threads_leave_stdout_to_the_app` | PENDING | `TestParityShadowCallsOnTwoThreadsLeaveStdoutToTheApp` (internal/harness): got 1 mismatch, `$stdout` not restored, the app's text `a\n` only |
| `rbconv_keeps_unsigned_results_above_i64_max_integers` | not applicable | reads the Rust conversion code of the magnus extension; the promise (a u64 above i64 max comes back an Integer) is `tests/ruby_unsigned.rs`, ported below |
| `lib_rs_avoids_redundant_closure_for_zero_arg_fallible_functions` | not applicable | a clippy lint on the generated Rust `lib.rs`; the Go port has no generated Ruby extension |

### src/harness_ruby.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_ruby_below_the_minimum_gets_the_cause_and_the_fix` | not applicable | explains an rb-sys build failure; the Go library is built by `go build -buildmode=c-shared` without Ruby, and the Ruby version is `doctor`'s check (Ruby 3 or newer) |
| `a_newer_or_unknown_ruby_keeps_rb_sys_error` | not applicable | rb-sys build error text, as above |
| `a_ruby_chosen_through_ruby_var_says_to_change_it` | not applicable | rb-sys reads `RUBY`; no Ruby at build time in Go |
| `the_version_probe_drops_rubyopt_as_rb_sys_does` | not applicable | the probe exists for rb-sys |
| `other_build_failures_are_left_alone` | not applicable | `explain_old_ruby` wraps cargo's failure; nothing to wrap in Go |

### tests/ruby_recording.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `ruby_recording_fails_on_unencodable_results_and_preserves_cases` | PENDING | `TestParityRubyRecordingFailsOnUnencodableResultsAndPreservesCases`: record fails and the earlier cases.jsonl is kept (checked), but the error does not say the result cannot be encoded |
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

### PENDING, by owner

- **internal/codegen** (`ruby.go`, with the batch wire): `TestParityRubyModulesBridgeRecordAndDiff`
  (loop slice) still skips: the Ruby wrapper writes no batch classes
  (`Textkit::Words::SlugifyBatch` with `run(sep = "-", max: nil)` and `rank(per_page = 10, min:
  0)`; codegen_batch_native.rs `ruby_wrapper`). Go's batches cross the binary wire
  (`GoAnythingWire`, Python's and JS's runtimes); the Ruby wrapper speaks only the JSON wire, so
  this is a new Ruby binary-wire runtime in the wrapper, not a small fix. Left for a separate
  change.

- **internal/shadow** (`ruby.go`): `shadow_calls_on_two_threads_leave_stdout_to_the_app`. The Ruby
  shadow sets the process-wide `$stdout` to a buffer during each call and back after, so the app's
  output on another thread is captured into a call's buffer, the comparison counts a mismatch, and
  the second call to finish restores the first call's buffer. The reference keeps one
  thread-aware proxy (`STDOUT_RB`) that sends each thread's output to its own buffer.
- **internal/harness** (`harness.go`, `droppedMessage`):
  `ruby_recording_fails_on_unencodable_results_and_preserves_cases`. Record fails and keeps the
  earlier recording, but the error lists the inputs as "the process ended before it answered ...
  exit status 3": driver.rb writes "a result is not text JSON can hold" to stderr, and
  `droppedMessage` keeps only the first line of each reason. The reference says "cannot encode
  recorded result".

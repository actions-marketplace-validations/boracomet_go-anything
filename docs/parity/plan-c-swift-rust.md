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
| ported, added by this slice | 16 (13 pass, 3 skip PENDING) |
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
| `passes_structs_of_scalars_by_value_and_char_pointer_pointers` | not applicable | structs by value and `char **` outs stay in C in go-anything (docs/languages.md, "Kept in C"); `classify` in internal/lang/c says so |
| `counts_the_implementations_ported_functions_call` | ported (added) | `TestParityCountsTheImplementationsPortedFunctionsCall` (new `CalledImplementations`) |
| `scans_c_risks` | ported (already) | `TestScansCRisks` |

### src/codegen_c.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `the_shadow_gives_the_port_a_cursor_into_its_own_copy` | not applicable | the cursor is a `char **` argument, which stays in C in go-anything |
| `test_pointee` | not applicable | a helper for `**` types of the Rust ABI layer; go-anything's C bridge carries one-star pointers only (lang/c `pointee`, `TestAVolatileByteBufferIsStillABuffer`) |
| `test_inner` | not applicable | same: `inner` peels one star off `**` types, which do not cross |
| `test_c_decl` | ported (added) | `TestParityCDecl` (every reference case, `const char *const *argv` included, and the prototype spellings) |

### src/harness_c.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `c_units_record_only_where_the_driver_can_fork` | ported (added) | `TestParityCUnitsRecordOnlyWhereTheDriverCanFork` (new `cForking`, called by the C driver's `Command`) |
| `c_literal_escapes_quotes_question_marks_and_non_ascii_bytes` | not applicable | the reference compiles cases into a C driver; go-anything's C driver is Python ctypes and writes no C literal |
| `a_second_driver_run_in_the_crate_waits_for_the_first` | not applicable | nothing shared to lock: the Go C driver compiles `original.so` under a per-process name and renames it, and writes its signatures atomically |
| `timings_from_an_earlier_run_are_not_read_as_this_ones` | not applicable | bench timings come on the driver's own pipe (fd 3), not from a file an earlier run could leave |

### tests/c_pointers.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `pointer_arguments_cross_the_c_bridge` | ported (already) | `TestCEndToEnd` (bytes with a length, a written buffer, out scalars, strings, typedef'd scalars, a project `time.h`; record, build, diff, wrong ports refused). Differences by design: `find_byte` returns a pointer and is kept in C; `refresh` of a module with out arguments is refused (`bridge --force`) rather than read as `CChars`; bench and gate are not run there |

### tests/c_structs.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `structs_by_value_and_pointers_into_strings_cross_the_c_bridge` | not applicable | structs by value, `char **` outs into a string and returned pointers stay in C in go-anything (docs/languages.md) |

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
| `an_array_of_unsigned_integers_keeps_its_range_too` | PENDING | `TestParityAnArrayOfUnsignedSwiftIntegersKeepsItsRangeToo`: `[UInt64]`, `UInt64?`, `[[UInt]]` give the port `int64`, not `uint64` |
| `the_generated_file_imports_what_its_error_messages_need` | ported (already) | `TestTheSwiftCodecCarriesUnsignedIntegersAndImportsFoundation` (the import, before the first declaration) |
| `the_codec_carries_an_unsigned_case_and_its_conformances` | ported (already) | `TestTheSwiftCodecCarriesUnsignedIntegersAndImportsFoundation` |
| `the_wrapper_keeps_labels_defaults_and_throws` | ported (already) | `TestTheSwiftWrapperKeepsLabelsDefaultsAndThrows` and `TestTheSwiftDriverDecodesCallsAndNamesTheErrorOfThePort` |

### src/harness_swift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_target_is_its_sources_folder` | ported (added) | `TestParityASwiftTargetIsItsSourcesFolder` |
| `traps_match_traps_and_errors_match_type_and_message` | ported (already) | `TestSwiftErrorsAgreeOnTypeAndText` (ok values are compared by the shared diff) |
| `a_case_that_answered_before_the_kill_is_not_timed_out` | PENDING | `TestParityASwiftCaseThatAnsweredBeforeTheKillIsNotTimedOut` (a Swift original whose `atexit` outlasts the per-case limit: its answered case is recorded as timed out) |
| `two_runs_of_one_driver_keep_their_own_answers` | ported (added) | `TestParityTwoRunsOfOneSwiftDriverKeepTheirOwnAnswers` (one compiled driver, two concurrent runs, real swiftc) |

### tests/swift.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `a_target_is_bridged_with_its_labels_and_throws` | ported (already) | `TestSwiftPortedMatchesAndWrongPortsFail` (stubs, wrapper with labels and throws, the C module) and `TestTheFixtureTargetIsReadThroughThePlugin` (`applyTwice` kept as a closure). The `--batch` and shadow refusals are the bridge's and shadow's |
| `a_target_records_diffs_and_gates` | ported (already) | `TestSwiftPortedMatchesAndWrongPortsFail` (record with traps, diff of a correct port, five wrong ports refused); gate is not run there |
| `a_swift_crate_is_benched_with_a_row_per_function` | not applicable | `bench` is not built for Swift yet (docs/languages.md, Swift: "no `shadow`, `--batch`, `bench` or `profile` yet") |

### src/lang/go.rs, ported to Rust as a source language

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `maps_types` | ported (added) | `TestParityMapsTypes` (`Vec<String>`, `HashMap<String, Vec<i64>>`; a struct and integer keys refused) |
| `a_fixed_size_array_is_a_list_only_as_a_whole_parameter_or_result` | not applicable | about `encoding/json` and Go arrays; Rust arrays `[T; N]` stay in Rust (docs/languages.md) |
| `a_struct_with_a_fixed_size_array_field_is_not_a_plain_struct` | not applicable | Rust structs stay in Rust |
| `hidden_nested_struct_does_not_add_phantom_fields` | not applicable | Rust structs stay in Rust |
| `finds_exports` | ported (added) | `TestParityFindsExports` (public functions in order; a method and a private function left out; a generic one kept; a struct parameter kept). Go's variadic has no Rust counterpart |
| `collects_exported_sentinel_errors` | not applicable | Go sentinel errors (`var ErrX = errors.New`); a Rust error is a value of a type, rebuilt only as `String` or `Box<dyn Error>` |
| `unquotes_errors_new_literals` | not applicable | unquoting the sentinels' Go string literals |

### src/codegen_go.rs, ported to Rust as a source language

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `reads_a_fixed_size_array` | not applicable | Go array-length literals; Rust arrays stay in Rust. Its unsigned line is `go_unsigned.rs` below |
| `go_codegen_reserves_its_own_bindings` | ported (added) | `TestParityRustWrapperAndDriverReserveTheirOwnBindings` (parameters `answer`, `e`, `v`, `args`, `a0` and a function `goany`; record, build, diff all match with real cargo) |
| `qualifies_local_types` | not applicable | qualifies Go struct types of the original package; Rust structs do not cross |
| `maps_sentinel_errors_in_wrapper_driver_and_shadow` | not applicable | Go sentinel errors |
| `diff_handles_legacy_cases_without_sentinel_and_rejects_plain_error` | not applicable | Go sentinel errors |
| `typed_rs_avoids_redundant_closure_for_zero_arg_fallible_functions` | not applicable | a clippy cleanliness rule of the reference's generated Rust port; go-anything's port is Go and its generated Rust (wrapper, driver) is not linted by the gate |
| `record_keeps_nested_non_finite_floats_and_invalid_utf8` | ported (added) | `TestParityRustRecordKeepsNestedNonFiniteFloats` (NaN and infinities inside lists and f32, as arguments and results, recorded with markers; a port matches). A Rust `String` cannot hold invalid UTF-8 |

### src/harness_go.rs

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `local_module_version_follows_the_major_version_in_the_path` | not applicable | Go's module major-version rule; the Rust driver depends on the original by path, with no version |
| `a_rebuild_relinks_the_driver_and_drops_foreign_static_libraries` | not applicable | the Rust wrapper loads `build/lib<unit>` with `dlopen` at run time; no static library is linked into the driver to go stale |

### tests/go_*.rs, ported to Rust as a source language

| Reference test | Status | Go test or reason |
| --- | --- | --- |
| `records_go_internal_packages` (go_internal_packages.rs) | not applicable | a Rust private module cannot be called from outside the crate, so it stays in Rust with its reason: `TestAPrivateModuleKeepsItsFunctionsInRust` |
| `record_reads_tabbed_go_mod_directives_with_comments` (go_mod_directives.rs) | ported (added) | `TestParityRustRecordReadsACargoTomlWithTabsAndComments` (records) and `TestParityCargoTomlWithTabsAndCommentsNamesTheCrate` (internal/lang/rust) |
| `record_resolves_versioned_go_modules_in_directories_with_spaces` (go_module_paths.rs) | ported (added) | `TestParityRustRecordsCratesInFoldersWithSpaces` (a dashed package name, a `[lib] name`) |
| `record_uses_cgo_when_available_for_the_original_module` (go_record_cgo.rs) | ported (added) | `TestParityRustRecordsAnOriginalThatCallsC` (`extern "C"` `labs`) |
| `go_ports_run_once_per_call_and_the_shadow_leaves_stdout_alone` (go_shadow.rs) | not applicable | Rust has no shadow in go-anything (docs/languages.md: "`enable` and `shadow` do nothing else") |
| `unsigned_64_bit_go_integers_keep_their_range_in_the_port` (go_unsigned.rs) | PENDING | `TestParityUnsigned64BitRustIntegersKeepTheirRangeInThePort`: the recording holds `11400714819323198485`, but the stubs take `int64` for `u64`/`usize` |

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

### PENDING, by owner

- **internal/codegen** (types.go, goany): an unsigned 64-bit integer (Swift `UInt64`/`UInt`, Rust
  `u64`/`usize`) crosses as the dialect's `int`, so the port takes `int64` and a value above
  Int64.max does not fit (`goany.Int64`: "does not fit int64"). The reference gives the port `u64`.
  Tests: `TestParityAnArrayOfUnsignedSwiftIntegersKeepsItsRangeToo`,
  `TestParityUnsigned64BitRustIntegersKeepTheirRangeInThePort`. The lang plugins (mine) would also
  need a dialect spelling for it once codegen has one.
- **internal/harness** (run.go `runDriver`): when the per-case timer fires after the running case
  answered (the driver is slow to exit), the answer is replaced by `timed out`. Test:
  `TestParityASwiftCaseThatAnsweredBeforeTheKillIsNotTimedOut`.
- **internal/gate** (no skipped test): gate does not count `CalledImplementations` with the
  original's size for a C unit (gate.rs:256).

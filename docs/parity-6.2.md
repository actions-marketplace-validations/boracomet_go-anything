# Upstream 5.2.0 to 6.2.0 fixes: what was considered

Our port was made from rust-anything 5.1.1. This table lists the upstream changelog entries (5.2.0 to
Unreleased) that were looked at, by group, with the test that keeps each fix. It is a triage, not a
line-by-line audit: the changelog has about 2900 lines and was searched by language keyword, so
entries that name no language in their first line, or none of the words searched for, were not read.
Rust-only entries (clippy, crates, napi, cargo, mimalloc) and cosmetic ones were skipped.

Generated `goany` code and wrapper templates: not changed by any entry below.

| Group | Upstream entries (examples) | Status | Test |
| --- | --- | --- | --- |
| Python | #2361-#2364 locale, platform, terminal, `Path.home`; #2375 module-state writes; #2177 `sys.argv`, `mkstemp`; signed defaults; BOM in setup files; unencodable results | fixed | `internal/lang/python/parity_62_test.go`, `internal/recording/python_parity_62_test.go`, `internal/harness/python_driver_62_test.go`, `internal/explore/python_62_test.go`, `internal/profile/python_62_test.go` |
| TS/JS | #2178 `process.argv`, `os.freemem`, `path.resolve`; #2017 `process.getuid`, `os.cpus`; bigint/Date/Set/Map generation; V8 coverage BOM | fixed (coverage BOM already fine: `internal/harness/ts.go` strips it) | `internal/lang/ts/parity_62_test.go`, `internal/recording/ts_parity_62_test.go`, `internal/harness/ts_driver_62_test.go`, `internal/gate/ts_parity_62_test.go`, `internal/codegen/ts_parity_62_test.go` |
| Java, Kotlin | collection mutators, `printStackTrace()`, `Year.now`, `Clock.system*`, `System.lineSeparator`, temp/canonical file reads, `measureTimeMillis`, pom BOM | fixed | `internal/lang/java/parity_62_test.go`, `internal/lang/kotlin/parity_62_test.go`, `internal/harness/kotlin_62_test.go` |
| C# | #2241 constant defaults, #2207 `Environment.ProcessPath`, `Guid.CreateVersion7`, `Path.GetTempFileName`, `TimeZoneInfo.Local`, `Console.OpenStandardOutput`, verbatim strings, `.csproj` BOM | fixed | `internal/lang/csharp/parity_62_test.go` |
| PHP | #2206 `password_hash`; #2185/#1823 memory/load/posix reads; #1969/#1954 `$_ENV_CACHE`, `$GLOBALS`; #1813 raw `STDOUT`/`vprintf`; #1649 `realpath`; #1657 constant defaults; #1973 `preg_*` named pattern; #1729 required nullable `undefined`; `_` and radix literals; comment in parameter list; returns by reference | fixed | `internal/lang/php/parity_62_test.go`, `TestParity62PHPRequiredNullableParameterGetsNull` |
| Ruby | #2204 `ARGV`/`$0`; #2158 `File.realpath`, `Pathname.pwd`; `Process.ppid/euid/gid/egid/groups`; `Dir.getwd`, `File.expand_path(`, `$$`; `DateTime.now`, `Time.current`, `Process.clock_gettime`, `Kernel.rand`, bare `rand`; #1970 `=begin`; #1969 longer names; #1380 constant defaults; comment in parameter list; #1568 `printf`/`putc`/`p`; hex/underscore literals | fixed | `internal/lang/ruby/parity_62_test.go` |
| Ruby | `private_class_method :clamp_all` hides only that name (#1955); singleton `private` | already fine (probed, `class << self` and `private_class_method` honour exact names) | none added |
| Ruby | #1636 regex literal in `when` / `gsub( /re/` gave no regex traps | fixed (`UsesRegex` reads the parse) | `internal/recording/ruby_62_test.go` |
| C | #2229 `mkstemp`/`mkdtemp`; #2186 `getentropy`/`getrandom`; #2153 `realpath`/`sysconf`; #1929 `getgid`/`getegid`; #1640 printing through same-file helpers (also env and clock); #1957 functions in include guards, `#if 1`, `extern "C"`; other `#if` blocks listed with a blocker | fixed | `internal/lang/c/parity_62_test.go` |
| C | `putc`/`dprintf`/`vfprintf`/wide prints, `arc4random`/`drand48`/`rand_r`, `clock_gettime`, `getpid`/`getuid`/`uname` | already fine (in our lists) | `internal/lang/c/c.go` |
| C | `write` to descriptors other than 1 and 2 is not a print | not applicable (we keep every `write` in C: stricter, cannot let a wrong port pass) | none |
| Swift | #2203 `CACurrentMediaTime`, `NSDate()`, `NSUUID()`; `CommandLine.arguments`; `getpid` family incl. `Darwin.`/`Glibc.`; #1746 `TimeZone/Locale/Calendar.current`; #1400 `lrand48` family; #1918 `ContinuousClock.now`, `time(nil)`, `Date(timeIntervalSinceNow:)`; `FileHandle.standardOutput`; typed throws; non-literal defaults | fixed | `internal/lang/swift/parity_62_test.go` |
| PowerShell | #2188 temp-file calls and `New-TemporaryFile`; #2159 `Resolve-Path`, `GetFullPath`; `$PSScriptRoot`, `$PID`, `$PSHOME`; #1926 `Get-Culture`, `Get-TimeZone`, `$PSCulture`; `[System.Environment]::`, `[System.Console]::`; #1577 `[guid]::NewGuid`, `[Random]::new`, `Stopwatch`; #1856 whole-name matching (`$PidFile`, `Get-DateFormat`); #1341/#1342 `[decimal]`, `[uint64]`, `[char]` parameters; `$env:X` inside a double-quoted string (ours was blind to it); multiline `Export-ModuleMember @( ... )` | fixed | `internal/lang/powershell/parity_62_test.go` |
| PowerShell | UTF-16LE preserved on cutover (`enable`/`disable`); also UTF-8 BOM | fixed (all languages' `enable`) | `internal/enable/encoding_62_test.go`, BOM variant of `TestEnableThenDisableLeavesTheFileByteForByte` |
| Shared | #2258 `RULES.md` with BOM or as UTF-16 | fixed | `internal/rules/encoding_62_test.go` |
| Shared | BOM at the start of `Gemfile`, `Package.swift`, `pyproject.toml`/`setup.cfg`/`setup.py`, `pom.xml`/gradle, `.psd1` (#1165, #1188) | fixed where our reader did not strip it; sources with a BOM parse in every language | `internal/lang/*/bom_62_test.go` (sources only; the manifest readers have no unit test of their own) |
| Shared | `known-diffs.jsonl` in UTF-16 (#1221) | already fine: `recording.KnownDiffs` refuses it naming the file | none |
| Shared | `record --inputs` / `known-diffs` BOM; `package.json` BOM (`analyze`, `app`) | already fine (readers trim the mark) | none |
| Shared | `analyze` reads UTF-16 sources | already fine (`analyze.readSource`) | none |
| Shared | Unreleased: `diff` stops a Ruby, Java or C port that loops on one case and names it | already fine for Ruby (shared `runDriver` limit, `GO_ANYTHING_CASE_TIMEOUT`, every driver writes `{"start": i}`); Java and C drivers also write it, by reading the code | `TestParity62RubyPortThatLoopsOnOneCaseTimesOutAndNamesIt` (Ruby only) |
| Shared | `record`/`app` with `generate.go` changes | checked: `internal/recording` tests pass; `gate` on `demo/ts-textkit` and `demo/py-colorsys` passes with the recordings unchanged | none |
| Shared | `app front-door` on a UTF-16 library (#372 region) | not done (not looked at; `analyze` itself reads UTF-16) | none |
| Shared | `doctor`, `setup`, `package` guard files, `gate --junit-from`, `bench --compare`, `profile --pprof`, `app shadow-replay`, `app client-check`, obligations, package discovery | not done / not looked at: features, not bug fixes, or no small test to reproduce | none |
| Rust, napi, cargo, clippy, mimalloc, Windows argument files | | not applicable | none |

Not run: the Java and C hang case (only Ruby was exercised), any JVM/.NET/Swift/pwsh execution test beyond
the unit tests above, `go test ./...`.

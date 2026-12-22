# Changelog

What changed for a user of go-anything, newest first. What was run to check each change is in
[docs/STATUS.md](docs/STATUS.md). Back to the [README](README.md).

## Unreleased

## 0.4.2 (2026-12-17)

- Release workflow only: the npm job gave npm a path it read as a GitHub repository. The program is the same as 0.4.1.

## 0.4.1 (2026-12-17)

The rest of rust-anything's fixes from 5.2.0 to its commit of 2026-12-16 ([docs/parity-6.2.md](docs/parity-6.2.md), "Second pass").

- `app replay`: a recorded HTTP case whose files were deleted fails. It used to pass.
- `gate`: a known difference that replaces another one counts as added.
- `diff`: a missing export is never explained by a known difference.
- `refresh` cannot write outside its module.
- Plan and wrapper fixes for PHP, Python, PowerShell, Ruby, Java, Kotlin, C#, Swift, C and TypeScript/JavaScript. UTF-16 sources are read in every language.
- MCP: the stateless protocol revision and failure codes. `setup` installs the skill for Cursor and reads settings files with comments.
- The Homebrew tap and the Scoop bucket pick up each release by themselves.

## 0.4.0 (2026-12-17)

**A port that passed `gate` can fail now.** A port that wrote `>` for `>=` passed when no recorded input sat on the threshold. `record` now tries every constant the original compares with and its neighbours, `gate` names the constants no case hits, and held-out inputs and `fuzz` draw them too.

- New commands: `coverage`, `mutate`, `confidence`, `next`, `explain`, `cases`, `contract`, `app report`, `app capture`, `app inspect`, `app shadow-replay` and `app client-check`.
- New `deps`: the Go side of 74 npm and 61 PyPI packages, offline. Each difference is marked `run` or `unverified`.
- New `security`: 11 checks of the original against the port, on loopback.
- New `skills`: 16 migration guides.
- New options: `gate --junit`, `--history` and `--accept-known-failures`; `bench --compare`, `--explain`, `--baseline` and `--batch-sweep`; `profile --pprof`; `diff --all`, `--group`, `--show` and `--write-known-failures`; `analyze --package`, `--include` and `--exclude`; `fuzz --sandbox` and `--journal`; `shadow --sample`, `--until` and `--side-effects`; `app record --stderr` and `--error-bodies`.
- `app shadow` prints `M/N responses matched (...)`, and can sample reads.
- `security run` exits non-zero when a check could not run.

## 0.3.2 (2026-12-13)

- Release workflow only: the version check of the darwin-arm64 build no longer fails. 0.3.1 has no release page for that reason.

## 0.3.0 (2026-12-07)

- **Spring Boot → Go**: Spring Boot projects are detected, their obligations are read, and `app front-door --spring` puts a Go front door before the app. Demo: [demo/real-world/spring-payroll](demo/real-world/spring-payroll).
- `record` explores the states of every TypeScript/JavaScript and Python class it records. MCP has an `explore` tool.
- MCP: a tool result over 32 KB comes back as a summary, and the new `result` tool reads the rest.
- A recording names the runtime it was made under, and a stale recording names the files that changed.
- `profile` reads source maps, `go` says why compiled JavaScript captured no calls, and `record --module` is new.
- `doctor` skips the JVM's "Picked up JAVA_TOOL_OPTIONS" line when it reads a Java or Kotlin version.
- A request path that starts with `//` is sent as a path, not as an absolute URL.

## 0.2.1 (2026-12-05)

- go-anything is MIT only. Versions up to 0.2.0 were released under MIT OR Apache-2.0 (see [NOTICE](NOTICE)).
- A Python `async def`, and a function that returns a `lambda` or an inner `def`, stay in Python with the reason.
- An executable script without an extension (a shebang) is found by `analyze`, `obligations` and `record`.
- C: every way of printing to stdout keeps the function in C, and `getenv` and the other environment reads are counted.
- Clock, randomness and environment detectors in all eleven languages.
- Python strings with a high surrogate followed by a low one keep two code points on input.
- `refresh` reads a port split over several files of `port/`.
- An export named `GoPanic` no longer replaces the Python wrapper's panic type.
- `doctor` and `app drift` say when a newer Laravel Go is released.
- `.deb` and `.rpm` packages for Linux.

## 0.2.0 (2026-12-04)

- Java, Kotlin, C# and PowerShell as source languages: eleven in all, each with a demo that passes `gate`.
- **Laravel → Laravel Go**: `analyze --whole-app` maps a Laravel app to Laravel Go, `obligations` reads its routes, and `app front-door --laravel-go` moves it route by route ([docs/laravel.md](docs/laravel.md)).
- Prettier 3.10.1 and ESLint 10.15.0 behind Go front doors ([demo/real-world](demo/real-world)).
- `build --profile android` for Java and Kotlin units, and `bridge --kind wasm`.
- An error prints `error: <message>` on stderr; a verdict keeps its `go-anything:` line. `--version` prints `go-anything <version>`.
- `gate`'s held-out inputs stay inside what a C parameter's type can hold.

## 0.1.0 (2026-12-03)

The first release: the unit loop from `analyze` to `gate` for Python, TypeScript/JavaScript, Ruby, C, Rust, PHP and Swift, whole apps with `app record`, `app front-door`, `app wire` and `app replay`, `obligations`, `go`, `setup` and the MCP server.

# Roadmap

What comes after v0.2.0, in the order it is planned. Each item says why, what done looks like, and a
rough size. What runs today is in [docs/STATUS.md](docs/STATUS.md); decisions already made are in
[DECISIONS.md](DECISIONS.md). Contributions are welcome on any item: see [CONTRIBUTING.md](CONTRIBUTING.md).

## Where things stand (2026-12-05)

For whoever picks this up next, human or agent. Read this, then [docs/STATUS.md](docs/STATUS.md),
[CLAUDE.md](CLAUDE.md) and [PLAN.md](PLAN.md).

- **Released:** v0.2.0 (2026-12-04): eleven source languages, every command and MCP tool, test parity
  with rust-anything, the whole Prettier and ESLint ports, Android, wasm, Laravel → Laravel Go.
- **On `main` since v0.2.0, not released yet:** items 1, 1b, 2, 3 (code) and 6 below; the license
  changed to MIT only, as rust-anything did (versions up to v0.2.0 were MIT OR Apache-2.0, see NOTICE);
  fixes for three tests that failed now and then on CI (PowerShell crashing on Ubuntu, the flake
  vendor hash under Go 1.25, a port race).
- **Next release, v0.2.1:** tag it once CI on `main` is green:
  `git tag -a v0.2.1 <sha> -m "go-anything v0.2.1" && git push origin v0.2.1`, then
  `gh release create v0.2.1 --verify-tag --title v0.2.1 --notes-file <notes>`. The release workflow
  builds the binaries and the `.deb`/`.rpm`; Homebrew, Scoop and npm publish only once their
  secrets exist (item 3). Release notes: what changed since v0.2.0, as listed in the items marked
  done below.
- **Waiting on the owner:** the three secrets (item 3); approval before opening public issues (item 4);
  the `go-anything` GitHub organization's avatar (upload `docs/assets/gondalf-square.png` in its
  settings). The organization's profile page is the `go-anything/.github` repository
  (`profile/README.md`); the code stays in `boracomet/go-anything`, as rust-anything keeps its code
  in its author's account.
- **Not done, in order:** item 4 (issues), item 5 (profile-guided builds), then items 7 to 10.
  Speed figures in the READMEs were all measured on a loaded machine; a quiet-machine rerun of the
  Laravel Go, Prettier and ESLint benchmarks has not been done (the machine never got quiet).
- **How work was run:** coding agents worked on separate branches in worktrees and one coordinator
  merged them into `main` after both gofmts (Go 1.25 and current), `go vet ./...`, the full
  `go test -count=1 -timeout 90m ./...` and every `demo/**/check.sh` passed. JVM and .NET tests
  need `PATH=/opt/homebrew/opt/openjdk/bin:$PATH DOTNET_ROOT=/opt/homebrew/opt/dotnet/libexec` on
  this machine. When `goany` or a wrapper template changes, run `go-anything refresh` on every
  committed port module (every `goany/goany.go` under `demo/` and `testdata/`) and every demo, or
  every demo's gate fails on its generated files.
- **Upstream to watch:** `gh api repos/erkamyaman/rust-anything/commits` for changes go-anything
  has no counterpart for yet; `doctor` and `app drift` say when Laravel Go has a newer release,
  and a weekly workflow runs the Laravel demo against it.

## Next: fixes, detectors, installation

### 1. Five known bugs (small) — done

Fixed on 2026-12-05, each with a test; see [docs/STATUS.md](docs/STATUS.md#fixed-after-v020). Found by trying rust-anything's open issues against go-anything v0.2.0:

- [x] A Python `async def` is bridged; its call returns a coroutine, so no port can match. It should
  stay in Python with the reason.
- [x] A Python function that returns a `lambda` or an inner `def` is bridged; a port that returns a
  constant can pass `gate`. It should stay in Python.
- [x] An executable Python CLI without a `.py` extension (a shebang script) is not seen: `analyze` finds
  no source files and `obligations` takes the repository for a TypeScript library. Discovery should
  read the shebang, and every command should accept `--lang`. (Done: the shebang is read, and
  `go/obligations-source.toml` gives `obligations`, `--check` and `app lift` the language.)
- [x] A C function that prints with `putc` (also `fputc`, `putchar`, `puts`, `fputs`, `dprintf`,
  `fwrite` to stdout) is bridged, while `printf` is caught; a port that prints nothing passes `diff`.
- [x] C does not count `getenv` (nor `secure_getenv`, `gethostname`, `getpid`, `getlogin`) as reading the
  environment.

Done when each has a test, and a `selftest` plant for the ones a wrong port could pass.

### 1b. `refresh` reads the whole port package (small) — done

`refresh` finds the port's functions in `port/port.go` only, so a module whose port is split over
several files (the ESLint demo's `report-go`) cannot be refreshed: "binds no function or class". It
should read every non-test `.go` file of `port/`, as `go build` does.

- [x] Done on 2026-12-05, with a test of a split port; report-go refreshed and its check passes.

### 2. Clock, randomness and environment detectors, every language (medium) — done

rust-anything widened these lists in every language (for example Python `time.localtime` and
`strftime`, PHP `gmdate` and `getmypid`, C `clock_gettime`, C# `Environment.TickCount`, Swift
`DispatchTime.now`, Java `ThreadLocalRandom` and `Set.of` ordering, Ruby `Dir.tmpdir`, TS/JS
`process.hrtime` and `os.tmpdir`, PowerShell time-only `[datetime]` parses), and accepted a space
before the parenthesis. Bring go-anything's lists up to the same set, with the reference's tests.

Started on 2026-12-05: Python (`time.localtime`, `strftime`, `ctime`, `perf_counter`,
`datetime.datetime.now`, `os.urandom`, `os.getpid`, `getpass.getuser`, `tempfile.gettempdir`, ...)
and TS/JS (`process.hrtime`, `crypto.randomInt`, `os.tmpdir`, `os.userInfo`, `process.pid`, ...),
both with a space before the parenthesis; C reads of the environment came with item 1.

- [x] Python and TS/JS (2026-12-05).
- [x] C, C#, Swift, Java, Kotlin, Ruby, PHP and PowerShell, with the reference's tests (2026-12-05;
  see [docs/STATUS.md](docs/STATUS.md#fixed-after-v020)).
- [x] Rust, which the reference has no source language for: lists after its Go ones (2026-12-05).
- [x] The Python `$codepoints` wire marker (rust-anything #1504 part 2): a high surrogate followed
  by a low one in a Python string survives input decoding as two code points.

### 3. Installation beyond `go install` (medium) — done in the code, waiting for secrets

- A Homebrew tap (`brew install boracomet/tap/go-anything`), a Scoop bucket, `.deb` and `.rpm`
  packages and a Nix flake, made by the release workflow (GoReleaser is the likely tool).
- The npm package published, with one optional package per platform instead of a download at install.
- An "Install" section in the README and on the site with each of these.

Done in the repository the way rust-anything did it (shell scripts and nfpm, not GoReleaser). The
Homebrew, Scoop and npm jobs are skipped until the owner creates `boracomet/homebrew-tap`,
`boracomet/scoop-bucket` and the secrets `HOMEBREW_TAP_TOKEN`, `SCOOP_BUCKET_TOKEN` and `NPM_TOKEN`.

- [x] Homebrew: `scripts/homebrew-formula.sh` and the `homebrew` release job (2026-12-05).
- [x] Scoop: `scripts/scoop-manifest.sh` and the `scoop` release job (2026-12-05).
- [x] `.deb` and `.rpm` for linux amd64 and arm64, built with nfpm on the Linux runners, uploaded and
  in `SHA256SUMS` (2026-12-05).
- [x] Nix: `flake.nix` with `buildGoModule` and a committed `vendorHash`, which a test keeps current;
  never built with Nix (2026-12-05).
- [x] npm: one optional package per platform, `scripts/npm-packages.mjs`, and the `npm` release job;
  not published yet (2026-12-05).
- [x] README "Install" section and `docs/install.md` (2026-12-05). There is no website (PLAN.md), so `docs/install.md` is the page.
- [x] The tap and bucket repositories exist (`boracomet/homebrew-tap`, `boracomet/scoop-bucket`, public, created 2026-12-05). Keep them public and do not rename them: `brew` and `scoop` read them.
- [ ] The owner's step: add the secrets `HOMEBREW_TAP_TOKEN` and `SCOOP_BUCKET_TOKEN` (a fine-grained GitHub token with Contents read/write on the two repositories) and `NPM_TOKEN` (an npm automation token), then tag a release. Without them those three jobs are skipped, not failed.

### 4. Issues for contributors (small)

Open the confirmed bugs above, and the rust-anything issues that also apply here, as small
"good first issue" issues with a way to reproduce each.

## Then: speed and Laravel Go

### 5. Profile-guided builds (medium)

`profile`, `go` and `bench` already run real workloads. Save a Go CPU profile of the port while
`bench` runs and build the module with `-pgo`, so every port gets the compiler's profile-guided
optimizations. Done when `bench` reports the speed-up with and without the profile.

### 6. Following Laravel Go (medium) — done

Laravel Go is in beta and released three versions in its first three days. Pin the `go.laravel.com`
version in the generated app, have `doctor` and `app drift` say when a newer one exists, run the
Laravel Go demo against the latest release on a schedule, and have `setup` offer Laravel Go's own
agent skills in a Laravel project.

- [x] The generated app pins `go.laravel.com`, and `doctor` reports the pinned version and the latest
  release as an information row, skipped offline (2026-12-05).
- [x] `app drift` says when a newer release exists, as news, never drift (2026-12-05).
- [x] The Laravel Go demo runs against the latest release on a schedule (`laravel-go-latest`
  workflow, weekly and on demand; 2026-12-05).
- [x] `setup` points to Laravel Go's own agent skills in a Laravel project, installing none
  (2026-12-05).

## Later: new capabilities

### 7. Replaying outside services (large)

`app record --effects http` already sends a server's outbound HTTP to a local sink. Keep what the
outside service answered, and give the same answers to the Go side in `app replay` and `app shadow`,
so apps that call LLMs, payment APIs or other services can be checked without calling them twice.

### 8. From shadow traffic to cases (medium)

Let `app shadow` keep the real requests whose answers differed as new recorded cases (with secret
values left out), and log a privacy-preserving description of each difference: the first differing
byte offset and a hash of each side.

### 9. Express → Go (large)

The Laravel → Laravel Go path, for Express apps: a front door on `net/http` (or chi/Gin) that answers
the ported routes in Go and proxies the rest to Node, with route-by-route fallback rates and `app lift`
at zero. `obligations` already reads Express routes. Rails and Django have no official Go framework;
they wait.

### 9b. Spring Boot → Go (large) — done

[boracomet/go-anything#1](https://github.com/boracomet/go-anything/issues/1). Done on 2026-12-07
(see [docs/spring.md](docs/spring.md)): `analyze --whole-app` maps a Spring Boot app to the standard
library, `obligations` reads Spring routes and environment reads, `app front-door --spring` is a
`net/http` front door, and `app lift` lifts it, run end to end with a JDK-only stand-in for the jar
(`demo/spring-notes`), and on a real Spring Boot 3.5 app built with Maven
([demo/real-world/spring-payroll](demo/real-world/spring-payroll/README.md): spring-guides/tut-rest's
payroll service, 164/164 recorded requests through a fresh front door, ported, lifted). Left: run
that demo in CI like the Laravel one (it needs a JDK and Maven's download), record a Spring app's
database after each request (an H2 or PostgreSQL dump), and Spring Security's 401/403s as recorded
cases.

### 10. What Go 1.27 makes possible (medium, optional)

- The JSON wire on `encoding/json/v2` for modules on Go 1.27 or newer.
- Generic methods: bridge the generic methods of Java, C#, Kotlin and TS classes that stay in the
  original today.
- When Go 1.28 is released (February 2027), raise the minimum Go version from 1.25 to 1.27.

## Rough size

Items 1 to 4 together are about a day of work; 5 and 6 about a day; 7 to 10 several days. They are
estimates, not commitments.

<p align="center">
  <img src="docs/assets/gondalf.png" width="160" alt="Gondalf, the Go Anything gopher wizard">
</p>

<h1 align="center">Go Anything</h1>

<p align="center">
<a href="https://pkg.go.dev/github.com/boracomet/go-anything"><img src="https://img.shields.io/github/go-mod/go-version/boracomet/go-anything?style=flat&colorA=111111&colorB=00ADD8&label=go" alt="Go version"></a>
<a href="https://github.com/boracomet/go-anything/stargazers"><img src="https://img.shields.io/github/stars/boracomet/go-anything?style=flat&colorA=111111&colorB=00ADD8&label=stars" alt="GitHub stars"></a>
<a href="#license"><img src="https://img.shields.io/badge/license-MIT-111111?style=flat&colorA=111111&colorB=00ADD8" alt="MIT license"></a>
</p>

<p align="center">
Migrate your app to Go, and check it still behaves the same.
</p>

<p align="center"><i>"You shall not pass... until <code>gate</code> does."</i><br>Gondalf the Gopher</p>

<p align="center"><b>Documentation:</b> <a href="docs/how-it-works.md">docs/how-it-works.md</a> · <b>Roadmap:</b> <a href="ROADMAP.md">ROADMAP.md</a> · <b>Changes:</b> <a href="CHANGELOG.md">CHANGELOG.md</a></p>

<p align="center"><a href="docs/README_TR.md">Türkçe</a> · <a href="docs/README_DE.md">Deutsch</a> · <a href="docs/README_ES.md">Español</a> · <a href="docs/README_FR.md">Français</a> · <a href="docs/README_PT.md">Português</a> · <a href="docs/README_IT.md">Italiano</a> · <a href="docs/README_NL.md">Nederlands</a> · <a href="docs/README_PL.md">Polski</a> · <a href="docs/README_RU.md">Русский</a> · <a href="docs/README_UK.md">Українська</a> · <a href="docs/README_AR.md">العربية</a> · <a href="docs/README_HI.md">हिन्दी</a> · <a href="docs/README_JA.md">日本語</a> · <a href="docs/README_KO.md">한국어</a> · <a href="docs/README_ZH.md">简体中文</a></p>

<p align="center">A Go port of <a href="https://github.com/erkamyaman/rust-anything">rust-anything</a> by Erkam Yaman.</p>

> [!TIP]
> **New: Laravel → Laravel Go.** Move a Laravel app to the official [Laravel Go](https://github.com/laravel/go)
> framework route by route, every response checked against the running PHP app. See
> [Laravel → Laravel Go](#laravel--laravel-go).

> [!NOTE]
> Go Anything is being built. This README describes the whole design; [docs/STATUS.md](docs/STATUS.md) says which commands run today.

## Quick start

Paste this into your coding agent:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Or install it yourself, then run `go-anything setup` (adds it to Claude Code, Codex, Cursor, Gemini
CLI, OpenCode and VS Code) and `go-anything doctor` (checks the runtimes your original needs, with the fix for each).

## Install

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # needs Go 1.25+ and a C compiler
export PATH="$(go env GOPATH)/bin:$PATH"   # if go-anything is then "command not found"
```

The [releases page](https://github.com/boracomet/go-anything/releases) has binaries for macOS (arm64,
x64), Linux (arm64, x64, glibc 2.35+) and Windows (x64), `.deb` and `.rpm` packages, and `SHA256SUMS`. With Nix: `nix run github:boracomet/go-anything` (the flake has not been built with Nix yet).

With Homebrew (macOS, Linux):

```sh
brew install boracomet/tap/go-anything
```

With Scoop (Windows):

```sh
scoop bucket add boracomet https://github.com/boracomet/scoop-bucket
scoop install go-anything
```

npm (`npm install -g go-anything`) is **not live yet**: npm refused the first publish, and until it
accepts one that command fails.

Every channel, what each needs and what has been checked: [docs/install.md](docs/install.md).

> [!WARNING]
> Recording runs the original's real code. Work on a copy, and point a server at a test database.
> `record --sandbox` runs it with no network, the repository read-only and a CPU limit
> (sandbox-exec on macOS, bubblewrap on Linux); without the flag there is no sandbox. What has been run
> on which system is in [STATUS](docs/STATUS.md).

> [!TIP]
> **Agents:** read [skills/go-anything/SKILL.md](skills/go-anything/SKILL.md) for the install steps, every command and the porting workflow.

## How it works

**What counts as done.** Behavior, not your tests. `record` runs the original on generated and given inputs and saves what each call returns, throws and prints. A port is done when `gate` passes: every recorded case matches (an error must have the original's type; its message text is not compared), and gofmt, `go vet`, `go test`, the `unsafe` and cgo check, the stub check and the check for recorded answers pasted into the port all pass. Your own tests run too.

**Your tests become cases.** `record --from-tests -- npx jest` (or `pytest`) runs the original's own suite and records the calls it makes to the unit. `--pin-clock` fixes the clock and random numbers on both sides (TS/JS and Python, through the C shared library), so date-dependent code can match. Calls whose arguments include a function, a symbol, a cycle, a RegExp or an Error are left out of what `--from-tests` records.

**Whole apps: CLIs and servers.** `app record` records a CLI (exit code, stdout, stderr, files written) or, with `--http`, a server's answers to every request. `app front-door` scaffolds `go/app`, a Go binary that owns the entry point and hands everything not ported yet to the original. `app wire` moves units over one at a time, `app replay` must stay at 100% while the fallback rate drops to zero, and `app lift` leaves a pure Go app.

**Side effects count.** A port that forgets to send the webhook or the email must fail. `app record --effects http,smtp` (or `--effect-env WEBHOOK_URL=http-url`) points the app at local stand-ins that record every outgoing call and mail, and `--db-dump "sqlite3 app.db .dump"` records the database after each request; replay checks the port does the same.

**What `app lift` waits for.** `go-anything obligations <repo>` lists what the original offers (exports, commands, flags, routes, environment variables, the places it fails on purpose), and `--evidence` links each item to the recorded cases that exercise it. `obligations --check` says what still blocks `app lift`: an item no case exercises, a family nobody attested, an expected file with a `...` line, a fallback the front door took that no case explains. Only exports can be listed in full; the rest is what the detectors recognise, and a person attests it (`obligations attest`) or waives an item with a reason (`obligations waive`); each decision writes an ADR. The MCP server offers `obligations`, `obligations_check` and `obligations_fallbacks`; the first two only read, the third writes only when given `write` or `inputs`, and none of them waives, attests or binds a case to an obligation: deciding is left to you. A port made with an earlier release stops at its next `app lift` until `obligations <repo> --check` lists nothing.

**The original keeps changing?** `drift <module>` (a unit) and `app drift` (an app) ask the original again and list what now answers differently, and the [GitHub Action](docs/install.md#github-action) runs `gate` on every push.

**You make the calls.** When you correct the port's behavior, `rules --add "<rule>"` keeps it, and every later agent prompt includes it. Everything go-anything generates lives in `<repo>/go/`; `enable` edits the original's files with one removable block, and `setup` writes your agents' config.

**Report or migrate, you pick.** `analyze` and `profile` only report: a ranked plan of what to port, and what is hot under a real workload. They are plain commands, so the report costs no tokens. `go` migrates one unit: it bridges the hottest function, records it, hands the port to your agent, then builds, diffs and gates it, and switches it on only when everything matches. It needs `profile`, so it runs for TS/JS, Python, Rust, Ruby and Java; it switches on in place for TS/JS and Python (`disable` switches it back off), and for the others it stops after `gate` and `bench`. PowerShell units go through `bridge`, `record`, `diff`, `gate` and `enable` by hand: `profile` does not run PowerShell.

**How long a run takes.** One `go` run ports one unit, with at most `--rounds` agent turns (3 by default): one for the port, then one per failing diff or gate. A whole app is one run per unit, so you can stop after any of them.

**Cheap model for the plan, strong model for the port.** The plan needs no model. For the port, pass any agent command: `go-anything go --agent "claude --model <model>" -- <workload>`.

**Agents.** `go-anything setup` adds it to Claude Code, Codex, Cursor, Gemini CLI, OpenCode and VS Code with GitHub Copilot. Any other MCP client can run `go-anything mcp`. The workflow skill lives in [skills/go-anything](skills/go-anything/SKILL.md).

## Free, all of it

No paid tier, account, license key or hosted server. Everything below ships in the binary, runs on
your machine and works offline.

| What | Command | Guide |
| --- | --- | --- |
| **Untested boundaries.** A port that writes `>` for `>=` matches every recorded case when none sits on the threshold. `record` now tries the constants the original compares with, and one step either side. | `go-anything coverage <module>` | [evidence](docs/evidence.md) |
| **Would the recording notice a mistake?** Plants small mistakes in a copy of the port and lists the ones no case catches. | `go-anything mutate <module>` | [evidence](docs/evidence.md) |
| **What to use in Go for an npm or PyPI package,** and which differences bite. Each is marked `run` (a test here shows it) or `unverified`. | `go-anything deps axios`, `deps .` | [deps](docs/deps.md) |
| **11 security checks** of the original against the port on loopback: access control, sessions, cookies, CORS, caches, deletion, replay, rate limits, log redaction, audit trail, release files. | `go-anything security demo` | [security checks](docs/security-checks.md) |
| **52 migration skills** for your coding agent: what to port first, HTTP services, databases, queues, retries, streams, WebSockets, editors, media and more. | `go-anything skills install` | [skills](docs/skills.md) |
| **A printable report of the whole migration,** with what has no evidence listed as missing. | `go-anything app report .` | [evidence](docs/evidence.md) |
| **What next, and how sure are we?** Reads the saved evidence; gives no invented score. | `go-anything next .`, `confidence <module>` | [evidence](docs/evidence.md) |
| **Port a function at a time.** `diff --write-known-failures` lists the cases the port does not match yet; `gate --accept-known-failures N` then says `passed with N known failures`. That is progress, not done: `enable` and `app lift` still refuse it. | `go-anything diff <module> --write-known-failures` | [tools](docs/tools.md) |
| **Shadow part of the traffic.** The shadow module compares a share of calls (`--sample`), stops on a date (`--until`), leaves side-effect exports alone (`--side-effects`), and can journal what differed for `fuzz --journal`. The journal holds real arguments, so it is created readable by its owner only. | `go-anything shadow <module> --sample 0.1`, `GO_ANYTHING_SHADOW_JOURNAL=<file>` | [rollout](docs/rollout.md), [privacy](docs/privacy.md) |
| **HTTP tools:** trace a server, compare sampled reads, replay recorded dependency answers, check a client's retries, streams and cancellation. | `go-anything app capture`, `inspect`, `shadow`, `shadow-replay`, `client-check` | [app HTTP](docs/app-http.md) |

A pass covers the cases that ran, not the whole app: read what the report lists as missing.

## Laravel → Laravel Go

A Laravel (PHP) app moves to the official [Laravel Go](https://github.com/laravel/go) framework
(`go.laravel.com` v0.2.0, beta) route by route, each route checked against the running PHP app:

```sh
go-anything analyze --whole-app .                 # every part of the Laravel app and its Laravel Go package, and what Laravel Go lacks
go-anything app record . --http -- php artisan serve --port {port}
go-anything obligations . --write                 # every route of routes/*.php, artisan command and env() read
go-anything app front-door . --laravel-go         # go/app: a Laravel Go app; every unported request goes to PHP
# port a route: a handler in go/app/handlers, a line in go/app/routes/api.go, then
(cd go/app && go build -o bin/artisan .)
go-anything app replay . --build go/app/bin/artisan   # 100% must pass; the fallback is listed per route
go-anything app lift .                            # refused while any case falls back; then pure Laravel Go
```

The [demo](demo/real-world/laravel-go/README.md) does it to a real open-source Laravel 11 app (a
RealWorld/Conduit API, MIT): 58 recorded requests, each with the SQLite database dumped after it,
replayed identically by the ported Laravel Go app at 0% fallback and then lifted, with `artisan`
hidden for the final replay. On an Apple M2 Pro, Laravel Go answered 2.4x to 12.9x the requests
per second of PHP's built-in server with 8 workers, and its handlers ran 2.8x to 6.4x faster in
process. How it works and what Laravel Go does not have yet: [docs/laravel.md](docs/laravel.md).

## Spring Boot → Go

A Spring Boot (MVC) REST app moves to idiomatic Go on the standard library (`net/http`, no
framework, no new dependency) route by route, each route checked against the running jar:

```sh
go-anything analyze --whole-app .                 # every part of the Spring app, where it goes in Go, and what has no counterpart
go-anything app record . --http -- java -jar target/app.jar --server.port={port}
go-anything obligations . --write                 # every @GetMapping/@RequestMapping route and every env var or @Value read
go-anything app front-door . --spring             # go/app: an http.ServeMux; every unported request goes to the jar
# port a route: a handler and a line in go/app/routes/routes.go, then
(cd go/app && go build -o bin/app .)
go-anything app replay . --build go/app/bin/app   # 100% must pass; the fallback is listed per route
go-anything app lift .                            # refused while any case falls back; then pure Go
```

[demo/spring-notes](demo/spring-notes/README.md) runs it end to end in about ten seconds, with a
JDK-only stand-in for the jar (not Spring); [spring-payroll](demo/real-world/spring-payroll/README.md)
does it to a real Spring Boot 3 app (spring-guides/tut-rest's payroll service, built with Maven):
164/164 recorded requests identical at 0% fallback, then lifted. How it
works and what stays in Java: [docs/spring.md](docs/spring.md).

## Real-world ports

Real code someone else wrote, taken through go-anything's loop. Each demo's README says what was run,
on what machine and with what result; speed figures were measured while other work ran on the same
machine, so they are lower bounds.

| Demo | What | Result |
| --- | --- | --- |
| [laravel-go](demo/real-world/laravel-go/README.md) | a Laravel 11 RealWorld API moved to Laravel Go | 58/58 requests identical, 0% fallback, lifted; 2.4x to 12.9x the requests per second of PHP |
| [spring-payroll](demo/real-world/spring-payroll/README.md) | spring-guides/tut-rest's payroll service (Spring Boot 3.5, JPA on H2) moved to `net/http` | 164/164 requests identical, 0% fallback, lifted |
| [prettier-go](demo/real-world/prettier-go/README.md) | Prettier 3.10.1, whole (JS/TS, CSS/SCSS/Less, Markdown, YAML, GraphQL) | 59/59 real files byte for byte, 13.8x one process per file; 4.6% fallback (rust-anything: 7.9%) |
| [eslint-go](demo/real-world/eslint-go/README.md) | ESLint 10.15.0 and its 90 rules, whole | 11,149/11,149 runs identical, 3.4% fallback; 19.5x on 441 real files |
| [ffmpeg-go](demo/real-world/ffmpeg-go/README.md) | 12 modules of FFmpeg's libavutil (C) | 59,425 calls match, `gate` passes on each |
| [fuse-go](demo/real-world/fuse-go/README.md) | Fuse.js's relevance scoring | 3,422/3,422 cases, 180/180 searches ranked as Fuse ranks them |
| [json-server-go](demo/real-world/json-server-go/README.md) | json-server's four pure units | 1,428 and 858 cases match |

## Languages

| Language | Status | Checked on |
| --- | --- | --- |
| TypeScript/JavaScript | Tested | this repository's fixtures; [ts-textkit](demo/ts-textkit/README.md) (2,379/2,379 cases), npm [ms](demo/js-ms/README.md) (3,176/3,176) |
| Python | Tested | this repository's fixtures; [py-textkit](demo/py-textkit/README.md) (2,416/2,416 cases), CPython's [colorsys](demo/py-colorsys/README.md) (8,048/8,048) |
| Rust | Tested | this repository's fixtures; [strsim](demo/rust-strsim/README.md) (944/944 cases) |
| Ruby | Tested | this repository's fixtures; [shellwords](demo/ruby-shellwords/README.md) (671/671 cases) |
| Java | Tested | this repository's fixtures; the [JDK's URLEncoder, URLDecoder and Integer](demo/java-jdk/README.md) (1,666/1,666 cases) |
| C | Tested | this repository's fixtures; four functions of [musl](demo/c-musl/README.md) (1,310/1,310 cases) |
| C# | Tested | this repository's fixtures; [Google.Protobuf's size computations](demo/csharp-protobuf/README.md) (2,995/2,995 cases) |
| PHP | Tested | this repository's fixtures; [XML_Util](demo/php-xml-util/README.md) (2,244/2,244 cases) |
| Kotlin | Tested | this repository's fixtures; [string-similarity-kotlin](demo/kotlin-string-similarity/README.md) (1,815/1,815 cases) |
| PowerShell | Tested | this repository's fixtures; three [dbatools](demo/powershell-dbatools/README.md) helpers (166/166 cases) |
| Swift | Tested | this repository's fixtures; [argparse strings](demo/swift-argparse-strings/README.md) (759/759 cases) |

**Verified** means ported end to end on real code someone else wrote; **Tested** means covered by this repository's tests on fixtures. No language is verified yet. Every run, with dates and how it was checked: [docs/STATUS.md](docs/STATUS.md).

## Commands

| Command | What it does |
| --- | --- |
| `go-anything go -- <workload>` | Profile, bridge the hottest function, record it, hand the port to your agent, gate it, switch it on |
| `go-anything analyze <repo>` | Ranked migration plan: units, readiness, risks, dependencies (`--package`, `--include`, `--exclude` plan only part of a repository) |
| `go-anything profile <repo> -- <workload>` | What is hot under a real workload, and what to port or batch |
| `go-anything worth-it <repo> -- <workload>` | Whether a port could reach the speed-up you want, before anyone writes it |
| `go-anything bridge <repo> <unit>` | Go port module with bindings for one unit, stubs in `port/port.go` |
| `go-anything record <module>` | Record what the original returns, throws and prints (`--inputs`, `--from-tests`, `--pin-clock`) |
| `go-anything diff <module>` | Replay every recorded case against the Go port (`--group`, `--show`; `--write-known-failures` / `--prune-known-failures` keep a list of cases not matched yet) |
| `go-anything bench <module>` | Time the original and Go on the recorded cases, bridge included (`--explain`; `--baseline` times the original before there is a port, `--batch-sweep` over `--batch-sizes`, TS/JS) |
| `go-anything fuzz <module>` | Fresh inputs through both sides: what the recording did not cover (`--journal` takes the inputs from a shadow journal) |
| `go-anything gate <module>` | The definition of done. `--accept-known-failures N` counts listed failures and says `passed with N known failures`, never a clean pass; `--history` prints earlier counts; `--base <ref>` refuses changes that make it easier to pass; `--build` gates a port written by hand |
| `go-anything selftest` | Plant wrong ports in a scratch folder and check that `diff` and `gate` refuse each |
| `go-anything enable` / `disable <module>` | Switch callers to Go, or back |
| `go-anything coverage` / `mutate` / `confidence` / `next <module>` | What the recording does not try, whether it notices mistakes, the evidence so far, one next step |
| `go-anything drift <module>` | Ask the original every recorded input again: did it change since? |
| `go-anything equiv <module>` | Compare the port with a reference port or an earlier commit |
| `go-anything cases` / `contract <module>` | What was recorded, by kind and count; one SHA-256 two machines can check |
| `go-anything explain <topic>` | Short offline guide to a Go mistake ports make, and what to test |
| `go-anything deps <package or .>` | The Go side of an npm or PyPI package, and the differences |
| `go-anything security list` / `init` / `run` / `demo` | Compare the original's and the port's security behavior on loopback |
| `go-anything skills` / `skills install` | The migration skills, for your agent |
| `go-anything report <module>` | `REPORT.md` and a card for a pull request |
| `go-anything app record` / `front-door` / `wire` / `replay` / `lift` / `drift` | Port a whole CLI or server |
| `go-anything app report` / `capture` / `inspect` / `shadow` / `shadow-replay` / `client-check` | Report on the whole app, and look closer at its HTTP |
| `go-anything app handoff <repo>` | Whether the build and the original can read the files the other one wrote |
| `go-anything projects <folder>` / `brief <module>` | What in a folder can be ported; one screen about one port |
| `go-anything rules <repo> --add "<rule>"` | Behavior you corrected, kept by every later port |
| `go-anything map <repo>` | Every unit, its port module, cases and last diff |
| `go-anything log <repo>` | Every switch on or off, wire, lift and gate result, from `go/audit.jsonl` |
| `go-anything setup` / `doctor` / `mcp` | Install for agents, check runtimes, MCP server |

## License

Licensed under [MIT](./LICENSE-MIT). go-anything is a Go port of rust-anything, © [Erkam Yaman](https://github.com/erkamyaman); see [NOTICE](NOTICE). The mascot, Gondalf the Gopher, is based on the Go gopher, designed by Renee French, and licensed under [CC BY 4.0](https://go.dev/blog/gopher). Ports and generated code in your repository are yours.

Unless you explicitly state otherwise, any contribution you intentionally submit for inclusion in go-anything is licensed under MIT, without any additional terms or conditions.

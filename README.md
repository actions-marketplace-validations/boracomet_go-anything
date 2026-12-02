<p align="center">
  <img src="docs/assets/gondalf.png" width="220" alt="Gondalf, the go-anything mascot: a Go gopher in a wizard's hat and robe, holding a staff">
</p>

<h1 align="center">go-anything</h1>

<p align="center"><i>"You shall not pass... until <code>gate</code> does."</i><br>Gondalf the Gopher</p>

go-anything is a Go port of [rust-anything](https://github.com/erkamyaman/rust-anything) by
Erkam Yaman. It keeps the same commands, the same loop and the same definition of done, with Go as
the tool and as the target language: migrate your app to Go one piece at a time, and check that
every piece still behaves the same as the original.

> **Status: in progress.** The project is at milestone M1 (see [docs/STATUS.md](docs/STATUS.md)).
> Only some commands run today, and nothing has been released yet. This README describes the design
> the commands are being built to, and says which ones are in progress.

## Quick start

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest
go-anything doctor            # checks the Go toolchain, cgo and the runtimes the original needs
```

`@latest` resolves to a published version, and none exists yet. Until one does, build from a
checkout: `go build -o go-anything ./cmd/go-anything`. [docs/install.md](docs/install.md) has the
requirements and the planned npm package and GitHub Action.

> [!WARNING]
> Recording runs the original's real code. Work on a copy, and point a server at a test database.

## How it works

The original stays the source of truth. `record` runs it on generated inputs and saves what each
call returns, throws and prints, one case per line in `cases.jsonl`. You or your coding agent write
the Go port in `port/port.go`. `diff` replays every recorded case against the port, and `gate`
decides when the port is done: every case matches, and the checks that stop a port from passing
without porting anything also pass. Callers of the original keep their API throughout.

Each unit goes through the same steps:

```
analyze ──> bridge ──> record ──> port/port.go ──> build ──> diff ──> gate
 what to     the Go      what the     written by you    the shared    every recorded   done means
 port first  module      original     or your agent     library       case matches     this passes
             and stubs   does
```

[docs/how-it-works.md](docs/how-it-works.md) explains what a call is compared on, what `bridge`
decides, and what `gate` refuses to count. [docs/pitfalls.md](docs/pitfalls.md) lists the traps
of porting to Go, with examples.

## Languages

Go is the target here, not a source language: an app written in Go is already in the target
language. Rust takes its place in the list of source languages.

| Language | Status |
| --- | --- |
| Python | in progress (M1) |
| TypeScript/JavaScript | in progress (M1) |
| Ruby | planned (M5) |
| Java | planned (M5) |
| C | planned (M5) |
| PHP | planned (M5) |
| C# | planned (M5) |
| Kotlin | planned (M5) |
| PowerShell | planned (M5) |
| Swift | planned (M5) |
| Rust | planned (M5) |

Every language is added one at a time, and each is called done only after a real library has been
ported end to end. The milestones are in [PLAN.md](PLAN.md#milestones).

## Commands

"M1, in progress" means the command belongs to milestone M1 and is being built now. Which of them
run today is listed in [docs/STATUS.md](docs/STATUS.md). "Planned" names the milestone it is
scheduled for.

| Command | What it does | Status |
| --- | --- | --- |
| `go-anything analyze <repo>` | Ranked migration plan: units, readiness, risks, dependencies | M1, in progress |
| `go-anything bridge <repo> <unit>` | Go module with the bindings for one unit, and stubs in `port/port.go` | M1, in progress |
| `go-anything record <module>` | Record what the original returns, throws and prints | M1, in progress |
| `go-anything build <module>` | Build the shared library and wrapper the original loads | M1, in progress |
| `go-anything diff <module>` | Replay every recorded case against the Go port | M1, in progress |
| `go-anything gate <module>` | The definition of done | M1, in progress |
| `go-anything selftest` | Plant wrong ports in a scratch folder and check that `diff` and `gate` refuse each | M1, in progress |
| `go-anything rules <repo> --add "<rule>"` | Behavior you corrected, kept by every later port | M1, in progress |
| `go-anything log <repo>` | Every gate result and switch, from `go/audit.jsonl` | M1, in progress |
| `go-anything doctor` | Check the toolchain and print the fix for each problem | M1, in progress |
| `go-anything refresh <module>` | Rebuild the bindings after a signature changed in `port/port.go` | planned (M2) |
| `go-anything bench <module>` | Time the original and the Go port on the recorded cases | planned (M2) |
| `go-anything fuzz <module>` | Fresh inputs through both sides: what the recording did not cover | planned (M2) |
| `go-anything shadow <module>` | Drop-in that runs both and reports mismatches | planned (M2) |
| `go-anything enable` / `disable <module>` | Switch callers to Go, or back | planned (M2) |
| `go-anything report <module>` | `REPORT.md` and a card for a pull request | planned (M2) |
| `go-anything map <repo>` | Every unit, its module, cases and last diff | planned (M2) |
| `go-anything clean` | Remove the build folder that ports and bridges share | planned (M2) |
| `go-anything profile <repo> -- <workload>` | What is hot under a real workload | planned (M3) |
| `go-anything go -- <workload>` | Profile, bridge the hottest function, record it, and gate it, in one run | planned (M3) |
| `go-anything setup` / `mcp` | Install for coding agents; the MCP server | planned (M3) |
| `go-anything app record` / `front-door` / `wire` / `replay` / `lift` / `drift` | Port a whole CLI or server | planned (M4) |
| `go-anything obligations <repo>` | What the original offers, and what still blocks `app lift` | planned (M4) |
| `go-anything package` | Release builds and packages | planned (M6) |

## Mascot

Gondalf the Gopher guards the gate: a port that does not match the original does not get through. He is based on the Go gopher, designed by Renee French and licensed under [CC BY 4.0](https://go.dev/blog/gopher).

## License

go-anything is licensed under either of [MIT](LICENSE-MIT) or [Apache-2.0](LICENSE-APACHE), at your
option. It is a derived work of rust-anything, © Erkam Yaman, under the same terms; see
[NOTICE](NOTICE). Ports and generated code in your repository are yours.

Unless you explicitly state otherwise, any contribution you intentionally submit for inclusion in
go-anything, as defined in the Apache-2.0 license, is dual licensed as above, without any additional
terms or conditions.

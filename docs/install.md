# Install

Install go-anything, check the machine, and connect it to your coding agents. Back to the
[README](../README.md). What works today is in [STATUS](STATUS.md).

## Install

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest
go-anything doctor
```

No version is tagged yet, so `@latest` is not a release. When we ran it on 2026-12-03, the Go module
proxy resolved it to a pseudo-version of the newest commit on the default branch
(`v0.0.0-20261202221537-a5bfc666b79f`), and the install completed. That is whatever is pushed, not a
release, and it may not include work on a branch that is not merged yet. The binary reports its version
as `go-anything version 0.0.0-dev`, because no version is set at build time.

To run the code of a checkout, build it from the checkout:

```sh
git clone https://github.com/boracomet/go-anything.git
cd go-anything
go build -o go-anything ./cmd/go-anything
./go-anything doctor
```

`go-anything setup` (below) writes the path of the binary that runs it into your agents' settings, so
run it from the binary you mean the agents to use.

## What the machine needs

`go-anything doctor` checks each of these, prints the command that fixes what is missing, and exits 1
when a required item is missing. Its output on the machine in STATUS, on 2026-12-03, ended with
`Everything required is in place`, with `govulncheck` reported as missing and optional.

- **Go 1.25 or newer, required.** `go.mod` declares `go 1.25.0`. go-anything is built with it, and every
  port module is built with it. A port module's `go` line must not be newer than the Go that runs
  go-anything: `gate` type-checks the port, and an older toolchain refuses a newer `go` line. The message
  looks like `go: go.mod requires go >= 1.27.0 (running go 1.25.0; GOTOOLCHAIN=local)`, which is what
  go-anything shows when it is built with the older toolchain. Use a go-anything built with a Go at least
  as new as the port's `go` line.
- **gofmt, required.** It ships with Go. The check looks for it on `PATH`.
- **A C compiler, required.** Port modules are built with cgo (`-buildmode=c-shared`), and the tree-sitter
  parsers go-anything uses are cgo bindings. On macOS, install the Xcode Command Line Tools with
  `xcode-select --install`. On Linux, install gcc or clang (on Debian and Ubuntu,
  `sudo apt install build-essential`). The check builds and runs a one-line cgo program to prove the
  compiler works.
- **python3, for a Python original.** `doctor` expects 3.9 or newer. Optional: it matters only for the
  languages you port.
- **cc and python3, for a C original.** `record` and `diff` compile the original with cc and call it
  and the port's C library through Python's ctypes; doctor checks both above (cgo's compiler and
  python3). Optional in the same way.
- **node, for a TypeScript or JavaScript original.** `doctor` expects 22.6 or newer. Optional in the same
  way. The TypeScript demo's `enable` block needs Node 22.3 or newer, as its README says.
- **ruby, for a Ruby original.** `doctor` expects 3 or newer (Fiddle ships with it); macOS's system Ruby is 2.6. Optional in the same way.
- **cargo, for a Rust original.** `doctor` expects 1.77 or newer. Optional in the same way: cargo builds
  the driver that records a Rust original and the wrapper crate its callers load; rustc comes with it
  (install both with rustup).
- **php, for a PHP original.** `doctor` expects 8.1 or newer, built with the FFI extension (`php -m`
  lists `FFI`; `brew install php` has it, on Debian and Ubuntu it is `sudo apt install php-cli
  php-ffi`). Optional in the same way: the generated wrapper loads the Go library through FFI, and
  `record`, `diff` and `gate` pass `-d ffi.enable=1` themselves, so the system's `php.ini` stays as
  it is.
- **swiftc, for a Swift original.** `doctor` expects 5.9 or newer (Xcode, or a toolchain from
  swift.org). Optional in the same way: `record` and `diff` compile the Swift driver with it.
- **javac, for a Java original.** `doctor` expects 22 or newer (a JDK: the wrapper calls the Go library through the FFM API, final since Java 22; Homebrew's openjdk is keg-only, so put `$(brew --prefix openjdk)/bin` on PATH). Optional in the same way: `record` and `diff` compile the driver, the original and the wrapper with it.
- **kotlinc, for a Kotlin original.** `doctor` expects 1.9 or newer (`brew install kotlin`), running on Java 22 or newer, whose Foreign Function & Memory API the generated wrapper loads the Go library with. Optional in the same way: `record` and `diff` compile the Kotlin driver with it.
- **pwsh, for a PowerShell original.** `doctor` expects 7.4 or newer (`brew install powershell`, `winget install Microsoft.PowerShell`). Optional in the same way: the wrapper declares its P/Invoke methods with .NET's Reflection.Emit, which every PowerShell 7 has.
- **dotnet, for a C# original.** `doctor` expects 8 or newer (the .NET SDK: `brew install --cask dotnet-sdk`). Optional in the same way: `record` and `diff` compile the C# driver with `dotnet build`, and the wrapper loads the Go library with P/Invoke.
- **staticcheck and govulncheck, optional.** `gate` runs each of them when it is installed; a govulncheck
  finding only warns. Both come from `go install`, which `doctor` prints for each.

`doctor --json` prints the same checks as JSON.

Windows is not tested: CI runs on Ubuntu and macOS only. `doctor` has Windows fixes for each item, and the
`rules` file lock is not taken on Windows.

## Agents

`go-anything setup` registers the MCP server and, for agents that read skills, the workflow skill, with
each coding agent it finds on the machine. The agents are Claude Code, Codex, Cursor, Gemini CLI and
OpenCode; `--agent NAME` (repeatable) names the ones to set up. Run it with `--dry-run` first: it prints
each change and writes nothing.

We ran `setup --dry-run` on the machine and then `setup` against a scratch home folder, to see what it
writes. Each file it changed is backed up first as `<file>.go-anything.bak`, unless `--no-backup` is given.
For each agent that was set up, it wrote:

| Agent | MCP server entry | Skill |
| --- | --- | --- |
| Claude Code | `~/.claude.json`, under `mcpServers` | `~/.claude/skills/go-anything/` |
| Codex | `~/.codex/config.toml`, under `[mcp_servers.go-anything]` | `~/.codex/skills/go-anything/` |
| Cursor | `~/.cursor/mcp.json`, under `mcpServers` | none: Cursor reads no skill folder here |
| Gemini CLI | `~/.gemini/settings.json` | none |
| OpenCode | `~/.config/opencode/opencode.json` | `~/.config/opencode/skills/go-anything/` |

The entry runs the binary by its absolute path with the argument `mcp`, for example:

```json
{
  "mcpServers": {
    "go-anything": {
      "command": "/usr/local/bin/go-anything",
      "args": ["mcp"],
      "type": "stdio",
      "env": {}
    }
  }
}
```

`go-anything setup --remove` takes out only go-anything's entries and skill folders. `--remove` on the
scratch home folder printed each file it removed and each backup it kept.

To serve the tools to any other MCP client, run `go-anything mcp`. It speaks MCP over stdio and answers
`initialize` with the tools, the prompts and resources, and the skills extension. Every tool, its
parameters and what it may touch is in [tools](tools.md).

## GitHub Action

The repository is also an action that builds each port module and runs `gate` on it, and fails the
job when one fails:

```yaml
- uses: boracomet/go-anything@v0.1.0
  with:
    modules: go/my-port-go
    version: v0.1.0
```

Release binaries for macOS, Linux and Windows are on the
[releases page](https://github.com/boracomet/go-anything/releases), with their SHA-256 sums.

## Planned

- **An npm package** that installs the same command without a Go toolchain (milestone M6). The package
  is written but not published.

These follow the milestones in [PLAN.md](../PLAN.md#milestones).

## Development

```sh
go vet ./...
gofmt -l .                # prints nothing when the tree is formatted
go test ./...             # takes over ten minutes; STATUS records the last full run
```

The two demos are end-to-end checks. Each one builds go-anything from the repository, checks its port, and
switches the unit on and off:

```sh
demo/py-textkit/check.sh  # needs python3
demo/ts-textkit/check.sh  # needs node
```

Both scripts exited 0 on 2026-12-03 on the machine in STATUS. They restore the original file and the audit
log when they finish.

## Update or remove

To update, run the `go install` line above again. To remove:

```sh
go-anything setup --remove
rm "$(go env GOPATH)/bin/go-anything"
```

`setup --remove` leaves each `<file>.go-anything.bak` in place; delete those yourself when you no longer
need them.

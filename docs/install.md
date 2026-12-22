# Install

Install go-anything, check the machine, and connect it to your coding agents. Back to the
[README](../README.md). What works today is in [STATUS](STATUS.md).

## Install

Pick one. Every channel installs the same binary, `go-anything`; then run `go-anything doctor`.

| Channel | Command | Live? |
| --- | --- | --- |
| Go | `go install github.com/boracomet/go-anything/cmd/go-anything@latest` | yes |
| Release binaries | download from the [releases page](https://github.com/boracomet/go-anything/releases) | yes, since v0.2.0 |
| `.deb` / `.rpm` | `sudo apt install ./go-anything_<version>-1_amd64.deb`, `sudo dnf install ./go-anything-<version>-1.x86_64.rpm` | from the first release after v0.2.0 |
| Nix | `nix run github:boracomet/go-anything`, `nix profile install github:boracomet/go-anything` | once this flake is on the default branch; never built (no Nix on the machine in STATUS) |
| Homebrew | `brew install boracomet/tap/go-anything` | yes, since v0.3.0 |
| Scoop | `scoop bucket add boracomet https://github.com/boracomet/scoop-bucket` then `scoop install go-anything` | yes, since v0.4.0 |
| npm | `npm install -g go-anything`, or `npx go-anything` | not yet: npm refused the first publish (see [npm](#npm)) |

The Homebrew tap and the Scoop bucket update themselves: each repository has a workflow,
`go-anything.yml`, that looks at the latest release every hour (or when started by hand) and writes
its own formula or manifest with the built-in GitHub token, so no secret is needed. After a release
they follow within about an hour. Prereleases are not picked up. GitHub turns a schedule off in a
public repository after 60 days without activity; start the workflow by hand or enable it again then.

npm is written to by the `npm` job of [`release.yml`](../.github/workflows/release.yml). Its secret has
been set since 2026-12-17, but npm refused the first publish (`E404` on a package that does not exist
yet), so npm has published nothing. The token must be allowed to create packages.

### Go

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest
```

It builds from source, so it needs Go 1.25 or newer and a C compiler (tree-sitter is linked with
cgo; see below). The binary goes to `$(go env GOPATH)/bin` (`~/go/bin` unless `GOBIN` or `GOPATH`
is set), which is often not on `PATH`: if `go-anything` is then "command not found", add it.

```sh
export PATH="$(go env GOPATH)/bin:$PATH"   # put this line in ~/.zshrc or ~/.bashrc to keep it
```

A cgo warning from tree-sitter-swift (`'TOKEN_COUNT' macro redefined`) is printed during the build
and is harmless. A binary built this way reports the module version it was installed at (`@latest`
gives the latest tag); `go build` in a checkout reports the version Go derives from git (for
example `0.3.1-0.20261207205634-b7b60c74eed8+dirty`), and `go run` reports `0.0.0-dev`.

### Release binaries

Each release holds `go-anything-v<version>-<platform>.tar.gz` (`.zip` on Windows) for
`darwin-arm64`, `darwin-x64`, `linux-arm64`, `linux-x64` and `win32-x64`, each with the binary,
`LICENSE-MIT`, `NOTICE` and `README.md`, and `SHA256SUMS` over every file of the release. The Linux
binaries need glibc 2.35 or newer (Ubuntu 22.04, Debian 12); musl (Alpine) has none.

```sh
shasum -a 256 -c SHA256SUMS --ignore-missing
tar xzf go-anything-v0.2.0-darwin-arm64.tar.gz
sudo mv go-anything-v0.2.0-darwin-arm64/go-anything /usr/local/bin/
```

### .deb and .rpm

From the first release after v0.2.0 on, each Linux runner of the release workflow also builds a
`.deb` and an `.rpm` of its binary with [nfpm](https://nfpm.goreleaser.com/) (pinned, config in
[`nfpm.yaml`](../nfpm.yaml)): `go-anything_<version>-1_amd64.deb`, `..._arm64.deb`,
`go-anything-<version>-1.x86_64.rpm` and `...aarch64.rpm`, listed in `SHA256SUMS`. They install
`/usr/bin/go-anything` and the licence files under `/usr/share/doc/go-anything/`. There is no apt or
yum repository: download the file and install it with `apt install ./<file>` or `dnf install ./<file>`.

### Nix

[`flake.nix`](../flake.nix) builds go-anything from source with `buildGoModule` for x86_64 and
aarch64 Linux and macOS, and has `apps.default` and a dev shell. `vendorHash` is committed; when
`go.mod` or `go.sum` change, `internal/pack`'s `TestFlakeVendorHash` fails and prints the new value
(it computes the hash Nix would, without Nix). Nix is not installed on the machine in STATUS, so the
flake itself has never been evaluated or built; there is no `flake.lock` yet.

### Homebrew

```sh
brew install boracomet/tap/go-anything
```

The formula (macOS arm64 and x64, Linux arm64 and x64) downloads the release archive and checks it
against the release's checksum. The tap's workflow writes `Formula/go-anything.rb` with
[`scripts/homebrew-formula.sh`](../scripts/homebrew-formula.sh). To update it at once after a release:

```sh
gh workflow run go-anything.yml -R boracomet/homebrew-tap
```

If `brew install` says "No available formula" although the formula is there, the tap was added
before it existed: run `brew update` (or `brew untap boracomet/tap`) and install again.

### Scoop

```sh
scoop bucket add boracomet https://github.com/boracomet/scoop-bucket
scoop install go-anything
```

The bucket's workflow writes `bucket/go-anything.json` with
[`scripts/scoop-manifest.sh`](../scripts/scoop-manifest.sh). To update it at once after a release:

```sh
gh workflow run go-anything.yml -R boracomet/scoop-bucket
```

### npm

```sh
npm install -g go-anything
npx go-anything mcp
```

`go-anything` is a small launcher. The binary of each platform is its own package,
`go-anything-darwin-arm64`, `-darwin-x64`, `-linux-arm64`, `-linux-x64` and `-win32-x64`, listed as
optional dependencies, so npm installs only the one for the machine; nothing is downloaded at
install and no install script runs. The release job `npm` builds the six packages from the release
archives with [`scripts/npm-packages.mjs`](../scripts/npm-packages.mjs) and publishes the platform
packages first. To turn it on: set the secret `NPM_TOKEN` to an npm token of the account that will own the six names,
with read and write access to all packages, so that it can create them (none of them existed on
2026-12-22). More in [packaging](packaging.md#the-npm-package-of-go-anything-itself).

### From a checkout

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
each coding agent it finds on the machine. The agents are Claude Code, Codex, Cursor, Gemini CLI,
OpenCode and VS Code with GitHub Copilot (`vscode`); `--agent NAME` (repeatable) names the ones to set up. Run it with `--dry-run` first: it prints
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
| VS Code (GitHub Copilot) | `~/.copilot/mcp-config.json`, under `mcpServers` | `~/.copilot/skills/go-anything/` |

VS Code's Copilot agent and the Copilot CLI read the same folder: `$COPILOT_HOME`, or `~/.copilot` when
that is not set. This is the place VS Code's
[MCP configuration reference](https://code.visualstudio.com/docs/agents/reference/mcp-configuration) names
for new servers (read on 2026-12-22). A session of the older Local agent, which VS Code removes in
February 2027, reads the profile's own `mcp.json` instead, and `setup` does not write that file. Add the
server there with VS Code's command:

```sh
code --add-mcp '{"name":"go-anything","type":"stdio","command":"go-anything","args":["mcp"]}'
```

A Gemini CLI, OpenCode or Copilot file that holds comments is left as it is, because writing it back would
lose them: `setup` prints the entry to paste and exits 2.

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
- uses: boracomet/go-anything@v0.5.1
  with:
    modules: go/my-port-go
    version: v0.5.1
```

On a pull request, `base` also fails the job when the branch weakens what the gate checks
([Changes to what the gate checks](how-it-works.md#changes-to-what-the-gate-checks)):

```yaml
- uses: actions/checkout@v4
- uses: boracomet/go-anything@v0.5.1
  with:
    modules: go/my-port-go
    base: ${{ github.event.pull_request.base.sha }}
    accept-trust-changes: ${{ vars.GO_ANYTHING_ACCEPTED }}
```

The action fetches the base commit when a shallow checkout does not have it. `accept-trust-changes`
takes the SHA-256 the check prints under its list, once somebody has read it. Keep it in a repository
variable, as here, and not in the workflow file: a branch can edit that file. These two inputs need a
`version` of go-anything that has `gate --base`.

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

To update, run the install command of your channel again (`brew upgrade go-anything`, `scoop update
go-anything`, `npm update -g go-anything`, the `go install` line). To remove, first take it out of
your agents, then remove it the way it came:

```sh
go-anything setup --remove
rm "$(go env GOPATH)/bin/go-anything"       # go install
brew uninstall go-anything                   # Homebrew
scoop uninstall go-anything                  # Scoop
npm uninstall -g go-anything                 # npm
sudo apt remove go-anything                  # .deb (sudo dnf remove go-anything for .rpm)
```

`setup --remove` leaves each `<file>.go-anything.bak` in place; delete those yourself when you no longer
need them.

# Ship a port as a package

Once a port passes `gate`, `go-anything package <module>` lays it out the way the original's users
install code: an npm package for a TypeScript/JavaScript port, a wheel for a Python port. Back to the
[README](../README.md). Nothing here is published, and nothing in this repository claims it is.

```sh
go-anything package go/textkit-go                       # writes go/textkit-go/build/package/
go-anything package go/textkit-go --dry-run             # lists the files instead
go-anything package go/textkit-go --name textkit-fast --version 2.0.0 --out dist/textkit
```

| Flag | Default |
| --- | --- |
| `--name` | the module's name (`textkit-go`): one ported unit is not the whole original package |
| `--version` | the original's: the nearest `package.json`, or `pyproject.toml` (`setup.cfg`, `__version__`); `0.1.0` with a note when there is none |
| `--out` | `<module>/build/package`: `gate` reads every Go file of a port module except the ones under `build/`, so a package folder elsewhere in the module (its `go/` holds a copy of the port) would be checked as if it were the port |
| `--fallback` | npm only: the module the loader requires where no library fits |
| `--dry-run` | write nothing, list the files |
| `--json` | print what was done as JSON |

The output folder holds `go-anything-package.json`, the list of files the last run wrote; a rerun
replaces those and leaves anything else you added. A non-empty folder without it is refused.

`package` refuses a module whose `port/` still holds a `go-anything: not ported` stub (`--dry-run`
still lists what it would write), a module with an export or class kept in the original (the
wrapper loads those from the original's repository, which a package does not carry), and a bridge
that is not the C shared library. It then runs the recorded cases through what it wrote, loaded as an
install loads it, and fails on a case that differs. The notes say `Verified: all N recorded cases ...`
or `Not verified: ...` with the reason: no recorded cases, no library of this machine in the
package, `GO_ANYTHING_MODE=old` set in the environment, or koffi not installed.

## What a port module ships

A port module is one C shared library (`go build -buildmode=c-shared`) and the wrapper the original's
callers load: ctypes for Python, koffi for TypeScript/JavaScript. A package is the wrapper plus a
library per platform, and the Go sources the library is built from (`go/`, without tests).

| Platform key | Go target | Library | Wheel tag | Runner the workflow uses |
| --- | --- | --- | --- | --- |
| `darwin-arm64` | darwin/arm64 | `lib<name>.dylib` | `macosx_12_0_arm64` | `macos-latest` |
| `darwin-x64` | darwin/amd64 | `lib<name>.dylib` | `macosx_12_0_x86_64` | `macos-15-intel` |
| `linux-x64-gnu` | linux/amd64 | `lib<name>.so` | `manylinux_2_35_x86_64` | `ubuntu-22.04` |
| `linux-arm64-gnu` | linux/arm64 | `lib<name>.so` | `manylinux_2_35_aarch64` | `ubuntu-22.04-arm` |
| `win32-x64` | windows/amd64 | `<name>.dll` | `win_amd64` | `windows-latest` |

The runner labels are as of writing; check the ones GitHub offers before relying on them. musl
Linux (Alpine), FreeBSD and 32-bit systems have no library: an npm package then loads its
fallback, and a wheel is not built for them.

## Which targets can be built from which host

A port module uses cgo, so the library is linked by a C compiler for the **target**. Go itself
cross-compiles, but cgo does not without one.

| From | To | How |
| --- | --- | --- |
| any | the same OS and architecture | natively: `go build -buildmode=c-shared` with the system C compiler (clang from Xcode's command line tools on macOS, gcc on Linux, a MinGW-w64 gcc on Windows) |
| macOS arm64 | macOS x86_64 (or the reverse) | the same compiler: `GOARCH=amd64 CGO_ENABLED=1 go build -buildmode=c-shared ...`. Built here (a Mach-O x86_64 dylib); not loaded, since this machine has no Rosetta |
| Linux or macOS | Linux of the other architecture, or Linux from macOS | needs a cross C compiler: `CC=aarch64-linux-gnu-gcc` / `x86_64-linux-gnu-gcc` (Debian and Ubuntu's `gcc-aarch64-linux-gnu`, `gcc-x86-64-linux-gnu`), or `CC="zig cc -target x86_64-linux-gnu"`, or a container of the target. Not run here |
| Linux or macOS | Windows | `CC=x86_64-w64-mingw32-gcc` (MinGW-w64). Not run here |
| Linux | macOS | needs Apple's SDK (osxcross, or `zig cc`), under Apple's licence terms, which you must check first. Not run here |

A cross-built library has also never been loaded on its target by this tool. That is why the generated
workflows, and [`release.yml`](../.github/workflows/release.yml), build each platform on a runner of
that platform and load-check it there instead of cross-compiling.

`package` never builds for another platform. It copies this machine's library (when `go-anything
build` made a fresh one) into the package and says so; every other platform's library comes from the
workflow it writes, or from a build you make yourself.

## TypeScript/JavaScript: an npm package

```
package/
  package.json        main package: koffi, optionalDependencies on every <name>-<platform>
  index.cjs           the Go port for this platform, or the fallback
  native.cjs          finds the library: ./npm/<key>/ (a local build), then the <name>-<key> package
  binding.cjs         the port module's generated index.cjs, loading the library through native.cjs
  fallback/           the original, when it is one plain JS file that imports nothing
  npm/<key>/          one package per platform: package.json (os, cpu, libc) and the library
  go/                 the Go sources the library is built from
  .github/workflows/<name>-npm.yml
```

npm installs only the platform package whose `os`, `cpu` and `libc` match. Where none does,
`index.cjs` loads the fallback: the original file copied in, or the module given with `--fallback`
(for example the original npm package). A TypeScript original is not copied, since Node does not
strip types under `node_modules`: pass built JS with `--fallback`. Without a fallback the package
throws, naming the platform and the builds it has.

`GO_ANYTHING_MODE=old` loads the fallback on any platform; `=new` throws instead of falling back,
which is the mode to check an installed package in. The exports carry `Symbol.for('go-anything.backend')`,
`'go'` or `'original'`, and `GO_ANYTHING_DEBUG` prints a line when the fallback is used. `shadow` is
not a mode of a package: it loads the Go port.

When the module was built (`go-anything build`), this machine's library is copied into its platform
folder, so the package can be tried before CI runs:

```sh
npm pack package/npm/darwin-arm64 && npm pack package
npm install ./textkit-go-darwin-arm64-1.0.0.tgz ./textkit-go-1.0.0.tgz
```

`.github/workflows/<name>-npm.yml` builds each platform's library on its runner, checks that koffi
loads it, and packs every package into the `npm-tarballs` artifact. Publish the platform packages
before the main one, and only under names you own: until `<name>-<key>` exists on npm, anyone could
publish it.

## Python: a wheel

```
package/
  src/<module>/__init__.py   the module under the original's name: the port, or the original
  src/<module>/_port.py      the generated wrapper, loading the library from _lib/
  src/<module>/_original.py  the original, when it is one .py file
  build_wheel.py             writes the wheel from src/ and one built library (standard library only)
  go/                        the Go sources the library is built from
  dist/                      the wheel of this machine, when the module was built
  .github/workflows/<name>-wheels.yml
```

The wheel is `py3-none-<platform>`: ctypes loads the library, so it does not depend on the Python
version or its ABI, and one wheel per platform covers every CPython from 3.9 on. The port of `textkit.py` installs
as `import textkit`; a unit `src/textkit/words.py` installs as `textkit.words`. The wheel's version is
the package's in PEP 440 form (`1.2.0-rc.1` becomes `1.2.0rc1`).

`GO_ANYTHING_MODE=old` runs the original (`_original.py`) when the wheel carries it, and a name the
port does not define (an exception class, a constant) is served from it. What the original imports
is not checked: a wheel does not declare its dependencies.

`package` builds the wheel for this machine with `python3 build_wheel.py`, and the smoke run replays the
recorded cases through that wheel's unpacked module. A wheel of another platform is made the same way
from that platform's library:

```sh
cd package/go && go build -buildmode=c-shared -trimpath -o ../lib/libtextkit_go.so .
cd .. && python3 build_wheel.py --lib lib/libtextkit_go.so --tag manylinux_2_35_x86_64 --out dist
```

## Where the workflow goes

GitHub runs workflows only from the repository's `.github/workflows/`. `package` writes the workflow
inside the output folder, with `working-directory` set to that folder relative to the repository
root, and says where to move it. The generated workflows have not been run on GitHub, so the other
platforms' libraries are untested until they are.

## In CI: the GitHub Action

[`action.yml`](../action.yml) at the root of this repository is a composite action that runs
`go-anything gate` on each port module and fails the job when any of them fails, so a port cannot
drift from the original unnoticed. It sets Go up with `actions/setup-go`, installs go-anything with
`go install github.com/boracomet/go-anything/cmd/go-anything@<version>` (cgo and a C compiler, which
GitHub's runners have), then gates every module in a group of its own, going on after a failure.
The runner needs the runtime of the original too (Node and Python are on GitHub's images).

```yaml
- uses: actions/checkout@v4
- uses: boracomet/go-anything@<ref>
  with:
    modules: |
      go/parse-go
      go/format-go
```

| Input | Default |
| --- | --- |
| `modules` | `.`: port module folders, one per line or separated by spaces. An empty list fails the step instead of passing with nothing gated |
| `version` | `latest`: what `go install` takes after the `@`: a tag such as `v0.1.0`, a branch, a commit, or `latest` |

Nothing is tagged or released yet, so `<ref>` and `version` can only name a branch or a commit
today; `latest` then resolves to the newest commit of the default branch.

The action has not been run on GitHub: that needs a workflow in a repository there. Its shell steps
were run locally (a test, `internal/pack/action_test.go`, runs the gate step with this tree's binary
on the Python demo's module, and the install step was run as written in a scratch `GOPATH`).

## Releases of go-anything itself

[`.github/workflows/release.yml`](../.github/workflows/release.yml) builds the `go-anything` binary
and attaches it to a GitHub release. It runs **only when a tag `v*` is pushed**, so merging it runs
nothing, and it writes nothing but the release: no registry, no secret.

- `check`: the tag is `v<major>.<minor>.<patch>[-prerelease]`, `gofmt -l .` prints nothing, `go vet
  ./...` and the quick tests (`core`, `jsonv`, `spec`, `setup`) pass. The whole suite runs in `ci.yml`
  on the same commit.
- `build`: one runner per platform, natively, since the binary links tree-sitter through cgo and
  needs that platform's C compiler (see the table above): `ubuntu-22.04` and `ubuntu-22.04-arm`
  (glibc 2.35 or newer), `macos-latest` (arm64), `macos-15-intel`, `windows-latest`. The version is
  set with `-ldflags "-X github.com/boracomet/go-anything/internal/cli.Version=<tag without v>"`, the
  binary is run with `--version` and must print the tag's version, and the archive
  `go-anything-<tag>-<key>.tar.gz` (`.zip` on Windows) holds the binary, `LICENSE-MIT`,
  `LICENSE-APACHE`, `NOTICE` and `README.md`. `<key>` is `linux-x64`, `linux-arm64`, `darwin-arm64`,
  `darwin-x64` or `win32-x64`.
- `github`: `SHA256SUMS` over every archive, and the release (a prerelease when the tag has a `-`),
  with generated notes.

This is the contract [`npm/go-anything`](../npm/go-anything/package.json) downloads from: the asset
names and `SHA256SUMS`.

It has not run on GitHub, and no tag or release exists. Checked here: the file parses as YAML, runs on
tags only, and its tag check, `Build`, `Check the binary` and `Archive` steps were run on this machine
(macOS arm64) with a tag that is not released, through `bash -eo pipefail` as GitHub runs them
(`internal/pack/release_test.go`). The other four platforms, the Windows `7z` step and the `github`
job were not run.

## The npm package of go-anything itself

[`npm/go-anything/`](../npm/go-anything/package.json) is the package `npx go-anything` would run.
It holds no binary: `npm install` runs `lib/postinstall.js`, which downloads the archive of the
binary **of the package's own version** for this platform from that version's GitHub release,
checks it against the release's `SHA256SUMS` and keeps it in `binaries/<key>/`. The `go-anything`
command (`bin/go-anything.js`) runs that binary with the same arguments, standard input and output
and exit status, so `npx go-anything mcp` serves MCP. With install scripts off (`--ignore-scripts`,
pnpm's default) or an install that was offline, the command downloads on its first run.

| Variable | Effect |
| --- | --- |
| `GO_ANYTHING_SKIP_DOWNLOAD=1` | the install script downloads nothing |
| `GO_ANYTHING_DOWNLOAD_BASE` | the folder that holds the archives and `SHA256SUMS`, instead of the release (a mirror) |
| `GO_ANYTHING_BINARY` | run this binary instead |

It refuses to install an archive that `SHA256SUMS` does not list or does not match, keeps nothing
then, and refuses its own development version (`0.0.0-dev`: no release has that version).
`SHA256SUMS` comes from the same release as the archive, so this catches a damaged or cut-short
download, not a release someone replaced. The platforms are the release's (`linux-x64`,
`linux-arm64`, `darwin-arm64`, `darwin-x64`, `win32-x64`); musl Linux and the rest get a message
that names `go install`.

**It is not published, and cannot be by accident:** `package.json` says `"private": true`, which
makes `npm publish` refuse it. `npm pack --dry-run` lists its nine files and talks to no registry.
What was checked here: the launcher and the install script against a real HTTP server on this
machine that serves an archive and `SHA256SUMS` made from a binary built here (first run downloads,
the second does not, a wrong or missing checksum and a cut-short archive install nothing, `mcp` and
the exit status pass through; `internal/pack/npmpkg_test.go`). Not checked: the download from GitHub
itself (it redirects to another host, which the script follows), the Windows `.zip` path (it relies
on the `tar` that Windows ships), and any musl system.

### What the owner must do to publish it

None of this has been done, and none of it is for a tool to do:

1. **Own the name.** `go-anything` has to be free on npm and yours (an account you log into
   yourself), or take a scope you own and change `name` to `@<scope>/go-anything`.
2. **Tag a release.** `git tag v0.1.0 && git push origin v0.1.0` runs
   [`release.yml`](../.github/workflows/release.yml), which builds the five archives and
   `SHA256SUMS` and attaches them to a release. Wait until the release holds all of them.
3. **Match the version.** In `npm/go-anything/package.json` set `version` to the tag without the
   `v` (`0.1.0`): the package downloads the release of exactly that version.
4. **Remove `"private": true`.**
5. **Publish** from `npm/go-anything/`: `npm pack --dry-run` once more, then `npm publish --access
   public` with your own credentials. Then, on a clean machine, `npx go-anything@0.1.0 --version`.

The GitHub Action installs with `go install` and needs none of this.

## Not covered

- **A whole app's front door.** rust-anything's `package` also packs a CLI front door (`rust/app`)
  as an npm command with a binary per platform. go-anything has no front door yet (`app front-door`
  and `app wire` are M4), so that path is left out; it comes with them.
- **wasm.** The `wasm` bridge is a later milestone; `package` refuses it.
- Ruby, Java and the other source languages: the harness records Python and TypeScript/JavaScript
  only.
- A module with kept exports or classes that stay in the original (see above).
- A custom exception class of a TypeScript original: it comes back as an `Error` with that name.
- Publishing, and the other platforms' libraries: see the workflows above.

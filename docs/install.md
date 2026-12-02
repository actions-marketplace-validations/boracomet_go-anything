# Install

Back to the [README](../README.md). What works today is in [STATUS](STATUS.md).

## With `go install`

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest
go-anything doctor
```

`@latest` installs the newest published version. No version has been published yet, so this
command does not work until one is. Until then, build from a checkout:

```sh
git clone https://github.com/boracomet/go-anything.git
cd go-anything
go build -o go-anything ./cmd/go-anything
./go-anything doctor
```

## What the machine needs

`go-anything doctor` checks each of these and prints the command that fixes what is missing. It
exits non-zero only when a required item is missing.

- **Go 1.25 or newer, required.** `go.mod` declares `go 1.25.0`. go-anything is built with it, and
  every port module is built with it.
- **gofmt, required.** It ships with Go. The check looks for it on `PATH`.
- **A C compiler, required.** Port modules are built with cgo (`-buildmode=c-shared`), and the
  tree-sitter parsers go-anything uses are cgo bindings. On macOS, install the Xcode Command Line
  Tools with `xcode-select --install`. On Linux, install gcc or clang (on Debian and Ubuntu,
  `sudo apt install build-essential`). On Windows, install MinGW-w64 gcc, or the Visual Studio Build
  Tools with the C++ workload.
- **python3, for a Python original.** `doctor` expects 3.9 or newer. It is optional: you need it
  only for the languages you port.
- **node, for a TypeScript or JavaScript original.** `doctor` expects 22.6 or newer. It is optional
  in the same way.
- **staticcheck and govulncheck, optional.** `doctor` reports them and gives the `go install`
  command for each. They are extra checks, not part of `gate`.

## Planned

- **An npm package** that installs the same command without a Go toolchain (milestone M6).
- **A GitHub Action** that runs `gate` on every push, as a step in your own workflow (milestone M6).
- **Release builds** of the binary for each platform, made by `package` (milestone M6).

These follow the milestones in [PLAN.md](../PLAN.md#milestones).

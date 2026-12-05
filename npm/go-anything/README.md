# go-anything (npm)

Installs [go-anything](https://github.com/boracomet/go-anything) and puts `go-anything` on the
PATH. This package holds only a small launcher. The binary of each platform is its own package,
listed here as an optional dependency, and npm installs only the one that fits your machine:

| Package | Platform |
| --- | --- |
| `go-anything-darwin-arm64` | macOS, Apple silicon |
| `go-anything-darwin-x64` | macOS, Intel |
| `go-anything-linux-arm64` | Linux arm64, glibc 2.35 or newer |
| `go-anything-linux-x64` | Linux x64, glibc 2.35 or newer |
| `go-anything-win32-x64` | Windows x64 |

Nothing is downloaded at install and no install script runs.

```sh
npx go-anything --version
npx go-anything mcp          # the MCP server
```

`--omit=optional` (or `--no-optional`) skips the platform package; the command then says so.
Alpine and other musl systems have no binary. Elsewhere:
`go install github.com/boracomet/go-anything/cmd/go-anything@latest`.

`GO_ANYTHING_BINARY` runs another binary instead of the platform package's.

In the repository this folder is the template: `package.json` says `"private": true` and version
`0.0.0-dev` so that it cannot be published by accident. `scripts/npm-packages.mjs` builds the six
packages of a release from its archives, and the `npm` job of the release workflow publishes them.

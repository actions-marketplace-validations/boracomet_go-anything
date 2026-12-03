# go-anything (npm)

Installs [go-anything](https://github.com/boracomet/go-anything) and puts `go-anything` on the
PATH. The package holds no binary: after install it downloads the binary of **its own version** for
your platform from that version's GitHub release (`go-anything-v<version>-<platform>`), checks it
against the release's `SHA256SUMS`, and keeps it in `binaries/`.

```sh
npx go-anything --version
npx go-anything mcp          # the MCP server
```

Linux needs glibc 2.35 or newer (Alpine and other musl systems have no binary); the other
platforms are macOS (arm64, x64) and Windows (x64). Elsewhere:
`go install github.com/boracomet/go-anything/cmd/go-anything@latest`.

| Variable | Effect |
| --- | --- |
| `GO_ANYTHING_SKIP_DOWNLOAD=1` | the install script downloads nothing (the command downloads on first run) |
| `GO_ANYTHING_DOWNLOAD_BASE` | the folder that holds the archives and `SHA256SUMS`, instead of the GitHub release |
| `GO_ANYTHING_BINARY` | run this binary instead |

`SHA256SUMS` comes from the same release as the archive, so the check catches a damaged or cut-short
download, not a release someone replaced.

This package is not published, and `package.json` is marked `"private": true` so that it cannot be
published by accident; see `docs/packaging.md` in the repository.

# `go-anything deps`

`go-anything deps` is a free, offline package lookup that tells you what to use in Go for an npm or
PyPI dependency (standard library first) and which concrete Go behavior differences will bite in a
port. It needs no network access, no account, and no API key.

## Usage

Look up one package:

```sh
go-anything deps axios
go-anything deps requests --ecosystem pypi
go-anything deps @anthropic-ai/sdk --json
```

Scan a repository's direct dependencies (`package.json`, `requirements.txt`, and `pyproject.toml`):

```sh
go-anything deps .
go-anything deps ./my-service --ecosystem npm --json
```

When scanning a repository:

- Direct dependencies from `package.json` (`dependencies` and `devDependencies`), `requirements.txt`
  (including `-r` / `--requirement` includes inside the repository), and `pyproject.toml`
  (`[project].dependencies`, `[project.optional-dependencies]`, `[dependency-groups]`, and
  `[tool.poetry.*]`) are read.
- Dev dependencies are marked (`dev: true` in JSON, `dev` tag in Markdown).
- Packages not in the offline catalog are listed explicitly under **Unknown dependencies**
  (`unknown` in JSON).

List every cataloged package:

```sh
go-anything deps --list
go-anything deps --list --ecosystem pypi --json
```

The same operations are exposed through the MCP tool `deps` (`target`, `ecosystem`, `list`).

## Catalog format

The catalog lives in two TOML files embedded into the binary via `go:embed`:

- `internal/deps/catalog/npm.toml`
- `internal/deps/catalog/pypi.toml`

Each file starts with `ecosystem = "npm"` or `ecosystem = "pypi"`, followed by `[[packages]]` entries:

```toml
[[packages]]
name = "axios"
aliases = []                   # optional: alternate package or import names
category = "http-client"
summary = "Promise-based HTTP client"
no_direct_equivalent = false   # set true when Go has no direct drop-in (e.g. numpy, pandas)
advice = ""                    # required when no_direct_equivalent = true
pitfalls = [                   # optional: headings in docs/pitfalls.md (verified by tests)
  "docs/pitfalls.md#maps-iterate-in-random-order",
]

[[packages.go]]
pkg = "net/http"
stdlib = true                  # stdlib entries MUST appear before third-party entries
when = "Default choice for HTTP requests, timeouts, streaming, and custom RoundTripper middleware."

[[packages.go]]
pkg = "golang.org/x/crypto/bcrypt"
module = "golang.org/x/crypto" # required when pkg is a subpackage of a Go module
stdlib = false
when = "Pure-Go bcrypt implementation."

[[packages.differences]]
note = "net/http returns err == nil for 4xx and 5xx responses; check resp.StatusCode explicitly."
evidence = "run"               # "run" or "unverified"
test = "TestBehaviorHTTPNon2xxNotError" # required when evidence = "run", omitted when "unverified"
```

### Evidence labels

Every behavior difference declares an `evidence` level, printed plainly in both Markdown and JSON:

- `run`: a fast, standard-library-only Go test in `internal/deps/behavior_test.go` demonstrates the
  Go side of the stated difference. `test` names that test function, and `go test ./internal/deps/`
  fails if the named test does not exist.
- `unverified`: a documented behavior note that is not directly executed by a test in this
  repository (for example, behavior specific to a third-party Go module not in `go.mod`).

Never mark a difference as `run` without a real test in `internal/deps/behavior_test.go`, and never
guess behavior details—if unsure, leave the sentence out.

## How to contribute

1. Add or update the entry in `internal/deps/catalog/npm.toml` or `internal/deps/catalog/pypi.toml`:
   - Put standard-library packages (`stdlib = true`) before any third-party Go modules.
   - If a third-party recommendation imports a subpackage (such as `golang.org/x/crypto/bcrypt`),
     set `module = "golang.org/x/crypto"` so the module check resolves the module path cleanly.
   - If Go has no real drop-in (for example, `numpy`, `pandas`, `scikit-learn`, `django`), set
     `no_direct_equivalent = true` and give honest, concrete `advice`.
   - Keep behavior differences as short, verifiable sentences. When the Go side uses only the
     standard library, add a fast test to `internal/deps/behavior_test.go` and set
     `evidence = "run"` and `test = "TestBehavior..."`. Otherwise set `evidence = "unverified"`.
   - Only reference `docs/pitfalls.md#<anchor>` headings that exist in `docs/pitfalls.md`.
2. Run the unit and catalog integrity tests:

   ```sh
   go test ./internal/deps/ ./internal/cli/ -run "Deps|Behavior|Catalog"
   ```

3. Verify every third-party Go module path resolves without touching `go.mod`:

   ```sh
   ./scripts/check-deps-catalog.sh
   ```

   This script runs `GOFLAGS=-mod=mod go list -m -versions <module>` from a temporary directory
   outside the repository. Drop or fix any module path that fails to resolve.

# Contributing

Thanks for helping. Back to the [README](README.md).

## Read first

- [PLAN.md](PLAN.md): what "1:1" means, the Rust-to-Go term table, the layout, the milestones, and
  which area owns which folder.
- [CLAUDE.md](CLAUDE.md): the rules for everyone working in this repository, human or agent.
- [DECISIONS.md](DECISIONS.md): the decisions already made, with their reasons. Change one there, with its
  reason, rather than silently in the code.
- [STATUS](docs/STATUS.md): what runs today, and what was run to check it.

## Before a change

Run these from the repository root. A change is not ready until all three pass.

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...     # takes over ten minutes
```

For a change to a command or a check, also run the two demos. Each one builds go-anything, checks its port
and switches the unit on and off, and it restores the original file and the audit log when it finishes:

```sh
demo/py-textkit/check.sh  # needs python3
demo/ts-textkit/check.sh  # needs node
```

- Port the tests with the code. A check without a test that plants the thing it should refuse is not
  finished. `go-anything selftest` plants the wrong ports the checks are meant to refuse, and it should keep
  catching them.
- When what works changes, update [docs/STATUS.md](docs/STATUS.md). Write "verified" only for what you ran
  in the session you are in, and say what you ran.
- [docs/tools.md](docs/tools.md) is generated from the MCP tool list. Do not edit it by hand: the test
  `UPDATE_TOOLS_DOC=1 go test ./internal/cli -run DocsToolsMd` rewrites it.
- Shared contracts (`internal/core`, `internal/jsonv`, `go.mod`, `internal/cli/root.go`) change only when you
  must. List each change in the pull request, and say why.
- A command registers itself from its own `internal/cli/cmd_<area>.go` with `cli.Register`.

## Open the pull request

You don't need to ask before opening a pull request for a bug fix. For a bigger change (a new
language, a new command, a change to a check), open an issue first so we can agree on the shape.

Fork the repository, make the change on a branch, and run the checks of
[Before a change](#before-a-change). Then:

- Say what was wrong, how to reproduce it, and how the change fixes it.
- Link the issue (`Fixes #123`).
- Note anything you couldn't test (another OS, a runtime you don't have).
- Keep it to one change: two fixes are easier to review as two pull requests.

CI runs `gofmt`, `go vet` and `go test` on Ubuntu and macOS, and the demos on Ubuntu. CI's
`gofmt` is the one of the Go version in `go.mod`; a newer Go's `gofmt` can format a few lines
differently, so if CI disagrees with your machine, run the older one. For a first-time contributor,
GitHub waits for a maintainer to approve the CI run, so expect a short delay before the checks start.

Only a maintainer merges. Pull requests are merged with their commits kept, so your history stays
yours. If a change needs small adjustments, a maintainer may add a commit on top rather than ask
for another round.

## Licensing

go-anything is a derived work of rust-anything and is licensed under MIT OR Apache-2.0. Keep
[LICENSE-MIT](LICENSE-MIT), [LICENSE-APACHE](LICENSE-APACHE) and [NOTICE](NOTICE) as they are.
Unless you explicitly state otherwise, any contribution you intentionally submit for inclusion is
dual licensed under the same terms, without any additional terms or conditions.

## Security

Do not report a vulnerability in a public issue. See [SECURITY.md](SECURITY.md).

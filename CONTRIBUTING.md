# Contributing

Thanks for helping. Back to the [README](README.md).

## Read first

- [PLAN.md](PLAN.md): what "1:1" means, the Rust-to-Go term table, the layout, the milestones, and
  which area owns which folder. Changes go to the folder's owner, or are discussed first.
- [CLAUDE.md](CLAUDE.md): the rules for everyone working in this repository, human or agent.

## Before a change

Run these from the repository root. A change is not ready until all three pass.

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

- Port the tests with the code. A check without a test that plants the thing it should refuse is
  not finished.
- When what works changes, update [docs/STATUS.md](docs/STATUS.md). Write "verified" only for what
  you ran in the session you are in, and say what you ran.
- Shared contracts (`internal/core`, `internal/jsonv`, `go.mod`, `internal/cli/root.go`) change only
  when you must. List each change in the pull request, and say why.
- A command registers itself from its own `internal/cli/cmd_<area>.go` with `cli.Register`.

## Licensing

go-anything is a derived work of rust-anything and is licensed under MIT OR Apache-2.0. Keep
[LICENSE-MIT](LICENSE-MIT), [LICENSE-APACHE](LICENSE-APACHE) and [NOTICE](NOTICE) as they are.
Unless you explicitly state otherwise, any contribution you intentionally submit for inclusion is
dual licensed under the same terms, without any additional terms or conditions.

## Security

Do not report a vulnerability in a public issue. See [SECURITY.md](SECURITY.md).

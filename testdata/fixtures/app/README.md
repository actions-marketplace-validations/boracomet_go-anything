# Apps the `app record` and `app replay` tests run

- `python/` and `ts/` are rust-anything's `tests/fixtures/cli/python` and `tests/fixtures/cli/ts`
  (`tcli`), with the README's command name changed to go-anything.
- `c/`, `go/`, `java/`, `csharp/`, `ruby/` and `php/` are the same `tcli` in the other languages
  of rust-anything's `tests/fixtures/cli`, likewise renamed; the parity tests build the compiled
  ones in their temporary copy.
- `sh/` is the tool of rust-anything's `tests/app_fresh.rs`, with its project folder, for
  `--fresh`.
- `http/python/` and `http/ts/` are rust-anything's `tests/fixtures/http/python` and
  `tests/fixtures/http/ts` (`tserve`), the servers of `app record --http`, with the README's
  command name changed to go-anything.
- `http-json/python/` (`http.server`) and `http-json/node/` (`node:http`) are go-anything's own:
  one JSON server in two languages, which the tests copy with one thing changed (a status, a
  header, a price, the key order) to see that replay names that difference.

rust-anything is MIT OR Apache-2.0; see NOTICE at the repository root.

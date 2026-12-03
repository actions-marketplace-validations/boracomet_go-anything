# rust-strsim: a Rust crate ported to Go, four functions

[strsim](https://github.com/rapidfuzz/strsim-rs) 0.11.1 (MIT, see `strsim/LICENSE`), vendored
unchanged in `strsim/` from its crates.io source: string similarity (Levenshtein, Jaro,
Jaro-Winkler, ...) in one `src/lib.rs`, with no dependency. It is the first Rust original
go-anything ported.

- `go-anything bridge . src/lib.rs --name strsim-go` (in `strsim/`) wrote `strsim/go/strsim-go/`.
  Four functions cross: `levenshtein`, `normalized_levenshtein`, `jaro` and `jaro_winkler`. The
  generic ones and `hamming` (its error type is the crate's own) stay in Rust, and four more were
  kept by hand (`--keep`): not ported in this demo.
- `record --inputs ../inputs.jsonl` recorded 944 cases: generated strings, the semantic traps
  (non-ASCII, emoji, combining marks) and the pairs of the crate's documentation.
- `port/port.go` is the hand port, following the original line by line over runes (Rust's
  `chars()`).
- `rust/` is the wrapper crate: package `strsim-go`, library `strsim`, the same functions,
  answered by the Go library.

`./check.sh` builds the port, runs `diff` (944 of 944 match) and `gate` (passes), then runs
`caller/`, a small program using strsim, twice without changing its source: on the original,
and with its dependency switched to the wrapper crate. Both print the same bytes. Cargo's home
and target folder are temporary; nothing is fetched.

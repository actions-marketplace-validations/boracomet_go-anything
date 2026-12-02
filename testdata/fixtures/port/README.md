# Originals the bridge and harness tests port

- `python/src/textkit/words.py` is rust-anything's `tests/fixtures/python/src/textkit/words.py`,
  unchanged. `effects.py` holds the Python source of rust-anything's `tests/post_call_state.rs`
  (`sort_in_place`, `bump`, `shout`, `total`) and three functions of go-anything's own (`tally`,
  `first` with its `EmptyError`).
- `ts/src/text.ts` and `ts/src/nums.ts` are rust-anything's `tests/fixtures/lib/ts/src/`,
  unchanged. `effects.ts` holds the TS source of `tests/post_call_state.rs` (its `shout` named
  `loud`) and `tally`, `divide`, `first` with its `EmptyError`.
- `python/src/textkit/stack.py` is rust-anything's `tests/fixtures/python/src/textkit/stack.py`,
  unchanged: the class `Stack`. `python.classes.port.go.tmpl` is a correct Go port of it.
- `ts/src/stats.ts` is rust-anything's `tests/fixtures/classes/src/stats.ts` (`TextStats`,
  `LruCache`, and `Blocked`, which extends another class and stays in the original), with one
  change: its two constructor parameter properties (`private readonly separator`,
  `private readonly capacity`) are written as fields assigned in the constructor. Node 26
  strips types but no longer transforms TS (`--experimental-transform-types` is gone), and a
  parameter property needs the transform. `ts.classes.port.go.tmpl` is a correct Go port of it.

- `batch/python/src/match/fuzzy.py` and `batch/ts/src/fuzzy.ts` are go-anything's own: leaves a
  search box calls once per key (`score`, `slug`, `long_enough`/`longEnough`, `pages`), plus
  `echo` (values of every shape) and `pair` (parameters named like the wrappers' own locals), for
  the batch and binary wire tests. `batch.python.port.go.tmpl` and `batch.ts.port.go.tmpl` are
  correct Go ports of them (`{{LIB}}` is the module name); `batch.index.go.tmpl` is a
  `ScoreIndex` a port may add (`{{EMPTY}}` lets a test plant a wrong value).

rust-anything is MIT OR Apache-2.0; see NOTICE at the repository root.

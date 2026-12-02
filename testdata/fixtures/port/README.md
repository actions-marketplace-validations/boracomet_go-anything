# Originals the bridge and harness tests port

- `python/src/textkit/words.py` is rust-anything's `tests/fixtures/python/src/textkit/words.py`,
  unchanged. `effects.py` holds the Python source of rust-anything's `tests/post_call_state.rs`
  (`sort_in_place`, `bump`, `shout`, `total`) and three functions of go-anything's own (`tally`,
  `first` with its `EmptyError`).
- `ts/src/text.ts` and `ts/src/nums.ts` are rust-anything's `tests/fixtures/lib/ts/src/`,
  unchanged. `effects.ts` holds the TS source of `tests/post_call_state.rs` (its `shout` named
  `loud`) and `tally`, `divide`, `first` with its `EmptyError`.

rust-anything is MIT OR Apache-2.0; see NOTICE at the repository root.

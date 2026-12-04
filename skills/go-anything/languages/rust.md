# Rust ports

A Rust original is a library crate; a unit is one of its `.rs` files. The port is a C shared library
like every other, and the wrapper the original's callers load is a crate in the port module's
`rust/` folder: package `<original>-go`, library name the original's, the same module path and the
same signatures, answered by the Go library (loaded with `dlopen` on the first call). A caller
switches to the port by depending on it in place of the original:

```toml
strsim = { package = "strsim-go", path = "go/strsim-go/rust" }
```

`enable` and `shadow` say the same and do nothing else. `record --pin-clock`, `--from-tests` and
`profile` do not run Rust originals, and `--batch` is refused: the crate has no batch type yet.

## What `bridge` makes of a function

The unit's top-level `pub fn`s that code outside the crate can call (every module on the way is
`pub mod`). The types:

- `String`, `&str`, `&String` are `string`; every integer up to 64 bits (`i8` to `i64`, `u8` to
  `u64`, `usize`, `isize`) is `int64`; `f32` and `f64` are `float64`; `bool` is `bool`.
- `Vec<T>`, `&Vec<T>` and `&[T]` are `[]T`; `Option<T>` is `*T`; a `HashMap` or `BTreeMap` with
  `String` keys is a `Record` (a `goany.Value` parameter, a `*goany.Map` result); `()` returns
  `error` only.
- `Result<T, E>` returns `(T, error)` when E is `String` or `Box<dyn Error>`, which the wrapper can
  rebuild from text.
- Kept in Rust, each with its reason: generics, `&mut` parameters, `async`, `unsafe`, structs,
  tuples, arrays, `char`, `i128`, an error type of the crate's own, functions that print, and
  `pub(crate)` or private modules. Methods (`impl` blocks) are not bridged for Rust yet.

## Constructs

- **The two error paths.** `return Err(e)` becomes `errors.New("Err: " + message)` where message
  is `e`'s `Display`; the wrapper gives the caller `Err(message.into())`. A panic of the original
  is recorded as `panic: <message>` (`panic: attempt to add with overflow`); the port returns
  `errors.New("panic: <message>")` and the wrapper panics with the message. A Go `panic` is a
  `GoPanic` and never agrees with either.
- **Integer width.** Every integer is an `int64` in Go, but the original computes in its own width.
  `record` runs the original with overflow checks on, so `a + b` on two `i32` that overflows is
  recorded as a panic: check the width's range yourself (`if sum < math.MinInt32 || sum >
  math.MaxInt32`). A port that wraps (`int32(a + b)`) is refused. An argument out of the
  parameter's range (3000000000 for an `i32`) never reaches the port: the driver refuses it as
  `TypeError` on both sides.
- **Floats.** An `f64` sum (`iter().sum::<f64>()`) starts from `-0.0`, so the sum of `[-0.0]` is
  `-0.0`; start yours with `math.Copysign(0, -1)`. `f32` arithmetic rounds to 32 bits after every
  step: use `float32` in the port.
- **Strings.** Rust strings are UTF-8 and index by bytes (`&s[..n]` panics off a character
  boundary); `chars()` is Go's `[]rune`, `len()` is Go's `len`. `to_lowercase` and
  `split_whitespace` are Unicode-aware: Go's `strings.ToLower` and `strings.Fields` agree on most
  text, not on every special case.
- **Maps.** A `HashMap`'s order changes from run to run: both sides write a map's keys sorted, so
  order never decides a case.

## Recording and checking

`record` builds a small harness crate in the port module's `.go-anything/` folder with cargo,
depending on the original by path; `diff` builds another depending on the wrapper crate. Both use
the original's dependencies offline as cargo finds them; a crate with no dependency builds with a
cargo home of its own. `demo/rust-strsim` is a real port of four functions of strsim that passes
`gate`.

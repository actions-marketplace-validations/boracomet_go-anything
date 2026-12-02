# Python ports

The bridge loads the port's shared library through `ctypes`. Types come from the hints. An
unhinted parameter takes its default's type, else `float64` when the body does arithmetic with it,
else `any` (a JSON value). `*args`, `**kwargs` and generators stay in Python in M1.

Classes and methods come with milestone M2. In M1 a class is kept in the original.

## Constructs

- **Exceptions**: `raise ValueError("message")` becomes `fmt.Errorf("ValueError: message")`. A
  built-in exception goes by its name. The original's own class goes by its dotted path, as
  `mypkg.errors.ParseError: message`, which the bindings import.
- **None**: `Optional[T]` and `T | None` become `*T`. A parameter whose default is neither `None`
  nor a literal also becomes `*T`. A `*T` cannot tell an omitted argument from an explicit `None`.
  If the original tells them apart, write that in `go-anything rules` and ask the user how to handle
  it before you port it.
- **Integers**: Python's `int` is unbounded. Go's `int64` wraps silently. Use `int64` with an
  explicit range check, or `math/big`, and record the choice (see the port rules in the skill).
- **Floats**: `float` is `float64`.
- **Strings**: `len`, indexes and slices count code points. Use `[]rune` or `utf8` in Go.
- **Dicts** keep insertion order. A Go map does not. Keep the keys in a slice next to the map.
- **Sets**: their iteration order comes from Python's hashing. Sort before output.
- **Tuples** become several return values, or a struct when the caller names the fields.

## Traps

- **Floor division.** Python's `//` rounds toward minus infinity, and `%` takes the sign of the
  divisor. Go's `/` and `%` truncate toward zero, and `%` takes the sign of the dividend.

  ```text
  Python: -7 // 2 is -4,   -7 % 2 is 1,   7 % -2 is -1
  Go:     -7 / 2 is -3,    -7 % 2 is -1,  7 % -2 is 1
  ```

  Write floor division explicitly in the port: for integers, adjust the truncated quotient when the
  signs differ and the remainder is not zero.

- **Rounding.** Python's `round` rounds halves to even: `round(2.5)` is 2 and `round(0.5)` is 0. Go's
  `math.Round` rounds halves away from zero (`math.Round(0.5)` is 1). `math.RoundToEven` does what
  Python does.

- **NaN in `max` and `min`.** Python's `max(nan, 1, 2)` is `nan`, and `max(1, nan, 2)` is `2`. The
  first value wins unless a later one compares greater, and a comparison with NaN is false. Write the
  loop by hand to match.

- **Printing floats.** Python's `repr` prints `100.0`, `1000000.0` and `1e+16`. Go's `fmt.Println`
  prints `100` and `1e+06`. [docs/pitfalls.md](../../../docs/pitfalls.md) has a formatter that matches
  `repr`.

- **Regular expressions.** Python 3 patterns are Unicode by default, so `\d`, `\w`, `\s` and `\b`
  match non-ASCII text. Go's are ASCII. Name the Unicode classes (`\p{Nd}`, `\p{L}`) where the pattern
  needs them.

- **Letters and digits.** `str.isalpha` and `str.isdigit` follow Unicode categories. Match them with
  Go's `unicode` tables by category, not by ASCII ranges.

- **Lone surrogates.** A Python `str` can hold a lone surrogate, which is not valid UTF-8. Do not
  assume a Go string holds it. The wire carries such strings with a marker; see
  [docs/wire.md](../../../docs/wire.md) when it is written.

- **Time and randomness.** `time.time`, `datetime.now` and `random` give a different value on each
  run, so `record` cannot compare them. Keep those functions out of the unit in M1, and ask the user.
  Pinning the clock comes with milestone M2.

## Recording

In M1, `record` generates edge-case inputs. Recording from the original's own test suite
(`--from-tests`) comes with milestone M2.

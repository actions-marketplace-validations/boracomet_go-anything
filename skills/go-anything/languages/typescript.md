# TypeScript and JavaScript ports

The bridge loads the port's shared library through `koffi`. Types come from TypeScript annotations,
JSDoc or a sibling `.d.ts`. `port/port.go` has them after `bridge`. Functions that take or return
functions, generators, iterators and RegExp stay in JavaScript in M1. Classes and methods come with
milestone M2.

## Constructs

- **Errors**: `throw new TypeError("message")` becomes `fmt.Errorf("TypeError: message")`. The
  built-in classes (`TypeError`, `RangeError`, `SyntaxError`, `ReferenceError`, `URIError`,
  `EvalError`) are raised as themselves. Any other text is raised as a plain `Error` with that message.
- **`undefined` and `null`**: `T | undefined`, `T | null` and every parameter with a default become
  `*T`. A `*T` cannot tell `undefined` from `null`; if the original does, write that in
  `go-anything rules` and ask the user how to handle it.
- **Numbers**: `number` is a double, so it becomes `float64`, and the arithmetic stays the same.
  Note any place where the original relies on exact integers above 2^53 in `go-anything rules`.
  `NaN`, the infinities and negative zero cross as markers (`{"$num": "NaN"}`), see
  [docs/wire.md](../../../docs/wire.md).
- **Bitwise operators** convert to 32 bits first. `x | 0` is JavaScript's `ToInt32(x)`, and `x >>> 0`
  is `ToUint32(x)`. Converting a float64 to an `int32` in Go is not defined for values outside the
  `int32` range, so do the modulo 2^32 explicitly, as `ToInt32` does.
- **Strings** are UTF-16 code units in JavaScript. Every length, index and slice counts code units.
  Go strings are bytes and `range` gives code points, so convert with `unicode/utf16` before you slice.
- **Objects and `Map`/`Set`** keep insertion order. Integer-like object keys come first, in numeric
  order: `Object.keys({b: 1, 2: 1, a: 1, 1: 1})` is `['1', '2', 'b', 'a']`. Keep the order in a slice.

## Traps

- **Printing numbers.** `${n}` in JavaScript gives `1e+21` for 10^21 and `1e-7` for 10^-7, and `0`
  for `-0`. Go's `fmt` does not print like this. Use the rule of `Number.prototype.toString` in the
  port, not `%v`.

- **`Math.round`** rounds halves toward plus infinity: `Math.round(-2.5)` is -2 and `Math.round(2.5)`
  is 3. Go's `math.Round` rounds halves away from zero, so `math.Round(-2.5)` is -3.

- **`toFixed`.** `(2.5).toFixed(0)` is `"3"`. Go's `strconv.FormatFloat(2.5, 'f', 0, 64)` and `%.0f`
  round halves to even and give `"2"`. Write `toFixed` by hand for the halves.

- **`parseInt`** reads a prefix: `parseInt("12px")` is 12. `Number("12px")` is `NaN`. Go's `strconv.Atoi`
  fails on `"12px"`, so port the prefix rule.

- **`sort`** with no comparator compares strings: `[10, 9, 1].sort()` is `[1, 10, 9]`. A comparator
  that can return `NaN` needs the same handling as in the original.

- **Regular expressions.** `/k/i` without the `u` flag does not match the Kelvin sign (U+212A), and
  `/s/i` does not match the long s (U+017F). Go's `(?i)` matches both, because it folds Unicode.
  Write the case-insensitive class out by hand where the original is case-insensitive without `u`.
  Lookbehind and backreferences need the original's exact semantics; check them with recorded cases.

- **Lone surrogates.** A JavaScript string can hold a lone surrogate, which is not valid UTF-8. See
  the note in the Python file.

- **Dates, `Intl`, `toLocaleString`, `localeCompare`.** These depend on time zones and on ICU data.
  Keep them out of the port in M1 unless the user says otherwise. The checks do not cover them.

- **Time and randomness.** `Date.now()`, `new Date()` and `Math.random` change on each run. Keep them
  out of the unit in M1, and ask the user. Pinning them comes with milestone M2.

## Recording

In M1, `record` generates edge-case inputs. Recording from the original's own test suite
(`--from-tests`) comes with milestone M2.

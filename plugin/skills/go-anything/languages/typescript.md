# TypeScript and JavaScript ports

The port is a C shared library. The wrapper the original's callers load is `index.cjs` in the port
module: it loads the library through `koffi` (pinned in the port module's `package.json`, installed by
`build`) and keeps the original's names, parameters and defaults. `enable` can switch the unit on in
place, and `shadow` writes `shadow/<name>.shadow.ts`.

## What `bridge` makes of a function

Types come from TypeScript annotations, JSDoc or a sibling `.d.ts`; `port/port.go` has them after
`bridge`. What `bridge` printed for a scratch module of this kind:

- `string` is `string`, `number` is `float64`, `boolean` is `bool`, `number[]` is `[]float64`, and
  `...rest: number[]` is `*[]float64`.
- `x?: string`, `string | undefined` and `string | null` are `*string`, and so is a parameter with a
  default (`d = 5` is `*float64`, nil when the caller left it out).
- `Map<string, number>`, `Record<string, number>`, a tuple, an interface, an object shape, `any` and
  `bigint` parameters are `goany.Value`; so are the result of an object shape and the result of an
  arrow function exported with `const`.
- A function that prints takes `stdout *strings.Builder` last. An `async` function is bridged; its
  wrapper returns a promise.
- Kept in JavaScript, each with its reason: a function that takes or returns a function, a
  generic function (`<T>`), a function that checks `instanceof`, a generator, a function that reads
  `process.env`, and one that takes or returns a RegExp.

Classes and methods cross the bridge as [SKILL.md](../SKILL.md#classes-and-methods) says.

## Constructs

- **Errors.** `throw new TypeError("message")` becomes `errors.New("TypeError: message")`. The
  built-in classes (`TypeError`, `RangeError`, `SyntaxError`, `ReferenceError`, `URIError`,
  `EvalError`, `Error`) are thrown as themselves. Any other class name, as in `MyError: custom`,
  throws a plain `Error` whose `name` is that class, and text with no class is a plain `Error`.
  `diff` compares the class, and the message too after `record --messages`; match the message yourself
  where callers read it.
- **`undefined` and `null`.** Both become nil in a `*T`. If the original tells them apart, write
  that in `go-anything rules` and ask the user how to handle it. Inside a `goany.Value`, `undefined`
  is the marker `{"$undefined": true}`: `goany.Undefined()` makes it and `IsUndefined()` tests it.
- **Numbers.** `number` is a double, so it is `float64` and the arithmetic stays the same: `5 / 0` is
  `Infinity` and never panics, `0 / 0` and `5 % 0` are `NaN`, and `%` on numbers truncates like Go's
  `math.Mod` (`-7.5 % 2` is `-1.5`). Above 2^53 integers stop being exact: `2**53 + 1 === 2**53`. NaN,
  the infinities and negative zero cross as `{"$num": "NaN"}` markers. A `BigInt` crosses as a
  `{"$bigint": "digits"}` marker inside a `goany.Value`.
- **Bitwise operators** convert to 32 bits first: `(2**32 + 5) | 0` is 5, `2**31 | 0` is
  -2147483648, `1e10 | 0` is 1410065408, `NaN | 0` is 0, `-1 >>> 0` is 4294967295 and `5.7 | 0` is 5.
  Go's `int32(f)` is not that: for 1e10 it gave 2147483647 on arm64. These match `x | 0` and `x >>> 0` on
  20,042 values (random bit patterns, huge, negative, infinite and NaN):

  ```go
  func toInt32(f float64) int32 {
      if math.IsNaN(f) || math.IsInf(f, 0) {
          return 0
      }
      m := math.Mod(math.Trunc(f), 4294967296)
      return int32(uint32(int64(m)))
  }

  func toUint32(f float64) uint32 {
      if math.IsNaN(f) || math.IsInf(f, 0) {
          return 0
      }
      m := math.Mod(math.Trunc(f), 4294967296)
      return uint32(int64(m))
  }
  ```

- **Strings** are UTF-16 code units. Every length, index and slice counts code units: `"\u{1F600}".length`
  is 2, `"café".length` is 4, `"e\u0301".length` is 2 and `"\u{1F600}".slice(0, 1)` is a lone
  surrogate. Go's `len` is bytes: 4, 5 and 3 for the first three strings. Work on `[]uint16` from
  `unicode/utf16`: `utf16.Encode([]rune(s))` gives 2 units for the emoji, and
  `string(utf16.Decode(units))` turns a lone surrogate into U+FFFD, so a slice that can cut a pair
  must go back through `goany.Value`'s `{"$utf16": [units]}` marker, not a `string`.
- **Objects, `Map` and `Set`** keep insertion order, with one exception for objects: keys that are
  array indexes come first, in numeric order. `Object.keys({b: 1, 2: 1, a: 1, 1: 1})` is
  `['1', '2', 'b', 'a']`, and `Object.keys({b: 1, "-1": 1, "01": 1, 4294967295: 1, 4294967294: 1, a: 1})`
  is `['4294967294', 'b', '-1', '01', '4294967295', 'a']` (an index stops at 4294967294). `goany.Map[V]`
  keeps pure insertion order, so sort the index-like keys yourself.
- **Classes.** Hierarchies become composition and interfaces; `instanceof` checks become type
  switches or stay in JavaScript.

## Traps

Every Go function below was run against the JavaScript it stands for, on the inputs named.

- **Printing numbers.** `${n}` and `String(n)` give `1e+21` for 10^21, `1e-7` for 10^-7, `100` for `100.0`
  and `0` for `-0`; `String(1e20)` is `100000000000000000000`. Go's `fmt` and `strconv.FormatFloat(x, 'g', -1, 64)`
  do not print like this, and `fmt.Println` gives `-0` for negative zero. This matches `String(x)` on
  20,030 numbers:

  ```go
  func jsNumber(f float64) string {
      switch {
      case math.IsNaN(f):
          return "NaN"
      case math.IsInf(f, 1):
          return "Infinity"
      case math.IsInf(f, -1):
          return "-Infinity"
      case f == 0:
          return "0"
      }
      sci := strconv.FormatFloat(f, 'e', -1, 64) // shortest digits: d.ddde+XX
      at := strings.IndexByte(sci, 'e')
      exp, _ := strconv.Atoi(sci[at+1:])
      if exp >= -6 && exp < 21 {
          return strconv.FormatFloat(f, 'f', -1, 64)
      }
      sign := "+"
      if exp < 0 {
          sign, exp = "-", -exp
      }
      return sci[:at] + "e" + sign + strconv.Itoa(exp)
  }
  ```

  (The ignored `Atoi` error cannot happen, since `FormatFloat` wrote the exponent: mark it
  `// INFALLIBLE: FormatFloat wrote this exponent`.)

- **`Math.round`** rounds halves toward plus infinity: `Math.round(-2.5)` is -2, `Math.round(2.5)` is 3
  and `Math.round(-0.4)` is `-0`. Go's `math.Round` rounds halves away from zero, so `math.Round(-2.5)`
  is -3. `math.Floor(x + 0.5)` is not the answer either, because the addition can round up. This
  matches `Math.round`, negative zero included, on 20,030 numbers:

  ```go
  func jsRound(x float64) float64 {
      if math.IsNaN(x) || math.IsInf(x, 0) {
          return x
      }
      r := math.Floor(x)
      if x-r >= 0.5 {
          r++
      }
      if r == 0 && (x < 0 || math.Signbit(x)) {
          return math.Copysign(0, -1)
      }
      return r
  }
  ```

- **`toFixed`** rounds the exact value of the double, and an exact tie goes away from zero:
  `(2.5).toFixed(0)` is `"3"`, `(0.125).toFixed(2)` is `"0.13"`, `(1.005).toFixed(2)` is `"1.00"` and
  `(-1.5).toFixed(0)` is `"-2"`. `strconv.FormatFloat(2.5, 'f', 0, 64)` and `%.0f` round a tie to even
  and give `"2"` (and `"0.12"` for 0.125). From 1e21 on, `toFixed` returns `String(x)`. This matches
  `toFixed(0..8)` on 12,200 value and digit pairs, with ties and negative numbers among them:

  ```go
  func jsToFixed(x float64, digits int) string {
      if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) >= 1e21 {
          return jsNumber(x)
      }
      neg := x < 0
      if neg {
          x = -x
      }
      exact := new(big.Rat).SetFloat64(x)
      scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
      exact.Mul(exact, new(big.Rat).SetInt(scale))
      exact.Add(exact, big.NewRat(1, 2))
      n := new(big.Int).Div(exact.Num(), exact.Denom()) // floor: both are positive
      s := n.String()
      if digits > 0 {
          for len(s) <= digits {
              s = "0" + s
          }
          s = s[:len(s)-digits] + "." + s[len(s)-digits:]
      }
      if neg {
          s = "-" + s
      }
      return s
  }
  ```

  Note `(-0.0001).toFixed(2)` is `"-0.00"`, which this gives, and `(-0).toFixed(1)` is `"0.0"`, which it
  also gives because `-0 < 0` is false.

- **Parsing numbers.** `parseInt("12px")` is 12, `parseInt("0x1f")` is 31, `parseInt("1e3")` is 1,
  `parseInt("1_000")` is 1, `parseInt("")` and `parseInt("\u0663")` are `NaN`, and `parseFloat("1e3x")` is
  1000. `Number("12px")` and `Number("1_000")` are `NaN`, `Number("")` is 0 and `Number(" 12 ")` is 12.
  Go's `strconv.Atoi` fails on every one of those inputs, so port the prefix rule you need. Python's
  `int("1_000")` is 1000, so do not reuse a number parser across the two languages.

- **`sort`** with no comparator compares strings as UTF-16 code units: `[10, 9, 1].sort()` is
  `[1, 10, 9]`, and `undefined` goes last. Because UTF-16 order is not code point order, `["\uff5e", "\u{1F600}"].sort()`
  puts the emoji first, where `sort.Strings` (UTF-8 bytes) puts `\uff5e` first, as Python's `sorted` does. Compare
  `utf16.Encode` units where it matters. `Array.prototype.sort` is stable; `sort.Slice` is not (on 100
  items with two key values it reordered equal keys): use `sort.SliceStable`. A comparator that can
  return `NaN` needs the same handling as in the original.

- **`Math.max` and `Math.min`** give `NaN` when any argument is `NaN`, wherever it is, and
  `Math.max(-0, 0)` is `0` while `Math.min(0, -0)` is `-0`. Go's built-in `max` and `min` and
  `math.Max` and `math.Min` agree on all of that. Python's `max` does not (see the Python file).

- **Fused multiply-add.** The Go compiler may turn `x*y + z` into one fused operation. On arm64 with
  `x = 1 + 2^-30` and `z = -(1 + 2^-29)`, `x*x + z` is `8.67e-19` in Go and `0` in JavaScript;
  `float64(x*x) + z` gives `0`. Wrap the product in `float64(...)`.

- **Whitespace.** JavaScript's `\s`, `trim()` and `split(/\s+/)` use 25 code points: `\t \n \v \f \r`, space,
  U+00A0, U+1680, U+2000 to U+200A, U+2028, U+2029, U+202F, U+205F, U+3000 and U+FEFF. Go's regexp `\s`
  is ASCII only and lacks 20 of them, `\v` included. `unicode.IsSpace` differs at two: it has U+0085, which
  JavaScript does not, and lacks U+FEFF. Both of these equal JavaScript's whitespace on every code point:

  ```go
  func jsSpace(r rune) bool { return r != 0x85 && unicode.IsSpace(r) || r == 0xFEFF }

  const jsS = `[\t\n\v\f\r \x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}]`
  ```

  `strings.TrimFunc(s, jsSpace)` is `s.trim()`; `strings.TrimSpace` is not (it keeps U+FEFF and trims U+0085).

- **Regular expressions.** `\w`, `\d` and `\b` are ASCII in JavaScript, with or without `u`, and in Go, so
  `/\w/.test("\u00e9")` is false in both and a pattern that only uses them ports as written. `\s` differs
  (above). `/k/i` without the `u` flag does not match the Kelvin sign (U+212A), and `/s/i` does not
  match the long s (U+017F); with `u` they do, and so does `/\w/iu` (`/\w/i` does not). Go's `(?i)k`,
  `(?i)s` and `(?i)\w` match both. Write the
  case-insensitive class out by hand (`[kK]`) where the original has `/i` without `u`. Lookahead
  and lookbehind, backreferences and the `y` flag have no RE2 counterpart: ask the user before you pick a
  replacement library, and check the semantics with recorded cases.

- **Lone surrogates.** A JavaScript string can hold one (`"\ud800".length` is 1, and
  `encodeURIComponent("\ud800")` throws `URIError`). A Go `string` parameter refuses it: the wrapper
  throws `TypeError: argument 'x': the string holds a lone surrogate, which a Go string cannot hold`.
  Take a `goany.Value` where the original must accept it: the string arrives as `{"$utf16": [units]}`.

- **Case.** `"İ".toLowerCase()` has 2 UTF-16 units (`i` and U+0307), `"ΣΑΣ".toLowerCase()` is
  `σας` (final sigma) and `"ß".toUpperCase()` is `SS`. `strings.ToLower` gives one `i` and
  `σασ`, and `strings.ToUpper("ß")` leaves the letter alone. `cases.Lower(language.Und)` and
  `cases.Upper(language.Und)` from `golang.org/x/text/cases` gave the same three answers as JavaScript.
  `toLocaleLowerCase("tr")` maps `I` to `ı`: locale-dependent.

- **JSON.** `JSON.stringify` drops `undefined` members, writes `NaN` and `-0` as `null` and `0`, turns
  `undefined` and functions in an array into `null`, writes a `Date` as an ISO string, escapes lone
  surrogates, and does not escape `<`, `>` or `&`. It keeps insertion order (index-like keys first). Go's `json.Marshal` fails on
  NaN (`json: unsupported value: NaN`), escapes `<`, `>` and `&` as `\u003c`, `\u003e` and `\u0026`, sorts map
  keys and decodes numbers into `float64`. Write JSON text by hand where the original's bytes matter.

- **`Intl`, `localeCompare`, `normalize`, `toLocale*`.** They run on the engine's ICU data and the machine's
  locale: `(1234567.891).toLocaleString("en-US")` is `1,234,567.891`, with `"de-DE"` it is
  `1.234.567,891`, and `"a".localeCompare("B")` is -1 where `"a" < "B"` is false. `"\u00e4".localeCompare("z", "sv")`
  is 1 and with `"de"` it is -1. The standard library has no counterpart, and `golang.org/x/text` has its own tables
  (see `docs/risks.md` in the repository). Keep these out of the port unless the user says otherwise,
  and record accented, CJK and Thai inputs if they stay in.

- **Dates.** A date-time without a zone is read in the machine's time zone:
  `new Date("2024-01-01T00:00:00").getTime()` gave 1704067200000 with `TZ=UTC`, 1704034800000 with
  `TZ=Asia/Tokyo` and 1704085200000 with `TZ=America/New_York`, and
  `new Date(2024, 0, 1).getTimezoneOffset()` gave 0, -540 and 300. A date-only ISO string is UTC.
  `Date.parse("2024-1-1")` and `Date.parse("Jan 1 2024")` are legacy formats that gave the same
  local-time value as the zoneless ISO string. Port only the formats the data holds, and record with
  a date generator.

- **`URL`, `atob`, `btoa`, `TextDecoder`.** `new URL("HTTP://EXAMPLE.com:80/a b?x=1#f").href` is
  `http://example.com/a%20b?x=1#f`; Go's `url.Parse` of it keeps the host's case and the default port
  (`http://EXAMPLE.com:80/a%20b?x=1#f`). `btoa("\u00e9")` is `6Q==` (Latin-1) and `btoa` of an emoji throws
  `InvalidCharacterError`. `TextDecoder` drops a leading BOM and replaces invalid UTF-8 with U+FFFD.

- **Time and randomness.** `Date.now()`, `new Date()` and `Math.random` change on each run. `record` has
  no `--pin-clock` yet: keep them out of the unit, and ask the user.

## Recording

- Give `record` real inputs with `--inputs`: `record` generates inputs from the types, which covers
  strings and numbers but not a format (on `demo/ts-textkit` it recorded two successful calls of
  `parseDuration` on its own). Recording from the original's own tests with `--from-tests` is not built
  yet.
- Use `--messages` when callers print the error text.
- TypeScript that Node cannot run directly (extensionless imports, path aliases) needs an extra
  argument for node: `record`, `diff` and `bench` take `--node-arg` (for example
  `--node-arg=--import=tsx`). `gate` and `fuzz` do not list it, and `docs/STATUS.md` names the
  missing `--node-arg` of `gate`.

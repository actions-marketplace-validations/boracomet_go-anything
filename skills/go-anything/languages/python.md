# Python ports

The port is a C shared library. The wrapper the original's callers load is `python/<name>/__init__.py`
in the port module: it loads the library through `ctypes` and keeps the original's names,
parameters, defaults and exception classes. `enable` can switch the unit on in place, and `shadow`
writes `shadow/<name>_shadow.py`.

## What `bridge` makes of a function

A type comes from the hint. A parameter without one takes its default's type; without a default it
is guessed from the body, and otherwise it is a `goany.Value`, any JSON value. Read the stubs'
types before you write anything: `bridge --exports` hands the exports over by hand when a guess is
wrong. What `bridge` printed for a scratch module of this kind:

- `int` is `int64`, `float` is `float64`, `str` is `string`, `bool` is `bool`, `list[str]` is
  `[]string`, `Optional[str] = None` is `*string`, `list[int] | None` is `*[]int64`.
- `Dict[str, int]`, a union such as `int | str` and a parameter with no hint and no default are
  `goany.Value`. A default of `3`, `"s"`, `1.5` or `False` gives `int64`, `string`, `float64` or
  `bool`; `w=None` without a hint gives `goany.Value`.
- An unhinted parameter the body divides (`x / 2`), compares (`x > 3`) or passes to `math.sqrt` was
  guessed `float64`; `x * 2` was not. A `float64` cannot tell `1234567` from `1234567.0`, and Python
  prints the two differently: take `goany.Value` and read the type yourself where that matters.
- A parameter the body changes in place (`xs: list` with `xs.append(1)`) is a pointer
  (`*[]goany.Value`), and a function that prints takes `stdout *strings.Builder` last.
- Kept in Python, each with its reason: `*args`, `**kwargs`, generators, a parameter the function
  calls, a function that reads `os.environ`, a function whose return hint names a class of its own
  file, and a class with such a method, a public attribute or a keyword-only parameter.
- A function or method that returns an instance no hint tells about (no hint, a class from another
  file, a `namedtuple(...)`, a `Decimal`) is bridged, and callers would get a `dict` or a plain
  tuple. `record` names it, and `gate` refuses it, as `enable` does a function. No port can pass:
  bridge again with `--force --keep <function or class>`, or port the part that computes the value.

Classes and methods cross the bridge as [SKILL.md](../SKILL.md#classes-and-methods) says.

## Constructs

- **Errors.** `raise ValueError("message")` becomes `errors.New("ValueError: message")`. A built-in
  exception goes by its name. The original's own class goes by its dotted path, as
  `mypkg.errors.ParseError: message`, which the wrapper imports. Text without a class the wrapper can
  find (`boom`, or `mypkg.nowhere.Custom: ...`) is raised as a `ValueError` holding the whole text.
  `diff` compares the exception class, and the message too after `record --messages`: then the text
  must match, and Go's own error text (`strconv.Atoi: parsing "12a": invalid syntax`) is not
  Python's (`invalid literal for int() with base 10: '12a'`), so write the message yourself. An
  argument the wrapper cannot decode answers `TypeError`, which agrees with any recorded error.
  A Go `panic` is raised as `GoPanic` and never agrees with a recorded error.
- **None.** `Optional[T]` and `T | None` become `*T`, which is nil for an omitted argument and for an
  explicit `None`. If the original tells them apart, write that in `go-anything rules` and ask the
  user how to handle it before you port it.
- **Integers.** An `int` is `int64` and wraps silently where Python's grows. An int beyond 2^53
  crosses as an `{"$int": "digits"}` marker; a `goany.Value` carries it as its literal text
  (`Value.Literal()`, read it with `new(big.Int).SetString(lit, 10)`). An `int64` parameter takes it
  when it fits, and the wrapper answers `TypeError: argument 'a': integer ... does not fit int64`
  when it does not. `record` tries 2^63, -2^63-1 and 2^64 in every `int` parameter, so `diff` fails
  until you choose: write `*big.Int` for the parameter (and the result, where it can grow) in
  `port.go` and run `refresh`, or, when the user decides `int64` is enough for the real inputs, add
  one line per function to `known-diffs.jsonl`:
  `{"fn": "add", "when": "int-beyond-int64", "reason": "..."}`, with no `args` or `actual`. It
  accepts a refused integer and a result beyond `int64`, never a wrong answer. `gate` then needs
  `--accept-known-diffs N`: the entries added, or the cases they accept when those are more than a
  tenth of the recording, as they can be in a small one.
- **Enum members.** A result that is an `IntEnum` or `StrEnum` member is recorded as the member, not
  as its value: a port that returns `2` for `Level.HIGH` fails `diff`. Leave that function in Python.
- **bool is an int.** `True + 1` is `2` and `isinstance(True, int)` is true. Dict keys `1`, `1.0` and
  `True` are one key.
- **Strings.** `len`, indexes and slices count code points: `len("café")` is 4 and
  `len("\U0001F600")` is 1, where Go's `len` is 5 and 4. Use `[]rune` or `unicode/utf8`.
- **Collections.** A `dict` keeps insertion order: assigning to an existing key keeps its place,
  deleting a key and adding it again moves it to the end. `goany.Map[V]` does the same (checked);
  a Go `map` does not. Tuples, sets, bytes and dicts with non-string keys cross as `$tuple`, `$set`,
  `$bytes` and `$dict` markers (see `docs/wire.md` in the repository). Set iteration order comes from
  Python's string hashing and changes from run to run: sort before output.
- **Classes.** Hierarchies become composition and interfaces; `isinstance` checks become type
  switches. Go has embedding and interfaces, not inheritance.

## Traps

Every Go function below was run against the Python it stands for, on the inputs named.

- **Floor division and modulo.** Python's `//` rounds toward minus infinity and `%` takes the sign of
  the divisor. Go's `/` truncates toward zero and `%` takes the sign of the dividend.

  ```text
  Python: -7 // 2 is -4,  -7 % 2 is 1,   7 % -2 is -1
  Go:     -7 / 2 is -3,   -7 % 2 is -1,  7 % -2 is 1
  ```

  These match Python on 2,161 pairs of integers, the extremes of `int64` included, and on 5,255 pairs
  of floats, `-0.0`, infinities and subnormals included (`math.Mod` alone gives `-1.5` for
  `-7.5 % 2`, where Python gives `0.5`):

  ```go
  func floorDiv(a, b int64) int64 {
      q := a / b
      if a%b != 0 && (a < 0) != (b < 0) {
          q--
      }
      return q
  }

  func floorMod(a, b int64) int64 {
      r := a % b
      if r != 0 && (r < 0) != (b < 0) {
          r += b
      }
      return r
  }

  func floatMod(a, b float64) float64 {
      r := math.Mod(a, b)
      if r == 0 {
          return math.Copysign(0, b)
      }
      if (r < 0) != (b < 0) {
          r += b
      }
      return r
  }
  ```

  `math.MinInt64 / -1` wraps to `-9223372036854775808` in Go, where Python gives `9223372036854775808`.

- **Division by zero.** Python raises `ZeroDivisionError` for `1/0`, `1.0/0`, `5 % 0` and `5 // 0`.
  Go panics on an integer division by zero (`runtime error: integer divide by zero`) and gives
  `+Inf`, `-Inf` or `NaN` for floats. Test the divisor first and return the error
  `ZeroDivisionError: division by zero`. `/` on two ints is a float in Python (`6/2` is `3.0`), and
  `//` on floats is a float (`7.5 // 2` is `3.0`).

- **Rounding.** Python's `round` rounds halves to even: `round(2.5)` is 2, `round(0.5)` is 0,
  `round(3.5)` is 4 and `round(-2.5)` is -2. Go's `math.Round` goes away from zero (3, 1, 4, -3);
  `math.RoundToEven` does what Python does (2, 0, -2). `round(x, n)` rounds the exact binary value,
  so `round(2.675, 2)` is 2.67 and `round(0.125, 2)` is 0.12: `strconv.FormatFloat(x, 'f', n, 64)` read
  back with `strconv.ParseFloat` gave Python's `round(x, n)` on 9,585 values, and `FormatFloat`
  alone gave the text of `f"{x:.{n}f}"` on the same values.

- **NaN in `max` and `min`.** Python's `max(nan, 1, 2)` is `nan` and `max(1, nan, 2)` is `2`; `min(nan, 1, 2)`
  is `nan` and `min(1, nan, 2)` is `1`. The first value wins unless a later one compares greater, and
  a comparison with NaN is false. Go's built-in `max` and `min` and `math.Max` give NaN wherever the
  NaN is. Write the loop by hand.

- **Printing floats.** `repr` and `str` of a float give the shortest digits that read back the same:
  `100.0`, `1000000.0`, `1e+16`, `1e-05`, `0.30000000000000004`, `-0.0`, `inf`. Go's `fmt.Println`
  gives `100` for the first, `1e+06` for the second and `-0` for negative zero. This matches Python's `repr` on 20,030
  floats (random bit patterns, round values, powers of ten, `-0.0`):

  ```go
  func pyRepr(f float64) string {
      switch {
      case math.IsNaN(f):
          return "nan"
      case math.IsInf(f, 1):
          return "inf"
      case math.IsInf(f, -1):
          return "-inf"
      }
      sci := strconv.FormatFloat(f, 'e', -1, 64)
      exp, _ := strconv.Atoi(sci[strings.IndexByte(sci, 'e')+1:])
      if exp < -4 || exp >= 16 {
          return sci
      }
      s := strconv.FormatFloat(f, 'f', -1, 64)
      if !strings.Contains(s, ".") {
          s += ".0"
      }
      return s
  }
  ```

  (`exp` cannot fail to parse: `FormatFloat` wrote it, which is the reason for ignoring the error;
  mark the line `// INFALLIBLE: FormatFloat wrote this exponent` in a port.)

- **Fused multiply-add.** The Go compiler may turn `x*y + z` into one fused operation. On arm64 with
  `x = 1 + 2^-30` and `z = -(1 + 2^-29)`, `x*x + z` is `8.67e-19` in Go and `0.0` in Python and in
  JavaScript; `float64(x*x) + z` gives `0`. Wrap the product in `float64(...)` where the original
  rounds it first.

- **Regular expressions.** Python 3 patterns are Unicode by default: `\d` matches `٣٤`, `\w` matches
  `café`, `\s` matches U+00A0, and `\b` sees `é` as a word character. Go's `\d`, `\w`, `\s` and `\b`
  are ASCII (`\d+` finds nothing in `٣٤`, `\w+` finds `caf` in `café`). Name the Unicode classes,
  `\p{Nd}` and `[\p{L}\p{Nd}_]`, and add U+00A0 and the other spaces to `\s` by hand. Go's `regexp`
  has no lookaround and no backreferences; ask the user before you pick a replacement library.

- **Whitespace.** `str.split()`, `strip()` and `isspace()` use 29 code points: Go's `unicode.IsSpace`
  plus U+001C to U+001F, so `strings.Fields` does not split `"a\x1cb"`, where Python gives `['a', 'b']`.
  This equals `str.split()` and `str.strip()` on 5,000 strings built from the odd spaces, U+200B and
  U+FEFF (neither is whitespace in either language):

  ```go
  func pySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

  // strings.FieldsFunc(s, pySpace) is s.split(); strings.TrimFunc(s, pySpace) is s.strip().
  ```

  `splitlines()` breaks at more than `\n`: `\r\n`, `\v`, `\f`, U+001C to U+001E, U+0085, U+2028 and
  U+2029 as well. `bufio.Scanner` does not.

- **Letters and digits.** `str.isalpha` and the like follow Unicode categories, not ASCII ranges.
  `str.isdigit` is true for `"²"` (superscript two) and false for `"½"`; Go's `unicode.IsDigit` is
  false for the first, and `unicode.IsNumber` is true for both. `str.isdecimal` is the category `Nd`,
  which is `unicode.IsDigit`: they agreed on every code point but ten digits (U+11DE0 to U+11DE9) that
  Go 1.27's tables have and Python 3.14's do not. Match each method by its own rule, and compare with recorded cases. The
  Unicode version of Go's tables is the toolchain's and may not be Python's: a recorded case can differ
  only because of it (`docs/STATUS.md` has one).

- **Case.** `"ß".upper()` is `SS`, `"ΣΑΣ".lower()` is `σας` (final sigma) and `"İ".lower()` has two code
  points. `strings.ToUpper("ß")` leaves the letter alone, `strings.ToLower` gives `σασ` and one `i`.
  `cases.Upper(language.Und)` and `cases.Lower(language.Und)` from `golang.org/x/text/cases` gave
  Python's answer on those three. `casefold` is a third mapping (`"ß".casefold()` is `ss`).

- **Parsing numbers.** `int(" 12 ")` is 12, `int("1_000")` is 1000, `int("٣")` is 3 and `int("12a")` raises
  `ValueError`. `strconv.Atoi` fails on the first three. `int(2.7)` truncates like Go's conversion,
  but `int(float("nan"))` raises `ValueError` and `int(float("inf"))` raises `OverflowError`.

- **Lone surrogates.** A `str` can hold one, and `"\ud800".encode()` raises `UnicodeEncodeError`. A Go
  `string` parameter refuses it: the wrapper answers `TypeError: argument 'c': the string holds a
  lone surrogate, which a Go string cannot hold`, and `diff` shows the case as a mismatch where the
  original returned. To carry such strings, take a `goany.Value`: the string arrives as
  `{"$utf16": [code units]}`.

- **Sorting.** `sorted` is stable and compares code points. `sort.Strings` compares UTF-8 bytes, which
  gave the same order on `["a", "B", "z", "é", "～", "\U0001F600"]` (`B a z é ～ 😀`).
  `sort.Slice` is not stable: on 100 items with two key values it reordered equal keys. Use
  `sort.SliceStable` or `slices.SortStableFunc`.

- **JSON.** Python's `json.dumps` writes `NaN` bare, escapes non-ASCII (`"\u00e9"`) unless
  `ensure_ascii=False`, and writes `1.0` as `1.0`. Go's `json.Marshal` fails on NaN (`json: unsupported
  value: NaN`), writes `é` as is, escapes `<`, `>` and `&` as `\u003c`, `\u003e` and `\u0026`, writes
  `1.0` as `1`, and sorts map keys. If the port builds JSON text, write it by hand to the original's rules.

- **numpy, numba, Cython, JAX.** `analyze` rates `np.ndarray` parameters and returns a high risk,
  and compiled code is listed under "Already compiled". Keep such a function in Python, or port it
  with a caller that takes plain lists.

- **Time and randomness.** `time.time`, `datetime.now` and `random` give a different value on each
  run, so `record` cannot compare them. `record` has no `--pin-clock` yet: keep those functions out of
  the unit and ask the user.

## Recording

- Give `record` real inputs with `--inputs`; recording from the original's own tests with
  `--from-tests` is not built yet. For an untyped parameter, put the same number in twice, as an
  int and as a float (`1` and `1.0`): a `float64` cannot tell them apart.
- Use `--messages` when callers print the error text.

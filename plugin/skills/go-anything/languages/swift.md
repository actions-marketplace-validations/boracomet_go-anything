# Swift ports

A unit is a Swift file's top-level functions (not methods, not functions in an `extension`). The
bridge is a JSON entry point over the C ABI: a generated `swift/<Name>.swift` (`textkit-go` gives
`swift/TextkitGo.swift`) redeclares each function with its original labels, defaults and `throws`,
and reaches Go through the C module in `swift/<Name>Native/` (`module.modulemap` and a header).
There is no `shadow`, `--batch`, `bench` or `profile` yet: once `diff` passes, compile the wrapper
into the target in place of the original file, with `-I swift`, `-L build` and `-Xlinker -rpath
-Xlinker build`. Closures, `inout`, variadics, generics, `async`, `rethrows`, tuples, `Set`,
`Character`, Foundation types (`Date`, `Data`, `URL`) and the project's own structs, classes and
enums stay in Swift. Needs `swiftc` (Xcode or a Swift 5.9+ toolchain). Swift is tested on one
fixture and one small library, not on a library in production.

## Constructs

- **Errors**: Swift throws values, and `record` keeps `String(describing: error)` as the message
  and the error's type name as its class: `ScoreError.outOfRange(150)` is recorded as `outOfRange(150)`
  of type `ScoreError`. Return the same text: `fmt.Errorf("ScoreError: outOfRange(%d)", n)`. `diff`
  compares the type and the text, always. The wrapper throws `<Name>Error` with `typeName` and
  `message`, so code that catches `ScoreError` itself must catch that instead.
- **Traps**: Swift stops the program on `Int` overflow, `!` on `nil`, an index out of range,
  `Int(x)` of a `Double` out of range and division by zero; `record` keeps such a case as a trap
  (`"error_type": "trap"`). Go wraps where Swift traps: write the overflow check out and `panic`
  with `// INFALLIBLE: Swift traps here too` above it (gate's `panics` check refuses a panic
  without it). A Go panic reaches Swift as a trap (the wrapper calls `fatalError`), and `diff`
  compares a trap with a trap. `&+`, `&-` and `&*` wrap in Swift as they do in Go.
- **Numbers**: `Int`, `Int32` and the other signed and narrow widths are `int64` in the port; an
  input that does not fit the declared width is not recorded. `UInt` and `UInt64` cross as JSON
  numbers too, and `int64` keeps their bits, not their sign. `Float` is `float64` in the port
  while Swift computes in single precision: compute in `float32` and widen.
- **Optionals and collections**: `T?` is `*T`, `[T]` is `[]T`, and `[String: T]` is
  `*goany.Map[T]`. A `Dictionary` iterates in a different order on every run unless
  `SWIFT_DETERMINISTIC_HASHING=1` (the drivers set it); results are recorded with their keys
  sorted, so a port may build them in any order, but code that returns the order of iteration
  (`Array(d.keys)`) answers differently from one toolchain to the next.

## Traps

- **Graphemes**: `String.count`, indices, `prefix`, `reversed` and `first` work on grapheme
  clusters (`"👍🏽".count` and `"e\u{301}".count` are 1). Go's `range` and `len([]rune(s))` count
  code points: segment with a grapheme library (`github.com/rivo/uniseg`), or write the rules
  out. `==` compares canonical equivalence (`"é" == "e\u{301}"` is true): compare normalized
  forms (`golang.org/x/text/unicode/norm`).
- **Casing**: `lowercased()` maps each character on its own, with no final-sigma rule (`"ΣΑΣ"`
  becomes `"σασ"`), where `strings.ToLower` writes `ς` at the end of a word: map each rune with
  `unicode.ToLower` (and `İ` to `i̇`).
- **Double to text**: `"\(x)"` and `String(x)` print the shortest digits that read back the same,
  with `.0` on whole numbers (`1.0`), an exponent from 1e16 up and below 1e-4 (`1e+16`, `1e-05`),
  and `inf`, `-inf`, `nan`. `strconv.FormatFloat(x, 'g', -1, 64)` prints `1`, `1e+16` and
  `1e-05`: write the rules out, and record whole, tiny and huge values.
- **Splitting**: `split(separator: " ")` compares whole characters, so a space followed by a
  combining mark is not a separator, and empty pieces are dropped.
- **Clock and random** (`Date()`, `.random(in:)`, `UUID()`): `--pin-clock` does not cover Swift;
  pass the time and the seed in as parameters.

# Kotlin ports

The port is a C shared library, which the JVM loads with the Foreign Function & Memory API
(`java.lang.foreign`, Java 22 or newer). A unit is a file or a folder of a Gradle (or Maven)
module; `record` and `diff` need `kotlinc` and `java` on `PATH`. The wrapper is Kotlin, in the
port module's `kotlin/` folder:

- `kotlin/<path of the original file>`: the original file, unchanged except that each ported
  function's body calls the Go library. Its package, `@file:JvmName`, signatures and defaults are
  the original's, so callers compiled against the original run unchanged on it. Compile it in
  place of the original file.
- `kotlin/goanything/<lib>/GoAnything.kt`: the runtime those bodies call (a JSON codec, the type
  conversions, the library loader). Compile it with the wrapper.

Run with `--enable-native-access=ALL-UNNAMED -Dgo-anything.lib.<lib>=<module>/build/lib<lib>.dylib`
(or put `build/` on `java.library.path`). There is no `enable` for Kotlin: `shadow` writes
`shadow/<name>.shadow.kt`, the original file with each ported function running both sides and
returning the original's answer, which you compile in place of the original file. `--batch` is
refused: the wrapper has no batch class yet.

## What `bridge` makes of a function

Top-level functions cross, and `@JvmStatic` functions of an `object`, a `companion object` or a
nested object. Private, protected and internal functions are not exported.

- `String` is `string`; `Int`, `Long`, `Short`, `Byte` are `int64`; `Double`, `Float` are
  `float64`; `Boolean` is `bool`; `List<T>` (and `MutableList`, `Collection`, `Iterable`,
  `Array<T>`, `IntArray`, `LongArray`, `DoubleArray`, `BooleanArray`) is a slice; `Map<String, V>`
  is a `*goany.Map[V]`; `T?` is a pointer.
- Extension functions, `suspend`, `inline`, `@JvmName`, generics, `vararg`, an expression body
  with no return type, an overloaded name, `Char`, `Any`, `Set`, `Pair`, lambdas, `Sequence`,
  `ByteArray`, `ShortArray`, `FloatArray`, a class type, a top-level or `object` `var` the body
  reads, and `System.getenv` keep the function in Kotlin, each with its reason.
- A collection parameter the body changes in place (`xs.sort()`, `m[k] = v`) is a pointer, and a
  function that prints (`println`, `print`, `System.out`) takes `stdout *strings.Builder` last.

## Constructs

- **Errors**: `require` throws `IllegalArgumentException`, `check` and `error` throw
  `IllegalStateException`, `!!` `NullPointerException`, `/` by zero `ArithmeticException` with
  the message `/ by zero`: return `errors.New("ArithmeticException: / by zero")`. The wrapper
  throws the class the text names (the original's packages are searched first, then `java.lang`,
  `java.util`, `kotlin`); recordings keep the simple class name in `error_type`.
- **Numbers**: `Int` wraps at 32 bits (`Int.MAX_VALUE + 1` is `Int.MIN_VALUE`): compute in
  `int32` where the original can overflow. A value out of a parameter's range is refused by the
  driver before the call (`TypeError`), on both sides alike.
- **Strings** are UTF-16: `length`, `substring` and indexes count UTF-16 units, and
  `Char.isLetterOrDigit` is false for each half of a surrogate pair. Work on `utf16.Encode`.

## Traps

- **Case mapping**: `lowercase()` is Java's `toLowerCase(Locale.ROOT)`: `İ` becomes `i̇` (two
  characters) and a capital sigma at the end of a word becomes `ς`; Go's `strings.ToLower` does
  neither.
- **Whitespace**: `trim()` and `isWhitespace` include the Unicode spaces, NBSP too;
  `Regex("\\s")` is ASCII whitespace only.
- **Floating point**: the JVM rounds every `*` before the `+` that follows; on arm64 Go fuses
  `a + b*c` into one multiply-add, which can differ in the last bit. Write
  `a + float64(b*c)`: the explicit conversion forbids the fusion.
- **Collections**: `HashMap` and `HashSet` iterate in hash order; `mutableMapOf` and
  `LinkedHashMap` in insertion order (a `goany.Map` keeps it).

## Not here

Android (`build --profile android`, replay under ART) is not part of go-anything: there is no
Android SDK on the machines it is tested on.

## Proven on

The rust-anything Kotlin fixture (`testdata/fixtures/kotlin`): 986/986 recorded cases match and
`gate` passes, and wrong ports are refused (`internal/harness/kotlin_test.go`).

# Java ports

The port is a C shared library. The wrapper the original's callers load is `java/` in the port
module: one class per class of the unit with ported methods, with the original's package, name and
`public static` signatures (`throws` clauses included), each calling the Go library through the FFM
API (`java.lang.foreign`, final since Java 22: `doctor` checks `javac` 22 or newer). Compile
`java/` in place of the classes it ports (the original's other classes stay), and run with
`--enable-native-access=ALL-UNNAMED` and `-Dgo-anything.lib.<lib>=<module>/build/lib<lib>.dylib`
(or the environment variable `GO_ANYTHING_LIB_<LIB>`, or the library in `java.library.path`).
rust-anything loads its Rust library through JNI; a Go c-shared library exports plain C symbols,
which FFM calls with no C glue. There is no `enable` for Java (rust-anything has none either):
`shadow` writes `shadow/Shadow<Name>.java` (class `goanything.Shadow<Name>`), whose methods run the
original and the port and return the original's answer; compile it with the original classes and
`java/goanything/`. `--batch` is refused: the wrapper has no batch class yet.

## What `bridge` makes of a method

A unit is a package (a folder). Its `public static` methods of public top-level classes cross;
instance methods and the methods of other classes stay. `String` is `string`, `int`, `long`, `short`
and `byte` (boxed too) are `int64`, `double` and `float` are `float64`, `boolean` is `bool`, a
`List`, array or ordered set (`TreeSet`, `SortedSet`, `LinkedHashSet`) is a slice, a `Map` with
`String` keys is a `goany.Value` parameter (a `*goany.Map[T]` result), `Optional<T>` and
`OptionalInt` are `*T`. `char`, `Object`, an unordered `Set`, functional interfaces, streams,
generic and variadic methods stay in Java, and so does a method that reads app state: a singleton
(`getInstance()`), a `static` field that is not `final`, the clock, the default locale, the
environment or `System.err`. Two methods of one name in the package (overloads, or one name in two
classes) both stay: the bridge names a method by its name alone.

A method that changes an array or collection argument in place takes it by pointer in `port.go`;
one that writes to `System.out` takes `stdout *strings.Builder` last.

## Constructs

- **Errors**: return `errors.New("NumberFormatException: message")`. The wrapper throws that class:
  a simple name is looked up in the unit's own packages, then `java.lang`, `java.util`, `java.io`,
  `java.time` and `java.util.concurrent`; any other class takes its full name. A checked exception
  is thrown as it is (the wrapper's method declares it, as the original's does). `diff` compares the
  class's simple name, and the message after `record --messages`. A Go panic is a `goanything.GoPanic`
  (an `Error`), which never agrees with the original.
- **null**: a `null` argument where the port takes a value throws `NullPointerException` in the
  wrapper before Go runs; `Optional.empty()` is `nil`.
- **Arguments that do not fit**: `record` hands an `int` parameter values past 32 bits too; both
  sides answer `TypeError` for them (the driver converts before calling), so they agree.
- **Numbers**: Java's `int` is 32 bits and wraps (`Integer.MAX_VALUE + 1` is `-2147483648`), and a
  shift takes its count modulo 32 (64 for `long`): compute in `int32` and mask the count. `float`
  computes in single precision. Integer division by zero throws `ArithmeticException: / by zero`.
- **Strings**: Java indexes UTF-16 code units (`charAt`, `substring`, `length`): index through
  `utf16.Encode([]rune(s))`. A lone surrogate becomes U+FFFD on the way to Go.

## Traps

- **Case mapping**: `toLowerCase(Locale.ROOT)` maps `İ` to `i̇` (two characters) and a final `Σ`
  to `ς`; `toUpperCase` maps `ß` to `SS`. Go's `unicode.ToLower` and `ToUpper` do neither.
- **Digits**: `Character.digit` and `Integer.parseInt` take any Unicode decimal digit (`١٢` is 12)
  and fullwidth letters; `Character.isLetterOrDigit` works on one UTF-16 unit, so nothing beyond
  U+FFFF is a letter.
- **Whitespace**: `trim()` strips every unit up to U+0020; regex `\s` is `[ \t\n\x0B\f\r]`, and
  Go's `\s` has no `\x0B`.
- **UTF-8**: `new String(bytes, UTF_8)` replaces each malformed sequence (its longest valid prefix)
  with one U+FFFD; Go's `range` over bytes replaces each bad byte.
- **Collections**: `HashMap` and `HashSet` iterate in hash order: sort, or say so in
  `known-diffs.jsonl`.
- **Classpath**: when the unit imports classes from outside its source tree, set `CLASSPATH` to the
  jars and class folders the project builds against before `record`, `diff` and `bench`.

## Proven on

`demo/java-jdk`: openjdk 27's own `java.net.URLEncoder`, `java.net.URLDecoder` and static methods of
`java.lang.Integer`, 1666/1666 recorded cases with error messages compared, `gate` passes, and a
caller, unchanged, prints the same bytes compiled against the original or the wrapper classes.

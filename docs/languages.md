# Languages

Back to the [README](../README.md). The status of each language is in [STATUS](STATUS.md). This
page says what each source language's plugin supports; the details per language are also in
`skills/go-anything/languages/<language>.md`, which agents read before a port.

`analyze` detects the language from the repository, and `--lang` picks it by hand. `bridge` and
`record` take the same flag when the detection is not what you want. Eleven source languages have a
plugin under `internal/lang/`:

| Language | `--lang` | Unit | The port's wrapper |
| --- | --- | --- | --- |
| Python | `python` | a file `analyze` lists as a unit (`.py`) | the C shared library, loaded through ctypes by `python/<name>/__init__.py` |
| TypeScript/JavaScript | `ts` | a file `analyze` lists as a unit (`.ts`, `.js`) | the C shared library, loaded through koffi by `index.cjs` |
| C | `c` | a `.c` file | a C library: the Go side as a c-archive linked with a generated C bridge |
| Ruby | `ruby` | a `.rb` file | the C shared library, loaded through Fiddle by `ruby/<name>.rb` |
| Rust | `rust` | one `.rs` file of a library crate | a crate in the port module's `rust/` folder that answers through `dlopen` |
| PHP | `php` | a `.php` file | a JSON dispatcher over PHP's FFI extension (`php/<module>.php`) |
| Swift | `swift` | a `.swift` file's top-level functions | a JSON entry point over the C ABI (`swift/<Name>.swift`) |
| Java | `java` | a `.java` file or package | Java classes with the original's names and signatures, calling the library through the FFM API (`java/`, Java 22 or newer) |
| Kotlin | `kotlin` | a `.kt` file or folder | the original file with each ported body calling the library through FFM (`kotlin/`, Java 22 or newer) |
| C# | `csharp` | a `.cs` file's `public static` methods | a JSON dispatcher over P/Invoke (`cs/<Module>.cs`, `<namespace>.Go` classes) |
| PowerShell | `powershell` | a `.ps1` or `.psm1` file's functions | a JSON dispatcher over P/Invoke, declared with Reflection.Emit (`ps/<module>.ps1`) |

TypeScript and JavaScript share one plugin: `--lang ts` covers both `.ts` and `.js` files, and
JavaScript types come from JSDoc tags. Types come from the source; [Types](types.md) lists what each
becomes in the port.

On this machine, `go-anything doctor` (2026-12-03) found: Go 1.27.4, gofmt, cgo with `CC cc`,
PHP 8.4.26, Python 3.14.7, Ruby 4.0.7, Swift 6.4 and Node 26.8.1 present; `cargo` missing (optional),
which means Rust originals cannot be recorded here; `staticcheck` and `govulncheck` missing
(optional). `doctor` exits non-zero only when a required check fails, so a language whose toolchain
is missing is still usable for the others.

## Python

The port is a C shared library. The wrapper loads it through ctypes and keeps the original's names,
parameters, defaults and exception classes. `enable` can switch the unit on in place, and `shadow`
writes `shadow/<name>_shadow.py`.

- **Types.** `int` is `int64`, `float` is `float64`, `str` is `string`, `bool` is `bool`,
  `list[str]` is `[]string`, `Optional[str]` is `*string`. `Dict[str, int]`, a union and an
  unhinted parameter are `goany.Value`. A parameter the body changes in place is a pointer; a
  function that prints takes `stdout *strings.Builder` last. `*args`, `**kwargs`, generators, a
  parameter the function calls, a function that reads `os.environ` and a class with a public
  attribute stay in Python.
- **Constructs.** `raise ValueError("message")` is `errors.New("ValueError: message")`; a class
  from the original goes by its dotted path. `Optional[T]` is `*T`. An `int` is `int64` and
  Python's has no limit: `record` tries three integers outside `int64` per `int` parameter, so
  take `*big.Int` and run `refresh`, or accept that one difference in `known-diffs.jsonl`
  ([the wire](wire.md#known-diffsjsonl)). A result that is an enum member is recorded as the member,
  not as its value, so a function that returns one stays in Python. Strings count code
  points in Python and bytes in Go. A `dict` keeps insertion order, as `goany.Map` does.
- **Traps** include `//` and `%` rounding toward minus infinity, `ZeroDivisionError`, `round`
  halves to even, `max`/`min` with NaN, float printing, Unicode `\d`/`\w`/`\s`, `str.split`'s odd
  whitespace, `str.isalpha` by Unicode category, case mapping (final sigma, `ß` to `SS`), lone
  surrogates, stable sorting, and `json.dumps`.
- **Recording.** Give `record` real inputs with `--inputs`: it generates strings and numbers but not
  a format. Use `--messages` when callers print the error text. Classes and methods cross the bridge
  as the skill describes.

## TypeScript/JavaScript

The port is a C shared library loaded through koffi. `enable` switches the unit on in place, and
`shadow` writes `shadow/<name>.shadow.ts`.

- **Types.** `string` is `string`, `number` is `float64` (a double, as in JavaScript), `boolean` is
  `bool`, `number[]` is `[]float64`. An optional or defaulted parameter is a pointer. `Map`,
  `Record`, a tuple, an interface, an object shape, `any` and `bigint` are `goany.Value`. A
  function that prints takes `stdout *strings.Builder` last; an `async` function's wrapper returns
  a promise. Functions that take or return functions, a generic function, `instanceof`, a
  generator, `process.env` and `RegExp` stay in JavaScript.
- **Constructs.** `throw new TypeError("message")` is `errors.New("TypeError: message")`; another
  class name throws a plain `Error` with that name. `undefined` and `null` both become nil in `*T`.
  Numbers are doubles. Strings are UTF-16 code units, where Go's `len` is bytes: work on
  `[]uint16`. Objects, `Map` and `Set` keep insertion order, with index-like object keys first.
- **Traps** include number printing, `Math.round`, `toFixed`, `parseInt`/`parseFloat`, `sort` by
  UTF-16 units and stability, `Math.max`/`min` with NaN, JavaScript whitespace, `\s` in regular
  expressions, lone surrogates, case mapping, `JSON.stringify`, `Intl`/`localeCompare` data, date
  parsing in the machine's zone, and `URL`/`btoa`.
- **Recording.** Give `record` real inputs with `--inputs`. TypeScript Node cannot run directly
  (extensionless imports, path aliases) needs `--node-arg` (for example `--node-arg=--import=tsx`);
  `record`, `diff` and `bench` take it.

## C

The port is a C library with the original's function names and C signatures: `build` links the Go
side (a c-archive) with a generated C bridge into `build/lib<unit>.dylib` (`.so` on Linux) and
writes `build/<unit>.h` beside it. A C caller includes that header and links that library in place
of the original's objects, unchanged. Each call crosses as the JSON wire, so `bench` measures the
crossing. `record` and `diff` compile the original with `cc` and call both libraries through
Python's ctypes, one fork per case on the original's side.

- **Types.** Every C integer is `int64`; `float`/`double` are `float64`; `bool` is `bool`. An
  integer leaves cut to its C width, so compute in that width where the original wraps. `const
  char *s` is `[]byte` (without the NUL). A byte pointer followed by its length is `[]byte`, one the
  function writes is `*[]byte`, and a pointer to one written scalar is `*int64`.
- **Kept in C**, each with its reason: a returned pointer, a string with a separate length, an array
  pointer with a count, `char **`, structs, function pointers, variadic functions, and a function
  that prints.
- **Errors and crashes.** C has no exceptions; a port that returns an error or panics aborts the
  process. A case on which the original crashes is recorded as `crash: signal N`, and only a crash
  agrees with it.
- **Traps.** `char` is signed on arm64 macOS and x86, unsigned on arm64 Linux; `ctype` is
  ASCII-only; a macro argument that is an operator is a parse error; a function that defines a libc
  name (`strcmp`, `malloc`) must stay in C.
- **Steps it lacks:** no `enable`, `record --pin-clock`, `record --from-tests`, `--batch` or
  `profile`; `shadow` writes a C shadow. `demo/c-musl` is the recorded example.

## Ruby

The port is a C shared library. The wrapper `ruby/<name>.rb` loads it through Fiddle (part of Ruby 3
and later), reopens the original's modules and redefines each ported module function with the
original's parameter list. Load it after the original files. There is no `enable`; `shadow` writes
`shadow/<name>_shadow.rb`.

- **What crosses.** Module functions (`def self.name`, `module_function`, `extend self`, `class <<
  self`). Instance methods of classes stay in Ruby. Types come from YARD tags; an untagged
  parameter takes its default's type, else `float64` when the body does arithmetic with it, else
  `goany.Value`. `*args`, `**options`, `&block`, `yield`, a name ending in `!` or `=`, `$stderr`,
  `Time.now`, `rand`, `ENV` and `@`/`@@` variables keep a function in Ruby. A parameter the body
  changes in place is a pointer; a function that prints takes `stdout *strings.Builder` last.
- **Constructs.** `errors.New("ArgumentError: message")` raises that class (a namespaced class is
  looked up by name). Integers never overflow in Ruby; past int64 the recording holds an
  `{"$int": "digits"}` marker and the port wraps, so list it in `known-diffs.jsonl` or use
  `math/big`. Symbols and non-string hash keys have their own markers inside JSON values.
- **Traps.** Integer `/` and `%` floor; `downcase` maps each character alone and `ß` upcases to
  `SS`; `split` with no argument is ASCII whitespace; `String#sum` is a byte checksum; `Array#sum`
  adds Integers exactly and Floats with Kahan-Babuska compensation.
- **Proven on.** `demo/ruby-shellwords`: Ruby's own `shellwords.rb` (Ruby 4.0.7), 671 of 671
  recorded cases with error messages compared, `gate` passes, and a caller, unchanged, prints the
  same bytes on the port (as the language's skill records it).

## Rust

A Rust original is a library crate; a unit is one of its `.rs` files. The port is a C shared library
like every other, and the wrapper is a crate in the port module's `rust/` folder: package
`<original>-go`, the original's library name, module path and signatures, answered by the Go
library through `dlopen`. A caller switches to the port by depending on it in place of the
original. `enable` and `shadow` do nothing else. `record --pin-clock`, `--from-tests` and `profile`
do not run Rust originals, and `--batch` is refused.

- **What crosses.** The unit's top-level `pub fn`s that code outside the crate can call. `String`,
  `&str` and `&String` are `string`; every integer up to 64 bits is `int64`; `f32`/`f64` are
  `float64`. `Vec<T>`, `&Vec<T>` and `&[T]` are `[]T`; `Option<T>` is `*T`; a `HashMap` or
  `BTreeMap` with `String` keys is a `Record`. `Result<T, E>` returns `(T, error)` when `E` is
  `String` or `Box<dyn Error>`. Generics, `&mut`, `async`, `unsafe`, structs, tuples, arrays,
  `char`, `i128`, the crate's own error type, functions that print and private modules stay in
  Rust; methods are not bridged yet.
- **Constructs.** `Err(e)` becomes `errors.New("Err: " + message)`; a panic is recorded as `panic:
  <message>` and the port returns `errors.New("panic: <message>")`. Every integer is an `int64` but
  the original computes in its own width, so check the width's range where it overflows. An `f64`
  sum starts from `-0.0`; `f32` arithmetic rounds after every step.
- **Recording.** `record` builds a small harness crate in the port module's `.go-anything/` folder
  with cargo, depending on the original by path; `diff` builds another depending on the wrapper
  crate. This machine has no `cargo`, so Rust originals cannot be recorded here until it is
  installed. `demo/rust-strsim` is the recorded example: four functions of strsim that pass `gate`.

## PHP

The bridge is a JSON dispatcher over PHP's FFI extension (`ext-ffi`): a unit's top-level functions
with scalar, string, list and assoc-array parameters, and the `public static` methods of a `final`
class that sits alone in its file. `php -m` must list `FFI` (`doctor` checks only that `php` runs).
`record`, `diff` and `gate` pass `-d ffi.enable=1` themselves. There is no `enable`, `shadow`,
`--pin-clock`, `--from-tests` or `--batch` for PHP.

- **Kept in PHP**, each with its reason: a class that is not `final`, instance methods, static or
  public properties, constants, a method that returns by reference, `callable` and object
  parameters, `...$args`, generators, and a default that names a constant or creates an object. One
  kept method keeps its whole class.
- **Constructs.** `errors.New("TypeError: message")` throws that class, and a namespaced class name
  when the class exists and is a `Throwable`; any other text throws a `RuntimeException`. `?int`
  is `*int64`. An `int` that overflows becomes a float; `/` gives a float unless the division is
  exact. Strings are bytes. An array is an ordered map: a list crosses as a JSON array, any other
  array as an object, and an empty object comes back as `[]`. Output goes to `stdout
  *strings.Builder`; a parameter taken by reference is a pointer the port changes.
- **Traps.** `strtr` replaces longest key first and never rescans; PHP prints 14 significant digits
  and uses exponent form below 1e-4 and from 1e15; `==` compares numeric strings as numbers;
  results that are not UTF-8 are written with substitution characters.
- **After `diff` passes**, require the generated `php/<module>.php` where the app required the
  original; it replaces that file, so whatever else the file held has to move to a file that stays
  required. `demo/php-xml-util` is the recorded example.

## Swift

A unit is a Swift file's top-level functions (not methods, not functions in an `extension`). The
bridge is a JSON entry point over the C ABI: a generated `swift/<Name>.swift` redeclares each
function with its original labels, defaults and `throws`, and reaches Go through the C module in
`swift/<Name>Native/`. There is no `shadow`, `--batch`, `bench` or `profile` yet: once `diff`
passes, compile the wrapper into the target in place of the original file. Closures, `inout`,
variadics, generics, `async`, `rethrows`, tuples, `Set`, `Character`, Foundation types and the
project's own structs, classes and enums stay in Swift. Needs `swiftc` (Xcode or a Swift 5.9+
toolchain).

- **Constructs.** Swift throws values; `record` keeps the error's type name as its class and
  `String(describing: error)` as its message, and the port returns the same as
  `fmt.Errorf("ScoreError: outOfRange(%d)", n)`. The wrapper throws `<Name>Error` with `typeName`
  and `message`. `Int` and the other integer widths are `int64`, `Float` is `float64` (`f32`
  arithmetic is done in `float32` and widened); `T?` is `*T`, `[T]` is `[]T`, `[String: T]` is
  `*goany.Map[T]`.
- **Traps.** Swift stops the program on integer overflow, `!` on nil, an index out of range, `Int(x)`
  out of range and division by zero; `record` keeps such a case as a trap, and the Go port panics
  with an `// INFALLIBLE:` line. `String.count` and friends work on grapheme clusters, Go on code
  points. `lowercased()` has no final-sigma rule. `"\(x)"` prints the shortest digits that read
  back the same, with `.0` on whole numbers.
- **Tested on** one fixture and one small library (`demo/swift-argparse-strings`), not on a library
  in production.

## Java, Kotlin, C# and PowerShell

What each of them keeps in the original, how its wrapper is loaded and which commands it has are in
the skill pages the agents read: [Java](../skills/go-anything/languages/java.md),
[Kotlin](../skills/go-anything/languages/kotlin.md), [C#](../skills/go-anything/languages/csharp.md)
and [PowerShell](../skills/go-anything/languages/powershell.md). Each is tested on fixtures and one
library: `demo/java-jdk`, `demo/kotlin-string-similarity`, `demo/csharp-protobuf` and
`demo/powershell-dbatools`.


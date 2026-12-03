# PHP ports

The bridge is a JSON dispatcher over PHP's FFI extension (`ext-ffi`): a unit's top-level functions
with scalar, string, list and assoc-array parameters, and the `public static` methods of a `final`
class that sits alone in its file. Anything else stays in PHP with the reason: a class that is not
`final`, has instance methods, static properties, public properties or constants, a method that
returns by reference, `callable` and object parameters, `...$args`, generators, a default that
names a constant or creates an object. One kept method keeps its whole class. Each call costs about
1 µs, so `bench` shows small functions slower than PHP.

`php -m` must list `FFI` (`doctor` checks it). The CLI allows FFI by default; `record`, `diff` and
`gate` pass `-d ffi.enable=1` themselves and never touch the system's `php.ini`. A web server needs
`ffi.enable=true` in its own.

There is no `enable`, no `shadow`, no `--pin-clock`, no `--from-tests` and no `--batch` for PHP
(rust-anything has none of them either). Once `diff` passes, require the generated
`php/<module>.php` (`xml-util-go` gives `php/xml_util_go.php`) where the app required the original.
It replaces that file, so whatever else the file holds (classes, constants, functions kept in PHP)
has to move to a file that stays required.

## Constructs

- **Errors**: `errors.New("TypeError: message")` throws that class, and so does a namespaced class
  name (`"App\\Errors\\ParseError: message"`) when the class exists and is a `Throwable`; any other
  text throws a `RuntimeException`. `diff` compares the class, and the message after
  `record --messages`. The original's own parameter types run in the generated wrapper too, so a
  `TypeError` for a wrong argument happens before Go.
- **null**: `?int` and `int|null` are `*int64`.
- **Numbers**: an `int` that overflows becomes a float (`PHP_INT_MAX + 1`). `/` gives a float unless
  the division is exact (`6 / 2` is the int `3`); `intdiv` for ints. `%` truncates as in Go, and `%`
  or `/` by zero throws `DivisionByZeroError` (message `Division by zero`). NaN, the infinities
  and `-0.0` inside an array or an untyped argument reach the port as `{"$num": "NaN"}` markers.
- **Strings**: PHP strings are bytes: `strlen("é")` is 2, `strtoupper` changes ASCII letters only
  and `[[:alpha:]]` without `/u` is ASCII. The `mb_*` functions count code points.
- **Arrays**: an ordered map (`goany.Map` where order reaches output). A list (keys 0 to n-1)
  crosses as a JSON array, any other array as an object; numeric string keys become ints
  (`["2" => 1]` has the int key `2`), and an empty object comes back as `[]`. Porting `ksort`
  means porting PHP's key comparison.
- **Output**: `echo`, `print`, `printf`, `print_r` and `var_dump` go to the `stdout *strings.Builder`
  the stub takes, and a parameter taken by reference (`array &$xs`) is a pointer the port changes.

## Traps

- **strtr**: `strtr($s, [...])` replaces left to right, longest key first, and never rescans what
  it wrote: `strings.NewReplacer` does the same for keys that do not prefix each other.
- **Printing floats**: PHP prints 14 significant digits, in exponent form below 1e-4 and from 1e15:
  `0.00001` is `1.0E-5`, `-0.0` is `-0`. JSON keeps `1.0` a float (`JSON_PRESERVE_ZERO_FRACTION`).
- **Loose comparison**: `==` compares numeric strings as numbers (`"1e3" == "1000"` is true) and
  `"abc" == 0` is false; write each comparison out in Go.
- **Results that are not UTF-8**: the driver writes them with substitution characters, so a port
  that differs only in such bytes can pass. Check that `cases.jsonl` holds the inputs you wrote for
  a behavior.

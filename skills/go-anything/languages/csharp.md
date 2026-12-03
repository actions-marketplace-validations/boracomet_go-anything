# C# ports

The bridge is a JSON dispatcher over P/Invoke: `cs/<Module>.cs` has the original's `public static`
methods in `<namespace>.Go` classes (`Acme.Text.Slug.Slugify` becomes `Acme.Text.Go.Slug.Slugify`),
each calling `GoAnythingCall` of the Go library through `[DllImport]`. `record` and `diff` compile a
driver with the project's sources (and the wrapper) by `dotnet build` and call the methods by
reflection. There is no `enable`, no `shadow`, no `--pin-clock`, no `--from-tests` and no `--batch`
for C# (rust-anything has none of them either): once `diff` passes, compile the wrapper into the
project and call the `.Go` classes, or alias them with `using`, with the built library
(`build/lib<module>.dylib`, `.so` or `.dll`) where the app loads native libraries from. Each call
crosses as JSON, so `bench` shows small methods slower than .NET. `ref`, `out`, `params`, generic
methods, delegates, `Task`, `decimal`, `ulong`, `char`, `object` and `dynamic` stay in C#, and so
does every overload of a name.

## Constructs

- **Errors**: return the exception's full type name: `errors.New("System.ArgumentNullException:
  Value cannot be null. (Parameter 'chars')")`, with `+` for a nested type
  (`Acme.Geo.Geometry+ParseException`). The wrapper throws that type with the message; a name that
  resolves to no exception type throws `InvalidOperationException`. `diff` compares the type, and
  the message after `record --messages`.
- **null**: `int?` is `*int64`. A `null` record or plain-class argument makes the original throw
  `NullReferenceException` ("Object reference not set to an instance of an object."): check
  `IsNull()` on the `goany.Value` and return that error instead of computing with missing fields.
  Where the original throws for a `null` string, type the parameter `*string` in `port.go` and run
  `refresh`.
- **Arguments that do not fit**: an input no C# caller can pass (`2.5` for an `int`, a number for a
  record) is recorded as `GoAnything.InputError`, and the wrapper refuses it the same way; the port
  never sees it.
- **Records and plain classes**: one crosses as a JSON object (`goany.Value`) when it is public, has
  no base list, no constructor with arguments and only auto-properties that cross. A property the
  JSON leaves out keeps its default, as System.Text.Json does.
- **Numbers**: `int`, `long`, `short` and `byte` are all `int64` in the port, but C# wraps at the
  declared width unless the code is `checked` (`int.MaxValue + 1` is `-2147483648`): compute in
  `int32`. `checked` overflow throws `System.OverflowException` ("Arithmetic operation resulted in
  an overflow."). `float` is `float64` in the port while C# computes in single precision: compute in
  `float32` and widen. Integer division by zero throws `System.DivideByZeroException`. Write
  `float64(a*b) + c` where C# multiplies then adds: Go may fuse the two on arm64, .NET does not.
- **Strings**: C# indexes UTF-16 code units (`"😀".Length` is 2; `Substring`, `IndexOf`): count with
  `unicode/utf16`. A string can hold a lone surrogate; it crosses as `{"$utf16": [...]}` and a Go
  `string` parameter refuses it. With the user's yes, list such cases in `known-diffs.jsonl` with
  that reason rather than mapping them to U+FFFD.
- **Collections**: `Dictionary` iterates in insertion order while nothing is removed (`goany.Map`);
  `HashSet` iterates in hash order: sort before output. LINQ queries run lazily: port the
  materialized result.
- **Effects**: a method that changes a list, array or dictionary argument in place takes a pointer
  in the port, and the wrapper writes the result back into the caller's collection; `Console.Write*`
  goes to the `stdout *strings.Builder` the stub takes. `Console.Error`, `Debug` and `Trace` keep the
  method in C#.

## Traps

- **Rounding**: `Math.Round(2.5)` is `2` and `Math.Round(-2.5)` is `-2` (halves to even), as
  `math.RoundToEven`; Go's `math.Round` goes away from zero. `(int)2.7` truncates to `2`.
- **Culture**: `ToString()` and string interpolation format numbers with the current culture
  (`0.1` prints `0,1` under `tr-TR`). Record on the culture the app runs with.
- **Casing**: `ToLowerInvariant` leaves `İ` alone and has no final-sigma rule (`ΣΑΣ` becomes
  `σασ`); `OrdinalIgnoreCase` never folds `ı` or `ſ` to ASCII. Fold per character as .NET does, not
  with `strings.ToLower`. A case-insensitive `[a-z]` matches `İ` on macOS but not under invariant
  globalization (`DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1`): record on the machine the code runs on.
- **`char.IsDigit`** is any Unicode decimal digit (`'٣'`), as `unicode.IsDigit`; `char.IsAsciiDigit`
  is `0`-`9` only.
- **`GetHashCode`** of a string differs between processes: a result built from it cannot be
  recorded.

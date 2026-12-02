# The risks `analyze` scores

Every risk below appears in a plan as `title xN` with the lines that raised it. The table says how
bad it usually is and where it bites. The severities are the ones `analyze` scores with: each
risk costs `weight × ln(1 + count)` readiness points, where a high risk weighs 6, a medium one 3
and a low one 1, so one high risk costs 4.2.

The list is [`internal/risks/risks.go`](../internal/risks/risks.go). These are the same 36 titles
`analyze` can emit, with the severities it scores them at, and `internal/risks/doc_test.go`
fails when this table and that list disagree.

| Risk | Severity | Where it bites |
| --- | --- | --- |
| String offsets and slicing | high | TS/JS `slice`, `indexOf`, `matchAll`; string indexing and slicing in Python, Ruby, PHP (`substr`, `strpos`), Java, Kotlin, C#, Go; C `strlen`, `strcpy`, `sprintf`: offsets counted in UTF-16 units, characters or bytes, not Go's UTF-8 bytes (`len`, `s[i]`) |
| Regex features Go's `regexp` lacks | high | TS/JS, Python, Ruby, PHP, Java, Kotlin, C#, Go `regexp`, PowerShell `-match`/`-replace`: lookaround, backreferences, the `y` flag (RE2 has none of them); in Python 3, Ruby and Java also `\d`, `\w`, `\s` and `\b` (Unicode there, ASCII in Go), in TS/JS `\s` (more spaces in JS) and `/i` without `u` (JS never folds `ſ` to `s`, Go does) |
| Regexes built at runtime | high | TS/JS, Python, Ruby, PHP, Java, C#, PowerShell: `new RegExp(pattern)`, `re.compile(s)`, a pattern that is not a literal |
| Dynamic code (eval, code built at runtime, computed import) | high | TS/JS `eval`, `new Function`, computed `import()`; Python `exec`, `compile`, `__import__`; Ruby `eval`, `instance_exec`; PHP `eval`, `create_function`; PowerShell `Invoke-Expression`, `Add-Type` |
| Dynamic typing | medium | TS/JS `any`, `'key' in value`, `==` and `!=`; Python `getattr`, `isinstance`; Ruby `method`; PHP `==`; Java `instanceof` and casts; Kotlin `is`/`as`; C# `dynamic`, `is`/`as`; Go `interface{}` and type switches; PowerShell `$script:`/`$global:` |
| Insertion-ordered maps and object keys | high | TS/JS `Map`, `Set`, `Object.keys`, `.sort()` without a comparator (compares as UTF-16 strings); Python `dict`; PHP arrays; Ruby hashes; PowerShell `[ordered]` dictionaries: Go's `map` iterates in random order on purpose |
| Async and promises | medium | TS/JS `Promise` and `async`/`await`; Python `async`/`await`; C# `async`/`await` |
| Generators | medium | TS/JS `function*`; Python, Ruby and PHP `yield`; C# `yield` and LINQ queries |
| Class inheritance | medium | TS/JS, Python, Ruby, PHP, Java, Kotlin, C#, PowerShell classes: `extends`, base classes, mixins and traits (Go has embedding and interfaces, not inheritance) |
| Reflection and prototypes | medium | TS/JS `Proxy`, `Reflect`, `Symbol`; Python `globals`/`vars`; Ruby `send`, `is_a?`; PHP variable variables; Java `java.lang.reflect`, `getClass()`; Kotlin `::class`; C# `System.Reflection`; Go `reflect`; C function-like macros |
| Callback-shaped APIs | medium | TS/JS, Ruby, PHP, Java, Kotlin, C#, Go, PowerShell script blocks: function-typed parameters make a chatty bridge, and a C shared library cannot call a function of its caller without a trampoline |
| Exceptions | low | all eleven: `throw`, `raise`, `try`, Go `panic`/`recover`/`defer`, C `setjmp`/`longjmp`/`abort`/`exit`/`signal`, PowerShell `trap`/`Write-Error`: in Go an `error` return can be dropped without a compiler error |
| Number semantics | low | TS/JS `number`, bitwise operators, `Math.round`, `Math.sin`/`pow`/`exp`/`log` and the other transcendental functions (last digit differs from libm), `toFixed`, `toPrecision`, `toString(radix)`, `parseInt`/`parseFloat` (and `Number.parseInt`/`Number.parseFloat`); Python bitwise operators; PHP `/`; C# `decimal`: `strconv.FormatFloat` and `fmt` print floats their own way |
| JSON round-trips | medium | TS/JS `JSON`, Ruby, PHP, Go `encoding/json`, PowerShell `ConvertTo-Json`: key order, `undefined`, `NaN`; Go's `encoding/json` sorts map keys, escapes `<`, `>` and `&`, and decodes numbers into `float64` |
| Integer width and overflow | medium | Python, Ruby and PHP `**` and `<<`; Java, Kotlin, C# shifts, `*` and hash codes; Go and C shifts and conversions: Go wraps silently and never panics |
| Division and modulo | medium | Python, Ruby, PHP, Java, Kotlin, C#, Go, C: `/` and `%` on negatives, Python `//` (floor division: Go's `/` truncates); Python `"..." % args` is string formatting and not counted |
| Hash iteration order | high | Python `set`; Java and Kotlin `HashMap`/`HashSet` (also through `import java.util.*`); C# `Dictionary`/`HashSet`; Go `map` range (also over a variable declared as a map); PowerShell `@{}` hashtables |
| Pointers and manual memory | high | C pointers, `malloc`, `memcpy`; Go `unsafe` and pointer types; C# `unsafe` |
| Concurrency | medium | Go goroutines and `sync`, Java and Kotlin threads and `synchronized`, C# `lock` and `System.Threading`, Python, Ruby, PHP and C threads, PowerShell `Start-ThreadJob` |
| Null references | medium | Java, C#, PHP `null`; Kotlin nullable types; Go and Ruby `nil`; C `NULL`; PowerShell `$null`: in Go a `nil` map panics on write and a typed `nil` in an interface is not `nil` |
| Runtime changes to code | high | Ruby `define_method` and friends, Python `Class.method = ...`, PHP `class_alias`/`runkit_*`/`uopz_*` |
| Already compiled (numba, Cython, JAX) | medium | Python: decorated code that is not plain Python any more |
| numpy array parameters | high | Python: `np.ndarray` arguments and returns |
| Platform-specific C (asm, volatile, bitfields, packing) | high | C: `asm`, `volatile`, `:3` bitfields, `#pragma pack` |
| Clock and random numbers | low | TS/JS `Date.now`/`Math.random`, Python `time.time`/`random`/`os.urandom` (also `from time import time`), Go `time.Now`/`rand`, Java `System.currentTimeMillis`, Ruby `Time.now`, PHP `date`/`time`, C# `DateTime.Now`, Swift `Date()`, PowerShell `Get-Date`/`Get-Random`/`New-Guid`: `record --pin-clock` covers TS/JS with the C shared library bridge and Python; elsewhere compare by hand |
| Implicit output and the pipeline | medium | PowerShell: `Write-Output`, `echo` and values left uncaptured go to the pipeline |
| Case-insensitive comparison | medium | PowerShell `-eq`, `-like`, `-match`, `-contains` and `switch` ignore case |
| Implicit type conversion | medium | PowerShell: casts such as `[int]"abc"`, and `/` on integers giving a double |
| Intl and locale-aware strings | high | TS/JS `Intl.*`, `localeCompare`, `toLocaleLowerCase`, `toLocaleString` (and its `Date` and `Time` forms), `normalize("NFC")`: engine ICU data; Go's standard library has none, `golang.org/x/text` has its own tables, CJK word breaks differ |
| Date parsing | high | TS/JS `Date.parse`, `new Date(string)`, `new Date(y, m, d)` and the local-time getters (`getHours`, `getDay`, `getTimezoneOffset`): V8's legacy formats and the machine's time zone; test with a date generator |
| Global and app state | medium | Java and Kotlin: a singleton's static accessor (`LocaleManager.instance()`, `getInstance()`), Java static fields that are not `final`: `bridge` keeps a function that reads them in the original |
| URL and encoding APIs | high | TS/JS `new URL`, `URLSearchParams`, `TextEncoder`/`TextDecoder`, `atob`/`btoa`: WHATWG URL, where Go's `net/url` follows RFC 3986 and does not normalize the host |
| Runtime traps (overflow, `!`, index out of range) | medium | Swift: `Int` overflow, `!` on `nil`, array index out of range, division by zero stop the program |
| Strings counted in grapheme clusters | medium | Swift: `String.count`, indices, `prefix`, `reversed` and `==` work on grapheme clusters and canonical equivalence |
| Double to text | low | Swift: `\(x)`, `String(x)` and `description` of a `Double`: shortest digits, `1.0`, `1e-05`, `inf` |
| State outside the arguments (globals, environment) | medium | TS/JS module-level `let` assigned in a function and `process.env`; Python `global`, `os.environ`, `os.getenv`; Go, Java, Kotlin, Ruby, PHP, C#, PowerShell, Swift environment reads (`os.Getenv`, `System.getenv`, `ENV`, `getenv`, `$env:`, `ProcessInfo`): `bridge` keeps such an export in the original |

## What differs from rust-anything's table, and why

The target is Go, so the same 36 constructs are judged against Go's rules. Four rows changed;
the others only have their text adapted (Go's `map`, `error`, `nil`, UTF-8 `string`).

- **Regex features Go's `regexp` lacks** (title changed from "the `regex` crate"; severity stays
  high). RE2 has no lookaround and no backreferences, like Rust's `regex`, so the features the scan
  looks for are the same. What moves is the class check: Go's `\d`, `\w`, `\s` and `\b` are ASCII
  where Rust's crate is Unicode. A JS pattern's `\d`, `\w` and `\b` now agree with Go and are no
  longer counted; its `\s` (JS matches U+FEFF and the Unicode spaces) and a Python 3, Ruby or Java
  pattern's four classes are, because those languages are Unicode by default. `/i` without `u` is
  still a trap: Go's `(?i)` folds `ſ` to `s` and the Kelvin sign to `k`, as Rust's does.
- **Insertion-ordered maps and object keys** (medium to **high**). Go's `map` iterates in random
  order on purpose, differently on every run, so a port that keeps a JS object, a `Map` or a Python
  `dict` in a `map` is wrong even against itself. Rust's `HashMap` is also unordered but the
  reference pointed at `indexmap`; Go has no standard ordered map. It is the largest source of
  wrong ports, as `PLAN.md` says.
- **URL and encoding APIs** (medium to **high**). Rust's `url` crate follows the WHATWG standard
  like JS's `URL`. Go's `net/url` follows RFC 3986: no host lowercasing or Punycode, a default port
  kept, other handling of backslashes and opaque paths. A port needs its own implementation or
  `golang.org/x/net/idna` plus care, so it costs what a high risk costs.
- **JSON round-trips** (low to **medium**). `serde_json` with `preserve_order` keeps key order and
  prints floats with the shortest round-trip form. `encoding/json` sorts map keys, escapes `<`, `>`
  and `&`, replaces invalid UTF-8, matches struct fields without regard to case and decodes numbers
  inside `any` as `float64`. A port that is not careful differs on common data.

Kept at the reference's severity, with the reason:

- **Integer width and overflow** stays medium. Go wraps silently and never panics, and Rust's
  release build wraps too, so the distance did not grow; the guidance now says that nothing
  tells you at run time and points at `math/big` for Python's unbounded `int`.
- **Hash iteration order** stays high (it already was); its text adds that Go's own order is
  randomized per run.
- **Exceptions**, **Null references**, **Number semantics** and **Double to text** keep their
  severity. Their text names the Go traps (a dropped `error`, a typed `nil`, `strconv.FormatFloat`
  and `fmt`), which `gate` checks separately.
- **Strings**: Go's `len` is bytes and `range` is code points, the same family as Rust, so
  **String offsets and slicing** stays high.
- **Callback-shaped APIs** stays medium: a C shared library cannot hold a caller's function
  without a C trampoline, as a napi or PyO3 module could.

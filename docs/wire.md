# The wire

How a call crosses from the original's runtime into a Go port module and back, and how
`record` and `diff` write and read what calls did. Everything here is JSON (UTF-8); the
binary wire rust-anything generates for structured values is a later optimization.

## The C ABI

Every port module builds (`go-anything build`, which runs `go build -buildmode=c-shared`) into
`build/lib<name>.dylib` (`.so` on Linux, `<name>.dll` on Windows) exporting two symbols and
nothing else:

```c
char* GoAnythingCall(const char* request, size_t len, size_t* out_len);
void  GoAnythingFree(char* answer);
```

`request` is `len` bytes of JSON, not NUL-terminated. The answer is allocated with `malloc`,
its length written to `*out_len`; the caller copies it and hands the pointer back to
`GoAnythingFree`. The library keeps no state between calls. Both symbols are generated
(`main.go`); the dispatch table is `wire.go`; the decoding and encoding is the `goany` package
copied into every port module.

The source language loads the library with its FFI: `ctypes` in Python
(`python/<name>/__init__.py`), `koffi` in Node (`index.cjs`, with `koffi` pinned in the port
module's `package.json`; `build` installs it).

## Request

```json
{"fn": "slugify", "args": ["Héllo", "-"], "kwargs": {"max_length": 8}}
```

- `fn` is the original's name of the function.
- `args` has one entry per parameter, in order. The wrappers bind the caller's positional and
  keyword arguments to the original's signature themselves (Python raises its own `TypeError`
  for a missing argument, as the original would), so a wrapper sends every parameter by
  position. A rest parameter (`*args`, `...xs`) is one array. A left-out optional parameter
  without a literal default is `{"$undefined": true}`.
- `kwargs` is optional: arguments by the original's parameter names, used when `args` is
  shorter than the parameter list.

## Answer

```json
{"ok": "hello-wo"}
{"error": "ValueError: size must be positive"}
{"panic": "go-anything: not ported: chunk"}
{"ok": null, "args_after": {"xs": [1, 2, 3]}, "stdout": "pushed\n"}
```

- `ok` is the result. A function returning nothing answers `null` for Python (None) and
  `{"$undefined": true}` for JS.
- `error` is the error the port returned, as `"Class: message"`. The wrappers rebuild the
  class:
  - Python: a dotted name (`textkit.errors.Bad`) is imported; a bare name is a built-in
    exception (`ValueError`, `KeyError`, ...) or, failing that, a class of the original's own
    modules (`EmptyError` from `textkit.effects`). The class is called with the message, or
    made without its `__init__` when that takes other arguments. Text without a known class is
    `ValueError(text)`.
  - JS: a built-in class (`TypeError`, `RangeError`, `SyntaxError`, `ReferenceError`,
    `URIError`, `EvalError`, `Error`) is itself; any other name is an `Error` whose `name` is
    that class (the original's own classes are out of the wrapper's reach). Text without a
    class is `new Error(text)`.
- `panic` is a Go panic recovered in `GoAnythingCall` (a stub not ported yet, a bug). The
  wrappers raise `GoPanic` (Python: a `BaseException`, so `except Exception` does not catch it;
  JS: an `Error` named `GoPanic` with `code: 'GO_PANIC'`). A panic never agrees with a recorded
  error.
- `args_after` is present for a function whose original changes arguments in place (the
  manifest's `mutates`): the value of each such parameter after the call, by name, whether the
  call returned or failed. The wrapper writes it back into the caller's own object (list,
  dict, set, bytearray in Python; array, plain object, Map, Set in JS), keeping the identity
  of nested containers whose shape did not change.
- `stdout` is what the port wrote to its `stdout *strings.Builder` (the manifest's `prints`).
  The wrapper writes it to `sys.stdout` or `process.stdout` before it returns or raises.
- An argument the bindings cannot decode answers `{"error": "TypeError: argument 'x': ..."}`
  (or `TypeError: missing argument 'x'`). For Python this agrees with any recorded error,
  since the original was handed the same wrong value (rust-anything's rule for PyO3).

## Types

`bridge` reads parameter and return types in the TS-like dialect the language plugins write
into `go-anything.json`, by the rules of rust-anything's `RType::from_ts`:

| Dialect | Go in `port.go` | On the wire |
| --- | --- | --- |
| `string`, string literal unions | `string` | string, or `$utf16` |
| `number` | `float64` | number (written with `.0` or an exponent), or `$num` |
| `int` | `int64` | integer, or `$int` |
| `boolean`, `x is T` | `bool` | boolean |
| `pybytes` | `[]byte` | `$bytes` |
| `pypath` | `string` | `$path` |
| `void`, `undefined`, `None` | no result: `error` only | `null` (Python) or `$undefined` (JS) |
| `T[]`, `Array<T>`, rest parameters | `[]T` | array (Python tuples as `$tuple` are read too) |
| `T \| undefined`, `T \| null`, `x?: T` | `*T` (nil for none) | null or `$undefined` |
| `Record<string, T>` result | `*goany.Map[T]` (insertion-ordered) | object, in order |
| `Record<string, T>` parameter, object shapes, unions, anything else | `goany.Value` | any JSON, markers kept |
| `Promise<T>` | `T` (the wrapper is `async`) | as `T` |

A parameter with a literal default (`sep="-"`, `n = 4`, `True`) is the plain type: the
wrapper's signature carries the default. A parameter with another default (`None` aside,
which is `*T`) is a pointer, nil when the caller left it out, and `port.go` says what the
original's default is. A `Record` parameter is a `goany.Value` because `record` hands
structured parameters values of other shapes too, as callers may, and the port has to answer
what the original answers to them. A parameter the original changes in place is a pointer
(`*[]float64`, `*goany.Value`; a `*goany.Map` is changed through itself). A function that
prints takes `stdout *strings.Builder` last.

Every stub returns `(T, error)` or `error`, and panics with
`go-anything: not ported: <name>` until it is ported.

## Markers

JSON cannot express everything a call passes or returns. Such values travel as one-key
objects, the same in requests, answers, `cases.jsonl` and `--inputs`:

| Marker | Meaning | Written by | Go reads it as |
| --- | --- | --- | --- |
| `{"$undefined": true}` | JS `undefined`; a left-out argument; Python reads it as `None` | JS codec, generators, Python wrapper (`_MISSING`) | nil for `*T`; refused elsewhere |
| `{"$num": "NaN"}`, `"Infinity"`, `"-Infinity"`, `"-0"` | the floats JSON lacks | every codec | `float64` |
| `{"$int": "digits"}` | a Python int beyond 2^53 | Python codec | `int64` when it fits, else `TypeError` |
| `{"$float": "1.0"}` | a Python float with an integral value, so `1.0` and `1` stay apart | Python record driver | `float64` |
| `{"$utf16": [units]}` | a string with a lone surrogate | Python and JS codecs | `string` when the units are well-formed; else `TypeError` (a Go string cannot hold one) |
| `{"$bytes": [0..255]}` | `bytes`, `bytearray`, `Uint8Array` | Python and JS codecs, Go | `[]byte` |
| `{"$buffer": [..]}` | a Node `Buffer` | JS codec | `[]byte` |
| `{"$path": "text"}` | a `pathlib` path (`{"$path": {"$bytes": [..]}}` when it is not UTF-8) | Python codec, Go | `string` |
| `{"$tuple": [..]}` | a Python tuple | Python codec | a slice |
| `{"$set": [..]}` | a Python set (sorted) or a JS `Set` (in order) | Python and JS codecs | `goany.Value` |
| `{"$dict": [[k, v], ..]}` | a dict with keys that are not strings | Python codec | `goany.Value` |
| `{"$map": [[k, v], ..]}` | a JS `Map` | JS codec | `goany.Value` |
| `{"$bigint": "digits"}` | a JS `BigInt` | JS codec | `goany.Value` |
| `{"$date": "ISO"}` | a JS `Date` (`"Invalid"` for an invalid one) | JS codec | `goany.Value` |
| `{"$typed": {"kind", "values"}}` | a JS typed array other than `Uint8Array` | JS codec | `goany.Value` |
| `{"$object": {..}}` | a JS object whose own keys look like a marker | JS codec | `goany.Value` |
| `{"$object": "Class", "attrs": {..}}` | a Python object by its `__dict__` (a dataclass is rebuilt from it) | Python codec | `goany.Value` |
| `{"$datetime"}`, `{"$date"}`, `{"$time"}`, `{"$timedelta"}`, `{"$decimal"}`, `{"$fraction"}`, `{"$uuid"}`, `{"$complex"}`, `{"$range"}` | standard-library values, by value | Python record driver | `goany.Value` |
| `{"$repr": "Type", "text": ".."}` | anything else Python, by its `repr` (without `text` when that holds an address) | Python codec | `goany.Value` |
| `{"$cycle": true}`, `{"$function": name}`, `{"$symbol": ..}`, `{"$regexp": ..}`, `{"$error": ..}` | what cannot cross at all, recorded so a difference shows | record drivers | `goany.Value` |

A float the port returns is written with a decimal point or an exponent (`1.0`, `1e+21`), so a
Python caller gets a `float` and not an `int`.

## cases.jsonl

One call per line, members in this order (rust-anything's, so either tool reads the other's
recordings):

```json
{"fn":"word_counts","args":["a a b ccc"],"kwargs":{"min_length":2},"ok":{"ccc":1},"post":true}
{"fn":"sort_in_place","args":[[3,1,2]],"ok":null,"post":true,"args_after":[[1,2,3]]}
{"fn":"shout","args":["hi"],"ok":"HI","post":true,"stdout":"hi\n"}
{"fn":"chunk","args":[[1,2],-1],"error":"ValueError: size must be positive","post":true}
{"fn":"divide","args":[1,0],"error":"division by zero","error_type":"RangeError","post":true}
```

- `fn`, `args` (as given to the call), `kwargs` (Python keyword arguments, when any).
- Exactly one of `ok` (the result, through the codec) and `error`. Python writes
  `"Class: message"`; TS/JS writes the message in `error` and the class in `error_type` (the
  constructor's name, else `name`; `Error` for a throw of something that is not an `Error`).
- `post: true`: the line holds what the call did besides returning. A line without it (an
  older recording) is compared by result only, and `diff` says so.
- `args_after` (every argument, through the codec) only when an argument changed;
  `kwargs_after` likewise for Python keyword arguments; `stdout` only when the call printed.
  `print`/`sys.stdout.write` in Python and `console.log`/`process.stdout.write` in JS are
  captured; standard error is not.
- Members this version does not know are kept, in order, after these.

`record --inputs <file.jsonl>` reads lines of the same codec: `{"fn": name, "args": [..]}`,
with `"kwargs": {..}` for Python only. Class lines (`class`, `ctor`, `calls`) are refused
until classes cross the bridge.

## recorded-from.json

```json
{
  "unit": "src/textkit/",
  "files": 3,
  "fingerprint": "8c1f0b3a2d4e5f60",
  "loosened": {"float_tolerance": null, "ignore_key_order": false, "messages": false},
  "cases": 612,
  "cases_hash": "0f1e2d3c4b5a6978",
  "generated": 612,
  "dropped": 0
}
```

`fingerprint` is FNV-1a 64 over the unit's files in path order (each file's path relative to
the repository, a 0 byte, its bytes, a 0 byte), taken before the recording ran: a later change
makes the recording stale. `cases_hash` is FNV-1a 64 over the first `cases` lines of
cases.jsonl, each with `\n`: an edited or removed line makes it altered; appended lines do
not. `loosened` is what the comparison allowed when it was recorded. `generated` counts the inputs
`record` ran; `dropped` the ones the original ended the run on (`gate` refuses a recording that
dropped any). Inputs the original ran too long on are neither recorded nor dropped. Which
inputs were left out, and why, is in `.go-anything/left-out.json` (`{"timed_out": [..],
"dropped": [..]}`, each `{"fn", "args", "why"}`).

## known-diffs.jsonl

Differences a person accepted, one per line, each with a non-empty `reason`:

```json
{"fn": "f", "args": [5], "actual": {"ok": 2}, "reason": "rounds half to even, as the spec says"}
{"fn": "total", "when": "int-beyond-i64", "reason": "Python ints are unbounded; int64 wraps"}
```

The first form accepts exactly that case giving exactly that `actual` (as `diff --json` prints
it); a different wrong result still fails. The second accepts every mismatch of `fn` whose
recorded result holds an int outside int64. An entry that no longer matches any mismatch is
listed as stale (`gate` fails on it). Lines starting with `//` are comments.

## The drivers

`record` and `diff` run a small driver in the original's runtime: `python3
.go-anything/driver.py <inputs.json> original|port ...` or `node .go-anything/driver.mjs ...`,
in the original's repository. The inputs file is `{"sources": [..], "cases": [{"fn",
"module", "args", "kwargs"}]}`. The driver writes to file descriptor 3, one JSON line each:
`{"start": i}` when case `i` starts (after its module is imported), then `{"i": i, "ok" |
"error" (+ "error_type"), "args_after", "kwargs_after", "stdout", "now": {..}}` (`now` is the
arguments after the call, changed or not, for showing a mismatch). A case that runs longer
than `GO_ANYTHING_CASE_TIMEOUT` seconds (10 by default) is stopped and left out of a recording,
or is a `no response` mismatch in `diff`; so is a case on which the process ends. A new driver
goes on with the next case.

## What a case is compared on

- Results: equal as JSON values, numbers as numbers, keys in order. `record
  --float-tolerance t` lets floats differ by `t` times the larger magnitude (absolute below
  1); `3` against `3.0` never passes on tolerance. `--ignore-key-order` compares objects as
  sets of keys.
- Errors: Python, the same class (with `--messages` the same text), or the bindings refusing
  an argument. TS/JS, a built-in class must be itself; a class of the original's own may come
  back as a plain `Error`; with `--messages` the message must be the same. A Go panic never
  agrees.
- Effects (lines with `post`): `args_after`, `kwargs_after` and `stdout` must be what the
  original left, whether the call returned or threw.

A mismatch is located at its channel (`return`, `throw`, `return vs throw`, `arguments after
the call`, `keyword arguments after the call`, `stdout`), the JSON path of the first
difference (`$.items[2].name`), and the kind (`value`, `type`, `missing key`, `extra key`,
`key order`, `length`, `error class`, `no response`), with the differing character for text.
Mismatches with the same function, channel, path (indices dropped) and kind share an id: the
first 8 hex digits of FNV-1a 64 over `fn \0 channel \0 path \0 kind`.

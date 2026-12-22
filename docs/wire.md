# The wire

How a call crosses from the original's runtime into a Go port module and back, and how
`record` and `diff` write and read what calls did. A call crosses as JSON (UTF-8), or, when
its arguments have the declared shape, as the compact bytes of the [binary wire](#the-binary-wire),
whose answer is the same. [Batches](#batches) take many values of one parameter once and run
the function over all of them per call.

## The C ABI

Every port module builds (`go-anything build`, which runs `go build -buildmode=c-shared`) into
`build/lib<name>.dylib` (`.so` on Linux, `<name>.dll` on Windows) exporting three symbols and
nothing else:

```c
char*   GoAnythingCall(const char* request, size_t len, size_t* out_len);
void    GoAnythingFree(char* answer);
int64_t GoAnythingWire(int64_t op, int64_t handle, const uint8_t* in, size_t len, uint8_t* out, size_t cap);
```

The first two are the JSON wire, described below; the third is the [binary wire](#the-binary-wire).

`request` is `len` bytes of JSON, not NUL-terminated. The answer is allocated with `malloc`,
its length written to `*out_len`; the caller copies it and hands the pointer back to
`GoAnythingFree`. A function call keeps no state between calls; the objects of a ported class
are the only state the library holds ([Classes](#classes)). The symbols are generated
(`main.go`); the dispatch tables are `wire.go`; the decoding and encoding is the `goany` package
copied into every port module (`goany/wire.go` for the binary wire, `goany/objects.go` too when
the unit has classes), and a unit with batches has a generated `batch` package.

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

## Classes

A class of the unit crosses the bridge unless the language plugin found a reason it cannot,
and then it stays in the original with that reason, as `class: <reason>` in `kept`: it inherits
from another class, has public attributes or fields, special methods, accessors, static or
async methods, a constructor or method with a parameter or result that cannot cross (in Python also
a keyword-only parameter, or a returned instance of a class of the file), or a method
that changes an argument or prints (a scenario's recording keeps what each step returned, not
what it did besides, so such a method could not be checked). `bridge --keep Name` keeps one by
hand.

In `port.go` a class is a Go type with a constructor and one method per method of the original:

```go
type Stack struct{ items []string }                       // the state the instances keep
func NewStack(capacity int64) (*Stack, error)              // the constructor: an error is the original's raise
func (s *Stack) Push(item string) (int64, error)           // a method, typed as a function is
```

The object lives in Go. The wrapper's class (`class Stack` in `__init__.py` and in `index.cjs`,
with the original's constructor and method signatures) holds only its handle, and these requests
go through the same `GoAnythingCall`:

| Request | Answer |
| --- | --- |
| `{"new": "Stack", "args": [..], "kwargs": {..}}` | `{"handle": 7}`, or `{"error"}` / `{"panic"}` as for a function |
| `{"class": "Stack", "method": "push", "handle": 7, "args": [..], "kwargs": {..}}` | `{"ok": ..}`, `{"error"}` or `{"panic"}` |
| `{"release": 7}` | `{"ok": null}`: the object is dropped (an unknown handle too) |
| `{"live": true}` | `{"ok": n}`: how many objects are held (`_live()` in Python, `__goAnythingLive()` in JS) |

A handle is an integer from 1, never reused while the library is loaded. A method call on a
released or unknown handle, or on an object of another class, answers `{"panic"}`. The wrappers
release a handle when the caller's object is collected: Python in `__del__` (at once when the
last reference goes, under CPython), JS through a `FinalizationRegistry` (when the garbage
collector gets to it). An object whose constructor failed holds no handle. Methods take no
`stdout` and no pointer parameters, and their answers carry no `args_after` or `stdout`.

## Types

`bridge` reads parameter and return types in the TS-like dialect the language plugins write
into `go-anything.json`, by the rules of rust-anything's `RType::from_ts`:

| Dialect | Go in `port.go` | On the wire |
| --- | --- | --- |
| `string`, string literal unions | `string` | string, or `$utf16` (`$codepoints` from Python) |
| `number` | `float64` | number (written with `.0` or an exponent), or `$num` |
| `int` | `int64` | integer, or `$int` |
| `pyint` (a Python `int` the port took as `*big.Int`, see [refresh](#refresh)) | `*big.Int`, any size; `T \| undefined` is nil for none | integer, or `$int` |
| `uint` (a Rust `u64` or `usize`, a Swift `UInt64` or `UInt`) | `uint64`, its whole range | integer, or `$int` |
| `boolean`, `x is T` | `bool` | boolean |
| `pybytes` | `[]byte` | `$bytes` |
| `pypath` | `string` (the name's bytes, UTF-8 or not) | `$path` |
| `void`, `undefined`, `None` | no result: `error` only | `null` (Python) or `$undefined` (JS) |
| `T[]`, `Array<T>`, rest parameters | `[]T` | array (Python tuples as `$tuple` are read too) |
| `T \| undefined`, `T \| null`, `x?: T` | `*T` (nil for none) | null or `$undefined` |
| `Record<string, T>` result, or a parameter the port typed (`typed`, see [refresh](#refresh)) | `*goany.Map[T]` (insertion-ordered) | object, in order; a parameter also reads `$dict` |
| `Record<string, T>` parameter, object shapes, unions, anything else | `goany.Value` | any JSON, markers kept |
| `Promise<T>` | `T` (the wrapper is `async`) | as `T` |

A parameter with a literal default (`sep="-"`, `n = 4`, `True`) is the plain type: the
wrapper's signature carries the default. A parameter with another default (`None` aside,
which is `*T`) is a pointer, nil when the caller left it out, and `port.go` says what the
original's default is. A `Record` parameter is a `goany.Value` because `record` hands
structured parameters values of other shapes too, as callers may, and the port has to answer
what the original answers to them; a port that wants the map types the parameter as
`*goany.Map[T]` and runs `refresh`, and a value of another shape is then refused by the
parameter's name. A parameter the original changes in place is a pointer
(`*[]float64`, `*goany.Value`; a `*goany.Map` is changed through itself). A function that
prints takes `stdout *strings.Builder` last.

Every stub returns `(T, error)` or `error`, and panics with
`go-anything: not ported: <name>` until it is ported (`<Class>` for a constructor,
`<Class>.<method>` for a method).

## refresh

`refresh <module>` reads the signatures in `port/port.go` (with `go/parser`), updates the
manifest to them and regenerates `main.go`, `wire.go`, `goany/` and the wrapper; `port.go` is
never written. It reads three things a port may change:

- A parameter taken by pointer to its stub's type, when that type can change in place (a slice,
  `[]byte`, a `goany.Value`): the parameter goes into `mutates`, and the wrapper writes its value
  after the call back into the caller's object. A pointer to a string, number or boolean is an
  optional value instead (`T | undefined`): those cannot change in place in Python or JS.
- A last parameter `stdout *strings.Builder`: the function prints (`prints`).
- Another type: read back into the dialect by the table above (`int64` is `int`, `uint64` is
  `uint`, `[]T` is `T[]`, `*T` is `T | undefined`, `*goany.Map[T]` is `Record<string, T>`,
  `goany.Value` is `unknown`, and in a port of Python `*big.Int` is `pyint`). A parameter the port takes as a `*goany.Map[T]` (where `bridge`
  wrote `goany.Value`) is marked `"typed": true` in the manifest, so the wire decodes the argument
  into the map (rust-anything's refresh keeps the port's own `HashMap` parameter). A Go type the
  wire does not carry (`int`, `float32`, a struct) is refused, and so is a parameter added or
  removed: that changes the original's API, which `bridge --force` reads.

Constructors and methods are read the same way, except that they cannot print or change their
caller's arguments.

`refresh` also reads the index a port defines for a batch (`<Fn>Index`, see [Batches](#batches))
and records it in the manifest, and `refresh --batch function:param` adds a batch to a bridged
module; a batch the port cannot serve leaves the module as it was.

## The binary wire

rust-anything's `wire.rs` and `codegen_tswire.rs`, with a C ABI where it has napi-rs and PyO3.
A call crosses as compact bytes instead of JSON text, written and read by code `bridge` and
`refresh` generate per function on both sides: an encoder in the wrapper (`_w_<Fn>` in
`__init__.py`, `enc_<Fn>` in `index.cjs`) and a reader in `wire.go` (`wire<Fn>`), a writer of
the result in `wire.go` and a decoder in the wrapper (`_r_<Fn>`, `dec_<Fn>`).

Which functions: as the reference decides, every function that is synchronous, changes none of
its arguments, does not print and has no rest parameter (a function with effects answers with
more than a result). The others, and every class, keep the JSON wire. Every type of the table
above crosses, `goany.Value` included, except `uint` (its functions keep the JSON wire); bytes
and paths from Python only.

A call goes through the JSON wire instead, and gets exactly the answer it got before, when:

- an argument does not have the declared type at run time (a number for a `string`, a `bool` for
  an `int`, a list where a dict was declared, an int beyond int64, a string with a lone
  surrogate, a JS object of a class, a `Map`, a `BigInt`...); the encoder answers None or false;
- Go cannot read the bytes (the answer's status 3);
- the library was built from other signatures than the wrapper (the wrappers ask once for the
  library's wire table, op -2, and compare it with the one they were generated with) or before
  the binary wire existed (no `GoAnythingWire`);
- in JS, a call arrives while another is encoding (a getter that calls the port).

Bytes, little endian: an int64 or a float64 is 8 bytes, a boolean 1, a count or a length 4 (u32),
a string its length and its UTF-8 bytes (bytes Go holds that are not UTF-8 are written as U+FFFD
one by one, as `encoding/json` writes them on the JSON wire), a path its length and its name's
bytes (`os.fsencode`, so a name that is not UTF-8 keeps them). A list is its count and its items,
an optional value a presence byte (0 none, 1 a value) and the value, an ordered map its count and
its keys and values. A JS `int` crosses as a float64. A `goany.Value` is tagged:

| Tag | Value |
| --- | --- |
| 0 | undefined (`{"$undefined": true}` in Go) |
| 1, 2, 3 | null, false, true |
| 4 | an integer: int64 (from the wrappers) |
| 5 | a number: its JSON literal, as `json.dumps` or `String(n)` writes it, so the port reads the same literal |
| 6 | a string |
| 7 | an array: count, items |
| 8 | an object: count, then a key (string) and a value per member, in order |

What JSON cannot express crosses inside a value as the JSON wire's markers, which are objects:
NaN is `{"$num": "NaN"}` (tag 8, one member). The Python wrapper writes every value as `_enc`
would send it; the JS wrapper writes plain objects, arrays, numbers, strings, booleans, null and
undefined, and sends anything else through the JSON wire. A result that holds an object whose
only key is a marker goes through the wrapper's `_dec`/`dec`, as every JSON answer does.

An answer is a status byte and what follows: 0 the result, 1 an error's `"Class: message"`
(raised as on the JSON wire), 2 a panic's text (`GoPanic`), 3 "use the JSON wire".

`op` is a function's index in the wire table (the wired functions in manifest order), or:

| op | What |
| --- | --- |
| -1 | `in` is the 8-byte token of an answer that did not fit `out`: write it into this larger `out` |
| -2 | the wire table: `goany-wire/1`, a line per wired function, a line `;`, a line per batch class |
| -3 | make a batch: `in` is the class's index (u32) and its items; answers its handle (int64) |
| -4 | run batch `handle`: `in` is the other arguments; answers every item's result |
| -5 | rank batch `handle`: the other arguments and min (float64); answers indexes (u32 each) |
| -6 | release batch `handle` |
| -7 | how many batches are held (int64) |

The wrapper hands its own buffers with every call (`out` is 64 KiB, one per thread in Python): Go
writes the answer into `out` and returns its length. An answer larger than `out` is kept in Go,
`GoAnythingWire` returns minus its length and writes a token into `out`, and the wrapper fetches
it with op -1 and a buffer that large. Nothing is allocated for the caller to free, and a call
is one crossing. Python's ctypes releases the GIL during a call.

## Batches

rust-anything's `codegen_batch.rs` and `codegen_batch_native.rs`. `bridge --batch fn:param` (or
`refresh --batch` later) gives the wrapper a class `<Fn>Batch` (`ScoreBatch` for `score`):

```python
search = ScoreBatch(keys)       # the keys cross once and stay in Go
search.run(query)               # [score(k, query) for k in keys], in one call, on all cores
search.rank(query, 0.5)         # indexes of the keys whose score is at least 0.5, best first
```

```js
const search = new ScoreBatch(keys)
search.run(query)               // Float64Array
search.rank(query, 0.5)         // Uint32Array
```

What can be batched, with the reference's refusals: a function of the port that changes no
argument and does not print, is not async, whose batched parameter is a string, a number, an
int or a boolean and whose result is one of those. `run` takes the other parameters in order,
`rank` the same and `min` last (only for numeric results). Results: a Python list; in JS a
`Float64Array` for numbers, a `Uint8Array` for booleans, an array of strings. Items cross once:
strings as one joined UTF-8 text and each item's end offset (UTF-16 code units from JS, code
points from Python), numbers as float64s. An item of another type, or a string with a lone
surrogate, is refused when the batch is made (`TypeError`). The other arguments cross as for a
function, or as JSON when they do not fit, so a wrong one is refused with the JSON wire's
message.

`run` answers what calling the function once per item answers: every result, in order, or the
error of the first item (by index) that fails, as a loop stopping at the first error would. The
default index runs the port per item on a pool of `GOMAXPROCS` goroutines (rayon in the
reference; no allocator choice), each recovering its own panics. `rank` keeps the items whose
result is at least `min` (NaN never is) and orders them highest first, equal results in the
items' order, -0 below +0 (the total order of rust-anything's `total_cmp`).

A port prepares the items once by defining, in `port/port.go`:

```go
type ScoreIndex struct{ ... }
func NewScoreIndex(items []string) *ScoreIndex
func (x *ScoreIndex) Run(query string) ([]float64, error)
func (x *ScoreIndex) Rank(query string, min float64) ([]uint32, error) // optional
```

`bridge` and `refresh` find it, check its signatures and record it in the manifest (`"index":
"ScoreIndex"`, `"index_ranks": true`), and the generated `batch` package then runs it instead
of the default index. The manifest's `batches` entries are `{"function", "param"}` plus those
two fields. A batch's items are released when the caller's object is collected (`__del__`, a
`FinalizationRegistry`); `_batches_live()` and `__goAnythingBatches()` count them.

`gate`'s `batch` check (rust-anything's `batch_check.rs`) holds every batch whose port defines
its own index to the per-item answers (a default index calls the port once per item, which the
recorded cases already check, so it is not checked twice): the recorded cases of the function grouped by their other
arguments (a case that threw is a batch of one and must throw an error that agrees, as diff
compares errors), rank at a min below, in the middle of and above the run's results, and fresh
items with the other arguments of recorded groups, compared with the port called once per item.
It runs the generated `batch` package in a program it writes into `<module>/.go-anything/` and
removes. `--held-out-seed` replays its fresh items. `diff` runs the same check on the recorded
cases only (no fresh items), prints a `Batch <Index> (<function>):` line per custom index, writes
`batches` in `--json` (hashed with `--redact`) and exits 1 when one fails.


## Markers

JSON cannot express everything a call passes or returns. Such values travel as one-key
objects, the same in requests, answers, `cases.jsonl` and `--inputs`:

| Marker | Meaning | Written by | Go reads it as |
| --- | --- | --- | --- |
| `{"$undefined": true}` | JS `undefined`; a left-out argument; Python reads it as `None` | JS codec, generators, Python wrapper (`_MISSING`) | nil for `*T`; refused elsewhere |
| `{"$num": "NaN"}`, `"Infinity"`, `"-Infinity"`, `"-0"` | the floats JSON lacks | every codec | `float64` |
| `{"$int": "digits"}` | an int beyond 2^53 | Python, Rust and Ruby codecs | `int64` or `uint64` when it fits, else `TypeError` |
| `{"$float": "1.0"}` | a Python float with an integral value, so `1.0` and `1` stay apart | Python record driver | `float64` |
| `{"$utf16": [units]}` | a string with a lone surrogate | Python and JS codecs, Go (`goany.UTF16String`) | `string` when the units are well-formed; else `TypeError` (a Go string cannot hold one) |
| `{"$codepoints": [code points]}` | a Python string with a high surrogate directly followed by a low one, which `$utf16` would read back as one character (`"\udc00\ud800\udc00"` and `"\udc00\U00010000"` stay apart); other lone-surrogate strings keep `$utf16`, so recordings made before stay valid | Python record driver and wrapper | `string` when it holds no surrogate; else `TypeError` |
| `{"$bytes": [0..255]}` | `bytes`, `bytearray`, `Uint8Array` | Python and JS codecs, Go | `[]byte` |
| `{"$buffer": [..]}` | a Node `Buffer` | JS codec | `[]byte` |
| `{"$path": "text"}` | a `pathlib` path (`{"$path": {"$bytes": [..]}}` when its name is not UTF-8) | Python codec, Go | `string` (the name's bytes) |
| `{"$tuple": [..]}` | a Python tuple | Python codec | a slice |
| `{"$set": [..]}` | a Python set (sorted) or a JS `Set` (in order) | Python and JS codecs | `goany.Value` |
| `{"$dict": [[k, v], ..]}` | a dict with keys that are not strings, or hold a lone surrogate | Python codec | `goany.Value`; a typed `*goany.Map[T]` reads each key as a `string` (a lone surrogate is a `TypeError`) |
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

A class scenario is a line of its own: construct, then call methods in turn, with what each
step answered, the constructor first (`{"ok": true}` when it did not throw). A constructor that
throws ends the scenario: `results` then holds that one step.

```json
{"class":"Stack","ctor":[1],"calls":[{"args":["a"],"method":"push"},{"args":["b"],"method":"push"}],"results":[{"ok":true},{"ok":1},{"error":"OverflowError: stack is full"}]}
{"class":"LruCache","ctor":[0],"calls":[{"args":[],"method":"keys"}],"results":[{"error":"capacity must be at least 1","error_type":"RangeError"}]}
```

`record` generates at least 20 scenarios per class (as many as `--cases`): constructor
arguments that fit, then 1 to 12 calls of methods picked at random, a string argument often
reusing a string seen earlier in the scenario so that `set(k)` meets `get(k)`
(rust-anything's `scenarios`, with its seeds: on its classes fixture, the 200 `TextStats`
scenarios `record` writes by default are the same lines, byte for byte, as in rust-anything's
`demo/fixtures/classes-rs/cases.jsonl`).

`record --inputs <file.jsonl>` reads lines of the same codec: `{"fn": name, "args": [..]}`,
with `"kwargs": {..}` for Python only, and `{"class": name, "ctor": [..], "calls":
[{"method": name, "args": [..]}, ..]}` for a scenario.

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
  "dropped": 0,
  "file_sha256": {"src/textkit/index.ts": "e3b0c442...", "src/util.ts": "9f86d081..."},
  "runtime": {"program": "node", "version": "v22.11.0"}
}
```

`fingerprint` is FNV-1a 64 over the unit's files and the repository files they import,
directly or not, in path order (each file's path relative to the repository, a 0 byte, its
bytes, a 0 byte), taken before the recording ran: a later change to the unit or to a helper it
imports makes the recording stale. TS/JS follows relative imports, re-exports, `require` and
dynamic `import` (a type-only import is erased and not followed); Python follows `import a.b`,
`from a import b` and the relative forms, from the importing file's folder and from the
repository root. Nothing outside the repository, or under `node_modules`, `.git`,
`site-packages` or `__pycache__`, is followed. `files` counts all of them. `cases_hash` is FNV-1a 64 over the first `cases` lines of
cases.jsonl, each with `\n`: an edited or removed line makes it altered; appended lines do
not. `loosened` is what the comparison allowed when it was recorded. `generated` counts the inputs
`record` ran; `dropped` the ones the original ended the run on. `record` fails when it dropped
any and keeps the previous `cases.jsonl`, unless `--allow-dropped N` (or
`GO_ANYTHING_ALLOW_DROPPED=N`) allows up to N; `gate` then refuses a recording that dropped any.
Inputs the original ran too long on are neither recorded nor dropped. A Python input whose recorded line
would be over 64 MiB (`GO_ANYTHING_CASE_MAX_BYTES`) is dropped. Which
inputs were left out, and why, is in `.go-anything/left-out.json` (`{"timed_out": [..],
"dropped": [..]}`, each `{"fn", "args", "why"}`).

`file_sha256` is the SHA-256 of each file the fingerprint covers (as the original wrote it, a
block `enable` put there left out), by its path from the repository root, taken with the
fingerprint. A stale recording then names the files: `src/a.ts changed since it was recorded
(changed: util.ts (imported); added: src/c.ts; removed: src/b.ts)`, a file outside the unit marked
`(imported)`, at most five per kind and "N more" after that. A change that keeps the 64-bit
fingerprint is still stale. A recording made before `file_sha256` was kept has none and is judged by
its fingerprint, which says only that the unit changed. `runtime` is the program the original ran
under and the first line of its version banner (`node --version`, `python3 --version`, the C
compiler named by `CC` or `cc`, `ruby`, `java -version`, `php`, `dotnet`, `pwsh`, `swiftc`,
`cargo`). `diff` and `gate` add a note, not a failure, when they run under another: "the recording
was made under `node` (v22.11.0) and this run uses `node` (v24.1.0): a mismatch may come from the
runtime rather than the port". A recording without `runtime`, or a machine where the runtime does
not run, gets no note. Both fields are additive: older readers ignore them.

`instances` is for Python: the functions and methods whose results held an instance that the wrapper
does not give back as its class, with the classes: `{"pair": ["Pair"], "Box.size": ["Size"]}`, `{}` when
none did. The driver takes them from the live values, because `cases.jsonl` cannot tell: a named tuple is
a `$tuple` there, and a dict such as `{"$date": "2026-01-02"}` looks like a date. A recording without the
field was made before it was kept, or in another language; `gate` then reads the marks in `cases.jsonl`.

## known-diffs.jsonl

Differences a person accepted, one per line, each with a non-empty `reason`:

```json
{"fn": "f", "args": [5], "actual": {"ok": 2}, "reason": "rounds half to even, as the spec says"}
{"fn": "total", "when": "int-beyond-int64", "reason": "Python ints are unbounded; int64 wraps"}
```

The first form accepts exactly that case giving exactly that `actual` (as `diff --json` prints it);
a different wrong result still fails. The second accepts one difference of `fn`: the recorded result
holds an int outside int64, or the port refused such an int in the arguments (`OverflowError`, or
`TypeError: argument 'n': integer ... does not fit int64`). A port that took the argument and
answered wrong, panicked or gave no answer still fails, and so does every mismatch without such an
int. rust-anything's spelling, `int-beyond-i64`, is read too. `gate` asks for new entries by number
(`--accept-known-diffs N`), and for the number of cases when they accept more than a tenth of the
recording. An entry that no longer matches any mismatch is listed as stale (`gate` fails on it).
Lines starting with `//` are comments.

## The drivers

`record` and `diff` run a small driver in the original's runtime: `python3
.go-anything/driver.py <inputs.json> original|port ...` or `node [--node-arg ...]
.go-anything/driver.mjs ...`, in the original's repository. The inputs file is `{"sources":
[..], "cases": [{"fn", "module", "args", "kwargs"} or {"class", "module", "ctor", "calls"}]}`.
The driver writes to file descriptor 3, one JSON line each: `{"start": i}` when case `i` starts
(after its module is imported), then `{"i": i, "ok" | "error" (+ "error_type"), "args_after",
"kwargs_after", "stdout", "now": {..}}` (`now` is the arguments after the call, changed or not,
for showing a mismatch), or for a scenario `{"i": i, "results": [..]}`. The whole scenario is
one case for the time limit.

`bench` runs the same driver as `... bench <port> <min_ms>`: one process with the original and
the port loaded, which writes one line, `{"rows": [{"fn", "cases", "original_ns", "go_ns",
"speedup"}]}`. A function's arguments are decoded once, then whole passes over them are timed
until `min_ms` has passed on each side (async functions awaited, errors counted as calls); a
class's whole scenarios are timed the same way, its row named `class <Name>`. `bench` then runs
`diff` and adds `"failing": true` to each row whose recorded cases do not all match; `bench
--json` prints the rows, and every run leaves them in `.go-anything/bench.json` for `report` (a
run that fails removes the file first, so no earlier timings pass for its own). These are
rust-anything's fields, with `go_ns` for its `rust_ns`. A case that runs longer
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
- Class scenarios: as many steps as recorded, each agreeing as a result does (a value, or an
  error that agrees). Methods are compared on what they return; what an object holds shows
  through the calls after it.

A mismatch is located at its channel (`return`, `throw`, `return vs throw`, `arguments after
the call`, `keyword arguments after the call`, `stdout`, or `call N` for step N of a scenario:
`call 0` is the constructor, `call 3` the third method call; a step whose value differs is
preferred over two errors of other text, and agreeing steps that stop early are `length`), the
JSON path of the first
difference (`$.items[2].name`), and the kind (`value`, `type`, `missing key`, `extra key`,
`key order`, `length`, `error class`, `no response`), with the differing character for text.
Mismatches with the same function, channel, path (indices dropped) and kind share an id: the
first 8 hex digits of FNV-1a 64 over `fn \0 channel \0 path \0 kind`.

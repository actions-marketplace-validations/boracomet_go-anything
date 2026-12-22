# Types

`bridge` reads each exported function's types from the source and writes the port's signature in
`port/port.go` from them. This page lists, per language, what a source type becomes there, and which
types keep a function in its language, with the reason `bridge` gives. Back to the [README](../README.md).

The plugins write each type in one shared dialect, a TypeScript-like notation (`string`, `int`,
`number`, `string[]`, `string | undefined`, `Record<string, number>`), and `internal/codegen` maps that
dialect to Go. The mapping is the one in `internal/codegen/types.go`.

How to read the tables:

- **Port type** is the Go type of a parameter or result. A port function returns `(T, error)`, and the
  table gives the `T`. A function with no result returns `error` alone; one that prints also takes a
  `stdout *strings.Builder` parameter, which the wrapper prints for the caller.
- **`goany.Value`** means the value crosses as JSON as it is: objects, unions of different types and
  anything the mapping does not know. A parameter is a `goany.Value` when the source type is a
  dictionary or an object, because a caller may pass values of other shapes than the recorded ones.
- **`*goany.Map[T]`** is a dictionary a function returns. It keeps insertion order, because a Go `map`
  iterates in random order. A port may also take a dictionary parameter as one: change the stub's type
  and run `refresh`, which marks the parameter `typed`; a value of another shape is then refused by the
  parameter's name (see [wire.md](wire.md#refresh)).
- **Stays in the original** means the function keeps its language. The note is the reason `bridge`
  prints.
- A parameter with a default becomes a pointer (`*T`) when the source's default is not a literal the
  port can write, which in TypeScript is every parameter with a default. A plain literal default
  (`"-"`, `1`, `False`) stays a plain value, and the wrapper fills it in.

Two checks back the tables. `go test -run 'TestTypesMapToGo|TestParamTypes|TestLiteralDefaults'
./internal/codegen` tests the mapping rule by rule, and it passed on 2026-12-03 on the machine in STATUS.
Each row below was also checked by bridging a small fixture and reading the stub `bridge` wrote for it, on
the same day; the fixtures are described under each table.

## Python

Fixture: one module with one function per row, bridged with `bridge <dir> <file>.py`. The stubs read
`func TStr(a string) (string, error)` and so on, as written.

| Source type | Port type | Notes |
| --- | --- | --- |
| `str` | `string` | |
| `int` | `int64` | `*big.Int` once `port.go` says so and `refresh` ran: `record` tries integers outside `int64` |
| `float` | `float64` | |
| `bool` | `bool` | |
| `bytes` | `[]byte` | |
| `pathlib.Path` (`os.PathLike`) | `string` | the path's name: its text, or its bytes when they are not UTF-8 |
| `Optional[pathlib.Path]` | `*string` | |
| `List[str]`, `list[str]` | `[]string` | |
| `list[int \| None]` | `[]*int64` | |
| `Optional[int]`, `int \| None` | `*int64` | |
| `Dict[str, float]`, `dict[str, float]` | parameter `goany.Value`; result `*goany.Map[float64]` | |
| `dict[int, str]` | `goany.Value` | |
| `Tuple[int, int]` | `goany.Value` | |
| `Set[str]` | `goany.Value` | |
| `Union[int, str]`, `int \| str` | `goany.Value` | |
| `Literal["a", "b"]` | `string` | |
| `Any`, `object` | `goany.Value` | |
| `None` (a result) | no value: the function returns `error` alone | a function that prints also takes `stdout *strings.Builder` |
| `str = "-"`, `int = 1`, `bool = False` | `string`, `int64`, `bool` | a literal default: the caller's wrapper fills it in |
| `int = DEFAULT` (not a literal) | `*int64` | `nil` means the caller left it out |
| `int \| None = None` | `*int64` | |
| `*xs: int` | stays in the original | `*args` |
| `**kw: int` | stays in the original | `**kwargs` |
| `Callable[[int], int]` | stays in the original | takes or returns a function |
| `Iterator[int]`, a generator | stays in the original | "generator: returns a lazy iterator" |

A parameter with no hint takes the type of its default, else the plugin infers one from how the body
uses it. The demo `demo/py-textkit` overrides one inferred type with `bridge --exports`, because a Python
`float` and a Python `int` print differently, and the plugin had typed a value `number`. See
[pitfalls](pitfalls.md#a-go-float64-cannot-tell-an-int-from-a-float).

## TypeScript

Fixture: one file with one function per row, bridged with `bridge <dir> <file>.ts --lang ts`.

| Source type | Port type | Notes |
| --- | --- | --- |
| `string` | `string` | |
| `number` | `float64` | |
| `boolean` | `bool` | |
| `void` (a result) | no value: the function returns `error` alone | a function that prints also takes `stdout *strings.Builder` |
| `string[]`, `Array<string>`, `readonly string[]` | `[]string` | |
| `(string \| null)[]` | `[]*string` | |
| `string \| undefined`, `string \| null` | `*string` | |
| `'a' \| 'b'` | `string` | a union of string literals |
| `Promise<boolean>` | `bool` | the port is an ordinary function; a promise is not a Go value |
| `Record<string, number>` | parameter `goany.Value`; result `*goany.Map[float64]` | |
| `Map<string, number>` | `goany.Value` | |
| `{ x: number }` | `goany.Value` | |
| `string \| number` | `goany.Value` | |
| `unknown`, `any` | `goany.Value` | |
| `a?: number` | `*float64` | an optional parameter |
| `a: number = 1` | `*float64` | every TypeScript parameter with a default is a pointer |
| `...xs: string[]` | `*[]string` | a rest parameter, which the caller may leave out |
| `a?: string[]` | `*[]string` | |
| `(x: number) => number` | stays in the original | takes or returns a function |
| `RegExp` | stays in the original | takes or returns a RegExp |
| `Generator<number>` | stays in the original | a lazy iterator |

## JavaScript

Fixture: a `.js` file whose types come from JSDoc tags, bridged with `bridge <dir> <file>.js --lang ts`
(the same plugin as TypeScript reads the JSDoc).

| Source type (JSDoc) | Port type | Notes |
| --- | --- | --- |
| `{string}` | `string` | |
| `{number}` | `float64` | |
| `{boolean}` | `bool` | |
| `{string[]}` | `[]string` | |
| `{?number}` | `*float64` | a nullable value |
| `{number=}` | `*float64` | an optional parameter |
| `{...string}` | `*[]string` | a rest parameter, which may be left out |
| `{Object.<string, number>}` | `goany.Value` | |
| `{function(string): number}` | stays in the original | "calls its parameter `f`: a function value cannot cross the bridge" |
| `{RegExp}` | stays in the original | takes or returns a RegExp |

## Other types

- **Unsigned 64-bit integers** (a Rust `u64` or `usize`, a Swift `UInt64` or `UInt`) are `uint` in the
  dialect and `uint64` in the port, so a value above the `int64` range reaches it and comes back; the
  narrower unsigned types (`u32`, `UInt32`) fit `int64` and stay `int`.
- **JS string offsets**: a port of TS/JS code indexes strings in UTF-16 code units with the helpers of
  `goany` (`Units`, `IndexOf`, `LastIndexOf`, `SliceUnits`, `SliceText`, `ByteOffset`, `UTF16Offset`), and
  returns a substring that may cut a surrogate pair as a `goany.Value` from `goany.UTF16String`. `bridge`
  says so in a note when the unit works with string offsets.
- **A type `bridge` does not know** is a `goany.Value`: the value crosses as JSON, and the port answers
  what the original answers to it.
- **Classes**: a class with a public attribute stays in the original, with the reason `bridge` gives. A
  class whose attributes are private and whose members are methods crosses: the port has a constructor and
  its methods. See [how it works](how-it-works.md#what-bridge-decides).
- **Batches, the binary wire and the other languages' types** are not in this page, because they are not
  built. See [how it works](how-it-works.md#not-built-yet).

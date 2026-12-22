# Inputs and values

How `record` and `fuzz` choose the inputs they run, the `--inputs` file format, what
`record --messages` costs, and how values are written in a recording. The markers are listed in
full in [the wire](wire.md); the language type mappings are in [types](types.md).

## How `record` chooses inputs

`record <module>` runs every exported function on:

1. **Generated calls**: `--cases` per function (200 by default; `--count` is a hidden alias),
   drawn from each parameter's declared type. The seed comes from the function's name, so
   recording again draws the same calls.
2. **Traps**: semantic trap values of a parameter's type, one parameter at a time, the other
   arguments as in the first generated call. String parameters of a function in a file that uses
   regular expressions also get regex traps. A Python `int` parameter also gets 2^63, -2^63-1 and
   2^64, which an `int64` cannot hold. `record` prints how many cases came from the traps.
3. **Your inputs**: the lines of `--inputs <file>`, and with `--from-tests -- <command>` every call
   the original's own test suite makes to the unit's functions.
4. **Classes**: scenarios for each class, plus, for TS/JS and Python, the states `--explore-states`
   reaches.

In Python, a constant compared with `ord(c)` gives the characters around it, and an argument after a
left-out default is passed by name (`tail("a", limit=3)`).

A Python input whose recorded line would be over 64 MiB (`GO_ANYTHING_CASE_MAX_BYTES`), such as a string
padded to a width of 2147483647, is dropped: `record` lists it and fails unless `--allow-dropped`
accepts it.

`--cases 0` records nothing unless `--inputs` or `--from-tests` gives cases. When the string
argument of an `--inputs` line holds JSON (or base64 of JSON), `record` also makes calls with one
inner value changed.

`fuzz` draws from the same generator with a new seed each round (`--seed` for the first, later
rounds count up; `--time` keeps running rounds), or from your own program with
`fuzz --generator <command>`, which prints lines in the `--inputs` format. `--keep` appends the
mismatching cases (`--keep=all`: every fresh case) to `cases.jsonl`. `gate`'s held-out step draws
fresh calls from the built-in generator, plus recorded calls with one argument changed.

**Narrow the domain in the types.** A `string` parameter that reaches a regex or a parser gets
separators, emoji and half-strings, and the port must then match the original's parser on all of
them. Where the real domain is smaller, declare it (a string-literal union, a smaller type) and
add real data with `record --inputs`.

## The `--inputs` format

One JSON object per line (JSONL). Blank lines are skipped; a leading byte order mark is ignored.
A line that does not parse, is not an object or names something the unit does not have is
refused with `file:line` and the reason (a function the unit keeps in the original says so).

A function call:

```jsonl
{"fn": "slugify", "args": ["Héllo Wörld", "-"]}
{"fn": "slugify", "args": ["a b"], "kwargs": {"max_length": 8}}
```

- `fn` is the original's name of an exported function. `args` is required and is an array, one
  entry per parameter in order; a left-out optional parameter is `{"$undefined": true}`.
- `kwargs` is an object of argument names to values, only for languages with keyword arguments
  (Python, Ruby, ...; `null` and `{}` are always accepted). On another language a non-empty
  `kwargs` is refused with the list of languages that take it.

A class scenario: construct, then call methods in turn.

```jsonl
{"class": "Stack", "ctor": [2], "calls": [{"method": "push", "args": ["a"]}, {"method": "pop", "args": []}]}
```

- `class` names a class of the unit; `ctor` is the array of constructor arguments; `calls` is an
  array of `{"method": name, "args": [..]}`, each method must belong to the class.

Values JSON cannot hold are the markers below, in `args`, `kwargs`, `ctor` and `calls` alike.
`record` prints how many cases came from the file, and warns when one of them looks like personal
data or a key ([privacy](privacy.md#what-is-refused-or-redacted)).

## What `record --messages` costs

Without it, a thrown error matches on its class only (`TypeError`), and the verdict says how many
recorded errors were checked that way. With it the message must match too, in `diff`, `fuzz` and
`gate`, and the choice is saved in the manifest for every later check.

- Use it when callers read the message: shown to users, parsed, or part of the API.
- Its cost: every input on which the original throws now needs the same text from the port.
  Many throws come from the runtime, not the library (a regex engine's wording, `JSON.parse`
  positions), so the port must copy the engine's wording on inputs no caller sends.
- Narrow the domain first, then decide. `record --no-messages` goes back to classes only; it
  loosens the verdict, so only the user decides it.
- For C and Swift an error has no class: its text is compared whether or not the flag is given
  (`diff` reports `UncheckedMessages` 0 for them).

The other saved comparison settings work the same way: `--float-tolerance` (up to 1e-6 without
`--allow-large-tolerance`), `--ignore-key-order` and their `--no-` forms.

## How values are encoded

A recording (`cases.jsonl`) holds one call per line: `{"fn", "args", "ok": result}` or
`{"fn", "args", "error": message}` (TS/JS recordings add `error_type`),
with `kwargs`, `args_after`, `stdout` and `"post": true` when the call changed an argument or
printed. A class scenario line has `class`, `ctor`, `calls` and `results`. Values JSON cannot hold
are one-key objects (markers):

| Value | In the recording |
| --- | --- |
| `undefined` | `{"$undefined": true}` |
| `NaN`, `Infinity`, `-Infinity`, `-0` | `{"$num": "NaN"}`, `{"$num": "-0"}`, ... |
| a string with a lone surrogate | `{"$utf16": [code units]}` |
| an object that looks like a marker | `{"$object": {...}}` |

[The wire](wire.md) lists the rest (big integers, dates, maps, bytes and the other language
markers). Object keys keep their order. `go-anything cases <module> --stats` counts which markers
a recording uses, per function.

# json-server-go

[json-server](https://github.com/typicode/json-server) (MIT, commit `89a34a4`, 1.0.0-beta.15)
on its way to Go with go-anything's loop. This is the first stage: the four pure units of
`src/`, each bridged, recorded from Node, ported to Go and passing `gate`. The service, the
HTTP app and the lifted binary come after go-anything's whole-app flow (milestone M4); see
[What the next stage needs](#what-the-next-stage-needs).

| Folder or file | What it is |
| --- | --- |
| `where-operators-go`, `parse-where-go`, `matches-where-go`, `paginate-go` | the port modules of `src/where-operators.ts`, `src/parse-where.ts`, `src/matches-where.ts` and `src/paginate.ts`: `port/*.go` is the port, `cases.jsonl` what Node recorded, the rest is generated |
| `*-inputs.jsonl` | the extra inputs given to `go-anything record --inputs` |
| `exports/*.json` | the exports given to `go-anything bridge --exports` (see [What go-anything could not do](#what-go-anything-could-not-do)) |
| `DECISIONS.md`, `obligations-decisions.toml` | the two size decisions `gate` reads (ADR-001 for parse-where, ADR-002 for matches-where) |
| `check.sh` | rebuilds go-anything and the four modules, then runs `build`, `diff` and `gate` on each |
| `LICENSE-json-server` | json-server's MIT licence: the ports are derived from its code |

json-server itself is not copied here. The folder is laid out as the `go/` folder of a
json-server clone, which is where each module's `go-anything.json` (`"root": "../.."`) looks for
the original. `check.sh` makes that clone in a scratch folder (or takes one from
`JSON_SERVER_SRC`), exports commit `89a34a4` into it, installs dot-prop 10.1.0 (the version
json-server's lockfile pins, and the only package the four units load) and copies this folder in.

## The results

`check.sh` on 2026-12-03 (macOS arm64, Go 1.27.4, Node 26.8.1, fresh clone) printed:

```
json-server at 89a34a4:
  where-operators: 257/257 recorded cases match, gate passed
  parse-where: 394/394 recorded cases match, gate passed
  matches-where: 1428/1428 recorded cases match, gate passed
  paginate: 858/858 recorded cases match, gate passed
```

2,937 recorded cases in all, error messages compared (`record --messages`), and every check of
`gate` passed on each unit, held-out inputs included. This stage measures no speed and no memory:
four functions called one at a time across the JSON bridge say nothing about the server.

| Unit | Lines of TS | Lines of Go | Cases | From `--inputs` |
| --- | ---: | ---: | ---: | ---: |
| `where-operators` | 16 | 6 | 257 | 46 |
| `parse-where` | 54 (70 with `where-operators`) | 607 | 394 | 171 |
| `matches-where` | 70 (86 with `where-operators`) | 530 | 1,428 | 1,345 |
| `paginate` | 32 | 123 | 858 | 636 |

Lines of Go are what `gate`'s `size` check counts (no comments, no blank lines). parse-where and
matches-where are over the 3x plus 50 that `gate` allows by default and pass by a size decision
each, in `DECISIONS.md`: the original's lines do not count dot-prop, Node's query-string parser
or JavaScript's operators, and the ports carry them.

## How it was made

```sh
git clone https://github.com/typicode/json-server && cd json-server && git checkout 89a34a4
npm install --ignore-scripts && npm install --no-save --ignore-scripts dot-prop@10.1.0
go-anything bridge . src/<unit>.ts --exports exports/<unit>.json
go-anything record go/<unit>-go --inputs <unit>-inputs.jsonl --messages
# write go/<unit>-go/port/*.go
go-anything build go/<unit>-go
go-anything diff go/<unit>-go
go-anything gate go/<unit>-go
```

The inputs:

- `parse-where-inputs.jsonl`, `matches-where-inputs.jsonl` and `paginate-inputs.jsonl` start
  with rust-anything's inputs for the same units (`demo/real-world/json-server-rs/*-inputs.jsonl`)
  followed by its `test-inputs.jsonl`, the calls json-server's own tests make. The wire format is
  the same (`{"fn", "args"}`, plain JSON), so they are used as they are.
- Added here: `where-operators-inputs.jsonl` (the ten operators, near misses in case and
  spacing, prototype names), 101 parse-where queries (dot-prop's errors and `[]`, the array
  `length` traps, prototype names, Node's percent decoding, every form `Number()` reads) and 82
  matches-where calls (inherited `toString` and `constructor`, UTF-16 order against UTF-8 order,
  `String()` of numbers and arrays, final sigma, strings with lone surrogates, a string, number
  or `null` as the where object).

## What the ports had to carry

Each of these is a place where Go that looks like the TypeScript gives another answer, and a
recorded case says what Node does:

- **`new URLSearchParams(query)`** is not WHATWG decoding in Node: Node runs its own loop and
  decodes a name or value that holds a valid `%XX` with `querystring.unescape`, which tries
  `decodeURIComponent` and, where that throws, keeps the low byte of every UTF-16 unit and reads
  the bytes as UTF-8. `é%E9` is `��` (two replacement characters), not `é�`. The UTF-8 reader
  gives one U+FFFD per maximal ill-formed subpart, as Node does; Go's own conversion gives one
  per byte.
- **`Number(string)`**: JavaScript's whitespace (U+FEFF and the Unicode spaces) is trimmed, `""`
  is 0, `0x`, `0o` and `0b` are integers of any length rounded once, `Infinity` takes a sign,
  `5.` and `.5` are numbers, `1_000`, `0x` and `-0x10` are not. `strconv.ParseFloat` agrees on
  none of the edges, so it only runs after the syntax has been checked.
- **dot-prop 10.1.0's `setProperty`**: its path parser and error messages (`Invalid character 'x'
  in an index at position 3`, `Index was not closed`), `__proto__`, `prototype` and `constructor`
  dropping the whole path, indexes up to 1,000,000, and `[]` taking the previous segment back as a
  name with `parts.pop() || ''`, so `a.0[]` is `{"a":{"[]":...}}` (rust-anything's port writes
  `0[]` there). Writes go through what JavaScript would walk through: a function inherited from
  `Object.prototype` (`toString.x=1` changes nothing visible), a named property of an array
  (invisible in JSON), and an array's `length`, which throws `RangeError: Invalid array length`
  or, set to `[]`, empties the array and then throws `TypeError: Cannot create property '0' on
  number '0'`.
- **Objects list array-index keys first.** `b=1&2=2&1=1` is `{"1":...,"2":...,"b":...}`.
- **`<`, `<=`, `>`, `>=`** convert objects to strings first (an array joins its items, a
  function gives its source text), then compare two strings by UTF-16 code units and anything
  else as numbers, and every comparison with NaN is false. `"😀" > "￿"` is false in
  JavaScript and true in UTF-8 order.
- **`obj[key]`** reads a string's code units and `length`, an array's indexes, and what every
  object inherits from `Object.prototype`: `?toString:lt=g` matches every item, because
  `"function toString() { [native code] }" < "g"`. It throws `Cannot read properties of null
  (reading 'a')` on null and undefined, and `Object.entries` throws `Cannot convert undefined or
  null to object`.
- **`String(n)`** for `contains`: `1e+21`, `1e-7`, `0` for -0.
- **`toLowerCase()`** has full mappings and final sigma (`ΟΔΟΣ` ends in `ς`; `İ` is `i̇`), from
  `golang.org/x/text/cases`; a lone surrogate stays as it is.
- **`paginate`** runs on NaN and Infinity as JavaScript does (`perPage` 0.5 floors to 0 and gives
  `Infinity` pages), `slice` clamps negative and NaN offsets, and a string is sliced by UTF-16
  units, which can cut a surrogate pair: the half crosses back as `{"$utf16": [...]}`.

## What go-anything could not do

- **`bridge` refused all four units**, each for a reason worth fixing:
  - `JsonObject` (parse-where, matches-where) comes from `type-fest`. `bridge` does not read
    types from `node_modules`, so a library type is one it "cannot see through", though
    type-fest's `JsonObject` is plain data.
  - `isWhereOperator` returns `value is (typeof WHERE_OPERATORS)[number]`. A type predicate is a
    boolean whatever it names, but the type scan reads `WHERE_OPERATORS`, a value, as an unknown
    type.
  - `paginate<T>` is generic, and `bridge` keeps any export generic over a type parameter.
    rust-anything has `bridge --as-json T` for a type parameter the app only fills with data;
    go-anything's `bridge` has no equivalent yet.
  - The refusal says only `has no function or class that can cross the bridge (1 kept in the
    original)`; the reasons above had to be read out of the language plugin.

  Each unit was bridged with `--exports` and the exports in `exports/`, with the original's types
  kept except one: `paginate`'s `items` is `unknown` instead of `T[]`. `record` hands `items`
  values that are not arrays (strings, `null`, objects), and the original answers them (a string
  is sliced, `null` throws on `.length`, an object on `.slice`). As `T[]` the bindings would
  decode `items` as a `[]goany.Value` and refuse those 30 calls with their own `TypeError`, whose
  message is not the original's. rust-anything's port takes `items` as a JSON value too.
- **`record --from-tests`** is not built yet (M2 round 2), so json-server's own tests reach the
  recording only through the calls rust-anything harvested from them.
- **`gate`'s held-out inputs** add little where parameters are JSON values: for matches-where's
  two `JsonObject` parameters every input it generated was already recorded ("nothing new to
  try"), and parse-where gets a few dozen fresh and perturbed strings per run. The recorded
  traps above are what checks those ports.

## Known limits of the ports

None of these is reached by a recorded case or by the held-out inputs:

- matches-where reads only `Object.prototype`'s methods as inherited. A method of
  `Array.prototype`, `String.prototype` or `Number.prototype` (`map`, `trim`, `toFixed`) reads as
  undefined, where JavaScript reads a function, so `{"trim": {"ne": 1}}` on a string field would
  differ.
- matches-where treats a JavaScript object JSON cannot show (a `Map`, `Set`, `Date` or `BigInt`
  arriving as a marker) as an object with no keys; JavaScript compares a `Date` by its time.
- In Node, parse-where's writes through an inherited function (`toString.x=1`) stay on that
  function for the life of the process; the port forgets them. Nothing parse-where returns can
  show them.
- parse-where and matches-where each carry their own copy of `Number()` (`port/number.go`):
  every port module is its own Go module. When `service` is ported, the JavaScript helpers the
  units share may move to one module (rust-anything has `json-server-js`), and both size
  decisions are to be revisited then.

## What the next stage needs

- **`service`** (`src/service.ts`, the `Service` class over lowdb): it is built from a lowdb
  database and its writing methods are `async`, so the class stays in the original under today's
  rules.
  rust-anything bridged an adapter instead (`adapter/service-calls.ts`: run a list of Service
  calls on in-memory data, return every result and the data afterwards), which go-anything can
  bridge as a function today, with `--exports` while `bridge` cannot see through its types. The
  port then needs, beyond the four units: sort-on's ICU collation (`localeCompare`), inflection's
  singular and plural for embeds, dot-prop's `getProperty`, and the random ids of `randomId`
  (`randomBytes` of `node:crypto`), which a recording has to pin down: rust-anything's
  `record --pin-clock` (M2 round 2 here, not built yet) pins the clock and `Math.random`, not
  `randomBytes`, so its adapter numbers the ids instead.
- **`app`** (`src/app.ts`, `src/bin.ts`: tinyhttp's router, CORS, milliparsec's body parser,
  static files, the index page, the command line) needs M4: `app record --http` to record
  requests against the Node server, `front-door` and `wire` to route them to Go piece by piece,
  and `replay` to check them.
- **The lifted binary** needs M4's `lift`: one Go program with no Node, answering what the Node
  server answers on every recorded request.
- **The benchmark** (requests per second and idle memory against Node) needs the lifted binary
  and the recorded requests to drive it. No figure is claimed before then.

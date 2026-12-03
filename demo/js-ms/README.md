# js-ms: npm `ms` ported to Go

npm `ms` 2.1.3 turns `"2 days"` into milliseconds and a number of milliseconds back. Its whole
public API is one function, the CommonJS default export `ms(val, options)`; `parse`, `fmtShort`
and `fmtLong` are the internals that do the work. The task: make `ms` run in Go while `cli.js`,
a caller, prints exactly what it printed before, error messages included.

NOTICE: `index.js` is npm `ms` 2.1.3 (https://github.com/vercel/ms), © Vercel, Inc., under the
MIT License; `license.md` beside it is that license. `index.js` is unchanged.

## What is here

| | |
| --- | --- |
| `index.js`, `license.md`, `package.json` | The original, unchanged |
| `ms.js`, `exports.json` | The one-line adapter the port is bridged from (see below) |
| `cli.js` | A caller: one JSON call in, one JSON answer out, from the original or the port |
| `gen_inputs.mjs`, `inputs.jsonl` | The inputs given to `record --inputs` |
| `go/ms-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `go/DECISIONS.md`, `go/obligations-decisions.toml` | The size decision for JavaScript's runtime behavior |
| `check.sh` | Builds everything and runs every check, then a caller against both sides |

## The default export could not be bridged as it is

`bridge` reads the unit through the TypeScript/JavaScript plugin, which does not see a CommonJS
`module.exports = function` as an export. Its output on the original is:

```text
go-anything: unit index.js has no function or class that can cross the bridge (0 kept in the original)
```

Naming the export by hand with `--exports` (`"name": "default"`) bridges `index.js`, but the
generated wrapper then holds a binding named after the export, and `default` is a JavaScript
reserved word, so the wrapper does not parse:

```text
go-anything: node .../go/index-go/.go-anything/driver.mjs failed before the first case:
.../go/index-go/index.cjs:455
function default(val, options) {
         ^^^^^^^

SyntaxError: Unexpected token 'default'
```

`ms.js` is the bridge path around it: one line that exposes the package's own default export
under a name. It calls nothing else, and `gate`'s `size` and `coverage` checks follow the
`require` to `index.js`, so they measure the real function:

```js
module.exports = { ms: require("./index.js") };
```

Because that export is not a plain function declaration either, in-place switching is not
available for this unit; `enable` says so itself:

```text
go-anything: nothing to switch on in ms-go: ms: not a plain function declaration in ms.js, so callers keep the original
```

`check.sh` therefore compares a caller run against the package's default export with one run
against the port's wrapper (`MS_IMPL=go` in `cli.js`).

## How it was made

```sh
go-anything analyze .
go-anything bridge . ms.js --exports exports.json
node gen_inputs.mjs > inputs.jsonl
go-anything record go/ms-go --inputs inputs.jsonl --messages
# write go/ms-go/port/port.go
go-anything build go/ms-go
go-anything diff go/ms-go
go-anything gate go/ms-go
```

The parameter types are `any` (the package is plain JavaScript), so `record`'s generator cannot
guess that `val` is `"2 days"` or a number; on its own it recorded three trap calls. `gen_inputs.mjs`
writes the readme's calls, every unit and its spellings, numbers on both sides of every
formatting boundary, the `{long: true}` option and the values that throw. That is 3,073 of the
3,176 recorded cases. `record --messages` compares the thrown message as well as its class,
because `cli.js` prints both.

## What the port had to carry

`ms` is 111 lines because JavaScript's runtime does the work. `port.go` carries:

- `typeof` and JavaScript's truthiness over the values JSON can carry, including the markers for
  `undefined` and the floats JSON lacks.
- `Math.round`, which sends a half toward +∞ and keeps `-0` (`Math.round(-2.5)` is `-2`), where
  Go's `math.Round` goes away from zero.
- `String(number)`, ECMAScript's rule: `1e+21`, `1e-7`, `0` for -0, and fixed notation between
  those exponents, where `strconv.FormatFloat` picks other boundaries.
- `JSON.stringify` for the error message: its string escapes, `null` for NaN and the infinities,
  and object keys in JavaScript's own order (array indices ascending, then insertion order).
- The regular expression's `/i` without `u` folds only ASCII, so the port lowercases A-Z and
  matches the units case-sensitively; `\d` is ASCII; ` *` is U+0020 only.
- The 100-character limit is counted in UTF-16 units, so an emoji counts as two.

The port is 416 lines (3.7x the original's 112 lines counted through the import), over the limit
`gate` allows by default, so the unit has a size decision with its reason.

## How it was checked

On 2026-12-03, on macOS (arm64) with Node 26.8.1:

- `diff` matched 3,176 of 3,176 recorded cases, error messages included.
- `gate` passed every check: `size` at 3.7x under ADR-001, coverage 155 of the original's 157
  lines (the unreachable `default:` arm of the unit switch is the only miss), and held-out found
  no input it had not already generated.
- `check.sh` exited 0: `cli.js`, unchanged, printed the same bytes for 3,073 calls from the
  package's default export and from the Go port.

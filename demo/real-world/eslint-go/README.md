# eslint-go

[ESLint](https://github.com/eslint/eslint) 10.15.0 (tag `v10.15.0`, commit `a2101d9`, the
version rust-anything used) behind a Go front door, ported with go-anything's loop:
`eslint --no-config-lookup --rule ... --stdin` runs with the 90 ported rules are linted in Go,
byte-identical to ESLint (messages, locations, fixes, suggestions, `json` and `stylish` output,
exit codes); every other run goes to ESLint unchanged. It is the whole port rust-anything made
in `demo/real-world/eslint-rs`, written in Go from ESLint's JavaScript (none of rust-anything's
Rust is used); the first unit of this folder, ESLint's report side (`go/report-go`), stays as it
was.

ESLint is MIT licensed, Copyright OpenJS Foundation and other contributors
([`LICENSE-eslint`](LICENSE-eslint)). The Go in `linter-go` ports ESLint's code and the parts of
the packages it runs on: acorn 8.19.0 and acorn-jsx 5.3.2 (MIT), espree 11.2.0 and eslint-scope
9.1.2 (BSD-2-Clause), @eslint-community/eslint-utils 4.10.1 and @eslint-community/regexpp 4.12.4
(MIT), @eslint/plugin-kit's directive parser and eslint-visitor-keys 5.0.1 (Apache-2.0). Each Go
file names the JavaScript file it ports. No ESLint source, test or recorded case is copied here:
`scripts/setup.sh` and the scripts beside it regenerate them from a clone.

## Scope

In Go (see [`DECISIONS.md`](DECISIONS.md)):

- parsing: acorn, acorn-jsx and espree ported themselves (`linter-go/parser`), giving espree's
  tree, tokens, comments, ranges in UTF-16 units and its error messages
- `SourceCode`, the token store, the traverser with esquery selector ordering, `eslint-disable`,
  `-enable`, `-line`, `-next-line` directives with justifications and unused-directive reports
  and fixes, `/* eslint */` inline config, `/* global */` and `/* exported */`, the report
  translator, the fix loop (10 passes), `--fix-type`, `--quiet`, `--max-warnings`, rule option
  validation (an ajv subset with its defaults and messages)
- eslint-scope, ESLint's code path analysis, eslint-utils (`getStaticValue`, `ReferenceTracker`
  and the rest), regexpp's parser, validator and visitor, `ast-utils.js`
- the 64 rules of `eslint:recommended` and the same 26 others rust-anything chose
  ([`scripts/rules.txt`](scripts/rules.txt))
- the `json` and `stylish` formatters (with `--color`), the CLI's exit codes

In Node, as in rust-anything: config files, plugins, custom parsers and processors, the other
formatters, linting files named on the command line, `--fix`, caching, suppressions, parse
errors, config errors, the other 202 core rules, and rule options the port cannot reproduce
exactly (JavaScript regexes outside what the port's translators take, values `getStaticValue`
cannot compute exactly).

## Results

All run on 2026-12-04 on the machine named under Benchmark.

| Check | Result |
| --- | --- |
| Corpus | 11,149 CLI cases: 8,854 from ESLint's own RuleTester cases for the 90 rules, 896 real-file runs (448 files: ESLint's `lib/` and `bin/`, ms, Fuse.js, json-server; all 90 rules through `json --fix-dry-run` and `stylish`), 1,099 linter-core runs, 300 traps |
| Parser | equal to espree (tree, tokens, comments, parse errors with message and position) on all 240,280 inputs compared: every RuleTester `code` of all 292 rules' tests, the same texts cut short, under ES3 to ES2026, script, module, commonjs, JSX, globalReturn and impliedStrict, and the real files |
| Scope | eslint-scope's analysis equal on 26,561 of 26,561 inputs |
| Code paths | the enter, leave and code path event sequence and every segment graph equal to ESLint's `CodePathAnalyzer` on 26,663 of 26,663 inputs |
| Regex | regexpp's validation (message for message), callbacks and parse tree equal on 443,157 pattern results, 2,796 literals and 305 flag strings |
| eslint-utils, ast-utils | 0 differences from the JavaScript (2,472,774 `ast-utils.js` results; `getStaticValue` declines 1,240 values it cannot compute as V8 does) |
| `cmd/check` (every case in process) | 11,149 cases: 10,767 identical, 0 different, 382 sent to ESLint |
| `app replay --build` | **11,149/11,149, fallback 3.4% (383 cases): 10,766 runs answered fully in Go** |
| `gate eslint-stdin-go` | passes: 10,667/10,667 recorded `lintStdin` calls (every CLI run the port answers, apart from 100 traps), the wrapper's 29 lines all covered; held-out inputs off (ADR-007) |

rust-anything's numbers for the same port: 10,585 cases, fallback 3.6% (381), 10,204 answered in
Rust; `gate eslint-stdin-rs` on 10,192 calls.

What goes to ESLint, by the first thing the port does not take: `--rule` values ESLint itself
rejects (the traps) 295, parse errors 55, file names outside `.js`, `.mjs` and `.cjs` (or none)
8, dot-file and `node_modules` paths 6, inline config naming a rule not ported or giving it
options 5, `--help` and `--version` 2, other formats 2, `impliedStrict` 2, and one each of config
lookup, `ecmaVersion`, an invalid `--fix-type`, invalid options, an invalid severity, an unknown
rule and a rule not ported.

## Folders

| Folder | What it is |
| --- | --- |
| `app` | the front door made by `app front-door` and `app wire`: `units/eslint_stdin/` is the glue (reads stdin, lints with linter-go, hands the run with the bytes it read to ESLint on anything outside the port) |
| `linter-go` | the port (about 47,000 lines of Go without generated tables): `ast`, `parser`, `regexpp`, `scope`, `codepath`, `eslintutils`, `astutils`, `jsval`, `source`, `rule`, `linter`, `cli`, `rules/` (one file per rule, in seven group packages); `cmd/check` runs every recorded case in process, `cmd/bench` times it. [`MAP.md`](linter-go/MAP.md) maps every package to the JavaScript it ports and documents the rule API |
| `go/eslint-stdin-go` | `wrappers/eslint-stdin.js` (`lintStdin(args, text)`: ESLint's CLI on text) bridged and backed by linter-go |
| `go/report-go` | the first unit: `interpolate`, `applyFixes`, `formatStylish` (2,073/2,073, gate passes) |
| `wrappers` | that wrapper, copied into the clone by `scripts/setup.sh` |
| `scripts` | `setup.sh`, the corpus (`harvest-rule-tests.cjs`, `gen-real-inputs.cjs`, `gen-core-inputs.cjs`, `unit-inputs.cjs`), the comparison dumps of each package (`espree-dump.cjs`, `scope-dump.cjs`, `code-path-dump.cjs`, `regexpp-corpus.cjs`, `eslint-utils-dump.cjs`, `astutils-dump.cjs`) |
| `bench` | `cli.mjs` (one process per file, ESLint's CLI against the front door) and `inprocess-node.mjs` (ESLint's `cli.execute` warm in V8; `linter-go/cmd/bench` is the Go side) |

## Reproduce

```sh
scripts/setup.sh <work>
```

Record in four batches (one `app record` of all 10,849 inputs was killed by the system, see
below), each in its own folder with `node_modules` linked to `<work>/eslint-app/node_modules`,
then put the case files together in `<work>/eslint-app/go/app-cases` and merge the four
`go-anything.json` `recorded` lists and `go-anything.cases.json` `cases` maps:

```sh
cd <work>/recN && go-anything app record . --name eslint --inputs ../batch-N --normalize timestamps -- node node_modules/eslint/bin/eslint.js
```

Then:

```sh
cd linter-go && go run ./cmd/check -passed <work>/claimed.txt <work>/eslint-app/go/app-cases
node scripts/unit-inputs.cjs <work>/inputs.jsonl <work>/claimed.txt <work>/unit-inputs.jsonl
go-anything record go/eslint-stdin-go --count 0 --inputs <work>/unit-inputs.jsonl
go-anything gate go/eslint-stdin-go
(cd app && go build -o bin/eslint -ldflags "-X eslint/original.repo=<work>/eslint-app" .)
go-anything app replay <work>/eslint-app --build app/bin/eslint
ESLINT_WORK=<work> ./check.sh
```

`go/eslint-stdin-go/go-anything.json`'s `root` points at the clone relative to this worktree;
point it at `<work>/eslint` elsewhere. The benchmark (`names.txt`: the `real-json-` names of
`inputs.jsonl` whose lower-cased name is in `claimed.txt`, since `app record` lower-cases case
names):

```sh
node bench/cli.mjs <work>/eslint-app/node_modules/eslint/bin/eslint.js app/bin/eslint <work>/inputs.jsonl names.txt 3
node bench/inprocess-node.mjs <work>/eslint <work>/inputs.jsonl names.txt 20
(cd linter-go && go run ./cmd/bench <work>/inputs.jsonl names.txt 20)
```

## Benchmark

Apple M2 Pro (12 cores), macOS 27.0.1, Node 26.8.1, Go 1.27.4, run once each on 2026-12-04
with other sessions on the machine (1-minute load average 6.7 to 8.1 during the runs; `gate`
was running at the same time). All 441 real files the port answers (ESLint's `lib/` and `bin/`,
ms, Fuse.js with its `dist` bundles, json-server; 1 to 3,000 lines), all 90 rules on, `-f json
--fix-dry-run`.

| | ESLint | Go | Ratio |
| --- | ---: | ---: | ---: |
| CLI, one process per file (median of 3 per file), total | 68.30 s | 3.50 s | 19.5x |
| CLI, per file | | | median 22.9x, lowest 4.2x, highest 28.1x, none slower |
| in process (ESLint's `cli.execute` warm in V8 against `cli.Run`, median of 20 per file), total | 2,207 ms | 1,135 ms | 1.9x |
| in process, per file | | | median 1.38x, lowest 0.82x, highest 2.68x; 48 of 441 files slower in Go |
| the file ESLint took longest on (Fuse.js's `dist/fuse.js`, in process) | 284.9 ms | 112.1 ms | 2.5x |

Every CLI run printed the same bytes from both. Most of the CLI gap is Node starting and
loading ESLint. In process the port is 1.9x, against rust-anything's 3x on its machine: nothing
was tuned for speed yet, and each AST node is one struct of about 1 KB (ADR-004), so allocation
and garbage collection are most of the parser's time (the parser alone measured 3 to 7 ms per
70 to 90 KB file in CPU time, about espree's).

## What the port had to get right

- acorn uses one object for `local` and `exported` in `export {x}` (and `imported`/`local`), so
  ESLint's traverser visits it twice; the Go tree shares the pointer.
- `ForOfStatement.await`, template element ranges with the backtick and `${`, keywords used as
  property names typed `Identifier`, and RegExp literal values that are null only where V8
  cannot build them (the `Hrkt` script property in Node 26).
- Node writes a lone surrogate in a message to stdout as U+FFFD; the port's strings keep it as
  WTF-8 until the write.
- `String(number)`, `toPrecision` and radix conversion as V8 writes them, the JavaScript `\s`
  set, and the rules' JavaScript regex options translated to Go only where both engines agree.
- A test file's tester-level plugin must not drop its rule's cases (rust-anything's pitfall):
  only cases naming the plugin's rules are left out.

## Found in go-anything (not fixed here: `internal/` is out of this task's scope)

- `app record` of the 10,849 inputs in one process was killed (exit 137) after
  running for over 45 minutes (1.9 GB resident when last looked at) and wrote nothing: it keeps every case until the
  end. Recording in four batches into separate folders and merging the files worked.
- `bridge` kept `lintStdin` (a plain CommonJS function, `module.exports = { lintStdin }`) in the
  original, saying only "1 kept", with no reason; passing the export with `--exports` worked.
- `app wire` wrote the unit's `replace` path relative to the app folder's symlink rather than
  to the folder `go.mod` is in, and did not add the port's own dependency (`eslintgo`), so the
  front door did not build until both `replace` lines were written by hand.
- `app record` lower-cases case names (`real-json-Fuse-...` is stored as `real-json-fuse-...`),
  so a case can no longer be found by its input's name; a first bench run missed the 50 Fuse.js
  files that way.
- `gate`'s held-out check draws arbitrary `lintStdin(args, text)` inputs (`lintStdin([], "")`, a
  run with config lookup and no `--stdin`); the port answers only the stdin path (ADR-001) and
  refuses the rest, as the front door hands those runs to ESLint, so 88 of 100 held-out inputs
  "differ" by design. There is no way to give a unit its input domain; the gate was run with
  `--held-out-cases 0` (ADR-007).
- The front door's flag table had no `--fix-type`, `--format` or `--exit-on-fatal-error`
  although recorded cases use them; they were added by hand to `app/cli/cli.go`.

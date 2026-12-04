# Decisions: ESLint to Go

Original: ESLint 10.15.0 (tag `v10.15.0`, commit a2101d992ab8a5d49ab7c960e9f5f67707530703, the
version and commit rust-anything used), its production dependencies installed with `npm install
--omit=dev`, copied to `node_modules/eslint` of the app folder. `go/DECISIONS.md` holds the
first unit's size decision, which `gate` reads.

## ADR-001: Scope is the CLI's stdin path with flag-only config
Status: accepted (2026-12-04)
Context: as in rust-anything. ESLint's config is a JavaScript file that has to be evaluated, and
plugins, parsers and formatters are JavaScript modules loaded at run time. `--no-config-lookup`
with `--rule`, `--global` and `--parser-options` gives a complete config without a file, and
`--stdin` gives a file without file enumeration, ignore files or caching.
Decision: the front door lints in Go when the run is `--no-config-lookup ... --stdin` with only
the flags rust-anything's front door takes (`--rule`, `--global`, `--parser-options` with
`ecmaFeatures.jsx` and `globalReturn`, `-f json|stylish`, `--fix-dry-run`, `--fix-type`,
`--stdin-filename` (`.js`, `.mjs`, `.cjs` inside the working directory), `--quiet`,
`--max-warnings`, `--report-unused-disable-directives(-severity)`,
`--report-unused-inline-configs`, `--no-inline-config`, `--color`/`--no-color`,
`--exit-on-fatal-error`). Everything else goes to ESLint unchanged, with the stdin bytes the
front door already read.
Consequences: config files, plugins, custom parsers, processors, other formatters, file
arguments, `--fix`, caching, suppressions and parse errors stay in Node.

## ADR-002: Rule set
Status: accepted (2026-12-04)
Decision: the same 90 rules as rust-anything: the 64 of `eslint:recommended` and 26 widely used
ones (`scripts/rules.txt`). A run that enables another rule, or gives options the port does not
validate, goes to ESLint.

## ADR-003: A port of acorn and espree, not a third-party Go parser
Status: accepted (2026-12-04)
Context: rust-anything parsed with oxc and mapped its tree, tokens and ranges to espree's,
refusing 17 of 30,099 inputs. Go has no parser that produces espree's tree; esbuild's is
internal to its module and drops what ESLint reads (token types, comments, exact ranges).
Decision: port acorn 8.19.0, acorn-jsx 5.3.2 and espree 11.2.0 themselves (`linter-go/parser`),
working on UTF-16 code units as acorn does, with acorn's early errors and regexp validator.
Consequences: the parser equals espree on every input compared (240,280, parse errors and their
messages included), so nothing is refused for parsing differences; parse errors still go to
ESLint by ADR-001, as in rust-anything.

## ADR-004: One node struct for every ESTree type
Status: accepted (2026-12-04)
Decision: `linter-go/ast.Node` has one field per ESTree property (with separate fields where a
name is a list in one type and a node in another), pointers for identity, and
eslint-visitor-keys' child order. acorn's shared `local`/`exported` identifier is one pointer.
Consequences: rules read fields directly, as the JavaScript does; a node is about 1 KB, which
is most of the parser's allocation cost.

## ADR-005: Corpus
Status: accepted (2026-12-04)
Decision: ESLint's own RuleTester cases for the 90 rules as CLI runs
(`scripts/harvest-rule-tests.cjs`: options as `--rule`, globals as `--global`, `script` and
`commonjs` as `.cjs`, every fifth through `stylish`, invalid cases with an output through
`--fix-dry-run`; custom-parser cases, cases naming a test-only plugin's rule and one lone
surrogate left out; `languageOptions.ecmaVersion` dropped, as no CLI flag sets it), real files
(ESLint's `lib/` and `bin/`, ms 3.0.0-canary.1, Fuse.js v7.1.0, json-server v1.0.0-beta.3, all 90
rules, `json --fix-dry-run` and `stylish`), linter-core runs written for this port
(`scripts/gen-core-inputs.cjs`), and the tool's traps.
A tester that registers a test-only plugin keeps its other cases (rust-anything's pitfall: a
tester-level plugin had dropped whole rules).

## ADR-006: Equivalence bar
Status: accepted (2026-12-04)
Decision: byte-identical stdout, stderr and exit code, with the working directory as `[CWD]`.
Where a rule or a package cannot reproduce V8 exactly (a JavaScript regex option outside what
the translators take, a value `getStaticValue` cannot compute exactly), it declines and the
whole run goes to ESLint.

## ADR-007: Gate unit
Status: accepted (2026-12-04)
Context: `bridge` crosses synchronous functions that do not print; ESLint's `cli.execute` is
async and prints through `console`.
Decision: `wrappers/eslint-stdin.js` exports `lintStdin(args, text)`, which runs ESLint's
`bin/eslint.js` in a child process and returns `{ stdout, stderr, code }` with the working
directory as `[CWD]`. It is bridged as `go/eslint-stdin-go`, recorded on the CLI cases the port
answers, and backed by `linter-go`. `gate` runs with `--held-out-cases 0`: its held-out inputs
are arbitrary argument lists, almost all outside ADR-001's stdin path, which the port refuses
by design and the front door hands to ESLint; the recorded cases (every CLI run the port
answers) are the check.

## ADR-008: Not lifted
Status: accepted (2026-12-04)
Decision: as in rust-anything, the front door stays a front door: ESLint stays installed and
answers the runs outside ADR-001.

# Decisions: Prettier to Go

Original: Prettier 3.10.1 as npm ships it (`package.json` pins it; `npm ci` installs it into
`node_modules/prettier`), read from its source at tag `3.10.1` for the port. rust-anything's
`demo/real-world/prettier-rs` did the same on Prettier 3.6.2; its decisions are the starting
point, and where this port decided differently it says why.

## ADR-001: Headline numbers are the replay's fallback rate and the benchmark's match count
Status: accepted (2026-12-04)
Decision: the front door's fallback rate over the recorded CLI cases (every case replayed byte
for byte: stdout, stderr, exit code), and the benchmark: the 59 JS/TS files of rust-anything's
three real repositories, formatted by `prettier` and by the Go binary, one process per file.
Consequences: a file counts only when Go formats all of it.

## ADR-002: Whole-file fallback; a hand-written Go parser for JavaScript and TypeScript
Status: accepted (2026-12-04)
Context: rust-anything parsed with oxc. Go has no parser that gives typescript-estree's tree
with comments and exact ranges: esbuild's is internal to its module and drops what a formatter
needs, typescript-go's is internal too, tree-sitter's grammar recovers from errors Prettier
reports and its tree is not ESTree.
Decision: `port/js/parse` parses JavaScript and TypeScript into typescript-estree's ESTree (the
tree Prettier's `typescript` parser hands its printer, after Prettier's postprocess), checked
node by node against `prettier.__debug.parse`. Both `.js` and `.ts` files get that tree, as
rust-anything gave oxc's ESTree to both. Any syntax error or node the port does not cover sends
the whole file to Prettier.
Consequences: no mixed Go/JS output inside one file; a JavaScript file Prettier would parse
with Babel is printed from the TypeScript tree, which the corpus checks byte for byte.

## ADR-003: Port Prettier's code, no third-party formatter
Status: accepted (2026-12-04)
Decision: every printer is a port of Prettier's own `src/language-*` and `src/document`; the
parsers are ports of the packages Prettier bundles (postcss and its SCSS/Less/value/selector/
media-query parsers, remark-parse and its plugins, yaml and yaml-unist-parser, graphql-js,
Babel's JSON path), each with its licence beside the port.

## ADR-004: Corpus
Status: accepted (2026-12-04)
Decision: the real files of rust-anything's three repositories at the same tags (vercel/ms
3.0.0-canary.1, Fuse.js v7.1.0, json-server v1.0.0-beta.3), walked as its
`scripts/gen-inputs.mjs` walked them: 59 JS/TS files (the benchmark) and their 54 JSON,
Markdown, YAML, CSS and SCSS files; plus the 300 traps `app record` adds. Prettier's own
fixtures are not recorded (as in rust-anything, none is copied here): the ports test against
them during development (`scripts/expect.mjs`).
Consequences: the recorded corpus is far smaller than rust-anything's 17,224 cases, which
mostly were Prettier's fixtures with option variants; the claim here is about real files.

## ADR-005: Errors stay on Prettier, except the Babel errors the port is sure of
Status: accepted (2026-12-04), amended (2026-12-04)
Decision: an invalid option, a config file, an ignore file, a file under node_modules, and any
syntax error the port is not sure of: Prettier answers. The front door prints "No parser could
be inferred" itself (it needs no parser), and, since the amendment, two errors of Prettier's
babel parser (@babel/parser 8.1.0): "Unexpected character 'c'." (the tokenizer meets a
character no token starts with; thrown) and "Missing semicolon." (recorded, thrown once the
parse ends), with Prettier's `[error] file: SyntaxError: … (line:column)` line and
@babel/code-frame's frame, exit code 2, when no colors could apply.
Context: rust-anything left every error to Prettier. Here the 300 traps are mostly non-ASCII
text fed to a parser, so errors decide the fallback rate (16.5% before, 46 of the 68 cases one
of these two errors, 3 more real files a missing semicolon before `assert`).
How the port is sure: it already rests on "the port formats a text only when Babel reads it
and Prettier prints it the same". The text before the character (or the whole text), with a
semicolon put where each is missing, must be a text the port formats; Babel then reads it
without error, so the original's errors are those missing semicolons and the character. A word
Babel or one of Prettier's Babel plugins reads with what follows (`async`, `module`, `struct`,
`as`, …) next to a missing semicolon, `await` (module and script read it differently), a flow
pragma, `|>` and `%A` make the answer unsure. Checked on 14,316 cases made from Prettier's own
fixtures (`scripts/error-cases.mjs`, four seeds): 955 Babel errors answered, all identical; 0
cases where the port answers and Prettier does not.
Consequences: TypeScript's, postcss's and the JSON parsers' errors still go to Prettier (16 of
the traps).

## ADR-006: Equivalence bar
Status: accepted (2026-12-04)
Decision: byte-identical stdout, stderr and exit code (rust-anything's ADR-006).

## ADR-007: Allow `src/go/format.ts` a port up to 20,000x its lines
Status: accepted (2026-12-04)
Context: the unit is `src/go/format.ts`, a 4-line adapter that calls `format()` of the npm
package `prettier`. `gate`'s `size` check counts the lines of the unit and of the files it
loads inside the repository; Prettier is in `node_modules`, so it counts 4 lines, and any port
of format() is thousands of times larger. The real comparison: the port is about 45,000 to
55,000 lines of Go for the parts of Prettier it covers (src/document, src/main, src/common,
src/utilities and src/language-{js,css,yaml,graphql,markdown,json}: 35,463 non-blank lines of
JavaScript at tag 3.10.1) plus the parsers Prettier bundles and the port carries (a
JavaScript/TypeScript parser where Prettier uses typescript-estree over TypeScript's own
parser, postcss with its SCSS, Less, value, selector and media query parsers, yaml and
yaml-unist-parser, graphql-js, Babel's JSON path, remark-parse with its plugins): about 1x.
Decision: `gate` passes the `size` check for `src/go/format.ts` up to 20,000x its lines.
Consequences: the check guards nothing for this unit; the recorded cases, the ports' own tests
against Prettier and the replay of the CLI cases are what check it.

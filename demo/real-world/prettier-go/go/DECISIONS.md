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

## ADR-005: Errors stay on Prettier
Status: accepted (2026-12-04)
Decision: a syntax error, an invalid option, a config file, an ignore file, a file under
node_modules: Prettier answers. The one error the front door prints itself is "No parser could
be inferred", which needs no parser.

## ADR-006: Equivalence bar
Status: accepted (2026-12-04)
Decision: byte-identical stdout, stderr and exit code (rust-anything's ADR-006).

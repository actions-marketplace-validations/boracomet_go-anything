// Package port is the Go port of `lib/go/report.ts` (TypeScript/JavaScript): three pieces of
// ESLint 10.15.0's report side, in report.go: `interpolate` (lib/linter/interpolate.js),
// `SourceCodeFixer.applyFixes` (lib/linter/source-code-fixer.js) and the `stylish` formatter
// (lib/cli-engine/formatters/stylish.js with lib/shared/text-table.js), with the JavaScript they
// lean on: `in` and the prototypes, V8's sort, `+` and the relational operators, and Node's
// util.styleText and stripVTControlCharacters.
//
// ESLint is MIT licensed, Copyright OpenJS Foundation and other contributors (LICENSE-eslint).
// Text is handled in UTF-16 code units, as JavaScript holds it.
package port

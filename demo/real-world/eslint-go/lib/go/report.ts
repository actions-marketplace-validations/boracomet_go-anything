// The unit go-anything ports: three pieces of ESLint 10.15.0's report side (MIT,
// LICENSE-eslint), unchanged in lib/: `interpolate` (rule messages' {{placeholders}},
// lib/linter/interpolate.js), `SourceCodeFixer.applyFixes` (the fix pass,
// lib/linter/source-code-fixer.js) and the `stylish` formatter (lib/cli-engine/formatters/
// stylish.js with lib/shared/text-table.js). They are CommonJS and two of them are not
// top-level named functions, so this file names them for `bridge`. applyFixes' shouldFix is
// taken as a boolean: the function form is a callback, which stays in ESLint.
import { createRequire } from 'node:module'

const require = createRequire(import.meta.url)
const SourceCodeFixer = require('../linter/source-code-fixer.js')
const interpolateModule = require('../linter/interpolate.js')
const stylish = require('../cli-engine/formatters/stylish.js')

/** A rule message with its {{placeholders}} filled from data. */
export function interpolate(text: string, data: unknown): string {
  return interpolateModule.interpolate(text, data)
}

/** The fixes of the messages applied to the text: `{ fixed, messages, output }`. */
export function applyFixes(sourceText: string, messages: unknown, shouldFix: boolean): unknown {
  return SourceCodeFixer.applyFixes(sourceText, messages, shouldFix)
}

/** ESLint's default `stylish` output for lint results. */
export function formatStylish(results: unknown, data: unknown): string {
  return stylish(results, data)
}

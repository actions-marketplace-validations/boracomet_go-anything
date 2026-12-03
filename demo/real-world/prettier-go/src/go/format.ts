// The unit go-anything ports for the front door: Prettier's `format()` (src/index.js in
// Prettier's repository; `prettier` 3.10.1 from npm, MIT, LICENSE-prettier), as rust-anything's
// js-format-rs bridged it. The npm package is the original: `npm ci` in this folder installs it.
import { format as prettierFormat } from 'prettier'

/** Formats `text` as Prettier does for `options` (`filepath` picks the parser). */
export async function format(text: unknown, options: unknown): Promise<unknown> {
  return prettierFormat(text as string, options as any)
}

// The unit go-anything ports: Prettier's doc printer, `printDocToString` of src/doc.mjs (Prettier
// 3.10.1's `prettier/doc` as npm ships it, MIT, LICENSE-prettier), as rust-anything's
// doc-printer-rs bridged it from src/document/printer.js. The bundle exports the printer as a
// member of `printer`, which `bridge` does not see as a function, so this file names it.
import { printer } from '../doc.mjs'

/** Prints a doc as Prettier does: `{ formatted, cursorNodeStart?, cursorNodeText? }`. */
export function printDocToString(doc: unknown, options: unknown): unknown {
  return printer.printDocToString(doc as any, options as any)
}

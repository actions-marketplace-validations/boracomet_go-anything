// Package port is the Go port of `src/go/print-doc.ts` (TypeScript/JavaScript): Prettier
// 3.10.1's doc printer, `printDocToString` (src/document/printer/printer.js in Prettier's
// repository, bundled in src/doc.mjs), with what it runs: propagateBreaks and traverseDoc,
// the indentation and print-result helpers, InvalidDocError's messages, and getStringWidth
// with emoji-regex, narrow-emojis and get-east-asian-width (width.go, emoji.go).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
//
// Text is handled in UTF-16 code units, as JavaScript holds it: cursor positions count units,
// and a lone surrogate in a doc prints as it is.
package port

import (
	"print_doc_go/goany"
)

// PrintDocToString is the port of `printDocToString` (src/go/print-doc.ts:8). Like the
// original, it marks groups that hold a hard break `break: "propagated"` in the doc it is
// given, and keeps the marks made before an error.
func PrintDocToString(doc *goany.Value, options goany.Value) (goany.Value, error) {
	d := decode(*doc)
	out, err := printDocToString(d, decode(options))
	if d.changed() {
		*doc = d.encode()
	}
	if err != nil {
		return goany.Value{}, err
	}
	return out.encode(), nil
}

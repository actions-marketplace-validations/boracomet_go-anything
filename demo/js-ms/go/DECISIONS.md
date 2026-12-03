# Decisions

## ADR-001: Allow `ms.js` a port up to 5x its lines

Status: accepted (2026-12-03)

Context: npm `ms` 2.1.3 exports its one function as a CommonJS default export
(`module.exports = function`). go-anything's JS wrapper names its binding after the export, and a
binding called `default` is not a JavaScript identifier, so the port is bridged from `ms.js`, a
one-line adapter that exposes the same function under a name. `gate` counts the lines of the unit
and what it imports, so it measures `index.js` (111 lines) too: 112 lines in all. The function is
plain JavaScript, and the port carries what the Go standard library does not: `typeof`,
JavaScript's truthiness, `Math.round`'s tie toward +∞, ECMAScript's `String(number)`,
`JSON.stringify` with JavaScript's key order, the regex's ASCII-only `/i`, and the 100 UTF-16-unit
limit. The port is 413 lines (3.7x), over the 3x plus 50 that `gate` allows without a decision.

Decision: `gate` passes the `size` check for `ms.js` up to 5x the original's lines plus 50.

Consequences: A port over 5x still fails. The extra code is the JavaScript the original inherits
from its runtime, not a restatement of `ms`: every branch is recorded in `go/ms-go/cases.jsonl`
and the port has to reproduce it, error text included.

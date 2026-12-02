# Decisions

## ADR-001: Allow `src/parse-where.ts` a port up to 9x its lines
Status: accepted (2026-12-03)
Context: `parse-where.ts` is 54 lines (70 with `where-operators.ts`, which it imports) because three things do the work outside it: `new URLSearchParams(query)` as Node parses a string (its own loop in `internal/url.js`, then `querystring.unescape`, which falls back to `unescapeBuffer` and a UTF-8 decoder with replacement characters), `Number(string)`, and dot-prop 10.1.0's `parsePath` and `setProperty` (about 300 lines of JavaScript, with its error messages, its disallowed keys, `[]` and the array index limit). Go's standard library has none of them with these rules (`net/url` decodes `é%E9` differently, `strconv` reads `0x10` and `Infinity` differently), so the port carries them, and it is 607 lines of Go (8.7x), over the 3x plus 50 that `gate` allows without a decision.
Decision: `gate` passes the `size` check for `src/parse-where.ts` up to 9x the original's lines plus 50.
Consequences: A port over 9x still fails. rust-anything kept the same code in a shared crate (`json-server-js`) that its size check does not count; here it is in the port, where `gate`'s other checks (literals, runtime, panics) read it. When `service` is ported, the helpers it shares with this unit (Number(), dot-prop) may move to a shared module, and this decision is to be revisited then.

## ADR-002: Allow `src/matches-where.ts` a port up to 7x its lines
Status: accepted (2026-12-03)
Context: `matches-where.ts` is 70 lines (86 with `where-operators.ts`, which it imports) because JavaScript's operators do the work: `Object.entries` (array-index keys first), `obj[key]` on any value (with the TypeError for null and undefined, a string's code units, and what Object.prototype gives every object), the abstract relational comparison behind `<` and `<=` (ToPrimitive, then UTF-16 order or `Number()`), `===`, `String()` of numbers and arrays, and `toLowerCase()` with full mappings and final sigma. The port carries each of them, and it is 527 lines of Go (6.1x), over the 3x plus 50 that `gate` allows without a decision.
Decision: `gate` passes the `size` check for `src/matches-where.ts` up to 7x the original's lines plus 50.
Consequences: A port over 7x still fails. `Number()` is the same code as in the parse-where port (ADR-001); when `service` is ported, the helpers the three units share may move to a shared module, and both decisions are to be revisited then.

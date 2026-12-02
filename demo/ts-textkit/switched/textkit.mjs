// textkit, answered by the Go port.
//
// `go-anything enable` (milestone M2) will switch callers over by adding one removable block to
// the original `textkit.ts`. Until it exists, `run_switched.mjs` points cli.ts's import of
// `./textkit.ts` here, and the original file stays untouched.
import { createRequire } from "node:module";

const port = createRequire(import.meta.url)("../go/textkit-go/index.cjs");

export const { slugify, truncate, formatBytes, parseDuration } = port;

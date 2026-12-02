// Runs cli.ts, unchanged, with its import of `./textkit.ts` answered by the Go port.
//
//     node run_switched.mjs < examples.jsonl
import { registerHooks } from "node:module";

const original = new URL("./textkit.ts", import.meta.url).href;
const switched = new URL("./switched/textkit.mjs", import.meta.url).href;

registerHooks({
  resolve(specifier, context, nextResolve) {
    const resolved = nextResolve(specifier, context);
    return resolved.url === original ? { ...resolved, url: switched } : resolved;
  },
});

await import("./cli.ts");

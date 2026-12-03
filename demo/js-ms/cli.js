// A caller of ms, unchanged by the port.
//
// Reads one JSON call per line ({"fn": "ms", "args": [val] or [val, options]}) and prints one
// JSON answer per line: the number or string the function returned, or the error it threw. The
// wire markers docs/wire.md lists are turned back into the values they stand for.
//
// MS_IMPL picks what answers: unset or "original" calls the package's default export in
// index.js; "go" calls the Go port's wrapper in go/ms-go/index.cjs.
"use strict";

const impl = process.env.MS_IMPL === "go" ? require("./go/ms-go/index.cjs").ms : require("./index.js");

function plain(value) {
  if (Array.isArray(value)) return value.map(plain);
  if (value && typeof value === "object") {
    const keys = Object.keys(value);
    if (keys.length === 1) {
      const inner = value[keys[0]];
      if (keys[0] === "$undefined") return undefined;
      if (keys[0] === "$num") {
        return { NaN: NaN, Infinity: Infinity, "-Infinity": -Infinity, "-0": -0 }[inner];
      }
      if (keys[0] === "$float") return parseFloat(inner);
      if (keys[0] === "$int") return Number(inner);
    }
    const out = {};
    for (const key of keys) out[key] = plain(value[key]);
    return out;
  }
  return value;
}

// What a caller sees, in JSON: undefined and the floats JSON lacks travel as markers, and -0
// stays distinguishable from 0.
function show(value) {
  if (value === undefined) return { $undefined: true };
  if (typeof value === "number") {
    if (Number.isNaN(value)) return { $num: "NaN" };
    if (value === Infinity) return { $num: "Infinity" };
    if (value === -Infinity) return { $num: "-Infinity" };
    if (Object.is(value, -0)) return { $num: "-0" };
  }
  return value;
}

const lines = require("node:fs").readFileSync(0, "utf8").split("\n");
for (const line of lines) {
  if (line.trim() === "") continue;
  const call = JSON.parse(line);
  try {
    console.log(JSON.stringify(show(impl(...call.args.map(plain)))));
  } catch (error) {
    console.log(JSON.stringify({ error: error.name, message: error.message }));
  }
}

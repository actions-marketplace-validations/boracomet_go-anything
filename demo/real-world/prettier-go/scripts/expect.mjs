// Writes what Prettier 3.10.1 (this folder's node_modules/prettier) prints for files, as JSONL
// {name, filepath, options, input, output} (or {..., error}), for the ports' development tests.
//   node scripts/expect.mjs out.jsonl [--opt key=value]... <file or folder>...
// A folder is walked for files Prettier infers a parser for; `filepath` is the path as given.
// Options: numbers and booleans are parsed (--opt printWidth=40 --opt semi=false).
import fs from "node:fs";
import path from "node:path";
const prettier = await import(new URL("../node_modules/prettier/index.mjs", import.meta.url));
const [out, ...rest] = process.argv.slice(2);
const opts = {};
const roots = [];
for (let i = 0; i < rest.length; i++) {
  if (rest[i] === "--opt") {
    const [k, v] = rest[++i].split("=");
    opts[k] = v === "true" ? true : v === "false" ? false : /^-?\d+$/.test(v) ? +v : v;
  } else roots.push(rest[i]);
}
const files = [];
const walk = (p) => {
  const st = fs.statSync(p);
  if (st.isDirectory()) {
    for (const e of fs.readdirSync(p).sort()) if (!["node_modules", ".git", "__snapshots__"].includes(e)) walk(path.join(p, e));
  } else files.push(p);
};
roots.forEach(walk);
const lines = [];
let ok = 0, err = 0;
for (const f of files) {
  const info = await prettier.getFileInfo(f, { resolveConfig: false });
  if (!info.inferredParser || f.endsWith("format.test.js")) continue;
  const input = fs.readFileSync(f, "utf8");
  const options = { ...opts, filepath: f };
  try {
    const output = await prettier.format(input, options);
    lines.push(JSON.stringify({ name: f, filepath: f, parser: info.inferredParser, options, input, output }));
    ok++;
  } catch (e) {
    lines.push(JSON.stringify({ name: f, filepath: f, parser: info.inferredParser, options, input, error: String(e.message).split("\n")[0] }));
    err++;
  }
}
fs.writeFileSync(out, lines.join("\n") + (lines.length ? "\n" : ""));
console.log(JSON.stringify({ files: lines.length, formatted: ok, errors: err }));

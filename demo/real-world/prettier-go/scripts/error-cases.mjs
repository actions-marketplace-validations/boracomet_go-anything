// Writes syntax-error cases from Prettier's own fixtures, with what Prettier 3.10.1 (this
// folder's node_modules/prettier) answers for each, as JSONL {name, filepath, input, output}
// or {name, filepath, input, error} (error is the whole message: "… (line:column)" and the
// code frame). The ports' error tests (port/errors_test.go) read it.
//   node scripts/error-cases.mjs <prettier clone at 3.10.1> out.jsonl [seed]
//   node scripts/error-cases.mjs --app-cases go/app-cases out.jsonl.gz
//
// The second form writes the committed fixture port/testdata/error-cases.jsonl.gz: the same
// changes made to the recorded real JavaScript and TypeScript files under 8 KB (ms, Fuse.js,
// json-server; not Prettier's fixtures), with the seeds 1 to 8, gzipped.
//
// The cases: every file under tests/format/**/_errors_ (as it is), and every JavaScript, JSX
// and TypeScript fixture under tests/format/{js,jsx,typescript} three times, changed so that
// it may hold an error: a character no token starts with put at a point chosen from the file
// (emoji, U+0085, U+200B, a control character, punctuation and symbols outside ASCII), two
// lines joined into one (often a missing semicolon), and `with {` of import attributes
// written as `assert {`. The choices are seeded by the file's name (and the optional seed), so
// the output is the same on every run. Colors are off (stdout is a file, FORCE_COLOR unset).
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import zlib from "node:zlib";
const prettier = await import(new URL("../node_modules/prettier/index.mjs", import.meta.url));
const appMode = process.argv[2] === "--app-cases";
const [clone, out, seed = ""] = process.argv.slice(appMode ? 3 : 2);
if (!clone || !out) {
  console.error("usage: node scripts/error-cases.mjs <prettier clone> out.jsonl");
  process.exit(1);
}
delete process.env.FORCE_COLOR;
const formatDir = path.join(clone, "tests/format");
const files = [];
const sources = []; // {rel, text, errorFixture}
const walk = (p) => {
  for (const e of fs.readdirSync(p, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    if (e.name === "__snapshots__" || e.name === "node_modules") continue;
    const f = path.join(p, e.name);
    if (e.isDirectory()) walk(f);
    else if (e.name !== "format.test.js") files.push(f);
  }
};
if (appMode) {
  for (const f of fs.readdirSync(clone).sort()) {
    if (!/^real-.*\.toml$/.test(f)) continue;
    const rel = /"--stdin-filepath", "([^"]+)"/.exec(fs.readFileSync(path.join(clone, f), "utf8"))?.[1];
    if (!rel || !/\.(?:js|jsx|mjs|cjs|ts|mts|cts|tsx)$/.test(rel)) continue;
    const text = fs.readFileSync(path.join(clone, f.replace(/\.toml$/, ".stdin")), "utf8");
    if (Buffer.byteLength(text) > 8192) continue;
    for (let s = 1; s <= 8; s++) sources.push({ rel, text, seed: String(s), errorFixture: false });
  }
} else {
  walk(formatDir);
  for (const f of files) {
    const rel = path.relative(formatDir, f);
    const errorFixture = rel.split(path.sep).includes("_errors_");
    if (!errorFixture && !(jsLikeName(f) && /^(?:js|jsx|typescript)\//.test(rel))) continue;
    sources.push({ rel, text: fs.readFileSync(f, "utf8"), seed, errorFixture });
  }
}
function jsLikeName(f) {
  return /\.(?:js|jsx|mjs|cjs|ts|mts|cts|tsx)$/.test(f);
}

const rng = (seed) => {
  let h = crypto.createHash("sha256").update(seed).digest();
  let i = 0;
  return (n) => {
    if (i + 4 > h.length) {
      h = crypto.createHash("sha256").update(h).digest();
      i = 0;
    }
    const v = h.readUInt32LE(i);
    i += 4;
    return v % n;
  };
};
const chars = ["👍", "\u0085", "​", "\u0001", "©", "¿", "‽", "€", "→", "‍", "′", "·"];
const cases = [];
for (const { rel, text, seed, errorFixture } of sources) {
  const tag = appMode ? "@" + seed : "";
  if (errorFixture) {
    cases.push({ name: rel, filepath: rel, input: text });
    continue;
  }
  const r = rng(rel + seed);
  // A character no token starts with, at a point between two characters of the file.
  const at = r(text.length + 1);
  cases.push({ name: rel + tag + "#char", filepath: rel, input: text.slice(0, at) + chars[r(chars.length)] + text.slice(at) });
  // Two lines joined.
  const nls = [...text.matchAll(/\n/g)].map((m) => m.index).filter((i) => i < text.length - 1);
  if (nls.length > 0) {
    const i = nls[r(nls.length)];
    cases.push({ name: rel + tag + "#join", filepath: rel, input: text.slice(0, i) + " " + text.slice(i + 1) });
  }
  if (/\bwith\s*\{/.test(text) && /\b(?:import|export)\b/.test(text)) {
    cases.push({ name: rel + tag + "#assert", filepath: rel, input: text.replace(/\bwith(\s*\{)/g, "assert$1") });
  }
}

const lines = [];
let formatted = 0, errors = 0, skipped = 0;
for (const c of cases) {
  const info = await prettier.getFileInfo(c.filepath, { resolveConfig: false });
  if (!info.inferredParser) {
    skipped++;
    continue;
  }
  try {
    const output = await prettier.format(c.input, { filepath: c.filepath });
    lines.push(JSON.stringify({ ...c, parser: info.inferredParser, output }));
    formatted++;
  } catch (e) {
    if (!e.loc) {
      skipped++;
      continue;
    }
    lines.push(JSON.stringify({ ...c, parser: info.inferredParser, error: e.message }));
    errors++;
  }
}
const body = lines.join("\n") + "\n";
fs.writeFileSync(out, out.endsWith(".gz") ? zlib.gzipSync(body, { level: 9 }) : body);
console.log(JSON.stringify({ cases: lines.length, formatted, errors, skipped }));

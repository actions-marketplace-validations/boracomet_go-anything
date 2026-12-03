// Writes printDocToString inputs from real files: each file is turned into its doc by Prettier's
// own `__debug.printToDoc` (the doc `format()` prints), breaks are propagated as the printer
// would, group ids (symbols) become strings, and the doc is written with the printer's options.
// rust-anything's scripts/harvest-docs.mjs does the same on Prettier's tests/format fixtures;
// this one takes the files of the folders it is given, as Prettier would infer their parser, and
// from JavaScript and TypeScript files also their top-level chunks (runs of top-level
// statements up to about 1,500 characters, cut where a line at column 0 follows a blank line),
// each printed on its own, so long files give docs of a size a case file can hold.
//
// Usage: node harvest-docs.mjs <prettier package folder> <out.jsonl> <folder>...
import fs from "node:fs";
import path from "node:path";

const [prettierDir, out, ...roots] = process.argv.slice(2);
const prettier = await import(path.join(prettierDir, "index.mjs"));
const { traverseDoc } = (await import(path.join(prettierDir, "doc.mjs"))).utils;

const MAX_BYTES = 12 * 1024; // source files at most this long
const MAX_JSON = 48 * 1024; // docs at most this long as JSON
const LIMITS = { js: 520, mjs: 120, cjs: 60, ts: 420, md: 640, yml: 40, yaml: 10, json: 90, css: 4 };
const CHUNK_LIMITS = { js: 700, mjs: 120, cjs: 40, ts: 400 };
const CHUNK_CHARS = 1500;
const VARIANTS = [
  { printWidth: 40 },
  { printWidth: 120 },
  { useTabs: true },
  { tabWidth: 4 },
  { printWidth: 60, useTabs: true, tabWidth: 8 },
  { endOfLine: "crlf" },
];

function propagateBreaks(doc) {
  const visited = new Set();
  const stack = [];
  const breakParent = () => {
    const g = stack.at(-1);
    if (g && !g.expandedStates && !g.break) g.break = "propagated";
  };
  traverseDoc(
    doc,
    (d) => {
      if (d.type === "break-parent") breakParent();
      if (d.type === "group") {
        stack.push(d);
        if (visited.has(d)) return false;
        visited.add(d);
      }
    },
    (d) => {
      if (d.type === "group" && stack.pop().break) breakParent();
    },
    true,
  );
}

function toJson(doc) {
  const ids = new Map();
  const id = (s) => {
    if (!ids.has(s)) ids.set(s, `g${ids.size}`);
    return ids.get(s);
  };
  const rec = (d) => {
    if (typeof d === "string") return d;
    if (Array.isArray(d)) return d.map(rec);
    const o = {};
    for (const [k, v] of Object.entries(d)) {
      if (typeof v === "symbol") o[k] = id(v);
      else if (k === "n" && typeof v === "number" && !Number.isFinite(v)) o[k] = { $num: v > 0 ? "Infinity" : "-Infinity" };
      else if (k === "n" && v && typeof v === "object") o[k] = { ...v };
      else if (v && typeof v === "object") o[k] = Array.isArray(v) ? v.map(rec) : rec(v);
      else o[k] = v;
    }
    return o;
  };
  return rec(doc);
}

function* files(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    if (entry.name === "node_modules" || entry.name === ".git" || entry.name === "dist") continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) yield* files(full);
    else if (entry.isFile()) yield full;
  }
}

function chunks(text) {
  const pieces = text.split(/\n\n(?=\S)/);
  const out = [];
  let current = "";
  for (const piece of pieces) {
    if (current && current.length + piece.length > CHUNK_CHARS) {
      out.push(current);
      current = "";
    }
    current = current ? current + "\n\n" + piece : piece;
  }
  if (current) out.push(current);
  return out.length > 1 ? out : [];
}

const counts = {};
const chunkCounts = {};
const lines = [];
let skipped = 0;
let big = 0;
const all = roots.flatMap((root) => [...files(root)]);
for (const file of all) {
  const ext = path.extname(file).slice(1);
  if (!(ext in LIMITS)) continue;
  const text = fs.readFileSync(file, "utf8");
  if (text.trim() === "") continue;
  if (ext in CHUNK_LIMITS && text.length <= 64 * 1024) {
    for (const chunk of chunks(text)) {
      if ((chunkCounts[ext] ?? 0) >= CHUNK_LIMITS[ext]) break;
      if (await add(chunk, file, ext, chunkCounts)) continue;
    }
  }
  if ((counts[ext] ?? 0) >= LIMITS[ext] || text.length > MAX_BYTES) continue;
  await add(text, file, ext, counts);
}

async function add(text, file, ext, counts) {
  let doc;
  try {
    doc = await prettier.__debug.printToDoc(text, { filepath: file });
  } catch {
    skipped++;
    return false;
  }
  propagateBreaks(doc);
  const json = toJson(doc);
  const n = (counts[ext] ?? 0) + 1;
  const variant = n % 4 === 0 ? VARIANTS[(n / 4) % VARIANTS.length] : {};
  const options = { printWidth: 80, tabWidth: 2, useTabs: false, endOfLine: "lf", ...variant };
  const line = JSON.stringify({ fn: "printDocToString", args: [json, options] });
  if (line.length > MAX_JSON) {
    big++;
    return false;
  }
  counts[ext] = n;
  lines.push(line);
  return true;
}
fs.writeFileSync(out, lines.join("\n") + "\n");
console.log({ docs: lines.length, counts, chunkCounts, skipped, big, mb: (lines.join("\n").length / 1e6).toFixed(1) });

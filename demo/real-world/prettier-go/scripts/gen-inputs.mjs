// Writes the CLI cases `app record --inputs` takes: one case per real file, Prettier's CLI
// formatting it from stdin (`--stdin-filepath real/<repo>/<path>`), as rust-anything's
// scripts/gen-inputs.mjs did for its real repositories.
//   node scripts/gen-inputs.mjs <folder holding the repositories> <out.jsonl> [--js-only]
// The folder holds ms (3.0.0-canary.1), fuse (Fuse.js v7.1.0) and json-server
// (v1.0.0-beta.3), cloned at those tags. Walked like the reference: node_modules, dist, .git
// and (for code) docs are skipped, and so are minified files and lock files.
import fs from "node:fs";
import path from "node:path";
const [root, out, flag] = process.argv.slice(2);
const code = /\.(js|ts|mjs|tsx)$/;
const other = /\.(json|json5|md|ya?ml|css|scss|less|graphql)$/;
const files = [];
const walk = (d, inDocs) => {
  for (const e of fs.readdirSync(d, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) {
      if (!["node_modules", "dist", ".git"].includes(e.name)) walk(p, inDocs || e.name === "docs");
    } else if (e.name.endsWith(".min.js") || e.name === "package-lock.json") {
      continue;
    } else if (code.test(e.name) ? !inDocs : flag !== "--js-only" && other.test(e.name)) {
      files.push(p);
    }
  }
};
for (const repo of ["ms", "fuse", "json-server"]) walk(path.join(root, repo), false);
const used = new Set();
const name = (s) => {
  let n = s.replace(/[^A-Za-z0-9]+/g, "-").replace(/^-|-$/g, "").toLowerCase();
  let k = n, i = 2;
  while (used.has(k)) k = `${n}-${i++}`;
  used.add(k);
  return k;
};
const lines = files.map((p) => {
  const rel = "real/" + path.relative(root, p);
  return JSON.stringify({ name: name(rel), args: ["--stdin-filepath", rel], stdin: fs.readFileSync(p, "utf8") });
});
fs.writeFileSync(out, lines.join("\n") + "\n");
console.log(JSON.stringify({ files: lines.length, code: files.filter((f) => code.test(f)).length }));

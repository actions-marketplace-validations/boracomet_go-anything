// The benchmark: every case of inputs.jsonl formatted by Prettier's CLI and by the Go front
// door, one process per file each, from the current folder (run it from an empty folder so no
// config applies). Prints both total times and how many outputs are byte-for-byte the same.
//   node bench/cli.mjs <prettier/bin/prettier.cjs> <front door binary> <inputs.jsonl> [names.txt] [--runs N]
// As rust-anything's bench/cli.mjs, plus --runs (each tool's time is the best of N passes)
// and the count of cases the front door handed to Prettier (GO_ANYTHING_FALLBACK_LOG).
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
const argv = process.argv.slice(2);
let runs = 1;
const ri = argv.indexOf("--runs");
if (ri >= 0) { runs = +argv[ri + 1]; argv.splice(ri, 2); }
const [prettierCli, frontDoor, inputs, names] = argv;
const want = names ? new Set(fs.readFileSync(names, "utf8").split("\n").filter(Boolean)) : null;
const cases = fs.readFileSync(inputs, "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l)).filter((c) => !want || want.has(c.name));
const log = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "prettier-bench-")), "fallbacks.log");
const run = (cmd, args, c, env) => {
  const start = process.hrtime.bigint();
  const r = spawnSync(cmd, [...args, ...c.args], { input: c.stdin, timeout: 60_000, env: { ...process.env, ...env } });
  const ms = Number(process.hrtime.bigint() - start) / 1e6;
  if (r.status === null) throw new Error(`timeout ${c.name}`);
  return { ms, out: r.stdout.toString(), err: r.stderr.toString(), status: r.status };
};
let best = { node: Infinity, go: Infinity };
let same = 0;
const differ = [];
for (let pass = 0; pass < runs; pass++) {
  let node = 0, go = 0;
  same = 0;
  differ.length = 0;
  fs.writeFileSync(log, "");
  for (const c of cases) {
    const a = run(process.execPath, [prettierCli], c, {});
    const b = run(frontDoor, [], c, { GO_ANYTHING_FALLBACK_LOG: log });
    node += a.ms;
    go += b.ms;
    if (a.out === b.out && a.err === b.err && a.status === b.status) same++;
    else differ.push(c.name);
  }
  best = { node: Math.min(best.node, node), go: Math.min(best.go, go) };
}
const fallbacks = fs.readFileSync(log, "utf8").split("\n").filter(Boolean).length;
console.log(JSON.stringify({
  cases: cases.length,
  identical: same,
  fallbacks,
  prettier_ms: Math.round(best.node),
  front_door_ms: Math.round(best.go),
  speedup: +(best.node / best.go).toFixed(1),
  runs,
  differ,
}));

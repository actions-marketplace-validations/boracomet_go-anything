// node bench/cli.mjs <eslint bin/eslint.js> <front door binary> <inputs.jsonl> <names.txt> [runs]
//
// One process per file: ESLint's CLI against the front door, on the input cases named in
// names.txt (their args and stdin), each run `runs` times (default 3) in an empty working
// directory of its own; the median per file is kept. Every run's stdout, stderr and exit code
// must be the same bytes from both, or the bench stops.
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const [eslintBin, frontDoor, inputsFile, namesFile, runsArg] = process.argv.slice(2);
const runs = Number(runsArg || 3);
const wanted = new Set(fs.readFileSync(namesFile, "utf8").split("\n").filter(Boolean));
const cases = fs.readFileSync(inputsFile, "utf8").split("\n").filter(Boolean).map(l => JSON.parse(l)).filter(c => wanted.has(c.name));
const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "eslint-bench-"));
const env = { ...process.env };
delete env.FORCE_COLOR;
delete env.NO_COLOR;

function time(cmd, args, input) {
	const t = process.hrtime.bigint();
	const r = spawnSync(cmd, args, { input, cwd, env, maxBuffer: 1 << 28 });
	return { ms: Number(process.hrtime.bigint() - t) / 1e6, out: `${r.status}\n${r.stdout}\n${r.stderr}` };
}
const median = xs => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)];

let totalNode = 0;
let totalGo = 0;
const ratios = [];
for (const c of cases) {
	const node = [];
	const go = [];
	for (let i = 0; i < runs; i++) {
		const a = time(process.execPath, [path.resolve(eslintBin), ...c.args], c.stdin);
		const b = time(path.resolve(frontDoor), c.args, c.stdin);
		if (a.out !== b.out) {
			console.error(`different output: ${c.name}`);
			process.exit(1);
		}
		node.push(a.ms);
		go.push(b.ms);
	}
	totalNode += median(node);
	totalGo += median(go);
	ratios.push(median(node) / median(go));
}
ratios.sort((a, b) => a - b);
console.log(`${cases.length} files, ${runs} runs each, same bytes from both`);
console.log(`ESLint ${(totalNode / 1000).toFixed(2)} s, front door ${(totalGo / 1000).toFixed(2)} s, ${(totalNode / totalGo).toFixed(1)}x`);
console.log(`per file: median ${median(ratios).toFixed(1)}x, lowest ${ratios[0].toFixed(1)}x, highest ${ratios.at(-1).toFixed(1)}x, slower ${ratios.filter(r => r < 1).length}`);
fs.rmSync(cwd, { recursive: true, force: true });

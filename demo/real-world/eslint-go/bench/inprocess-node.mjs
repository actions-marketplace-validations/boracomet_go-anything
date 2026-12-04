// node bench/inprocess-node.mjs <eslint clone> <inputs.jsonl> <names.txt> [runs]
//
// In process: ESLint's own CLI (`lib/cli.js` execute, as bin/eslint.js runs it, output kept
// in memory) on each named case's args and stdin, warm in V8: every case runs `runs` times
// (default 20) after one warm-up pass over all of them, and the median per case is kept.
// The Go side is linter-go/cmd/bench, which runs cli.Run the same way.
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

const [clone, inputsFile, namesFile, runsArg] = process.argv.slice(2);
const runs = Number(runsArg || 20);
const require = createRequire(path.resolve(clone, "package.json"));
const cli = require("./lib/cli");
const wanted = new Set(fs.readFileSync(namesFile, "utf8").split("\n").filter(Boolean));
const cases = fs.readFileSync(inputsFile, "utf8").split("\n").filter(Boolean).map(l => JSON.parse(l)).filter(c => wanted.has(c.name));
const sink = () => {};
console.log = console.info = console.error = console.warn = sink;
const out = process.stdout.write.bind(process.stdout);
const median = xs => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)];

for (const c of cases) {
	await cli.execute(["node", "eslint", ...c.args], c.stdin);
}
let total = 0;
const per = [];
for (const c of cases) {
	const ts = [];
	for (let i = 0; i < runs; i++) {
		const t = process.hrtime.bigint();
		await cli.execute(["node", "eslint", ...c.args], c.stdin);
		ts.push(Number(process.hrtime.bigint() - t) / 1e6);
	}
	total += median(ts);
	per.push(`${c.name}\t${median(ts).toFixed(3)}`);
}
fs.writeFileSync(path.join(path.dirname(namesFile), "inprocess-node.tsv"), `${per.join("\n")}\n`);
out(`${cases.length} cases, median of ${runs}, total ${total.toFixed(0)} ms\n`);

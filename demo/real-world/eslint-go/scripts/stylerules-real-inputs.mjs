// Writes a real-file inputs file for one rule group: the runs of real-inputs.jsonl (as
// gen-real-inputs.cjs writes them) with the --rule value replaced by the group's rules at
// "error", keeping every n-th file so about <count> runs remain (json and stylish of each).
//
//   node stylerules-real-inputs.mjs <real-inputs.jsonl> <out.jsonl> <rule,rule,...> [count]
import fs from "node:fs";

const [input, output, ruleList, countArg] = process.argv.slice(2);
const rules = ruleList.split(",");
const count = Number(countArg || 100);
const ruleValue = JSON.stringify(Object.fromEntries(rules.map(r => [r, "error"])));
const all = fs.readFileSync(input, "utf8").trim().split("\n").map(l => JSON.parse(l));

// Group the runs by file (the name without the formatter part), keeping the file order.
const byFile = new Map();
for (const c of all) {
	const key = c.name.replace(/^real-(?:json|stylish)-/u, "");
	if (!byFile.has(key)) byFile.set(key, []);
	byFile.get(key).push(c);
}
const files = [...byFile.keys()];
const step = Math.max(1, Math.floor(files.length / Math.max(1, Math.floor(count / 2))));
const out = [];
for (let i = 0; i < files.length; i += step) {
	for (const c of byFile.get(files[i])) {
		const args = c.args.slice();
		const at = args.indexOf("--rule");
		args[at + 1] = ruleValue;
		out.push(JSON.stringify({ ...c, args }));
	}
}
fs.writeFileSync(output, out.join("\n") + "\n");
console.log(`${out.length} runs from ${Math.ceil(files.length / step)} files`);

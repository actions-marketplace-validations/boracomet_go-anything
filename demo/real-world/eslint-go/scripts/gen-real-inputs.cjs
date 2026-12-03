// node scripts/gen-real-inputs.cjs <rules.txt> <out.jsonl> <label>=<dir> ...
//
// Real files as CLI runs: every .js, .mjs and .cjs file under each folder (node_modules,
// .git and minified files left out) is linted with all the rules in rules.txt at "error",
// once through `-f json --fix-dry-run` and once through `stylish`. The file name given to
// `--stdin-filename` is `<label>/<path in the folder>`, so the source type follows the
// extension as it would in the project.
"use strict";

const fs = require("node:fs");
const path = require("node:path");

const [rulesFile, out, ...folders] = process.argv.slice(2);
const rules = fs
	.readFileSync(rulesFile, "utf8")
	.split("\n")
	.map(l => l.trim())
	.filter(l => l && !l.startsWith("#"));
const ruleArg = JSON.stringify(Object.fromEntries(rules.map(r => [r, "error"])));

function walk(dir, rel, acc) {
	for (const e of fs.readdirSync(dir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
		if (e.name === "node_modules" || e.name === ".git") {
			continue;
		}
		const p = path.join(dir, e.name);
		const r = rel ? `${rel}/${e.name}` : e.name;
		if (e.isDirectory()) {
			walk(p, r, acc);
		} else if (/\.(c|m)?js$/u.test(e.name) && !/\.min\.(c|m)?js$/u.test(e.name)) {
			acc.push([p, r]);
		}
	}
	return acc;
}

const lines = [];
for (const spec of folders) {
	const [label, dir] = spec.split("=");
	for (const [file, rel] of walk(dir, "", [])) {
		const text = fs.readFileSync(file, "utf8");
		const name = `${label}/${rel}`;
		const slug = name.replace(/[^A-Za-z0-9]+/gu, "-");
		const base = ["--no-config-lookup", "--rule", ruleArg, "--stdin", "--stdin-filename", name];
		lines.push(JSON.stringify({ name: `real-json-${slug}`, args: [...base, "-f", "json", "--fix-dry-run"], stdin: text }));
		lines.push(JSON.stringify({ name: `real-stylish-${slug}`, args: base, stdin: text }));
	}
}
fs.writeFileSync(out, `${lines.join("\n")}\n`);
console.log(`${lines.length} runs`);

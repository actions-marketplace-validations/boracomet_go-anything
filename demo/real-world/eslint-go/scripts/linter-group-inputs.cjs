// Writes CLI inputs (jsonl, as linter-record-cases.mjs reads them) that run only a group's
// rules at "error", from two sources:
//
//   real:     every case of real-inputs.jsonl with its --rule value replaced
//   fixtures: every .js/.cjs/.mjs file under ESLint's tests/fixtures (under 200 kB), json format
//
//   node linter-group-inputs.cjs <real|fixtures> <real-inputs.jsonl | eslint clone> <rules, comma separated> <out.jsonl>
"use strict";

const fs = require("node:fs");
const path = require("node:path");

const [mode, from, ruleList, out] = process.argv.slice(2);
const cfg = JSON.stringify(Object.fromEntries(ruleList.split(",").map(r => [r, "error"])));
const lines = [];

if (mode === "real") {
	for (const line of fs.readFileSync(from, "utf8").trim().split("\n")) {
		const c = JSON.parse(line);
		const args = [...c.args];
		args[args.indexOf("--rule") + 1] = cfg;
		lines.push(JSON.stringify({ ...c, args }));
	}
} else if (mode === "fixtures") {
	const root = path.join(from, "tests", "fixtures");
	const files = [];
	(function walk(d) {
		for (const e of fs.readdirSync(d, { withFileTypes: true })) {
			const p = path.join(d, e.name);
			if (e.isDirectory()) walk(p);
			else if (/\.(?:js|cjs|mjs)$/u.test(e.name)) files.push(p);
		}
	})(root);
	for (const f of files) {
		const stdin = fs.readFileSync(f, "utf8");
		if (stdin.length > 200000) continue;
		const name = "fx-" + path.relative(root, f).replace(/[^A-Za-z0-9]+/gu, "-");
		lines.push(JSON.stringify({
			name,
			args: ["--no-config-lookup", "--rule", cfg, "--stdin", "--stdin-filename", "fx/" + path.basename(f), "-f", "json"],
			stdin,
		}));
	}
} else {
	throw new Error("mode must be real or fixtures");
}
fs.writeFileSync(out, lines.join("\n") + "\n");
console.log(`${lines.length} inputs in ${out}`);

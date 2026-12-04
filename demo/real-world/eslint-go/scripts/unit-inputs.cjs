// node scripts/unit-inputs.cjs <inputs.jsonl> <claimed.txt> <out.jsonl>
//
// The gate unit's inputs: every CLI case the port answers (claimed.txt, written by
// `linter-go/cmd/check -passed`) as a `lintStdin(args, text)` call for `go-anything record
// --inputs`. Traps are not in inputs.jsonl, so only the corpus' own cases are used.
"use strict";

const fs = require("node:fs");

const [inputs, claimedFile, out] = process.argv.slice(2);
const claimed = new Set(fs.readFileSync(claimedFile, "utf8").split("\n").filter(Boolean));
const lines = [];
for (const line of fs.readFileSync(inputs, "utf8").split("\n")) {
	if (!line) {
		continue;
	}
	const c = JSON.parse(line);
	if (claimed.has(c.name)) {
		lines.push(JSON.stringify({ fn: "lintStdin", args: [c.args, c.stdin] }));
	}
}
fs.writeFileSync(out, `${lines.join("\n")}\n`);
console.log(`${lines.length} calls`);

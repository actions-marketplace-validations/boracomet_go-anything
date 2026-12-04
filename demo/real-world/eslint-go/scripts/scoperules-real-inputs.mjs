// Writes real-file inputs for the scoperules group: the cases of real-inputs.jsonl with the
// --rule value replaced by the group's rules at "error", keeping every <step>th file (json and
// stylish runs both).
//
//   node scoperules-real-inputs.mjs <real-inputs.jsonl> <out.jsonl> [step]
import fs from "node:fs";

const [input, output, stepArg] = process.argv.slice(2);
const step = Number(stepArg ?? 4);
const rules = ["no-class-assign", "no-const-assign", "no-ex-assign", "no-func-assign", "no-global-assign",
	"no-import-assign", "no-redeclare", "no-shadow-restricted-names", "no-undef", "no-unused-vars",
	"no-unassigned-vars", "no-shadow", "no-use-before-define"];
const ruleValue = JSON.stringify(Object.fromEntries(rules.map(r => [r, "error"])));
const cases = fs.readFileSync(input, "utf8").trim().split("\n").map(l => JSON.parse(l));
const files = [...new Set(cases.map(c => c.name.replace(/^real-(json|stylish)-/u, "")))];
const keep = new Set(files.filter((_, i) => i % step === 0));
const out = [];
for (const c of cases) {
	if (!keep.has(c.name.replace(/^real-(json|stylish)-/u, ""))) continue;
	const args = c.args.slice();
	const i = args.indexOf("--rule");
	args[i + 1] = ruleValue;
	out.push(JSON.stringify({ ...c, name: c.name.replace(/^real-/u, "real-scope-"), args }));
}
fs.writeFileSync(output, out.join("\n") + "\n");
console.log(`${out.length} cases`);

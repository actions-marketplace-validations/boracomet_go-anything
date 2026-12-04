// Records ESLint CLI runs as trycmd cases (<name>.toml with args and status.code, .stdin,
// .stdout, .stderr; the working directory written as [CWD]), like `go-anything app record`,
// for linter-go's cmd/check while the integrator's recording is not there.
//
//   node linter-record-cases.mjs <eslint bin/eslint.js> <inputs.jsonl> <out dir> [name regex] [rule list]
//
// With a rule list (comma separated), only cases whose --rule values name only those rules
// are recorded.
import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const [eslintBinArg, inputs, outDir, nameRe, ruleList] = process.argv.slice(2);
const eslintBin = path.resolve(eslintBinArg);
const allowed = ruleList ? new Set(ruleList.split(",")) : null;
const re = nameRe ? new RegExp(nameRe, "u") : null;
fs.mkdirSync(outDir, { recursive: true });
const cases = fs.readFileSync(inputs, "utf8").trim().split("\n").map(l => JSON.parse(l))
	.filter(c => !re || re.test(c.name))
	.filter(c => {
		if (!allowed) return true;
		for (let i = 0; i < c.args.length; i++) {
			let v = null;
			if (c.args[i] === "--rule") v = c.args[i + 1];
			else if (c.args[i].startsWith("--rule=")) v = c.args[i].slice(7);
			if (v === null) continue;
			for (const m of v.matchAll(/"?([a-z][a-z0-9-]*(?:\/[a-z0-9-]+)?)"?\s*:/gu)) {
				if (!allowed.has(m[1])) return false;
			}
		}
		return true;
	});

function tomlString(s) {
	return JSON.stringify(s).replace(/\\u007f/gu, "\\u007F");
}

function run(c) {
	return new Promise(resolve => {
		const base = fs.mkdtempSync(path.join(os.tmpdir(), "eslintgo-rec-"));
		const cwd = path.join(base, "cwd");
		fs.mkdirSync(cwd);
		const real = fs.realpathSync(cwd);
		const child = spawn(process.execPath, [eslintBin, ...c.args], { cwd, env: { PATH: process.env.PATH, HOME: process.env.HOME } });
		const out = [], err = [];
		child.stdout.on("data", d => out.push(d));
		child.stderr.on("data", d => err.push(d));
		child.on("close", code => {
			const redact = b => {
				let t = Buffer.concat(b).toString("utf8");
				for (const f of [real, cwd]) t = t.split(f).join("[CWD]");
				return t;
			};
			const name = c.name;
			fs.writeFileSync(path.join(outDir, name + ".toml"),
				`bin.name = "eslint"\nargs = [${c.args.map(tomlString).join(", ")}]\nstatus.code = ${code}\nfs.sandbox = true\n`);
			if (c.stdin !== undefined) fs.writeFileSync(path.join(outDir, name + ".stdin"), c.stdin);
			fs.writeFileSync(path.join(outDir, name + ".stdout"), redact(out));
			fs.writeFileSync(path.join(outDir, name + ".stderr"), redact(err));
			fs.rmSync(base, { recursive: true, force: true });
			resolve();
		});
		child.stdin.on("error", () => {});
		child.stdin.end(c.stdin ?? "");
	});
}

let next = 0;
async function worker() {
	while (next < cases.length) {
		await run(cases[next++]);
	}
}
await Promise.all(Array.from({ length: Math.max(2, os.cpus().length - 2) }, worker));
console.log(`recorded ${cases.length} cases in ${outDir}`);

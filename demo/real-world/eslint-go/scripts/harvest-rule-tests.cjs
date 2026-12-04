// node scripts/harvest-rule-tests.cjs <eslint clone> <rules.txt> <out.jsonl>
//
// Turns ESLint's own RuleTester cases for the rules in rules.txt into CLI runs for
// `go-anything app record --inputs`: each case becomes
// `eslint --no-config-lookup --rule {...} [--global ..] [--parser-options ..] --stdin
// --stdin-filename <name> [-f json|stylish] [--fix-dry-run]` with the case's code on stdin.
//
// The test files are loaded with RuleTester replaced by a recorder, so nothing is linted here.
// Left out, with the count printed: cases with a custom parser, cases whose tester or case
// configures plugins or settings (a CLI run cannot load a test-only plugin: ESLint would drop
// the whole run with "could not find plugin"), and code with a lone surrogate (stdin is UTF-8).
// Identical runs are written once.
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const Module = require("node:module");

const [clone, rulesFile, out] = process.argv.slice(2);
const root = path.resolve(clone);
const rules = fs
	.readFileSync(rulesFile, "utf8")
	.split("\n")
	.map(l => l.trim())
	.filter(l => l && !l.startsWith("#"));

let current = null;
class Recorder {
	constructor(config = {}) {
		this.config = config;
	}
	run(name, rule, tests) {
		current.push({ name, tester: this.config, tests });
	}
	static setDefaultConfig() {}
	static resetDefaultConfig() {}
	static getDefaultConfig() {
		return {};
	}
	static get describe() {
		return (_, f) => f();
	}
	static get it() {
		return (_, f) => f();
	}
	static get itOnly() {
		return (_, f) => f();
	}
	static only(t) {
		return t;
	}
}
const testerPaths = new Set(
	["lib/rule-tester/rule-tester.js", "lib/rule-tester/index.js"].map(p => path.join(root, p)),
);
const load = Module._load;
Module._load = function (request, parent, isMain) {
	let resolved;
	try {
		resolved = Module._resolveFilename(request, parent, isMain);
	} catch {
		// A package the tests import that is not installed (a TypeScript or Babel parser, a
		// fixture parser): a stand-in, so its cases are counted as custom-parser cases.
		if (!request.startsWith(".")) {
			return { missingPackage: request, parse() {}, parseForESLint() {} };
		}
		return load.apply(this, arguments);
	}
	if (testerPaths.has(resolved)) {
		const real = load.apply(this, arguments);
		return real && real.RuleTester ? { ...real, RuleTester: Recorder } : Recorder;
	}
	return load.apply(this, arguments);
};

const loneSurrogate = /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/u;
const skipped = {};
const skip = why => {
	skipped[why] = (skipped[why] || 0) + 1;
};
const seen = new Set();
const lines = [];

function mergeLanguageOptions(a = {}, b = {}) {
	return {
		...a,
		...b,
		parserOptions: { ...(a.parserOptions || {}), ...(b.parserOptions || {}) },
		globals: { ...(a.globals || {}), ...(b.globals || {}) },
	};
}

for (const ruleName of rules) {
	current = [];
	const file = path.join(root, "tests/lib/rules", `${ruleName}.js`);
	require(file);
	let index = 0;
	for (const run of current) {
		const tester = run.tester || {};
		for (const kind of ["valid", "invalid"]) {
			for (const raw of run.tests[kind] || []) {
				const t = typeof raw === "string" ? { code: raw } : raw;
				const n = index++;
				if (typeof t.code !== "string") {
					skip("no code");
					continue;
				}
				const lo = mergeLanguageOptions(tester.languageOptions, t.languageOptions);
				if (lo.parser || t.parser || tester.parser) {
					skip("custom parser");
					continue;
				}
				// A tester that registers a test-only plugin keeps all its cases; only those that
				// name one of the plugin's rules (in an inline config) cannot run from the CLI.
				const plugins = Object.keys({ ...(tester.plugins || {}), ...(t.plugins || {}) });
				if (plugins.some(p => t.code.includes(`${p}/`))) {
					skip("uses a test plugin's rule");
					continue;
				}
				if (tester.settings || t.settings) {
					skip("settings");
					continue;
				}
				if (loneSurrogate.test(t.code)) {
					skip("lone surrogate");
					continue;
				}
				const conf = ["error", ...(t.options || [])];
				const args = ["--no-config-lookup", "--rule", JSON.stringify({ [run.name]: conf })];
				for (const [g, v] of Object.entries(lo.globals || {})) {
					const writable = v === true || v === "writable" || v === "writeable";
					args.push("--global", writable ? `${g}:true` : g);
				}
				// languageOptions.ecmaVersion has no CLI flag (parserOptions.ecmaVersion is
				// ignored by ESLint 10), so every run is recorded at the default, "latest".
				const po = { ...(lo.parserOptions || {}) };
				delete po.ecmaVersion;
				delete po.sourceType;
				if (Object.keys(po).length) {
					args.push("--parser-options", JSON.stringify(po).replace(/^\{|\}$/gu, ""));
				}
				const st = lo.sourceType;
				let filename = st === "script" || st === "commonjs" ? "x.cjs" : "x.js";
				if (typeof t.filename === "string" && /\.(c|m)?js$/u.test(t.filename) && !path.isAbsolute(t.filename)) {
					filename = t.filename.replace(/\.(c|m)?js$/u, st === "script" || st === "commonjs" ? ".cjs" : "$&");
				}
				args.push("--stdin", "--stdin-filename", filename);
				const stylish = n % 5 === 4;
				if (!stylish) {
					args.push("-f", "json");
				}
				if (kind === "invalid" && typeof t.output === "string" && t.output !== t.code) {
					args.push("--fix-dry-run");
				}
				const key = JSON.stringify([args, t.code]);
				if (seen.has(key)) {
					skip("duplicate run");
					continue;
				}
				seen.add(key);
				lines.push(JSON.stringify({ name: `rule-${run.name}-${kind[0]}${n}`, args, stdin: t.code }));
			}
		}
	}
}

fs.writeFileSync(out, lines.length ? `${lines.join("\n")}\n` : "");
console.log(`${lines.length} runs; left out: ${JSON.stringify(skipped)}`);

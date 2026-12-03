// Dumps espree's AST and eslint-scope's analysis of it, one JSON line per input, so the Go port
// of eslint-scope (linter-go/scope) can be compared on the same trees (ast.DecodeESTree reads
// the "ast" member).
//
// Inputs:
//   rules: the `code` of every RuleTester case in <eslint>/tests/lib/rules/*.js that runs on
//          espree (cases with a custom parser are skipped), with the languageOptions it uses;
//   lib:   every .js file of <eslint>/lib, as sourceType "commonjs";
//   real:  every .js/.mjs/.cjs file of the folders given (node_modules, dist, .git skipped), with
//          ESLint's default languageOptions for the extension (falling back to "script" when
//          "module" does not parse);
//   eval:  the rule cases that mention eval, analyzed with ignoreEval false.
//
// The options given to eslint-scope are the ones ESLint 10.15.0's lib/languages/js/index.js
// (analyzeScope) passes. Nodes are written as their index in a pre-order walk over
// eslint-visitor-keys (the order of ast.Node.EachChild).
//
// Usage: node scope-dump.cjs <eslint folder> <out folder> [<real folder>...]
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const Module = require("node:module");

const [eslintDir, outDir, ...realRoots] = process.argv.slice(2);
if (!eslintDir || !outDir) {
	console.error("usage: node scope-dump.cjs <eslint folder> <out folder> [<real folder>...]");
	process.exit(2);
}
const req = Module.createRequire(path.join(path.resolve(eslintDir), "package.json"));
const espree = req("espree");
const eslintScope = req("eslint-scope");
const evk = req("eslint-visitor-keys");
const LATEST_ECMA_VERSION = 2026;

// ---------------------------------------------------------------------------
// languageOptions as ESLint normalizes them, and parsing as languages/js/index.js parses.

function normalizeEcmaVersion(v) {
	switch (v) {
		case 3:
			return 3;
		case 5:
		case void 0:
			return 5;
		default:
			if (typeof v === "number") {
				return v >= 2015 ? v : v + 2009;
			}
	}
	return LATEST_ECMA_VERSION;
}

function isPlainObject(v) {
	return typeof v === "object" && v !== null && !Array.isArray(v) && !(v instanceof RegExp);
}

function merge(a, b) {
	const out = { ...a };
	for (const [k, v] of Object.entries(b || {})) {
		out[k] = isPlainObject(v) && isPlainObject(out[k]) && k !== "parser" ? merge(out[k], v) : v;
	}
	return out;
}

// Returns the analysis inputs for a text and its (raw) languageOptions, or null when it does not
// parse.
function prepare(text, rawLanguageOptions, ignoreEval) {
	const lo = merge({ sourceType: "module", ecmaVersion: "latest", parserOptions: {} }, rawLanguageOptions);
	lo.parserOptions = merge({}, lo.parserOptions || {});
	lo.ecmaVersion = normalizeEcmaVersion(lo.ecmaVersion);
	if (lo.sourceType) {
		lo.parserOptions.sourceType = lo.sourceType;
		if (lo.parserOptions.sourceType === "module" && lo.parserOptions.ecmaFeatures && lo.parserOptions.ecmaFeatures.globalReturn) {
			lo.parserOptions.ecmaFeatures = { ...lo.parserOptions.ecmaFeatures, globalReturn: false };
		}
	}
	let body = text;
	if (body.charCodeAt(0) === 0xfeff) {
		body = body.slice(1);
	}
	const textToParse = body.replace(/^#!([^\r\n]+)/u, (m, captured) => `//${captured}`);
	const parserOptions = Object.assign({ ecmaVersion: lo.ecmaVersion, sourceType: lo.sourceType }, lo.parserOptions, {
		loc: true,
		range: true,
		tokens: true,
		comment: true,
		eslintVisitorKeys: true,
		eslintScopeManager: true,
	});
	let ast;
	try {
		ast = espree.parse(textToParse, parserOptions);
	} catch {
		return null;
	}
	const ecmaFeatures = lo.parserOptions.ecmaFeatures || {};
	const ecmaVersion = lo.ecmaVersion || 5;
	const scopeOptions = {
		ignoreEval,
		nodejsScope: ecmaFeatures.globalReturn,
		impliedStrict: ecmaFeatures.impliedStrict,
		ecmaVersion: typeof ecmaVersion === "number" ? ecmaVersion : 6,
		sourceType: lo.sourceType || "script",
		childVisitorKeys: evk.KEYS,
		fallback: evk.getKeys,
		jsx: ecmaFeatures.jsx,
	};
	return { ast, scopeOptions };
}

// ---------------------------------------------------------------------------
// The dump.

function walk(node, fn, key) {
	fn(node, key);
	for (const k of evk.KEYS[node.type] || []) {
		const v = node[k];
		if (Array.isArray(v)) {
			for (const c of v) {
				if (c) {
					walk(c, fn, k);
				}
			}
		} else if (v && typeof v.type === "string") {
			walk(v, fn, k);
		}
	}
}

function dump(ast, sm) {
	const nodes = [];
	const nodeIdx = new Map();
	// espree shares one Identifier between a specifier's local and imported/exported (`export {x}`,
	// `import {x}`); it gets the index of its visit as `local`, and the other visit still takes a
	// number, as it does in the Go tree, where the two are distinct nodes.
	walk(ast, (n, key) => {
		if (!nodeIdx.has(n) || key === "local") {
			nodeIdx.set(n, nodes.length);
		}
		nodes.push(n);
	});
	const nid = n => (n === null || n === void 0 ? null : nodeIdx.has(n) ? nodeIdx.get(n) : `?${n.type}@${n.range}`);
	const scopeIdx = new Map(sm.scopes.map((s, i) => [s, i]));
	const sid = s => (s ? scopeIdx.get(s) : -1);
	const varId = v => {
		const s = v.scope;
		const i = s.variables.indexOf(v);
		if (i >= 0) {
			return `s${sid(s)}.v${i}`;
		}
		if (s.implicit) {
			const j = s.implicit.variables.indexOf(v);
			if (j >= 0) {
				return `i${j}`;
			}
		}
		return `x:${v.name}`;
	};
	const refId = r => `s${sid(r.from)}.r${r.from.references.indexOf(r)}`;
	const def = d => ({
		type: d.type,
		name: nid(d.name),
		node: nid(d.node),
		parent: nid(d.parent),
		index: typeof d.index === "number" ? d.index : null,
		kind: typeof d.kind === "string" ? d.kind : null,
		rest: d.type === "Parameter" ? !!d.rest : null,
	});
	const variable = v => ({
		name: v.name,
		ids: v.identifiers.map(nid),
		defs: v.defs.map(def),
		refs: v.references.map(refId),
		tainted: v.tainted,
		stack: v.stack,
	});
	const reference = r => ({
		id: nid(r.identifier),
		flag: r.flag,
		tainted: r.tainted,
		resolved: r.resolved ? varId(r.resolved) : null,
		w: r.isWrite() ? [nid(r.writeExpr), r.partial, r.init] : null,
	});
	const scope = s => {
		const o = {
			type: s.type,
			strict: s.isStrict,
			dynamic: s.dynamic,
			block: nid(s.block),
			upper: sid(s.upper),
			vscope: sid(s.variableScope),
			fes: s.functionExpressionScope,
			children: s.childScopes.map(sid),
			vars: s.variables.map(variable),
			taints: [...s.taints.keys()],
			refs: s.references.map(reference),
			through: s.through.map(refId),
			evalScope: s.directCallToEvalScope,
			thisFound: s.thisFound,
			isStatic: s.isStatic(),
			argMat: s.isArgumentsMaterialized(),
			thisMat: s.isThisMaterialized(),
		};
		if (s.implicit) {
			o.implicit = { vars: s.implicit.variables.map(variable), left: s.implicit.left.map(refId) };
		}
		return o;
	};
	const out = {
		scopes: sm.scopes.map(scope),
		global: sid(sm.globalScope),
		flags: [sm.isGlobalReturn(), sm.isModule(), sm.isImpliedStrict(), sm.isStrictModeSupported(), sm.__isES6()],
		declared: [],
		acquire: [],
	};
	for (const n of nodes) {
		const vars = sm.getDeclaredVariables(n);
		if (vars.length) {
			out.declared.push([nid(n), vars.map(varId)]);
		}
		const all = sm.acquireAll(n);
		if (all && all.length) {
			out.acquire.push([nid(n), sid(sm.acquire(n, false)), sid(sm.acquire(n, true))]);
		}
	}
	// addGlobals with every other name that goes through the global scope, and one that does not.
	const g = sm.globalScope;
	const names = [...new Set(g.through.map(r => r.identifier.name))].filter((_, i) => i % 2 === 0);
	names.push("zzNotThere");
	sm.addGlobals(names);
	out.addGlobals = {
		names,
		vars: g.variables.map(variable),
		through: g.through.map(refId),
		implicit: { vars: g.implicit.variables.map(variable), left: g.implicit.left.map(refId) },
	};
	return out;
}

function astJSON(ast) {
	return JSON.stringify(ast, function (key, value) {
		if (key === "loc" || key === "tokens" || key === "comments" || key === "start" || key === "end") {
			return void 0;
		}
		if (key === "value" && this && this.type === "Literal") {
			if (typeof value === "number") {
				return { $num: String(value) };
			}
			if (typeof value === "bigint") {
				return String(value);
			}
			if (value instanceof RegExp) {
				return {};
			}
		}
		return value;
	});
}

function line(src, text, languageOptions, ignoreEval = true) {
	const p = prepare(text, languageOptions, ignoreEval);
	if (!p) {
		return null;
	}
	const sm = eslintScope.analyze(p.ast, p.scopeOptions);
	const o = p.scopeOptions;
	const opts = {
		ecmaVersion: o.ecmaVersion,
		sourceType: o.sourceType,
		nodejsScope: !!o.nodejsScope,
		impliedStrict: !!o.impliedStrict,
		jsx: o.jsx === true,
		ignoreEval: o.ignoreEval,
	};
	const scope = dump(p.ast, sm);
	return `{"src":${JSON.stringify(src)},"opts":${JSON.stringify(opts)},"scope":${JSON.stringify(scope)},"ast":${astJSON(p.ast)}}`;
}

// ---------------------------------------------------------------------------
// Corpora.

function collectRuleCases() {
	const testsDir = path.join(path.resolve(eslintDir), "tests/lib/rules");
	const cases = [];
	let current = "";
	class RuleTester {
		constructor(config) {
			this.config = config || {};
		}
		static only(item) {
			return typeof item === "string" ? { code: item, only: true } : { ...item, only: true };
		}
		static setDefaultConfig() {}
		static resetDefaultConfig() {}
		static getDefaultConfig() {
			return {};
		}
		run(ruleName, rule, tests) {
			for (const kind of ["valid", "invalid"]) {
				(tests[kind] || []).forEach((item, i) => {
					const c = typeof item === "string" ? { code: item } : item;
					if (!c || typeof c.code !== "string") {
						return;
					}
					const languageOptions = merge(this.config.languageOptions || {}, c.languageOptions || {});
					if (languageOptions.parser && languageOptions.parser !== espree) {
						return;
					}
					delete languageOptions.parser;
					if (c.filename && /\.cjs$/u.test(c.filename) && !(c.languageOptions && c.languageOptions.sourceType) && !(this.config.languageOptions && this.config.languageOptions.sourceType)) {
						languageOptions.sourceType = "commonjs";
					}
					cases.push({ src: `${current}#${kind}${i}`, code: c.code, languageOptions });
				});
			}
		}
	}
	RuleTester.describe = RuleTester.it = RuleTester.itOnly = () => {};
	const origLoad = Module._load;
	Module._load = function (request, parent, isMain) {
		if (/rule-tester\/rule-tester$/u.test(request) || /rule-tester$/u.test(request)) {
			return RuleTester;
		}
		try {
			return origLoad.call(this, request, parent, isMain);
		} catch {
			return {};
		}
	};
	for (const g of ["describe", "it", "before", "after", "beforeEach", "afterEach"]) {
		global[g] = () => {};
	}
	for (const f of fs.readdirSync(testsDir).filter(f => f.endsWith(".js")).sort()) {
		current = f.replace(/\.js$/u, "");
		try {
			require(path.join(testsDir, f));
		} catch (e) {
			console.error(`skip ${f}: ${e.message}`);
		}
	}
	Module._load = origLoad;
	return cases;
}

function* files(dir) {
	for (const e of fs.readdirSync(dir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
		if (["node_modules", ".git", "dist"].includes(e.name)) {
			continue;
		}
		const full = path.join(dir, e.name);
		if (e.isDirectory()) {
			yield* files(full);
		} else if (e.isFile()) {
			yield full;
		}
	}
}

function writeCorpus(name, inputs) {
	const outFile = path.join(outDir, `${name}.jsonl`);
	const fd = fs.openSync(outFile, "w");
	const seen = new Set();
	let n = 0;
	let skipped = 0;
	for (const { src, code, languageOptions, fallback, ignoreEval } of inputs) {
		const key = JSON.stringify([code, languageOptions]);
		if (seen.has(key)) {
			continue;
		}
		seen.add(key);
		let l = line(src, code, languageOptions, ignoreEval);
		if (l === null && fallback) {
			l = line(src, code, fallback, ignoreEval);
		}
		if (l === null) {
			skipped++;
			continue;
		}
		fs.writeSync(fd, `${l}\n`);
		n++;
	}
	fs.closeSync(fd);
	console.log(`${name}: ${n} inputs written, ${skipped} did not parse -> ${outFile}`);
}

fs.mkdirSync(outDir, { recursive: true });
const ruleCases = collectRuleCases();
writeCorpus("rules", ruleCases);
// eslint-scope's eval handling (ESLint always passes ignoreEval: true): the rule cases that call
// eval, with ignoreEval false.
writeCorpus(
	"eval",
	ruleCases.filter(c => /\beval\b/u.test(c.code)).map(c => ({ ...c, ignoreEval: false })),
);
writeCorpus(
	"lib",
	[...files(path.join(path.resolve(eslintDir), "lib"))]
		.filter(f => f.endsWith(".js"))
		.map(f => ({ src: path.relative(eslintDir, f), code: fs.readFileSync(f, "utf8"), languageOptions: { sourceType: "commonjs" } })),
);
const real = [];
for (const root of realRoots) {
	for (const f of files(root)) {
		const ext = path.extname(f);
		if (![".js", ".mjs", ".cjs"].includes(ext)) {
			continue;
		}
		real.push({
			src: path.relative(path.dirname(path.resolve(root)), f),
			code: fs.readFileSync(f, "utf8"),
			languageOptions: { sourceType: ext === ".cjs" ? "commonjs" : "module" },
			fallback: ext === ".js" ? { sourceType: "script" } : null,
		});
	}
}
writeCorpus("real", real);

"use strict";

// node espree-dump.cjs <eslint clone> <real repos dir> <out.jsonl> [variants|extra]
//
// Builds the parser corpus and records what espree (the copy in the clone's node_modules) makes
// of each input, one JSON object per line:
//   {"name", "text", "textUnits" (UTF-16 units, only when the text has a lone surrogate), "options": {ecmaVersion, sourceType, jsx, globalReturn, impliedStrict,
//    allowReserved}, "ast": <Program as ast.DecodeESTree reads it> | "error": {message, index,
//    lineNumber, column}}
// The corpus: the `code` of every RuleTester case in tests/lib/rules/*.js (cases with a custom
// parser are skipped), the same texts cut at two thirds (for error messages), and every .js/.mjs/.cjs file under lib/, bin/ and the real repos. The
// text is what ESLint hands espree: BOM removed, a leading shebang turned into `//`.
// Numbers in Literal values are written as {"$num": String(v)} so NaN and Infinity survive;
// BigInt values as their string.

const Module = require("node:module");
const path = require("node:path");
const fs = require("node:fs");

const [clone, realDir, out, mode] = process.argv.slice(2);
const espree = require(path.join(clone, "node_modules/espree"));

// ---------------------------------------------------------------------------
// Rule tests

const collected = [];
let currentFile = null;

class StubRuleTester {
	static get RuleTester() {
		return StubRuleTester;
	}
	constructor(config) {
		this.config = config || {};
	}
	static only(item) {
		return typeof item === "string" ? { code: item } : item;
	}
	static setDefaultConfig() {}
	static resetDefaultConfig() {}
	static getDefaultConfig() {
		return {};
	}
	run(name, _rule, tests) {
		for (const kind of ["valid", "invalid"]) {
			for (const item of (tests && tests[kind]) || []) {
				const t = typeof item === "string" ? { code: item } : item;
				collected.push({ file: currentFile, kind, tester: this.config, test: t });
			}
		}
	}
}

const PARSER = Symbol("custom parser");
const origLoad = Module._load;
Module._load = function (request, parent, isMain) {
	if (/rule-tester\/rule-tester(\.js)?$|lib\/rule-tester(\/index(\.js)?)?$/u.test(request)) {
		return StubRuleTester;
	}
	if (request.startsWith("custom-parser:")) {
		return { [PARSER]: request, parse() {}, parseForESLint() {} };
	}
	if (
		request.includes("fixtures/parsers") ||
		request.includes("fixture-parser") ||
		request.startsWith("@typescript-eslint") ||
		request.startsWith("@babel") ||
		request.includes("babel-eslint") ||
		request.includes("typescript-eslint-parser")
	) {
		const stub = name => `custom-parser:${name}`;
		stub[PARSER] = request;
		stub.parse = () => {};
		stub.parseForESLint = () => {};
		return stub;
	}
	return origLoad.call(this, request, parent, isMain);
};
globalThis.describe = (_n, fn) => fn && fn();
globalThis.it = () => {};
globalThis.it.only = () => {};

const ruleDir = path.join(clone, "tests/lib/rules");
for (const f of fs.readdirSync(ruleDir).sort()) {
	if (!f.endsWith(".js")) {
		continue;
	}
	currentFile = f;
	try {
		require(path.join(ruleDir, f));
	} catch (e) {
		console.error(`skip ${f}: ${e.message}`);
	}
}
Module._load = origLoad;

function merge(a, b) {
	const o = { ...(a || {}) };
	for (const [k, v] of Object.entries(b || {})) {
		if (v && typeof v === "object" && !Array.isArray(v) && o[k] && typeof o[k] === "object") {
			o[k] = merge(o[k], v);
		} else {
			o[k] = v;
		}
	}
	return o;
}

function isParser(p) {
	return !!p && (typeof p === "object" || typeof p === "function") && (p[PARSER] || p.parse || p.parseForESLint);
}

// ESLint's js language parse(): text with BOM removed and the shebang turned into a comment.
const shebangPattern = /^#!([^\r\n]+)/u;
function eslintText(text) {
	return text.replace(/^﻿/u, "").replace(shebangPattern, (m, captured) => `//${captured}`);
}

const inputs = [];
const seen = new Set();
const skipped = {};
for (const c of collected) {
	const t = c.test;
	const lo = merge(c.tester.languageOptions, t.languageOptions);
	if (isParser(lo.parser)) {
		skipped.parser = (skipped.parser || 0) + 1;
		continue;
	}
	if (typeof t.code !== "string") {
		skipped.noCode = (skipped.noCode || 0) + 1;
		continue;
	}
	const po = lo.parserOptions || {};
	const ef = po.ecmaFeatures || {};
	let sourceType = lo.sourceType;
	if (sourceType === undefined) {
		sourceType = typeof t.filename === "string" && t.filename.endsWith(".cjs") ? "commonjs" : "module";
	}
	const options = {
		ecmaVersion: po.ecmaVersion !== undefined ? po.ecmaVersion : lo.ecmaVersion !== undefined ? lo.ecmaVersion : "latest",
		sourceType: po.sourceType !== undefined ? po.sourceType : sourceType,
		jsx: !!ef.jsx,
		globalReturn: !!ef.globalReturn,
		impliedStrict: !!ef.impliedStrict,
		allowReserved: po.allowReserved,
	};
	const text = eslintText(t.code);
	const key = JSON.stringify([text, options]);
	if (seen.has(key)) {
		continue;
	}
	seen.add(key);
	inputs.push({ name: `rule:${c.file}:${c.kind}`, text, options });
}

// Extra: every rule-test text cut at two thirds of its length, to exercise the error paths
// (the cases above almost all parse).
for (const input of inputs.slice()) {
	const units = input.text.length;
	if (units < 6) {
		continue;
	}
	const text = input.text.slice(0, Math.floor((units * 2) / 3));
	const key = JSON.stringify([text, input.options]);
	if (seen.has(key)) {
		continue;
	}
	seen.add(key);
	inputs.push({ name: `cut:${input.name.slice(5)}`, text, options: input.options });
}

// With the fourth argument "variants", the corpus is instead the rule-test texts under other
// options (ecmaVersion 5 and 2015 scripts, JSX, commonjs, globalReturn with impliedStrict) and cut
// at one third, which exercises the version checks and more error messages.
if (mode === "variants") {
	const base = inputs.filter(i => i.name.startsWith("rule:"));
	inputs.length = 0;
	seen.clear();
	const add = (name, text, options) => {
		const key = JSON.stringify([text, options]);
		if (!seen.has(key)) {
			seen.add(key);
			inputs.push({ name, text, options });
		}
	};
	const plain = { jsx: false, globalReturn: false, impliedStrict: false };
	for (const input of base) {
		const n = input.name.slice(5);
		add(`es5:${n}`, input.text, { ...plain, ecmaVersion: 5, sourceType: "script" });
		add(`es3:${n}`, input.text, { ...plain, ecmaVersion: 3, sourceType: "script" });
		add(`es2015:${n}`, input.text, { ...plain, ecmaVersion: 2015, sourceType: "script" });
		add(`es2019:${n}`, input.text, { ...plain, ecmaVersion: 2019, sourceType: "module" });
		add(`jsx:${n}`, input.text, { ...plain, ecmaVersion: "latest", sourceType: "module", jsx: true });
		add(`cjs:${n}`, input.text, { ...plain, ecmaVersion: "latest", sourceType: "commonjs" });
		add(`strict:${n}`, input.text, { ecmaVersion: "latest", sourceType: "script", jsx: false, globalReturn: true, impliedStrict: true });
		if (input.text.length >= 6) {
			add(`cut3:${n}`, input.text.slice(0, Math.floor(input.text.length / 3)), input.options);
		}
	}
}

// With "extra", the corpus is a list of hand-written edge cases (raw hashbangs, regexps V8
// rejects, JSX entities, escapes, numbers, error positions).
if (mode === "extra") {
	inputs.length = 0;
	const latest = { ecmaVersion: "latest", sourceType: "module", jsx: false, globalReturn: false, impliedStrict: false };
	const cases = [
		"#!/usr/bin/env node\nfoo()",
		"/\\p{Script=Hrkt}/u",
		"/\\p{scx=Katakana_Or_Hiragana}/v; /\\p{sc=Latn}/u",
		"/(?i:a)b/; /(?<a>x)|(?<a>y)/; /[\\q{abc|d}--\\q{d}]/v",
		"0x1fffffffffffff1; 0o777; 0b101n; 1_000.5e-3; .5; 5.; 0777; 089; 1e400; 123456789012345678901234567890n",
		"'\\u{1F600}\\x41\\101\\0'; `a${b}c\\u{41}`; tag`\\unicode and \\u{55}`",
		"a = { __proto__: 1, '__proto__': 2 }",
		"for await (const x of y) {} for (const x of y) {}",
		"label: for (;;) { continue label; }",
		"class A { #a; static { this.#a; } get #b() {} set #b(v) {} static async *m() {} }",
		"import x, { y as z, 'str' as w } from 'm' with { type: 'json' }; export { x as 'q' }; export * as ns from 'n';",
		"using x = f(); await using y = g();",
		"a ?? b; a?.b?.(c)?.[d]; a ||= b; a &&= b; a ??= b; a **= 2;",
		"let \\u0061bc = 1; var \\u{62} = 2;",
		"x = /[/]/g.test(y) / 2",
		"a\n++b",
		"if (a) function f() {}",
		"`unterminated",
		"var a = 'str",
		"({a = 1})",
		"({a: 1} = 2)",
		"function f(a, a) { 'use strict' }",
		"new.target",
		"export default class {}",
		"x = 08.5",
		"a => { yield }",
		"/(?<a>.)\\k<b>/",
		"<!-- comment\nx --> y",
		"\u2028\u2029x\r\ny\rz",
	];
	const jsxCases = [
		"<a b='&amp;&#x41;&#65;&nbsp;&bogus;' {...c}>text &lt; {d} <e:f/> <g.h.i/></a>",
		"<><a>\r\n  x\n</a></>",
		"<a>{/* empty */}</a>",
		"<a></b>",
		"<a>}</a>",
		"<div>Kevin</div>",
	];
	for (const [i, c] of cases.entries()) {
		inputs.push({ name: `extra:${i}`, text: c, options: latest });
		inputs.push({ name: `extra-script:${i}`, text: c, options: { ...latest, sourceType: "script" } });
		inputs.push({ name: `extra-es5:${i}`, text: c, options: { ...latest, ecmaVersion: 5, sourceType: "script" } });
	}
	for (const [i, c] of jsxCases.entries()) {
		inputs.push({ name: `extra-jsx:${i}`, text: c, options: { ...latest, jsx: true } });
	}
}

// ---------------------------------------------------------------------------
// Files

function walk(dir, acc) {
	for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
		if (e.name === "node_modules" || e.name === ".git") {
			continue;
		}
		const p = path.join(dir, e.name);
		if (e.isDirectory()) {
			walk(p, acc);
		} else if (/\.(js|mjs|cjs)$/u.test(e.name)) {
			acc.push(p);
		}
	}
	return acc;
}

function packageType(file) {
	for (let d = path.dirname(file); ; d = path.dirname(d)) {
		const pj = path.join(d, "package.json");
		if (fs.existsSync(pj)) {
			try {
				return JSON.parse(fs.readFileSync(pj, "utf8")).type || "commonjs";
			} catch {
				return "commonjs";
			}
		}
		if (path.dirname(d) === d) {
			return "commonjs";
		}
	}
}

const roots = mode ? [] : [path.join(clone, "lib"), path.join(clone, "bin")];
for (const r of mode ? [] : fs.readdirSync(realDir)) {
	roots.push(path.join(realDir, r));
}
for (const root of roots) {
	for (const file of walk(root, []).sort()) {
		const ext = path.extname(file);
		const sourceType =
			ext === ".cjs" ? "commonjs" : ext === ".mjs" ? "module" : packageType(file) === "module" ? "module" : "commonjs";
		inputs.push({
			name: `file:${path.relative(path.dirname(clone), file)}`,
			text: eslintText(fs.readFileSync(file, "utf8")),
			options: { ecmaVersion: "latest", sourceType, jsx: false, globalReturn: false, impliedStrict: false },
		});
	}
}

// ---------------------------------------------------------------------------
// Dump

function replacer(key, value) {
	if ((key === "start" || key === "end") && typeof value === "number") {
		return undefined;
	}
	if (typeof value === "bigint") {
		return value.toString();
	}
	if (key === "value" && typeof value === "number" && this && this.type === "Literal") {
		return { $num: String(value) };
	}
	if (value instanceof RegExp) {
		return {};
	}
	return value;
}

const fd = fs.openSync(out, "w");
let ok = 0;
let errors = 0;
for (const input of inputs) {
	const o = input.options;
	const opts = {
		ecmaVersion: o.ecmaVersion,
		sourceType: o.sourceType,
		ecmaFeatures: { jsx: o.jsx, globalReturn: o.globalReturn, impliedStrict: o.impliedStrict },
		loc: true,
		range: true,
		tokens: true,
		comment: true,
	};
	if (o.allowReserved !== undefined) {
		opts.allowReserved = o.allowReserved;
	}
	const rec = { name: input.name, text: input.text, options: o };
	if (/\p{Surrogate}/u.test(input.text)) {
		// JSON readers replace lone surrogates; keep the exact UTF-16 code units too.
		rec.textUnits = [];
		for (let i = 0; i < input.text.length; i++) {
			rec.textUnits.push(input.text.charCodeAt(i));
		}
	}
	try {
		rec.ast = espree.parse(input.text, opts);
		ok++;
	} catch (e) {
		rec.error = { message: e.message, index: e.index, lineNumber: e.lineNumber, column: e.column };
		errors++;
	}
	fs.writeSync(fd, `${JSON.stringify(rec, replacer)}\n`);
}
fs.closeSync(fd);
console.error(JSON.stringify({ inputs: inputs.length, ok, errors, collected: collected.length, skipped }));

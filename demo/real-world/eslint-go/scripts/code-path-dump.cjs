#!/usr/bin/env node
/*
 * Runs ESLint 10.15.0's own CodePathAnalyzer (from the clone's lib/) over espree trees and
 * records every event it emits, for linter-go/codepath's comparison test.
 *
 * Usage: node code-path-dump.cjs <eslint clone> <real repos dir> <out dir>
 *
 * Corpus: tests/fixtures/code-path-analysis/*.js, the `code` of every RuleTester case in
 * tests/lib/rules/*.js (custom parsers skipped, cases espree cannot parse skipped), the .js
 * files of lib/, and the .js/.cjs/.mjs files of the real repos (node_modules skipped).
 *
 * Output: one JSONL file per corpus part (fixtures, rules, lib, real). Each line is
 * {"name", "ast", "events"}: the espree AST in ast.DecodeESTree's format (no tokens,
 * comments or loc; number literal values as {"$num": String(v)}) and the event sequence:
 *   ["E", node] / ["L", node]                    inner enterNode / leaveNode
 *   ["onCodePathStart", cp, node]
 *   ["onCodePathEnd", cp, node, summary]
 *   ["onCodePathSegmentStart"|"onCodePathSegmentEnd"|
 *    "onUnreachableCodePathSegmentStart"|"onUnreachableCodePathSegmentEnd", seg, node]
 *   ["onCodePathSegmentLoop", from, to, node]
 * where node is "Type@start-end" (null when there is none). summary is
 *   {origin, upper, children, initial, final, returned, thrown,
 *    segs: [[id, reachable, next, prev, allNext, allPrev], ...] (sorted by id),
 *    trav, travSkip, travBreak, travRange}
 * segs holds every segment reachable from the initial segment, the final/returned/thrown
 * segments and the event segments of this code path through allNext/allPrev links. trav is
 * traverseSegments' visiting order; travSkip calls controller.skip() on every segment whose
 * number is divisible by 3; travBreak calls controller.break() after the fourth segment;
 * travRange (when trav has 3 or more) traverses with {first: trav[1], last: trav.at(-2)}.
 */

"use strict";

const fs = require("node:fs");
const path = require("node:path");
const Module = require("node:module");

const [eslintDir, realDir, outDir] = process.argv.slice(2);
if (!eslintDir || !realDir || !outDir) {
	console.error("usage: node code-path-dump.cjs <eslint clone> <real repos dir> <out dir>");
	process.exit(2);
}
const eslintLib = path.join(eslintDir, "lib");
const req = Module.createRequire(path.join(eslintDir, "package.json"));
const espree = req("espree");
const evk = req("eslint-visitor-keys");
const CodePathAnalyzer = require(path.join(eslintLib, "linter/code-path-analysis/code-path-analyzer.js"));
const Traverser = require(path.join(eslintLib, "shared/traverser.js"));

fs.mkdirSync(outDir, { recursive: true });

//------------------------------------------------------------------------------
// Parsing as ESLint's JS language does
//------------------------------------------------------------------------------

function parse(text, languageOptions) {
	const lo = languageOptions || {};
	const ecmaVersion = lo.ecmaVersion === undefined ? "latest" : lo.ecmaVersion;
	const sourceType = lo.sourceType || "module";
	const parserOptions = Object.assign({}, lo.parserOptions || {});
	if (sourceType === "module" && parserOptions.ecmaFeatures && parserOptions.ecmaFeatures.globalReturn) {
		parserOptions.ecmaFeatures = Object.assign({}, parserOptions.ecmaFeatures, { globalReturn: false });
	}
	let body = text.startsWith("﻿") ? text.slice(1) : text;
	body = body.replace(/^#!([^\r\n]+)/u, (m, c) => `//${c}`);
	return espree.parse(
		body,
		Object.assign({ ecmaVersion, sourceType }, parserOptions, {
			loc: true,
			range: true,
			tokens: false,
			comment: false,
		}),
	);
}

function astJSON(ast) {
	return JSON.stringify(ast, function (key, value) {
		if (key === "parent" || key === "loc" || key === "tokens" || key === "comments" || key === "start" || key === "end") {
			return undefined;
		}
		if (typeof value === "bigint") {
			return null;
		}
		if (key === "value" && typeof value === "number" && this && this.type === "Literal") {
			return { $num: String(value) };
		}
		return value;
	});
}

//------------------------------------------------------------------------------
// Recording
//------------------------------------------------------------------------------

function nk(node) {
	return node ? `${node.type}@${node.range[0]}-${node.range[1]}` : null;
}

function segNum(seg) {
	return Number(seg.id.slice(seg.id.lastIndexOf("_") + 1));
}

function ids(segs) {
	return segs.map(s => s.id);
}

function summarize(codePath, eventSegs) {
	const all = new Set();
	const queue = [codePath.initialSegment, ...codePath.finalSegments, ...codePath.returnedSegments, ...codePath.thrownSegments, ...eventSegs];
	while (queue.length) {
		const s = queue.pop();
		if (all.has(s)) {
			continue;
		}
		all.add(s);
		queue.push(...s.allNextSegments, ...s.allPrevSegments);
	}
	const segs = [...all].sort((a, b) => segNum(a) - segNum(b));
	const trav = [];
	codePath.traverseSegments(s => trav.push(s.id));
	const travSkip = [];
	codePath.traverseSegments((s, c) => {
		travSkip.push(s.id);
		if (segNum(s) % 3 === 0) {
			c.skip();
		}
	});
	const travBreak = [];
	codePath.traverseSegments((s, c) => {
		travBreak.push(s.id);
		if (travBreak.length === 4) {
			c.break();
		}
	});
	const travRange = [];
	if (trav.length >= 3) {
		const byId = new Map(segs.map(x => [x.id, x]));
		codePath.traverseSegments({ first: byId.get(trav[1]), last: byId.get(trav.at(-2)) }, s => travRange.push(s.id));
	}
	return {
		origin: codePath.origin,
		upper: codePath.upper ? codePath.upper.id : null,
		children: codePath.childCodePaths.map(c => c.id),
		initial: codePath.initialSegment.id,
		final: ids(codePath.finalSegments),
		returned: ids(codePath.returnedSegments),
		thrown: ids(codePath.thrownSegments),
		segs: segs.map(s => [s.id, s.reachable, ids(s.nextSegments), ids(s.prevSegments), ids(s.allNextSegments), ids(s.allPrevSegments)]),
		trav,
		travSkip,
		travBreak,
		travRange,
	};
}

function record(ast) {
	const events = [];
	const segsByPath = new Map();
	const inner = {
		enterNode(node) {
			events.push(["E", nk(node)]);
		},
		leaveNode(node) {
			events.push(["L", nk(node)]);
		},
		emit(name, args) {
			switch (name) {
				case "onCodePathStart":
					events.push([name, args[0].id, nk(args[1])]);
					break;
				case "onCodePathEnd":
					events.push([name, args[0].id, nk(args[1]), summarize(args[0], segsByPath.get(args[0].id) || [])]);
					break;
				case "onCodePathSegmentLoop":
					events.push([name, args[0].id, args[1].id, nk(args[2])]);
					break;
				default: {
					const seg = args[0];
					const cp = seg.id.slice(0, seg.id.lastIndexOf("_"));
					if (!segsByPath.has(cp)) {
						segsByPath.set(cp, []);
					}
					segsByPath.get(cp).push(seg);
					events.push([name, seg.id, nk(args[1])]);
				}
			}
		},
	};
	const analyzer = new CodePathAnalyzer(inner);
	Traverser.traverse(ast, {
		enter(node, parent) {
			node.parent = parent;
			analyzer.enterNode(node);
		},
		leave(node) {
			analyzer.leaveNode(node);
		},
		visitorKeys: evk.KEYS,
	});
	return events;
}

//------------------------------------------------------------------------------
// Corpus
//------------------------------------------------------------------------------

const counts = {};

function emitCase(out, part, name, text, languageOptions, seen) {
	const key = JSON.stringify([text, languageOptions || null]);
	if (seen && seen.has(key)) {
		return;
	}
	if (seen) {
		seen.add(key);
	}
	let ast;
	try {
		ast = parse(text, languageOptions);
	} catch {
		counts[part].unparsable++;
		return;
	}
	const json = astJSON(ast);
	let events;
	try {
		events = record(ast);
	} catch (e) {
		counts[part].analyzerError++;
		console.error(`${name}: analyzer threw: ${e.message}`);
		return;
	}
	fs.writeSync(out, `{"name":${JSON.stringify(name)},"ast":${json},"events":${JSON.stringify(events)}}\n`);
	counts[part].written++;
}

function openPart(part) {
	counts[part] = { written: 0, unparsable: 0, analyzerError: 0, skipped: 0 };
	return fs.openSync(path.join(outDir, `${part}.jsonl`), "w");
}

function listFiles(dir, re) {
	const out = [];
	for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
		if (ent.name === "node_modules" || ent.name.startsWith(".")) {
			continue;
		}
		const p = path.join(dir, ent.name);
		if (ent.isDirectory()) {
			out.push(...listFiles(p, re));
		} else if (re.test(ent.name)) {
			out.push(p);
		}
	}
	return out.sort();
}

// 1. code path analysis fixtures
{
	const out = openPart("fixtures");
	const dir = path.join(eslintDir, "tests/fixtures/code-path-analysis");
	for (const f of fs.readdirSync(dir).filter(n => n.endsWith(".js")).sort()) {
		const text = fs.readFileSync(path.join(dir, f), "utf8");
		let lo = null;
		for (const sourceType of ["script", "module", "commonjs"]) {
			lo = { ecmaVersion: "latest", sourceType };
			try {
				parse(text, lo);
				break;
			} catch {
				// try the next
			}
		}
		emitCase(out, "fixtures", f, text, lo, null);
	}
	fs.closeSync(out);
}

// 2. RuleTester cases
{
	const out = openPart("rules");
	const seen = new Set();
	const ruleTesterPath = path.join(eslintLib, "rule-tester/rule-tester.js");
	let current = "";

	function merge(a, b) {
		const r = Object.assign({}, a || {}, b || {});
		if ((a && a.parserOptions) || (b && b.parserOptions)) {
			r.parserOptions = Object.assign({}, (a && a.parserOptions) || {}, (b && b.parserOptions) || {});
			const fa = a && a.parserOptions && a.parserOptions.ecmaFeatures;
			const fb = b && b.parserOptions && b.parserOptions.ecmaFeatures;
			if (fa || fb) {
				r.parserOptions.ecmaFeatures = Object.assign({}, fa || {}, fb || {});
			}
		}
		return r;
	}

	class RuleTester {
		constructor(config) {
			this.config = config || {};
		}

		run(ruleName, rule, tests) {
			let i = 0;
			for (const kind of ["valid", "invalid"]) {
				for (const item of tests[kind] || []) {
					i++;
					const tc = typeof item === "string" ? { code: item } : item;
					if (!tc || typeof tc.code !== "string") {
						continue;
					}
					const lo = merge(this.config.languageOptions, tc.languageOptions);
					if (lo.parser) {
						counts.rules.skipped++;
						continue;
					}
					if (typeof tc.filename === "string" && tc.filename.endsWith(".cjs") && !lo.sourceType) {
						lo.sourceType = "commonjs";
					}
					const clean = {};
					for (const k of ["ecmaVersion", "sourceType", "parserOptions"]) {
						if (lo[k] !== undefined) {
							clean[k] = lo[k];
						}
					}
					emitCase(out, "rules", `${current}#${kind}${i}`, tc.code, clean, seen);
				}
			}
		}

		static setDefaultConfig() {}

		static only(x) {
			return x;
		}
	}
	RuleTester.describe = (n, fn) => fn();
	RuleTester.it = () => {};
	RuleTester.itOnly = () => {};

	const origLoad = Module._load;
	Module._load = function (request, parent, isMain) {
		let resolved;
		try {
			resolved = Module._resolveFilename(request, parent, isMain);
		} catch {
			return {};
		}
		if (resolved === ruleTesterPath) {
			return RuleTester;
		}
		return origLoad.apply(this, arguments);
	};
	global.describe = (n, fn) => fn();
	global.it = () => {};

	const dir = path.join(eslintDir, "tests/lib/rules");
	for (const f of fs.readdirSync(dir).filter(n => n.endsWith(".js")).sort()) {
		current = f.replace(/\.js$/u, "");
		try {
			require(path.join(dir, f));
		} catch (e) {
			console.error(`${f}: ${e.message}`);
		}
	}
	Module._load = origLoad;
	fs.closeSync(out);
}

// 3. lib/ and the real repos
for (const [part, dir, re] of [
	["lib", eslintLib, /\.js$/u],
	["real", realDir, /\.(?:c|m)?js$/u],
]) {
	const out = openPart(part);
	for (const f of listFiles(dir, re)) {
		const text = fs.readFileSync(f, "utf8");
		const name = path.relative(dir, f);
		let lo = null;
		for (const sourceType of f.endsWith(".cjs") || part === "lib" ? ["commonjs"] : ["module", "commonjs"]) {
			try {
				parse(text, { sourceType });
				lo = { sourceType };
				break;
			} catch {
				// try the next
			}
		}
		if (!lo) {
			counts[part].unparsable++;
			continue;
		}
		emitCase(out, part, name, text, lo, null);
	}
	fs.closeSync(out);
}

console.log(JSON.stringify(counts));

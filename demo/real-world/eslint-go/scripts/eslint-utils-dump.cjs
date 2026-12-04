// Dumps what @eslint-community/eslint-utils 4.10.1 computes on espree's trees, so the Go port
// (linter-go/eslintutils) can be compared on the same trees, and writes the port's table of
// JavaScript builtins.
//
//   node eslint-utils-dump.cjs tables <eslint folder> <out .go file>
//       Writes linter-go/eslintutils/builtins_table.go: every object reachable from the globals
//       getStaticValue knows (its builtinNames), with each own string-keyed property (data
//       value, reference to another builtin, or accessor), its prototype, and the canonical
//       names of the functions in eslint-utils' callAllowed and callPassThrough sets. Run it
//       with the Node.js the dumps are made with.
//
//   node eslint-utils-dump.cjs dump <eslint folder> <out folder> [<real folder>...]
//       Writes <out>/synth.jsonl (expressions that run the builtins getStaticValue may call on
//       edge cases), <out>/rules.jsonl (the `code` of the RuleTester cases of the rules listed
//       in scripts/rules.txt) and <out>/real.jsonl (the .js/.mjs/.cjs files of the real folders).
//       Each line holds the source text, espree's AST (with tokens, comments and loc; number
//       literal values as {"$num": String(v)}), the scope options, the global names ESLint
//       would add, and for nodes indexed by their position in a pre-order walk over
//       eslint-visitor-keys:
//         vals:  getStaticValue(node, getInnermostScope(globalScope, node)) for every node of a
//                type getStaticValue handles, when it is not null: [pos, enc(value), optional,
//                enc(getStringIfConstant(node, scope)) or null];
//         paren: positions where isParenthesized(1, node) is true; paren2: isParenthesized(2, ...);
//         side:  [pos, bits] for hasSideEffect with {}, {considerGetters}, {considerImplicitTypeConversion}
//                (bits 1, 2, 4), when any is true;
//         props: [pos, getPropertyName(node, scope)] for Member/Property/MethodDefinition/PropertyDefinition;
//         fns:   [pos, getFunctionNameWithKind(node, sourceCode), getFunctionHeadLocation(...)];
//         refs:  ReferenceTracker results (see TRACE below) as [kind, node index, path, type].
//       Values are encoded so that undefined, NaN, -0, Infinity, bigints, holes, builtins and
//       objects with their key order survive JSON (see enc()).
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const Module = require("node:module");

const [mode, eslintDir, out, ...realRoots] = process.argv.slice(2);
if (!mode || !eslintDir || !out) {
	console.error("usage: node eslint-utils-dump.cjs tables <eslint folder> <out.go> | dump <eslint folder> <out folder> [<real folder>...]");
	process.exit(2);
}
const req = Module.createRequire(path.join(path.resolve(eslintDir), "package.json"));

// ---------------------------------------------------------------------------
// Builtins: canonical names for every object reachable from getStaticValue's globals.

// eslint-utils' builtinNames.
const builtinNames = [
	"Array", "ArrayBuffer", "BigInt", "BigInt64Array", "BigUint64Array", "Boolean", "DataView", "Date",
	"decodeURI", "decodeURIComponent", "encodeURI", "encodeURIComponent", "escape", "Float32Array",
	"Float64Array", "Function", "Infinity", "Int16Array", "Int32Array", "Int8Array", "isFinite", "isNaN",
	"isPrototypeOf", "JSON", "Map", "Math", "NaN", "Number", "Object", "parseFloat", "parseInt", "Promise",
	"Proxy", "Reflect", "RegExp", "Set", "String", "Symbol", "Uint16Array", "Uint32Array", "Uint8Array",
	"Uint8ClampedArray", "undefined", "unescape", "WeakMap", "WeakSet",
];

// eslint-utils' callAllowed and callPassThrough, built the same way.
function callSets() {
	const callAllowed = [
		Array.isArray, Array.of, Array.prototype.at, Array.prototype.concat, Array.prototype.entries,
		Array.prototype.every, Array.prototype.filter, Array.prototype.find, Array.prototype.findIndex,
		Array.prototype.flat, Array.prototype.includes, Array.prototype.indexOf, Array.prototype.join,
		Array.prototype.keys, Array.prototype.lastIndexOf, Array.prototype.slice, Array.prototype.some,
		Array.prototype.toString, Array.prototype.values,
		typeof BigInt === "function" ? BigInt : undefined,
		Boolean, Date, Date.parse, decodeURI, decodeURIComponent, encodeURI, encodeURIComponent, escape,
		isFinite, isNaN, globalThis.isPrototypeOf,
		Map, Map.prototype.entries, Map.prototype.get, Map.prototype.has, Map.prototype.keys, Map.prototype.values,
		...Object.getOwnPropertyNames(Math).filter(k => k !== "random").map(k => Math[k]).filter(f => typeof f === "function"),
		Number, Number.isFinite, Number.isNaN, Number.parseFloat, Number.parseInt,
		Number.prototype.toExponential, Number.prototype.toFixed, Number.prototype.toPrecision, Number.prototype.toString,
		Object, Object.entries, Object.is, Object.isExtensible, Object.isFrozen, Object.isSealed, Object.keys, Object.values,
		parseFloat, parseInt, RegExp, Set, Set.prototype.entries, Set.prototype.has, Set.prototype.keys, Set.prototype.values,
		String, String.fromCharCode, String.fromCodePoint, String.raw,
		String.prototype.at, String.prototype.charAt, String.prototype.charCodeAt, String.prototype.codePointAt,
		String.prototype.concat, String.prototype.endsWith, String.prototype.includes, String.prototype.indexOf,
		String.prototype.lastIndexOf, String.prototype.normalize, String.prototype.padEnd, String.prototype.padStart,
		String.prototype.slice, String.prototype.startsWith, String.prototype.substr, String.prototype.substring,
		String.prototype.toLowerCase, String.prototype.toString, String.prototype.toUpperCase, String.prototype.trim,
		String.prototype.trimEnd, String.prototype.trimLeft, String.prototype.trimRight, String.prototype.trimStart,
		Symbol.for, Symbol.keyFor, unescape,
	].filter(f => typeof f === "function");
	return { callAllowed: new Set(callAllowed), callPassThrough: new Set([Object.freeze, Object.preventExtensions, Object.seal]) };
}

function isObj(v) {
	return v !== null && (typeof v === "object" || typeof v === "function");
}

// buildBuiltins names every object reachable (own string-keyed data properties and prototypes)
// from the builtin globals, breadth first, globals first.
function buildBuiltins() {
	const names = new Map();
	const order = [];
	const add = (o, name) => {
		if (!names.has(o)) {
			names.set(o, name);
			order.push(o);
		}
	};
	for (const n of builtinNames) {
		if (n in globalThis && isObj(globalThis[n])) {
			add(globalThis[n], n);
		}
	}
	add(Object.prototype, "Object.prototype");
	add(Function.prototype, "Function.prototype");
	for (let i = 0; i < order.length; i++) {
		const o = order[i];
		const base = names.get(o);
		for (const k of Object.getOwnPropertyNames(o)) {
			const d = Object.getOwnPropertyDescriptor(o, k);
			if ("value" in d && isObj(d.value)) {
				add(d.value, `${base}.${k}`);
			}
		}
		const p = Object.getPrototypeOf(o);
		if (p) {
			add(p, `proto(${base})`);
		}
	}
	return { names, order };
}

function numStr(v) {
	return Object.is(v, -0) ? "-0" : String(v);
}

function writeTables(outFile) {
	const { names, order } = buildBuiltins();
	const { callAllowed, callPassThrough } = callSets();
	const q = s => JSON.stringify(s);
	const lines = [];
	lines.push("// Code generated by scripts/eslint-utils-dump.cjs tables on Node.js " + process.version + "; DO NOT EDIT.");
	lines.push("");
	lines.push("package eslintutils");
	lines.push("");
	lines.push("// builtinTable lists every object reachable from getStaticValue's builtin globals.");
	lines.push("var builtinTable = []builtinObj{");
	for (const o of order) {
		const p = Object.getPrototypeOf(o);
		const props = [];
		for (const k of Object.getOwnPropertyNames(o)) {
			const d = Object.getOwnPropertyDescriptor(o, k);
			let kind;
			let val = "";
			if (!("value" in d)) {
				kind = d.get ? "pGetter" : "pNoGetter";
			} else {
				const v = d.value;
				if (isObj(v)) {
					kind = "pRef";
					val = names.get(v);
				} else if (v === undefined) {
					kind = "pUndef";
				} else if (v === null) {
					kind = "pNull";
				} else if (typeof v === "boolean") {
					kind = "pBool";
					val = String(v);
				} else if (typeof v === "number") {
					kind = "pNum";
					val = numStr(v);
				} else if (typeof v === "string") {
					if (!v.isWellFormed()) {
						throw new Error(`lone surrogate in ${names.get(o)}.${k}`);
					}
					kind = "pStr";
					val = v;
				} else {
					kind = "pOpaque";
					val = typeof v;
				}
			}
			props.push(`{${q(k)}, ${kind}, ${q(val)}}`);
		}
		const typ = typeof o === "function" ? "true" : "false";
		const tag = Object.prototype.toString.call(o);
		lines.push(`\t{name: ${q(names.get(o))}, isFunc: ${typ}, isArray: ${Array.isArray(o)}, tag: ${q(tag)}, proto: ${q(p ? names.get(p) : "")}, props: []bprop{${props.join(", ")}}},`);
	}
	lines.push("}");
	lines.push("");
	const canon = f => {
		if (!names.has(f)) {
			throw new Error(`not reachable: ${f.name}`);
		}
		return names.get(f);
	};
	lines.push("// callAllowedNames are eslint-utils' callAllowed functions, by canonical name.");
	lines.push("var callAllowedNames = []string{");
	for (const f of callAllowed) {
		lines.push(`\t${q(canon(f))},`);
	}
	lines.push("}");
	lines.push("");
	lines.push("// callPassThroughNames are eslint-utils' callPassThrough functions.");
	lines.push(`var callPassThroughNames = []string{${[...callPassThrough].map(f => q(canon(f))).join(", ")}}`);
	lines.push("");
	lines.push("// builtinGlobalNames are eslint-utils' builtinNames that are in the global object.");
	lines.push(`var builtinGlobalNames = []string{${builtinNames.filter(n => n in globalThis).map(q).join(", ")}}`);
	fs.writeFileSync(outFile, `${lines.join("\n")}\n`);
	console.log(`${order.length} builtin objects -> ${outFile}`);
}

if (mode === "tables") {
	writeTables(out);
	process.exit(0);
}

// ---------------------------------------------------------------------------
// The dump.

const espree = req("espree");
const eslintScope = req("eslint-scope");
const evk = req("eslint-visitor-keys");
const utils = req("@eslint-community/eslint-utils");
const confGlobals = require(path.join(path.resolve(eslintDir), "conf/globals.js"));
const { names: builtinObjNames } = buildBuiltins();
const LATEST_ECMA_VERSION = 2026;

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
	const o = { ...a };
	for (const [k, v] of Object.entries(b || {})) {
		o[k] = isPlainObject(v) && isPlainObject(o[k]) && k !== "parser" ? merge(o[k], v) : v;
	}
	return o;
}

function getGlobalsForEcmaVersion(ecmaVersion) {
	switch (ecmaVersion) {
		case 3:
			return confGlobals.es3;
		case 5:
			return confGlobals.es5;
		default:
			return ecmaVersion < 2015 ? confGlobals[`es${ecmaVersion + 2009}`] : confGlobals[`es${ecmaVersion}`];
	}
}

// prepare parses as ESLint 10.15.0's languages/js does and returns the scope options and the
// global names SourceCode#finalize adds (configured globals that are not "off").
function prepare(text, rawLanguageOptions) {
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
	const scopeOptions = {
		ignoreEval: true,
		nodejsScope: ecmaFeatures.globalReturn,
		impliedStrict: ecmaFeatures.impliedStrict,
		ecmaVersion: lo.ecmaVersion,
		sourceType: lo.sourceType || "script",
		childVisitorKeys: evk.KEYS,
		fallback: evk.getKeys,
		jsx: ecmaFeatures.jsx,
	};
	const configGlobals = Object.assign(
		Object.create(null),
		getGlobalsForEcmaVersion(lo.ecmaVersion),
		lo.sourceType === "commonjs" ? confGlobals.commonjs : void 0,
		lo.globals,
	);
	const globals = Object.keys(configGlobals).filter(n => configGlobals[n] !== "off");
	return { ast, scopeOptions, globals, text: body };
}

// enc encodes a JavaScript value as JSON: strings as themselves ({"$w": [code units]} when not
// well formed), null and booleans as themselves, and {"$": "u"} undefined, {"$n": String(v)}
// numbers ("-0" for -0), {"$b": digits} bigints, {"$g": name} builtins, {"$a": [...]} arrays
// ({"$": "h"} for holes), {"$o": [[key, value]...]} plain objects in Reflect.ownKeys order,
// {"$r": [source, flags, lastIndex]} regular expressions, {"$x": tag} anything else.
function enc(v, depth = 0) {
	if (depth > 50) {
		return { $x: "deep" };
	}
	switch (typeof v) {
		case "undefined":
			return { $: "u" };
		case "boolean":
			return v;
		case "number":
			return { $n: numStr(v) };
		case "string":
			return v.isWellFormed() ? v : { $w: Array.from({ length: v.length }, (_, i) => v.charCodeAt(i)) };
		case "bigint":
			return { $b: String(v) };
		case "symbol":
			return { $x: "symbol" };
		default:
	}
	if (v === null) {
		return null;
	}
	if (builtinObjNames.has(v)) {
		return { $g: builtinObjNames.get(v) };
	}
	const proto = Object.getPrototypeOf(v);
	if (Array.isArray(v) && proto === Array.prototype) {
		const keys = Reflect.ownKeys(v);
		if (keys.some(k => typeof k !== "string" || (k !== "length" && !/^(?:0|[1-9]\d*)$/u.test(k)))) {
			return { $x: "array+" };
		}
		const a = [];
		for (let i = 0; i < v.length; i++) {
			a.push(Object.hasOwn(v, i) ? enc(v[i], depth + 1) : { $: "h" });
		}
		return { $a: a };
	}
	if (v instanceof RegExp && proto === RegExp.prototype) {
		return { $r: [v.source, v.flags, v.lastIndex] };
	}
	if (proto === Object.prototype && typeof v === "object") {
		const entries = [];
		for (const k of Reflect.ownKeys(v)) {
			const d = Object.getOwnPropertyDescriptor(v, k);
			if (typeof k !== "string" || !("value" in d) || !d.enumerable) {
				return { $x: "object+" };
			}
			entries.push([k, enc(d.value, depth + 1)]);
		}
		return { $o: entries };
	}
	return { $x: Object.prototype.toString.call(v) };
}

// The getStaticValue operation types (eslint-utils' `operations`, without the TS ones).
const OPERATION_TYPES = new Set([
	"ArrayExpression", "AssignmentExpression", "BinaryExpression", "CallExpression", "ConditionalExpression",
	"ExpressionStatement", "Identifier", "Literal", "LogicalExpression", "MemberExpression", "ChainExpression",
	"NewExpression", "ObjectExpression", "SequenceExpression", "TaggedTemplateExpression", "TemplateLiteral",
	"UnaryExpression",
]);
const FUNCTION_TYPES = new Set(["FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression"]);
const PROPERTY_TYPES = new Set(["MemberExpression", "Property", "MethodDefinition", "PropertyDefinition"]);

const { READ, CALL, CONSTRUCT, ESM, ReferenceTracker } = utils;
const both = { [CALL]: 1, [CONSTRUCT]: 1 };
// TRACE: what no-obj-calls, no-misleading-character-class and no-useless-backreference track,
// and some more paths and kinds.
const GLOBAL_TRACE = {
	RegExp: { ...both, [READ]: 1, prototype: { [READ]: 1, exec: { [CALL]: 1 } } },
	Atomics: both,
	JSON: { ...both, parse: { [CALL]: 1, [READ]: 1 }, stringify: { [CALL]: 1 } },
	Math: { ...both, max: { [CALL]: 1 }, PI: { [READ]: 1 } },
	Reflect: both,
	Intl: both,
	Object: { [READ]: 1, keys: { [CALL]: 1 }, assign: { [CALL]: 1, [READ]: 1 }, prototype: { hasOwnProperty: { call: { [CALL]: 1 } } } },
	Promise: { [CONSTRUCT]: 1, all: { [CALL]: 1 }, resolve: { [CALL]: 1 } },
	require: { [CALL]: 1 },
	process: { env: { [READ]: 1, NODE_ENV: { [READ]: 1 } }, exit: { [CALL]: 1 } },
	console: { log: { [CALL]: 1 }, error: { [READ]: 1 } },
	Buffer: { [CONSTRUCT]: 1, from: { [CALL]: 1 } },
	Symbol: { [CALL]: 1, iterator: { [READ]: 1 } },
	Array: { [CALL]: 1, [CONSTRUCT]: 1, from: { [CALL]: 1 }, isArray: { [CALL]: 1 } },
};
const CJS_TRACE = {
	fs: { [READ]: 1, readFileSync: { [CALL]: 1 }, promises: { readFile: { [CALL]: 1 } } },
	path: { [READ]: 1, join: { [CALL]: 1 }, resolve: { [CALL]: 1, [READ]: 1 } },
	"node:path": { join: { [CALL]: 1 } },
	assert: { [CALL]: 1, strictEqual: { [CALL]: 1 } },
	util: { inspect: { [CALL]: 1 } },
};
const ESM_TRACE = {
	fs: { [READ]: 1, readFileSync: { [CALL]: 1 }, default: { [READ]: 1, readFileSync: { [CALL]: 1 } } },
	"node:fs": { [ESM]: true, readFileSync: { [CALL]: 1, [READ]: 1 }, default: { [READ]: 1, readFileSync: { [CALL]: 1 } } },
	path: { join: { [CALL]: 1 }, default: { join: { [CALL]: 1 } } },
	a: { [ESM]: true, [READ]: 1, b: { [READ]: 1 }, default: { [READ]: 1, c: { [CALL]: 1 } } },
	mod: { [READ]: 1, x: { [READ]: 1, y: { [CALL]: 1 } }, default: { [CONSTRUCT]: 1 } },
};
const TYPES = new Map([[READ, "read"], [CALL, "call"], [CONSTRUCT, "construct"], [ESM, "esm"]]);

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

function hasLoneSurrogate(ast) {
	let found = false;
	walk(ast, n => {
		if (n.type === "Literal" && typeof n.value === "string" && !n.value.isWellFormed()) {
			found = true;
		}
		if (n.type === "TemplateElement" && n.value && ((n.value.cooked && !n.value.cooked.isWellFormed()) || !n.value.raw.isWellFormed())) {
			found = true;
		}
	});
	return found;
}

function setParents(ast) {
	walk(ast, n => {
		for (const k of evk.KEYS[n.type] || []) {
			const v = n[k];
			for (const c of Array.isArray(v) ? v : [v]) {
				if (c && typeof c.type === "string") {
					c.parent = n;
				}
			}
		}
	});
}

function dumpUtils(ast, sm, text) {
	setParents(ast);
	const nodes = [];
	const nodeIdx = new Map();
	walk(ast, (n, key) => {
		if (!nodeIdx.has(n) || key === "local") {
			nodeIdx.set(n, nodes.length);
		}
		nodes.push(n);
	});
	const sourceCode = {
		text,
		ast,
		visitorKeys: evk.KEYS,
		getText(n) {
			return text.slice(n.range[0], n.range[1]);
		},
	};
	// The token store: ESLint's own, through a SourceCode.
	const { SourceCode } = req("./lib/languages/js/source-code");
	const sc = new SourceCode({ text, ast, scopeManager: sm, visitorKeys: evk.KEYS });
	const globalScope = sm.globalScope;
	const o = { vals: [], paren: [], paren2: [], side: [], props: [], fns: [], refs: [] };
	nodes.forEach((n, pos) => {
		const scope = utils.getInnermostScope(globalScope, n);
		if (OPERATION_TYPES.has(n.type)) {
			const r = utils.getStaticValue(n, scope);
			if (r !== null) {
				const str = utils.getStringIfConstant(n, scope);
				o.vals.push([pos, enc(r.value), r.optional === true, str === null ? null : enc(str)]);
			}
		}
		if (n.parent) {
			if (utils.isParenthesized(1, n, sc)) {
				o.paren.push(pos);
			}
			if (utils.isParenthesized(2, n, sc)) {
				o.paren2.push(pos);
			}
		}
		const bits =
			(utils.hasSideEffect(n, sourceCode) ? 1 : 0) |
			(utils.hasSideEffect(n, sourceCode, { considerGetters: true }) ? 2 : 0) |
			(utils.hasSideEffect(n, sourceCode, { considerImplicitTypeConversion: true }) ? 4 : 0);
		if (bits) {
			o.side.push([pos, bits]);
		}
		if (PROPERTY_TYPES.has(n.type)) {
			const name = utils.getPropertyName(n, scope);
			o.props.push([pos, name === undefined ? { $: "u" } : name]);
		}
		if (FUNCTION_TYPES.has(n.type)) {
			const loc = utils.getFunctionHeadLocation(n, sc);
			o.fns.push([pos, utils.getFunctionNameWithKind(n, sc), [loc.start.line, loc.start.column, loc.end.line, loc.end.column]]);
		}
	});
	const rec = (kind, it) => {
		for (const r of it) {
			o.refs.push([kind, nodeIdx.has(r.node) ? nodeIdx.get(r.node) : -1, r.path, TYPES.get(r.type)]);
		}
	};
	const strict = new ReferenceTracker(globalScope);
	rec("global", strict.iterateGlobalReferences(GLOBAL_TRACE));
	rec("cjs", strict.iterateCjsReferences(CJS_TRACE));
	rec("esm", strict.iterateEsmReferences(ESM_TRACE));
	const legacy = new ReferenceTracker(globalScope, { mode: "legacy", globalObjectNames: ["window", "globalThis"] });
	rec("esmLegacy", legacy.iterateEsmReferences(ESM_TRACE));
	rec("globalLegacy", legacy.iterateGlobalReferences(GLOBAL_TRACE));
	return o;
}

function astJSON(ast) {
	return JSON.stringify(ast, function (key, value) {
		if (((key === "start" || key === "end") && typeof value === "number") || key === "parent") {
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

function line(src, code, languageOptions) {
	const p = prepare(code, languageOptions);
	if (!p) {
		return null;
	}
	const sm = eslintScope.analyze(p.ast, p.scopeOptions);
	sm.addGlobals(p.globals);
	const so = p.scopeOptions;
	const opts = {
		ecmaVersion: so.ecmaVersion,
		sourceType: so.sourceType,
		nodejsScope: !!so.nodejsScope,
		impliedStrict: !!so.impliedStrict,
		jsx: so.jsx === true,
	};
	// Go's JSON decoder turns lone surrogates into U+FFFD, so such trees are not compared.
	const skip = !p.text.isWellFormed() || hasLoneSurrogate(p.ast);
	let utilsDump;
	try {
		utilsDump = dumpUtils(p.ast, sm, p.text);
	} catch (e) {
		console.error(`${src}: ${e.stack}`);
		return null;
	}
	return `{"src":${JSON.stringify(src)},"opts":${JSON.stringify(opts)},"globals":${JSON.stringify(p.globals)},"skip":${skip},"text":${JSON.stringify(p.text)},"utils":${JSON.stringify(utilsDump)},"ast":${astJSON(p.ast)}}`;
}

// ---------------------------------------------------------------------------
// Corpora.

function collectRuleCases(ruleNames) {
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
	for (const r of ruleNames) {
		current = r;
		try {
			require(path.join(testsDir, `${r}.js`));
		} catch (e) {
			console.error(`skip ${r}: ${e.message}`);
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
	const outFile = path.join(out, `${name}.jsonl`);
	const fd = fs.openSync(outFile, "w");
	const seen = new Set();
	let n = 0;
	let skipped = 0;
	for (const { src, code, languageOptions, fallback } of inputs) {
		const key = JSON.stringify([code, languageOptions]);
		if (seen.has(key)) {
			continue;
		}
		seen.add(key);
		let l = line(src, code, languageOptions);
		if (l === null && fallback) {
			l = line(src, code, fallback);
		}
		if (l === null) {
			skipped++;
			continue;
		}
		fs.writeSync(fd, `${l}\n`);
		n++;
	}
	fs.closeSync(fd);
	console.log(`${name}: ${n} inputs written, ${skipped} skipped -> ${outFile}`);
}

// synthCases are expressions that run getStaticValue's builtins on edge cases (number
// formatting of random doubles, string methods on surrogates, coercions, bigints, ...).
function synthCases() {
	let seed = 12345;
	const rand = () => {
		seed = (seed * 1103515245 + 12345) % 2147483648;
		return seed / 2147483648;
	};
	const lit = n => (Number.isNaN(n) ? "NaN" : n === Infinity ? "Infinity" : n === -Infinity ? "-Infinity" : Object.is(n, -0) ? "-0" : n < 0 ? `-${-n}` : String(n));
	const nums = [0, -0, 1, -1, 0.5, 1.5, 2.5, -2.5, 1.25, 1.005, 1.45, 0.1, 0.2, 0.3, 123.456, 1e21, 1e-7, 1.234e-7, 5e-324, 1.7976931348623157e308, 2 ** 53, 2 ** 53 + 2, 255, -255, 0.000001234, 999.995, 99.99, 1 / 3, 2 / 3, 123456789, NaN, Infinity, -Infinity];
	for (let i = 0; i < 400; i++) {
		const m = rand() * 10;
		const e = Math.floor(rand() * 60) - 30;
		nums.push(Number((m * 10 ** e).toPrecision(1 + Math.floor(rand() * 17))) * (rand() < 0.3 ? -1 : 1));
	}
	const out = [];
	for (const n of nums) {
		const x = `(${lit(n)})`;
		out.push(`${x}.toFixed(${Math.floor(rand() * 21)})`, `${x}.toPrecision(${1 + Math.floor(rand() * 21)})`, `${x}.toExponential(${Math.floor(rand() * 21)})`, `${x}.toExponential()`, `${x}.toString(${[2, 8, 16, 36, 10][Math.floor(rand() * 5)]})`, `String(${x})`, `${x} + ""`);
	}
	out.push(
		"(1).toFixed(101)", "(1).toFixed(-1)", "(1).toPrecision(0)", "(1).toFixed()", "(1).toPrecision()", "(255).toString(1)", "(255).toString(37)", "Number.prototype.toFixed(2)", "(1.5).toString(2)",
		"parseInt('0x1F')", "parseInt('  -12px')", "parseInt('101', 2)", "parseInt('z', 36)", "parseInt('12', 1)", "parseInt('123456789012345678901234567890')", "parseInt('')", "parseInt('-0')", "parseInt(0.0000005)", "parseInt('08')", "parseInt('0x')", "parseInt('ff', 16)", "parseInt('0xff', 16)", "parseInt('0xff', 10)", "parseInt(null, 36)", "parseInt('11', 2.9)", "parseInt('zzzzzzzzzzzzz', 36)",
		"parseFloat('3.14abc')", "parseFloat('.5')", "parseFloat('-.5e-3x')", "parseFloat('Infinityx')", "parseFloat('1e')", "parseFloat('e5')", "parseFloat('1.')", "parseFloat('-0')", "parseFloat('  +1e+400')", "parseFloat([' 7 '])",
		"Number('0b101')", "Number('')", "Number(' 12 ')", "Number('1_0')", "Number(null)", "Number([5])", "Number([1,2])", "Number({})", "Number(10n)", "Number()", "Number('-0x10')", "Number('.')", "Number('1e1000')", "Number.isNaN('x')", "isNaN('x')", "isFinite('12')", "isNaN(1n)", "Number.isFinite(Infinity)",
		"Math.max()", "Math.min()", "Math.max(1, NaN)", "Math.max(-0, 0)", "Math.min(0, -0)", "Math.max('3', [4])", "Math.round(-0.5)", "Math.round(2.5)", "Math.round(-2.5)", "Math.round(0.49999999999999994)", "Math.round(-0.2)", "Math.sign(-3)", "Math.sign(-0)", "Math.trunc(-4.7)", "Math.abs(-0)", "Math.ceil(-0.5)", "Math.floor(1.5)", "Math.sqrt(2)", "Math.fround(5.5)", "Math.fround(5.05)", "Math.clz32(1)", "Math.clz32(-1)", "Math.imul(3, -4)", "Math.imul(0xffffffff, 5)", "Math.pow(2, 10)", "Math.pow(2, 0.5)", "Math.pow(NaN, 0)", "2 ** 53", "2 ** 64", "3 ** 40", "(-2) ** 3", "(-0) ** 3", "0 ** -1", "Math.hypot(3, 4)", "Math.cbrt(27)", "Math.PI", "Math.E", "Math.sin(0)", "Math.random()",
		'"1" + 2', '1 + "2"', '[1,2] + ""', '({}) + ""', "[] + []", '1 - "x"', '"3" * "4"', "1 / 0", "-1 / 0", "0 / 0", "5 % -3", "-5 % 3", "5.5 % 2", "-0 % 5", "1 << 31", "-1 >>> 0", "-1 >> 28", "1 << 33", "2 ** -1", '"b" < "a"', '"10" < "9"', '10 < "9"', '"a" < 1', "null >= 0", "undefined < 1", "NaN <= NaN", "null == undefined", "null == 0", '"1" == 1', "true == 1", "[1] == 1", '[1] == "1"', "NaN != NaN", "[] == []", "({}) === ({})", '"\\ud83d" + "\\ude00"', '"a" + null', "true + 1", "null + undefined", '0.1 + 0.2', '1e21 + 1', "typeof NaN",
		"1n + 2n", "1n + 1", "5n / 2n", "-5n % 3n", "2n ** 64n", "1n < 2", "2 > 1n", "1n == 1", '1n == "1"', '"x" == 1n', '1n < "2"', "~5n", "-5n", "typeof 1n", "1n << 3n", "-9n >> 1n", "0n / 0n", "1n >>> 1n", "+1n", "2n ** -1n", "0x10n + 1n", "1n & 3n", "-1n | 4n", "1n ^ 3n", "1n + ''", "`${10n}`", "BigInt(10)", "BigInt('0x10')", "BigInt(' 12 ')", "BigInt('1.5')", "BigInt(1.5)", "BigInt(true)", "BigInt()", "BigInt(2 ** 60)", "1n == 1.5", "2n > 1.5", "String(-0n)",
		"typeof null", "typeof []", "typeof Math.max", "typeof Math", "typeof undefined", "void 0", '!""', "!!NaN", "~~3.7", '~"5"', "-'3'", "+[]", "+{}", "+'  0x1f '", "-null", "!Math",
		'[1,,3].join("-")', "[1,[2,[3,[4]]]].flat()", "[1,[2,[3,[4]]]].flat(Infinity)", "[1,[2]].flat(0)", "[1,,[2,,3]].flat()", "[1,2,3].at(-1)", "[1,2,3].at(5)", "[1,2,NaN].includes(NaN)", "[1,2,NaN].indexOf(NaN)", "[1,2,1].lastIndexOf(1)", "[1,2,1].lastIndexOf(1, -2)", "[1,2,1].lastIndexOf(1, undefined)", "[1,2,3].slice(-2)", "[1,2,3].slice(1, -1)", "[1,2].concat(3, [4, [5]])", "[,1].concat([,2])", "Array.isArray([])", "Array.isArray(Array.prototype)", "Array.of(1, 2)", "[null, undefined, 1].join()", "[1,2].toString()", "String([1,[2,3]])", '[..."a😀b"]', "[...[1,,2]]", "[...'']", "[...1]", "[...null]", "[1,,2].length", "[,].length", "[1,2].indexOf(2, -1)", "[1,2].includes(1, 5)", "[[1],[2]].join(';')", "[{}].join()", "[1,2].filter(Boolean)", "[3,1].sort()", "[1].map(String)", "[1,2].keys()",
		"Object.keys({b:1, a:2, 1:3, 0:4})", 'Object.values("ab")', "Object.entries([5,,6])", "Object.is(-0, 0)", "Object.is(NaN, NaN)", "Object.isFrozen(1)", "Object.isExtensible({})", "Object.isSealed([])", "Object.freeze({a:1})", "Object.seal([1])", "Object.preventExtensions({})", "Object({})", "new Object()", "Object(null)", "Object(1)", "new Object('x')", "Object.keys(null)", "Object.keys('')", "Object.keys(1)", "Object.keys(Math)",
		'({...[1,2], ..."xy", ...null, ...{a:1}})', '({a: 1, ["b" + 1]: 2, 3: 4, [1.5]: 5, __proto__: 6})', "({__proto__: null})", "({[1n]: 1, 2n: 2, 0x10: 3, 1e3: 4, .5: 5})", "({a: 1, a: 2, b: 3})", "({toString: 1}) + ''", "({toString: Math.max}) + ''", "({valueOf: 5}) + ''", "({get a() { return 1 }})", "({a() {}})", "({[Symbol.iterator]: 1})", "({...'😀'})",
		"String.fromCharCode(72, 105, 0x1F600)", "String.fromCodePoint(0x1F600, 97)", "String.fromCodePoint(-1)", "String.fromCodePoint(1.5)", "String.fromCharCode()", "String.raw`a\\n${1}b`", "String.raw({raw: ['x','y']}, 1, 2)", "String.raw({raw: 'abc'}, 1, 2, 3)", "String.raw({raw: []})", "String.raw()", "String(Symbol)", "String(Math)", "`${Math.max}`", "`${[1,2]}${{}}${null}`", "String(JSON)", "String(Object.prototype)", "String(String.prototype)", "String(Number.prototype)", "'' + Function.prototype", "String(Array.prototype)", "String(Reflect)", "`${Math}`",
		'encodeURIComponent("a b&ü😀")', 'encodeURI("http://x/a b?c=d#e")', 'encodeURIComponent("\\uD800")', "encodeURIComponent()", "decodeURIComponent('%41')", "escape('a b')", "unescape('%41')",
		"'abc'.length", "'abc'[1]", "'abc'['1.0']", "'abc'.foo", "'abc'[5]", "[1,2].length", "[1,2][-1]", "({a:1}).b", "({a:1}).toString", "({}).__proto__", "'a'.__proto__", "(1).__proto__", "Math.PI", "Math.max.name", "Math.max.length", "Number.MAX_SAFE_INTEGER", "Number.EPSILON", "Number.MIN_VALUE", "/a/g.flags", "/a/gimsuyd.flags", "/a/.source", "/a\\/b/.source", "/a/.lastIndex", "/a/.unicodeSets", "/a/.test", "/a/.test('a')", "/a/.global", "/[/]/.toString()", "String(/x/yi)", "/a/ + ''", "Map.prototype.size", "Map.prototype.size()", "Function.prototype.caller", "null?.a", "undefined?.a.b", "(null)?.a()", "Math.max?.(1,2)", "Math.nope?.(1)", "null.a", "undefined[0]", "Math?.max", "(void 0)?.()", "String.prototype.trim()", "String.prototype.toString()", "Math.toString()", "Math.max.toString()", "''.constructor", "[].constructor.isArray([])", "'x'.constructor.fromCharCode(65)", "({}).constructor.keys({a:1})", "'ab'.at.call('xy', 0)", "Object.prototype.toString.call([])",
		"'abc'.at(-1)", "'abc'.at(1.5)", "'abc'.at(100)", "'😀'.at(0)", "'abc'.charAt(1)", "'abc'.charAt(-1)", "'abc'.charCodeAt(-1)", "'😀'.codePointAt(0)", "'😀'.codePointAt(1)", "'abc'.codePointAt(9)", "'a'.concat(1, null, [1,2], {})", "'abc'.endsWith('c')", "'abc'.endsWith('b', 2)", "'abc'.endsWith(/c/)", "'abc'.includes('b', -5)", "'abc'.includes()", "'undefined'.includes()", "'abc'.indexOf('', 10)", "'abc'.indexOf('c', -1)", "'abca'.lastIndexOf('a', -1)", "'abca'.lastIndexOf('a', NaN)", "'abca'.lastIndexOf('a', 2)", "'abc'.lastIndexOf('')", "'abc'.normalize()", "'abc'.normalize('NFD')", "'abc'.normalize('x')", "'é'.normalize('NFD')", "'abc'.padEnd(5, 'xy')", "'abc'.padStart(10)", "'abc'.padStart(3, '')", "'abc'.padStart(6, '😀')", "'abc'.padEnd(-1)", "'abc'.slice(-2)", "'abc'.slice(1, -1)", "'abc'.slice(2, 1)", "'abcdef'.substr(-3, 2)", "'abc'.substr(1)", "'abc'.substr(-Infinity, 1)", "'abc'.substring(3, 1)", "'abc'.substring(NaN, 2)", "'AbC'.toLowerCase()", "'AbC'.toUpperCase()", "'straße'.toUpperCase()", "'İ'.toLowerCase()", "'  a b  '.trim()", "'\\uFEFF a\\u2028'.trimStart()", "' a '.trimEnd()", "' a '.trimLeft()", "' a '.trimRight()", "'abc'.toString()", "'abc'.startsWith('b', 1)", "'abc'.startsWith('')", "'a-b'.split('-')", "'ab'.repeat(2)", "'ab'.replace('a', 'c')", "'abc'.localeCompare('abd')", "'abc'.toLocaleUpperCase()", "'\\ud800'.at(0)", "'a\\ud800'.slice(1) + '\\udc00'", "'x'.padEnd(3, '\\ud800')",
		"Symbol.for('x')", "Symbol('x')", "new Map()", "new Set([1])", "new Date(0)", "Date.parse('2020-01-01')", "new RegExp('a', 'g')", "RegExp('a')", "new String('x')", "new Number(1)", "new Boolean(false)", "new Math.max()", "new BigInt(1)", "new Array(3)", "Array(3)", "JSON.stringify({a:1})", "Boolean([])", "Boolean(0n)", "String()", "String(null)", "String(undefined)", "String(123n)", "String([null])", "String({})", "isPrototypeOf(Object)",
		"[1, 2, 3].join(1n)", "['a', 'b'].join(undefined)", "[1].concat(Array.prototype)", "Array.prototype.concat.call(1, 2)", "Array.prototype.join.call('abc')",
	);
	const programs = out.map(e => `(${e});`);
	programs.push(
		"const a = [1, 2]; a.push(3); a.length;",
		"const a = [1, 2]; a.length; a[0];",
		"const o = {x: 1}; o.x = 2; o.x;",
		"const o = {x: 1}; o.x;",
		"let n = 1; n;",
		"let n = 1; n = 2; n;",
		"var v = 'x'; v + v;",
		"const a = b, b = a; a;",
		"const a = [1]; a[a]();",
		"const k = 'push'; const a = [1]; a[k](2); a;",
		"const s = 'abc'; s.length + s;",
		"const f = String.prototype.trim; f();",
		"const {x} = {x: 1}; x;",
		"const r = /a/g; r.flags + r.source;",
		"const big = 10n ** 20n; big * big;",
		"const t = `a${1}b${'c'}`; t;",
		"const m = Math; m.max(1, 2);",
		"function f() { const x = 1; return x + 1; }",
		"const x = 1; { const x = 2; x; } x;",
		"const arr = [1, 2]; arr.sort(); arr;",
		"const obj = {a: [1]}; obj.a.push(2); obj;",
		"const str = 'x'; str.foo = 1; str;",
		"const u = undefined; u;",
		"let i = 0; i++; i;",
		"const deep = " + "1 + ".repeat(800) + "1; deep;",
		"const NaN = 1; NaN;",
		"const undefined = 1; undefined;",
		"for (const q of [1]) { q; }",
	);
	return programs.map((code, i) => ({ src: `synth#${i}`, code, languageOptions: { sourceType: "script" } }));
}

fs.mkdirSync(out, { recursive: true });
writeCorpus("synth", synthCases());
const ruleNames = fs
	.readFileSync(path.join(__dirname, "rules.txt"), "utf8")
	.split("\n")
	.map(l => l.trim())
	.filter(l => l && !l.startsWith("#"));
writeCorpus("rules", collectRuleCases(ruleNames));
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

// Writes random ESLint CLI cases (JSONL: name, args, stdin) for the regexrules group
// (no-control-regex, no-empty-character-class, no-invalid-regexp,
// no-misleading-character-class, no-regex-spaces, no-useless-backreference,
// no-useless-escape, no-loss-of-precision), to record with linter-record-cases.mjs.
//
//   node regexrules-fuzz-inputs.cjs <eslint dir> <out.jsonl> [count] [seed]
//
// Lines espree rejects (as a module, the CLI's default for .js) are dropped.
"use strict";
const fs = require("node:fs");
const path = require("node:path");

const [eslintDir, out, countArg, seedArg] = process.argv.slice(2);
const espree = require(path.join(path.resolve(eslintDir), "node_modules", "espree"));
function parses(src) {
	try {
		espree.parse(src, { ecmaVersion: "latest", sourceType: "module" });
		return true;
	} catch {
		return false;
	}
}
const count = Number(countArg || 400);
let seed = Number(seedArg || 1);
function rnd() {
	seed = (seed * 1103515245 + 12345) & 0x7fffffff;
	return seed / 0x80000000;
}
const pick = a => a[Math.floor(rnd() * a.length)];
const int = n => Math.floor(rnd() * n);

const regexTokens = [
	"a", "b", "  ", "   ", " ", " +", "  *", "  ?", "  {2}", "\\ ", "[  ]", "[ a  ]", "\\x1f", "\\x0a", "\\u001f", "\\u{1f}",
	"\\t", "\\n", "\\0", "\\1", "\\2", "\\k<n>", "(?<n>x)", "(a)", "(", ")", "(?:", "(?=", "(?!", "(?<=", "(?<!",
	"|", "[", "]", "[]", "[^]", "\\[", "\\]", "\\-", "-", "\\^", "^", "$", "\\$", "\\.", ".", "\\/", "\\@", "\\#", "\\a",
	"\\e", "\\%", "\\&", "\\!", "\\,", "\\:", "\\=", "\\~", "\\`", "\\'", "\\\"", "\\\\", "{", "}", "\\{", "\\}", "*", "+", "?",
	"\\d", "\\D", "\\w", "\\b", "\\B", "\\p{L}", "\\P{M}", "\\q{ab}", "&&", "--", "\\&\\&", "[a--b]", "[a&&b]",
	"👍", "🇯🇵", "🇯", "🇵", "👶🏻", "🏻", "👨‍👩‍👦", "\u200d", "Á", "A\u0301", "\u0301", "\\u0301", "\\u{1F44D}", "\\uD83D\\uDC4D",
	"\\uD83D", "\\uDC4D", "\\u200d", "\\u{200d}", "\\🇯", "\\👍", "\\\u0301", "\\c", "\\cA", "x{1,", "\\8", "\\9",
];
const classTokens = ["a", "-", "\\-", "^", "\\^", "\\.", "\\$", "\\(", "\\)", "\\[", "\\]", "]", "[", "\\/", "\\!", "!", "!!", "\\!\\!",
	"👍", "🇯🇵", "👶🏻", "👨‍👩‍👦", "A\u0301", "\\u0301", "\\u{1F44D}", "\\uD83D\\uDC4D", "\\u{D83D}\\u{DC4D}", "  ", " ", "a-z", "\\d", "\\q{a|b}",
	"&&", "--", "\\&", "\\&\\&", "\\-\\-", "[a]", "\\🇯\\🇵", "\\👶\\🏻", "x\\u200dy", "x\u200dy\u200dz", "\\x1f", "\\x00-\\x1f", "\\#", "\\~\\~", "\\%"];

function regexPattern() {
	let p = "";
	const n = 1 + int(6);
	for (let i = 0; i < n; i++) {
		if (rnd() < 0.3) {
			let c = (rnd() < 0.3 ? "^" : "") ;
			const m = int(4);
			for (let j = 0; j < m; j++) c += pick(classTokens);
			p += "[" + c + "]";
		} else {
			p += pick(regexTokens);
		}
	}
	return p;
}
const flagsList = ["", "", "u", "v", "g", "i", "gu", "uv", "y", "d", "s", "gg", "x", "uu", "z", "m"];

function escapeForString(p, q) {
	return p.replace(/\\/gu, "\\\\").split(q).join("\\" + q).replace(/\n/gu, "\\n");
}
function regexUse() {
	const p = regexPattern();
	const f = pick(flagsList);
	const k = int(9);
	switch (k) {
		case 0: case 1: case 2:
			if (p.includes("/") && !p.includes("\\/")) return `/${p.replace(/\//gu, "\\/")}/${f.replace(/[^dgimsuvy]/gu, "")}`;
			if (p === "" ) return "/(?:)/";
			return `/${p}/${["", "u", "v", "g", "i"][int(5)]}`;
		case 3: return `new RegExp("${escapeForString(p, '"')}", "${f}")`;
		case 4: return `RegExp('${escapeForString(p, "'")}')`;
		case 5: return `new RegExp(\`${escapeForString(p, "`").replace(/\$\{/gu, "\\${")}\`, \`${f}\`)`;
		case 6: return `new RegExp("${escapeForString(p, '"')}", flags)`;
		case 7: return `new RegExp('${p.replace(/'/gu, "\\'").replace(/\n/gu, "\\n")}')`; // raw escapes in a string
		default: return `new window.RegExp("${escapeForString(p, '"')}", ${pick(["'u'", "\"\"", "`v`", "f", "'g' + 'u'"])})`;
	}
}

function numberLit() {
	const digits = n => { let s = ""; for (let i = 0; i < n; i++) s += "0123456789"[int(10)]; return s; };
	switch (int(12)) {
		case 0: return digits(1 + int(25));
		case 1: return digits(1 + int(5)) + "." + digits(int(25));
		case 2: return "0." + "0".repeat(int(10)) + digits(1 + int(20));
		case 3: return digits(1 + int(20)) + "e" + pick(["", "+", "-"]) + int(400);
		case 4: return "0x" + "0123456789abcdefABCDEF".split("").sort(() => rnd() - 0.5).join("").slice(0, 1 + int(20));
		case 5: return "0b" + Array.from({ length: 1 + int(70) }, () => int(2)).join("");
		case 6: return "0o" + Array.from({ length: 1 + int(25) }, () => int(8)).join("");
		case 7: return "0" + Array.from({ length: 1 + int(22) }, () => int(8)).join("");
		case 8: return pick(["9007199254740993", "9007199254740992", "1e21", "123456789012345678901234567890", "0.1", "1.0000000000000001", "5e-324", "2e-324", "1.7976931348623157e308", "1.8e308", "0.0", "0e5", "00", "0.00e0", "1_000_000", "1_000_000_000_000_000_001", "0x1_0000_0000_0000_0001", "0X20000000000001", "08", "09.5", "1.", "1.e5", ".5", ".12345678901234567890"]);
		case 9: return digits(1 + int(3)) + "_" + digits(1 + int(3)) + "." + digits(1 + int(18)) + "e-" + int(30);
		case 10: return "." + digits(1 + int(22)) + (rnd() < 0.5 ? "E" + int(20) : "");
		default: return digits(1 + int(17)) + "0".repeat(int(10)) + "." + "0".repeat(int(3));
	}
}

const strTokens = ["a", "\\a", "\\d", "\\$", "\\{", "${x}", "$\\{", "\\${", "\\'", '\\"', "\\`", "\\\\", "\\n", "\\0", "\\1", "\\8", "\\x41", "\\u0041",
	"\\u{1F44D}", "\\👍", "\\#", "\\ ", "\\\n", "\\\r\n", "\\\u2028", "\\-", "\\/", "\\e", "\\.", "\\@", "\\}", "\\[", "\\]", "👍", " "];
function stringLit() {
	let s = "";
	for (let i = 0, n = 1 + int(5); i < n; i++) s += pick(strTokens);
	const q = pick(["'", '"', "`", "`", "tag`"]);
	if (q === "'" || q === '"') {
		s = s.replace(/\$\{x\}/gu, "${");
		s = s.split(q).join("\\" + q);
		s = s.replace(/(^|[^\\])(['"])/gu, "$1\\$2");
		return q + s.replace(/(?<!\\)[\r\n\u2028]/gu, "") + q;
	}
	s = s.replace(/(^|[^\\])`/gu, "$1\\`");
	return (q === "tag`" ? "tag`" : "`") + s + "`";
}

function line() {
	switch (int(9)) {
		case 0: case 1: case 2: case 3: return `x = ${regexUse()};`;
		case 4: case 5: return `n = ${numberLit()};`;
		case 6: case 7: return `s = ${stringLit()};`;
		default: return pick(['"use\\ strict";', "var RegExp = foo; new RegExp('a  b');", "const p = '[👍]'; new RegExp(p);", "new RegExp(/[👍]/, 'u');", "new RegExp(/[👍]/);", "new RegExp(5);", "RegExp(...a);"]);
	}
}

const rules = ["no-control-regex", "no-empty-character-class", "no-invalid-regexp", "no-misleading-character-class", "no-regex-spaces", "no-useless-backreference", "no-useless-escape", "no-loss-of-precision"];
const ruleVariants = [
	Object.fromEntries(rules.map(r => [r, "error"])),
	{ ...Object.fromEntries(rules.map(r => [r, "error"])), "no-misleading-character-class": ["error", { allowEscape: true }], "no-useless-escape": ["error", { allowRegexCharacters: ["-", "#", "@", "a"] }], "no-invalid-regexp": ["error", { allowConstructorFlags: ["x", "z", "u"] }] },
];
const lines = [];
for (let i = 0; i < count; i++) {
	let src = "";
	for (let j = 0, n = 5 + int(15); j < n; j++) {
		const l = line();
		if (parses(src + l)) src += l + (rnd() < 0.1 ? "\r\n" : "\n");
	}
	const args = ["--no-config-lookup", "--rule", JSON.stringify(ruleVariants[i % 2]), "--stdin", "--stdin-filename", "f.js", "-f", i % 3 === 0 ? "stylish" : "json"];
	if (i % 4 === 1) args.push("--fix-dry-run");
	lines.push(JSON.stringify({ name: `rxfuzz-${String(i).padStart(4, "0")}`, args, stdin: src }));
}
fs.writeFileSync(out, lines.join("\n") + "\n");
console.log(`wrote ${lines.length} cases to ${out}`);

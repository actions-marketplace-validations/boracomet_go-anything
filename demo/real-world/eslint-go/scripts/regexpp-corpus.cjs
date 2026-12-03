// Writes the comparison corpus of linter-go/regexpp: pattern / flags pairs collected from
// ESLint's rule tests (every regex literal and every string given to RegExp(...) / new
// RegExp(...) in the code snippets of tests/lib/rules/*.js, and in the test files themselves),
// from ESLint's lib/ and from the real repos, plus synthetic edge cases; then, for each one,
// regexpp's results (as the ESLint clone's node_modules has it):
//   - pattern lines: for modes none/u/v x strict false/true at the default ecmaVersion, the
//     validatePattern result (ok or message + index), the validator's callback trace and the
//     parsePattern AST (JSON, parent as "Type@start", backreference/group links as "@start");
//     and validatePattern alone at ecmaVersion 5, 2015, 2017, 2018, 2019, 2020, 2022, 2023,
//     2024 for each mode;
//   - literal lines: validateLiteral trace and parseLiteral AST for several options;
//   - flags lines: validateFlags and parseFlags at several ecmaVersions.
// Strings go as UTF-16 code unit arrays (u16) so lone surrogates survive.
// Usage: node regexpp-corpus.cjs <eslint clone> <out dir> [extra source dirs...]
"use strict";

const fs = require("node:fs");
const path = require("node:path");

const [eslintDir, outDir, ...extraDirs] = process.argv.slice(2);
const req = (m) => require(require.resolve(m, { paths: [eslintDir] }));
const regexpp = req("@eslint-community/regexpp");
const espree = req("espree");

const patterns = new Map(); // key -> { src, flags }
const literals = new Set();
const flagStrings = new Set();

function addPattern(src, flags) {
	if (typeof src !== "string" || src.length > 2000) return;
	patterns.set(src, true);
	if (typeof flags === "string") flagStrings.add(flags);
}

function scanCode(code) {
	let tokens;
	for (const sourceType of ["module", "script"]) {
		try {
			tokens = espree.tokenize(code, { ecmaVersion: "latest", sourceType, ecmaFeatures: { jsx: true } });
			break;
		} catch {
			tokens = null;
		}
	}
	if (tokens) {
		for (const t of tokens) {
			if (t.type === "RegularExpression") {
				addPattern(t.regex.pattern, t.regex.flags);
				literals.add(t.value);
			}
		}
	}
	let ast = null;
	for (const sourceType of ["module", "script"]) {
		try {
			ast = espree.parse(code, { ecmaVersion: "latest", sourceType, ecmaFeatures: { jsx: true } });
			break;
		} catch {
			ast = null;
		}
	}
	return ast;
}

function walk(node, fn) {
	if (!node || typeof node.type !== "string") return;
	fn(node);
	for (const k of Object.keys(node)) {
		if (k === "parent") continue;
		const v = node[k];
		if (Array.isArray(v)) v.forEach((c) => c && typeof c.type === "string" && walk(c, fn));
		else if (v && typeof v.type === "string") walk(v, fn);
	}
}

function stringValue(n) {
	if (!n) return undefined;
	if (n.type === "Literal" && typeof n.value === "string") return n.value;
	if (n.type === "TemplateLiteral" && n.expressions.length === 0) return n.quasis[0].value.cooked;
	return undefined;
}

function collectRegExpCalls(ast) {
	walk(ast, (n) => {
		if ((n.type === "CallExpression" || n.type === "NewExpression") && n.callee.type === "Identifier" && n.callee.name === "RegExp") {
			const p = stringValue(n.arguments[0]);
			if (typeof p === "string") addPattern(p, stringValue(n.arguments[1]));
		}
	});
}

function scanFile(file, nested) {
	let text;
	try {
		text = fs.readFileSync(file, "utf8");
	} catch {
		return;
	}
	const ast = scanCode(text);
	if (!ast) return;
	collectRegExpCalls(ast);
	if (!nested) return;
	// Code snippets of the tests: every string and expression-less template.
	walk(ast, (n) => {
		const s = stringValue(n);
		if (typeof s === "string" && s.length < 20000) {
			const inner = scanCode(s);
			if (inner) collectRegExpCalls(inner);
			// The string itself may be a pattern given to a rule option or a RegExp call.
		}
	});
}

function listJs(dir, out = []) {
	let ents;
	try {
		ents = fs.readdirSync(dir, { withFileTypes: true });
	} catch {
		return out;
	}
	for (const e of ents) {
		if (e.name === "node_modules" || e.name.startsWith(".")) continue;
		const p = path.join(dir, e.name);
		if (e.isDirectory()) listJs(p, out);
		else if (/\.(c|m)?js$/.test(e.name)) out.push(p);
	}
	return out;
}

for (const f of listJs(path.join(eslintDir, "tests/lib/rules"))) scanFile(f, true);
for (const f of listJs(path.join(eslintDir, "lib"))) scanFile(f, false);
for (const d of extraDirs) for (const f of listJs(d)) scanFile(f, false);

const collected = patterns.size;

// --- synthetic edge cases ----------------------------------------------------------------
const synth = [
	"", "a", "abc", "a|b|", "|", "^$", "\\b\\B", "a*b+c?", "a*?b+?c??", "a{1}", "a{1,}", "a{1,2}", "a{2,1}", "a{1,2}?",
	"a{", "a{1", "a{1,", "a{,1}", "{", "}", "]", "a{99999999999999999999}", "a{1,99999999999999999999999}",
	"x{9007199254740993}", "{1}", "a**", "a{1}{2}", "^*", "$+", "\\b*", "(?=a)*", "(?!a)+", "(?<=a)*", "(?<!a)?",
	"(", ")", "(a", "a)", "()", "(?:)", "(?:a|b)", "(?", "(?a)", "(?<a>)", "(?<a>x)\\k<a>", "\\k<a>(?<a>x)",
	"\\k<b>(?<a>x)", "\\k", "\\k<a>", "\\ka", "(?<a>a)|(?<a>b)", "(?<a>a)(?<a>b)", "(?:(?<a>a)|(?<a>b))\\k<a>",
	"((?<a>a)|b)(?<a>c)", "(?<a>a)|((?<a>b)|(?<a>c))", "(?<$>a)", "(?<_1>a)", "(?<1a>a)", "(?<\\u0061>a)",
	"(?<\\u{61}>a)", "(?<a\\u{10FFFF}>a)", "(?<𝒜>a)", "(?<\\ud835\\udc9c>a)", "(?<a", "(?<>a)", "(?<a>a)\\k<a",
	"(a)\\1", "\\1(a)", "(a)\\2", "\\0", "\\00", "\\01", "\\012", "\\0123", "\\377", "\\400", "\\8", "\\9",
	"(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)\\10", "\\10", "(a)\\10", "\\c", "\\cA", "\\ca", "\\c1", "\\c_", "\\c*", "[\\c]",
	"[\\cA]", "[\\c1]", "[\\c_]", "[\\c*]", "\\x", "\\x4", "\\x41", "\\xg1", "\\u", "\\u004", "\\u0041",
	"\\u{41}", "\\u{110000}", "\\u{}", "\\u{0000000041}", "\\u{FFFFFFFFFFFFFFFFFF}", "\\ud83d\\ude00", "\\ud83d",
	"\\ude00", "\\ud83d\\u{de00}", "\\f\\n\\r\\t\\v", "\\-", "\\/", "\\a", "\\e", "\\q", "\\z", "\\_", "\\$",
	"\\.", "\\*", "\\ ", "\\é", "\\\\", "\\", "a\\", "[", "[]", "[^]", "[a-z]", "[z-a]", "[a-]", "[-a]", "[a-b-c]",
	"[\\d-a]", "[a-\\d]", "[\\d-\\w]", "[\\w-]", "[\\b]", "[\\B]", "[\\-]", "[\\]]", "[]]", "[a]]", "[[]", "[[]]",
	"[^a]", "[\\^]", "[\\s\\S]", "[\\0]", "[\\01]", "[\\8]", "[\\x41-\\x5A]", "[\\u0041-\\u{5A}]", "[😀-😂]",
	"[\\ud83d\\ude00-\\ud83d\\ude02]", "[\\ud83d-\\ude00]", ".", "\\d\\D\\s\\S\\w\\W", "\\p{L}", "\\P{L}",
	"\\p{Letter}", "\\p{gc=L}", "\\p{General_Category=Letter}", "\\p{sc=Latin}", "\\p{Script=Greek}",
	"\\p{scx=Grek}", "\\p{Script_Extensions=Latin}", "\\p{sc=Kawi}", "\\p{sc=Nag_Mundari}", "\\p{sc=Todhri}",
	"\\p{sc=Unknown}", "\\p{sc=Sunuwar}", "\\p{ASCII}", "\\p{Any}", "\\p{Assigned}", "\\p{Emoji}",
	"\\p{Extended_Pictographic}", "\\p{EBase}", "\\p{RGI_Emoji}", "\\P{RGI_Emoji}", "[\\p{RGI_Emoji}]",
	"[^\\p{RGI_Emoji}]", "\\p{Basic_Emoji}", "\\p{Emoji_Keycap_Sequence}", "\\p{RGI_Emoji_Flag_Sequence}",
	"\\p{foo}", "\\p{L", "\\p{}", "\\p", "\\pL", "\\p{gc=}", "\\p{=L}", "\\p{gc=Foo}", "\\p{Foo=Bar}", "\\p{L=L}",
	"\\p{lowercase}", "\\p{Lowercase}", "\\p{digit}", "\\p{cntrl}", "\\p{RGI_Emoji=x}",
	"[a&&b]", "[a--b]", "[[a]&&[b]]", "[[a]--[b]]", "[\\w&&\\d]", "[\\w--\\d]", "[a&&b&&c]", "[a--b--c]",
	"[a&&b--c]", "[a--b&&c]", "[a&&&b]", "[a&&]", "[&&a]", "[a--]", "[--a]", "[a-z&&b]", "[ab&&c]", "[a&b]",
	"[a!!b]", "[!!]", "[a##]", "[\\q{abc}]", "[\\q{a|bc|}]", "[\\q{}]", "[\\q{a}]", "[^\\q{a}]", "[^\\q{ab}]",
	"[^\\q{a|bc}]", "[\\q{abc]", "[\\q{\\d}]", "[\\q{a\\|b}]", "[\\q{\\x41}]", "[[\\q{ab}]--[a]]",
	"[^[\\q{ab}]--[a]]", "[^[\\q{ab}]&&[a]]", "[^[\\q{ab}]&&\\q{a}]", "[[[a]]]", "[[^a][b]]", "[a[b]c]", "[a-z[b]]",
	"[(]", "[)]", "[{]", "[}]", "[/]", "[|]", "[-]", "[a-]", "[\\&]", "[\\!]", "[\\(]", "[\\b]", "[\\q]",
	"[\\p{L}--\\p{N}]", "[\\p{L}&&\\p{Lu}]", "[\\d--[0-4]]", "[^\\d&&[0-4]]", "[\\P{RGI_Emoji}]",
	"(?i:a)", "(?m:a)", "(?s:a)", "(?ims:a)", "(?-i:a)", "(?i-m:a)", "(?i-i:a)", "(?ii:a)", "(?-ii:a)", "(?-:a)",
	"(?i-:a)", "(?x:a)", "(?i)", "(?i:", "(?i-", "(?-i)a", "(?i-ms:a)", "(?ms-i:a)", "(?ss:a)",
	"(?<=a)b", "(?<!a)b", "(?<=(?<a>x))\\k<a>", "(?<=\\1(a))", "(a)(?<!\\1)", "(?=(a))\\1", "(?!(a))\\1",
	"(a)|\\1", "(a\\1)", "\\k<a>|(?<a>b)", "(?<a>.)(?<b>.)\\k<a>\\k<b>", "(?<a>x)|(?<a>y)\\k<a>",
	"\\u{1F600}", "😀", "😀*", "[😀]", "\ud83d", "\ude00", "a\ud83d", "\ud83d*", "[\ud83d]", "[\ud83d-\ude00]",
	"😀+", " ", "\n", "\r", "a\nb", "[\n]", "\\ ",
	"\\u{ff}\\u{FF}", "\\u{0}", "\\c\\d", "\\c[", "a\\c", "^\\c", "[\\c\\d]", "[\\c-]", "[\\c-a]",
	"\\a\\b\\c\\d\\e\\f\\g\\h\\i\\j\\k\\l\\m\\n\\o\\p\\q\\r\\s\\t\\u\\v\\w\\x\\y\\z",
	"\\A\\B\\C\\D\\E\\F\\G\\H\\I\\J\\K\\L\\M\\N\\O\\P\\Q\\R\\S\\T\\U\\V\\W\\X\\Y\\Z",
	"[\\a\\c\\e\\g\\h\\i\\j\\k\\l\\m\\o\\p\\q\\y\\z]", "[\\A\\B\\C\\E\\F\\G\\H\\I\\J\\K\\L\\M\\N\\O\\P\\Q\\R\\T\\U\\V\\X\\Y\\Z]",
	"\\!\\\"\\#\\%\\&\\'\\,\\:\\;\\<\\=\\>\\@\\`\\~", "[\\!\\\"\\#\\%\\&\\'\\,\\:\\;\\<\\=\\>\\@\\`\\~]",
	"[\\!\\#\\%\\&\\,\\:\\;\\<\\=\\>\\@\\`\\~\\-]",
	"a{0}", "a{0,0}", "a{,}", "a{1,2,3}", "x{1}?", "(?:a){2}", "\\1{2}", "[a]{1,}", "\\p{L}{2}", "(?=a){2}",
	"(?<a>a)\\k<a>{2}", "(?<=a)+", "a|*", "a(|)b", "((((((a))))))", "(?:(?:(?:a)))", "a(?=b)c", "\\B+", "^+",
	"(?<a>a)(?<b>b)(?<c>c)\\k<c>\\k<b>\\k<a>", "(?<a>a)|(?<b>b)|(?<a>c)", "((?<a>a)|(?<a>b))\\k<a>",
	"(?:(?<a>a)|(?<a>b))(?<a>c)", "(?<a>a)\\k<a>(?<b>b)|(?<b>c)\\k<b>", "\\k<a>(?<a>b)|\\k<a>",
	"[\\-a]", "[a\\-z]", "[\\u{1F600}]", "[\\u{1F600}-\\u{1F602}]", "[\\u{1F602}-\\u{1F600}]",
	"^[\\w.+-]+@[\\w-]+\\.[\\w.-]+$", "(\\d{3})-(\\d{4})", "/", "a/b", "\\//", "[/]/", "\\u{10FFFF}", "\\u{10FFFF}+",
];
for (const s of synth) addPattern(s);

// Prefixes of every pattern (truncation reaches the error paths) and seeded mutations
// (a syntax character inserted or a code unit dropped).
const base = [...patterns.keys()];
for (const s of base) {
	if (s.length > 80) continue;
	for (let i = 1; i < s.length; i++) addPattern(s.slice(0, i));
}
let seed = 12345;
const rnd = (n) => {
	seed = (seed * 1103515245 + 12345) % 2147483648;
	return seed % n;
};
const INSERT = ["(", ")", "[", "]", "{", "}", "\\", "|", "?", "*", "+", "-", "^", "$", "&&", "--", "<", ">",
	"\\k", "\\q{", "\\p{", "\\u", "\\x", "\\c", "0", "1", "9", ",", "(?<a>", "(?:", "(?=", "(?<=", "\ud83d", "😀"];
for (const s of base) {
	if (s.length === 0 || s.length > 200) continue;
	for (let k = 0; k < 4; k++) {
		const i = rnd(s.length + 1);
		addPattern(s.slice(0, i) + INSERT[rnd(INSERT.length)] + s.slice(i));
		const j = rnd(s.length);
		addPattern(s.slice(0, j) + s.slice(j + 1));
	}
}
for (const s of ["", "g", "i", "m", "s", "u", "y", "d", "v", "gimsuyd", "gimsuydv", "uv", "gg", "ii", "x", "gx",
	"G", "dgimsuy", "\ud83d", "😀", "gimsuyvd", "ig", "ab", "-", "imsg", "vv", "uu"]) flagStrings.add(s);
const synthLits = ["/a/", "/a/g", "/a/u", "/a/v", "/a/uv", "/a/gg", "/a/x", "//", "/*/", "/a", "a/", "", "/[/]/",
	"/[a/", "/\\/", "/(?<a>x)\\k<a>/", "/\\k<a>/", "/\\k<a>/u", "/a\n/", "/\\p{L}/u", "/\\p{L}/", "/[\\q{a}]/v",
	"/[a&&b]/v", "/(?i:a)/", "/😀/u", "/\ud83d/u", "/a/gimsuyd", "/\\u{41}/u", "/a{2,1}/", "/(/", "/)/", "/a/ug",
	"/(?<a>a)|(?<a>b)/", "/[\\]]/", "/\\c/", "x/a/", "/a/\ud83d"];
for (const l of synthLits) literals.add(l);

// --- running regexpp ----------------------------------------------------------------------
const num = (n) => (typeof n === "number" && !Number.isFinite(n) ? String(n) : n);

function errOf(e) {
	if (e instanceof regexpp.RegExpSyntaxError) return { m: e.message, i: e.index };
	return { m: String(e && e.message), x: 1 };
}

function ser(n) {
	if (Array.isArray(n)) return n.map(ser);
	const o = {};
	for (const k of Object.keys(n)) {
		const v = n[k];
		if (k === "parent") o.parent = v ? `${v.type}@${v.start}` : null;
		else if (k === "resolved") o.resolved = Array.isArray(v) ? v.map((g) => `@${g.start}`) : `@${v.start}`;
		else if (k === "references") o.references = v.map((r) => `@${r.start}`);
		else if (v && typeof v === "object") o[k] = ser(v);
		else o[k] = num(v);
	}
	return o;
}

const HANDLERS = ["onLiteralEnter", "onLiteralLeave", "onRegExpFlags", "onPatternEnter", "onPatternLeave",
	"onDisjunctionEnter", "onDisjunctionLeave", "onAlternativeEnter", "onAlternativeLeave", "onGroupEnter",
	"onGroupLeave", "onModifiersEnter", "onModifiersLeave", "onAddModifiers", "onRemoveModifiers",
	"onCapturingGroupEnter", "onCapturingGroupLeave", "onQuantifier", "onLookaroundAssertionEnter",
	"onLookaroundAssertionLeave", "onEdgeAssertion", "onWordBoundaryAssertion", "onAnyCharacterSet",
	"onEscapeCharacterSet", "onUnicodePropertyCharacterSet", "onCharacter", "onBackreference",
	"onCharacterClassEnter", "onCharacterClassLeave", "onCharacterClassRange", "onClassIntersection",
	"onClassSubtraction", "onClassStringDisjunctionEnter", "onClassStringDisjunctionLeave",
	"onStringAlternativeEnter", "onStringAlternativeLeave"];

function tracer(opts, trace) {
	const o = { ...opts };
	for (const h of HANDLERS) o[h] = (...args) => trace.push([h, ...args.map(num)]);
	return o;
}

const MODES = [
	["none", undefined],
	["u", { unicode: true }],
	["v", { unicodeSets: true }],
];
const configs = [];
for (const strict of [false, true]) for (const [m] of MODES) configs.push({ kind: "parse", mode: m, strict });
for (const ecma of [5, 2015, 2017, 2018, 2019, 2020, 2022, 2023, 2024]) for (const [m] of MODES) configs.push({ kind: "validate", mode: m, ecma });
const litConfigs = [{ strict: false }, { strict: true }, { ecmaVersion: 2018 }, { ecmaVersion: 2015 }];
const flagEcmas = [5, 2015, 2018, 2022, 2025];

const u16 = (s) => Array.from({ length: s.length }, (_, i) => s.charCodeAt(i));
const modeFlags = Object.fromEntries(MODES);

function runPattern(src) {
	return configs.map((c) => {
		const flags = modeFlags[c.mode];
		if (c.kind === "validate") {
			try {
				new regexpp.RegExpValidator({ ecmaVersion: c.ecma }).validatePattern(src, 0, src.length, flags);
				return null;
			} catch (e) {
				return errOf(e);
			}
		}
		const opts = c.strict ? { strict: true } : {};
		const trace = [];
		let v = null;
		try {
			new regexpp.RegExpValidator(tracer(opts, trace)).validatePattern(src, 0, src.length, flags);
		} catch (e) {
			v = errOf(e);
		}
		let a;
		try {
			a = ser(new regexpp.RegExpParser(opts).parsePattern(src, 0, src.length, flags));
		} catch (e) {
			a = { error: errOf(e) };
		}
		return { v, t: trace, a };
	});
}

function runLiteral(src) {
	return litConfigs.map((opts) => {
		const trace = [];
		let v = null;
		try {
			new regexpp.RegExpValidator(tracer(opts, trace)).validateLiteral(src);
		} catch (e) {
			v = errOf(e);
		}
		let a;
		try {
			a = ser(new regexpp.RegExpParser(opts).parseLiteral(src));
		} catch (e) {
			a = { error: errOf(e) };
		}
		return { v, t: trace, a };
	});
}

function runFlags(src) {
	return flagEcmas.map((ecmaVersion) => {
		const trace = [];
		let v = null;
		try {
			new regexpp.RegExpValidator(tracer({ ecmaVersion }, trace)).validateFlags(src);
		} catch (e) {
			v = errOf(e);
		}
		let a;
		try {
			a = ser(new regexpp.RegExpParser({ ecmaVersion }).parseFlags(src));
		} catch (e) {
			a = { error: errOf(e) };
		}
		return { v, t: trace, a };
	});
}

fs.mkdirSync(outDir, { recursive: true });
const lines = [JSON.stringify({ configs, litConfigs, flagEcmas, version: JSON.parse(fs.readFileSync(path.join(eslintDir, "node_modules/@eslint-community/regexpp/package.json"), "utf8")).version })];
for (const src of patterns.keys()) lines.push(JSON.stringify({ k: "p", u16: u16(src), r: runPattern(src) }));
for (const src of literals) lines.push(JSON.stringify({ k: "l", u16: u16(src), r: runLiteral(src) }));
for (const src of flagStrings) lines.push(JSON.stringify({ k: "f", u16: u16(src), r: runFlags(src) }));
fs.writeFileSync(path.join(outDir, "corpus.jsonl"), lines.join("\n") + "\n");
console.log(`patterns: ${patterns.size} (${collected} collected, ${patterns.size - collected} synthetic new), literals: ${literals.size}, flags: ${flagStrings.size}`);

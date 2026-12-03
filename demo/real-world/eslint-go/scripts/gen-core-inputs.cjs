// node scripts/gen-core-inputs.cjs <out.jsonl>
//
// Linter-core CLI runs: directives, inline config, unused directives, fixes and fix types,
// severities, formats, colors, exit codes and the CLI flags of the stdin path, each snippet
// under several flag sets. Written by hand for this port; nothing is taken from ESLint's tests.
"use strict";

const fs = require("node:fs");

const out = process.argv[2];
const R = rules => JSON.stringify(rules);
const base = ["--no-config-lookup"];
const lines = [];
const add = (name, args, stdin) => lines.push(JSON.stringify({ name: `core-${name}`, args, stdin }));

const snippets = {
	"disable-all": "/* eslint-disable */\nvar a = b == c;\ndebugger;\n",
	"disable-enable": "/* eslint-disable eqeqeq */\nvar a = b == c;\n/* eslint-enable eqeqeq */\nvar d = e == f;\ndebugger;\n",
	"disable-line": "var a = b == c; // eslint-disable-line eqeqeq\nvar d = e == f; // eslint-disable-line\ndebugger; // eslint-disable-line no-console\n",
	"disable-next-line": "// eslint-disable-next-line eqeqeq\nvar a = b == c;\n/* eslint-disable-next-line\n  no-debugger */\ndebugger;\n// eslint-disable-next-line no-debugger -- because\nvar x = y == z;\n",
	"disable-justified": "/* eslint-disable eqeqeq -- legacy code */\nvar a = b == c;\n// eslint-disable-next-line no-debugger --why\ndebugger;\n",
	"disable-unused": "/* eslint-disable no-alert */\nvar a = 1;\n// eslint-disable-next-line eqeqeq\nvar b = 2;\nvar c = 3; // eslint-disable-line no-debugger, eqeqeq\n",
	"disable-unused-list": "var a = b == c; // eslint-disable-line no-debugger, eqeqeq, no-alert\n/* eslint-disable no-alert, no-debugger */\ndebugger;\n",
	"disable-unknown-rule": "/* eslint-disable not-a-rule */\nvar a = b == c;\n// eslint-disable-line foo/bar\n",
	"disable-block-line": "/* eslint-disable-line eqeqeq */ var a = b == c;\n/* eslint-disable-line eqeqeq\n */ var d = 1;\n",
	"enable-without-disable": "/* eslint-enable eqeqeq */\nvar a = b == c;\n/* eslint-enable */\n",
	"inline-off": "/* eslint eqeqeq: off */\nvar a = b == c;\ndebugger;\n",
	"inline-severity": "/* eslint eqeqeq: 1, no-debugger: [\"warn\"] */\nvar a = b == c;\ndebugger;\n",
	"inline-options": "/* eslint eqeqeq: [\"error\", \"smart\"] */\nvar a = typeof b == 'x';\nvar c = d == null;\nvar e = f == g;\n",
	"inline-bad-json": "/* eslint eqeqeq: [error */\nvar a = b == c;\n",
	"inline-bad-severity": "/* eslint eqeqeq: 7 */\nvar a = b == c;\n",
	"inline-bad-options": "/* eslint eqeqeq: [\"error\", \"sometimes\"] */\nvar a = b == c;\n",
	"inline-unknown-rule": "/* eslint no-such-rule: error */\nvar a = 1;\n",
	"inline-same-as-config": "/* eslint eqeqeq: error */\nvar a = b == c;\n",
	"inline-twice": "/* eslint eqeqeq: off */\n/* eslint eqeqeq: error */\nvar a = b == c;\n",
	"inline-line-comment": "// eslint eqeqeq: off\nvar a = b == c;\n",
	"global-comment": "/* global foo, bar: writable, baz:readonly */\nfoo = 1; bar = 2; baz = 3; qux = 4;\n",
	"global-comment-off": "/* global foo:off */\nfoo();\n",
	"globals-comment": "/* globals a */\na();\nb();\n",
	"exported": "/* exported foo, bar */\nvar foo = 1; var bar; var baz;\n",
	"fix-multi": "var a = b == c;\nvar d = e != f;\nif (x == y) { z(); }\n",
	"fix-overlap": "var a = b == c == d;\n",
	"fix-template": "var s = 'a' + b + 'c';\nvar t = x + 'y';\n",
	"fix-const": "let a = 1;\nlet b = 2; b++;\nlet {c, d} = e;\n",
	"fix-curly": "if (a) b();\nelse c();\nwhile (x) y();\n",
	"fix-var": "var a = 1;\nfor (var i = 0; i < 3; i++) {}\n",
	"bom": "﻿var a = b == c;\n",
	"crlf": "var a = b == c;\r\ndebugger;\r\n/* eslint-disable-next-line eqeqeq */\r\nvar d = e == f;\r\n",
	"shebang": "#!/usr/bin/env node\nvar a = b == c;\n",
	"empty": "",
	"only-comment": "// nothing\n",
	"unicode": "var s = 'é\u{1F600}'; var t = s == '中';\n",
	"parse-error": "var a = ;\n",
	"parse-error-jsx": "var a = <div>;\n",
	"tabs": "\tvar a = b == c;\n\t\tdebugger;\n",
	"long-lines": `${"var a = 1;".repeat(30)}\nvar b = c == d;\n`,
	"many-problems": Array.from({ length: 30 }, (_, i) => `var v${i} = a${i} == b${i};`).join("\n"),
	"undef": "foo(); bar = 1; window.x = 2; console.log(process);\n",
	"unused": "var a = 1; function f(b, c) { return c; } let { d, ...e } = g;\n",
	"suggestions": "var a = b == c;\nvar re = /a\\-b/;\nnew Promise(async function (resolve) { resolve(); });\n",
};

const rulesSets = {
	basic: { eqeqeq: "error", "no-debugger": "warn" },
	fixers: {
		eqeqeq: "error",
		"prefer-template": "warn",
		"prefer-const": "error",
		curly: "error",
		"no-var": "warn",
		"no-debugger": "error",
	},
	scope: { "no-undef": "error", "no-unused-vars": "warn", "no-alert": "warn", "no-console": "warn" },
	suggest: { eqeqeq: "error", "no-useless-escape": "error", "no-async-promise-executor": "error" },
};

const flagSets = [
	["json", ["-f", "json"]],
	["stylish", []],
	["fixdry", ["-f", "json", "--fix-dry-run"]],
	["rudd", ["-f", "json", "--report-unused-disable-directives"]],
	["rudd-warn", ["--report-unused-disable-directives-severity", "warn"]],
	["rudd-fix", ["-f", "json", "--fix-dry-run", "--report-unused-disable-directives"]],
	["ruic", ["-f", "json", "--report-unused-inline-configs", "error"]],
	["noinline", ["-f", "json", "--no-inline-config"]],
	["quiet", ["--quiet"]],
	["maxw0", ["--max-warnings", "0"]],
	["color", ["--color"]],
	["nocolor", ["--no-color", "-f", "stylish"]],
];

for (const [sname, text] of Object.entries(snippets)) {
	for (const [rname, rules] of Object.entries(rulesSets)) {
		for (const [fname, flags] of flagSets) {
			// Every snippet with the basic rules under every flag set; the others under four.
			if (rname !== "basic" && !["json", "stylish", "fixdry", "rudd"].includes(fname)) {
				continue;
			}
			add(`${sname}-${rname}-${fname}`, [...base, "--rule", R(rules), ...flags, "--stdin", "--stdin-filename", "src/x.js"], text);
		}
	}
}

// Fix types, one rule set with fixes of every type.
const typed = R({ eqeqeq: "error", curly: "error", "prefer-const": "error", "no-useless-escape": "error", "no-unused-labels": "error", "no-extra-boolean-cast": "error" });
const typedText = "foo: var a = b == c;\nif (x) y();\nlet z = 1;\nvar r = /\\-/;\nif (!!q) {}\n// eslint-disable-next-line no-alert\nvar k;\n";
for (const t of ["problem", "suggestion", "layout", "directive", "problem,layout", "suggestion,directive"]) {
	add(`fixtype-${t.replace(",", "-")}`, [...base, "--rule", typed, "--fix-dry-run", "--fix-type", t, "-f", "json", "--report-unused-disable-directives", "--stdin", "--stdin-filename", "x.js"], typedText);
}
add("fixtype-bad", [...base, "--rule", typed, "--fix-dry-run", "--fix-type", "nope", "--stdin"], typedText);
add("fixtype-without-fix", [...base, "--rule", typed, "--fix-type", "layout", "--stdin"], typedText);

// Flag forms, severities, extensions, globals and parser options.
const one = "var a = b == c;\ndebugger;\nfoo();\n";
const runs = [
	["sev-numbers", ["--rule", R({ eqeqeq: 2, "no-debugger": 1, "no-undef": 0 })]],
	["sev-strings", ["--rule", R({ eqeqeq: "warn", "no-debugger": "off", "no-undef": "error" })]],
	["sev-array", ["--rule", R({ eqeqeq: ["warn", "smart"], "no-undef": [2, { typeof: true }] })]],
	["levn-rule", ["--rule", "eqeqeq: error", "--rule", "no-undef: [warn, {typeof: true}]"]],
	["levn-rule-list", ["--rule", "eqeqeq: error, no-debugger: 1"]],
	["rule-twice", ["--rule", R({ eqeqeq: "warn" }), "--rule", R({ eqeqeq: "error" })]],
	["rule-equals", [`--rule=${R({ eqeqeq: "error" })}`]],
	["rule-unknown", ["--rule", R({ "no-such": "error" })]],
	["rule-bad-severity", ["--rule", R({ eqeqeq: "fatal" })]],
	["rule-bad-options", ["--rule", R({ eqeqeq: ["error", "never"] })]],
	["rule-not-ported", ["--rule", R({ "no-undef": "error", semi: "error" })]],
	["global", ["--rule", R({ "no-undef": "error" }), "--global", "foo"]],
	["global-list", ["--rule", R({ "no-undef": "error", "no-global-assign": "error" }), "--global", "foo,bar:true", "--global", "baz:false"]],
	["parser-jsx", ["--rule", R({ "no-undef": "error" }), "--parser-options", "ecmaFeatures:{jsx:true}"]],
	["parser-implied-strict", ["--rule", R({ "no-undef": "error" }), "--parser-options", "ecmaFeatures:{impliedStrict:true}"]],
	["parser-ecma", ["--rule", R({ "no-undef": "error" }), "--parser-options", "ecmaVersion:5"]],
	["format-json-meta", ["--rule", R({ eqeqeq: "error" }), "-f", "json-with-metadata"]],
	["format-compact", ["--rule", R({ eqeqeq: "error" }), "--format", "compact"]],
	["format-long", ["--rule", R({ eqeqeq: "error" }), "--format", "json"]],
	["maxw1", ["--rule", R({ eqeqeq: "warn", "no-debugger": "warn" }), "--max-warnings", "1"]],
	["maxw5", ["--rule", R({ eqeqeq: "warn" }), "--max-warnings", "5"]],
	["quiet-warn-only", ["--rule", R({ eqeqeq: "warn" }), "--quiet", "-f", "json"]],
	["exit-on-fatal", ["--rule", R({ eqeqeq: "error" }), "--exit-on-fatal-error"]],
	["no-rules", []],
];
for (const [name, flags] of runs) {
	add(`flags-${name}`, [...base, ...flags, "--stdin", "--stdin-filename", "x.js"], one);
}
for (const ext of ["x.mjs", "x.cjs", "lib/x.js", "x.ts", "x.jsx", "x"]) {
	add(`ext-${ext.replace(/[^a-z]/gu, "-")}`, [...base, "--rule", R({ "no-undef": "error", strict: "off" }), "--stdin", "--stdin-filename", ext], "module.exports = require('x'); import('y');\n");
}
add("no-filename", [...base, "--rule", R({ eqeqeq: "error" }), "--stdin"], one);
add("fatal-parse-exit", [...base, "--rule", R({ eqeqeq: "error" }), "--exit-on-fatal-error", "--stdin"], "var = ;\n");
add("help", ["--help"], "");
add("version", ["--version"], "");
add("config-lookup", ["--rule", R({ eqeqeq: "error" }), "--stdin"], one);

fs.writeFileSync(out, `${lines.join("\n")}\n`);
console.log(`${lines.length} runs`);

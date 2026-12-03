// Writes the inputs of the report unit from real lint runs: ESLint's own Linter (the eslint
// package folder given) lints each file with the recommended core rules plus fixable core rules, and
// each run becomes
//   - applyFixes(text, messages, true), and every fifth also with false,
//   - formatStylish([result], { color: false }) for files with problems (every seventh with
//     color: true, every eleventh with no data), and results of several files together,
//   - interpolate(template, data) for every core rule message template, with data built from its
//     placeholders,
// followed by edge cases written by hand.
// Usage: node harvest-inputs.mjs <eslint package folder> <out.jsonl> <folder>...
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

const [eslintDir, out, ...roots] = process.argv.slice(2);
const require = createRequire(path.join(eslintDir, "package.json"));
const { Linter } = require(path.join(eslintDir, "lib/api.js"));
const { builtinRules } = require(path.join(eslintDir, "lib/unsupported-api.js"));
// eslint:recommended: the core rules whose docs say recommended (@eslint/js is not installed
// with ESLint 10).
const recommended = Object.fromEntries(
  [...builtinRules].filter(([, rule]) => rule.meta?.docs?.recommended).map(([id]) => [id, "error"]),
);

const FIXABLE = {
  "prefer-const": "error", "no-var": "error", "object-shorthand": "warn", "prefer-arrow-callback": "warn",
  "prefer-template": "warn", curly: "error", "dot-notation": "warn", "no-useless-rename": "error",
  "prefer-object-spread": "warn", yoda: "warn", "arrow-body-style": "warn", "no-else-return": "warn",
  "no-lonely-if": "warn", "operator-assignment": "warn", "prefer-exponentiation-operator": "warn",
  "no-unneeded-ternary": "warn", "logical-assignment-operators": "warn", "prefer-numeric-literals": "error",
  eqeqeq: ["error", "smart"], "no-extra-bind": "warn", "no-useless-return": "warn", strict: "off",
  "no-implicit-coercion": "warn", "one-var": ["warn", "never"], "sort-imports": "warn", "func-style": "off",
  "unicode-bom": ["warn", "always"], "capitalized-comments": ["warn", "never"], "multiline-comment-style": ["warn", "separate-lines"],
};

const MAX_FILES = { js: 260, mjs: 80, cjs: 40, ts: 0 };
function* files(dir) {
  for (const e of fs.readdirSync(dir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    if (["node_modules", ".git", "dist"].includes(e.name)) continue;
    const full = path.join(dir, e.name);
    if (e.isDirectory()) yield* files(full);
    else if (e.isFile()) yield full;
  }
}

const linter = new Linter({ configType: "flat", cwd: "/project" });
const lines = [];
const add = (fn, args) => lines.push(JSON.stringify({ fn, args }));
const counts = {};
const results = [];
let n = 0;
for (const root of roots) {
  for (const file of files(root)) {
    const ext = path.extname(file).slice(1);
    if (!(ext in MAX_FILES) || (counts[ext] ?? 0) >= MAX_FILES[ext]) continue;
    const text = fs.readFileSync(file, "utf8");
    if (text.length > 40000) continue;
    counts[ext] = (counts[ext] ?? 0) + 1;
    const sourceType = ext === "cjs" || text.includes("require(") ? "commonjs" : "module";
    const config = [{
      languageOptions: { sourceType, ecmaVersion: "latest", globals: { console: "readonly", process: "readonly", module: "writable", require: "readonly", __dirname: "readonly" } },
      rules: { ...recommended, ...FIXABLE },
    }];
    const name = "/project/" + path.basename(path.dirname(file)) + "/" + path.basename(file);
    const messages = linter.verify(text, config, { filename: name });
    n++;
    if (messages.some((m) => m.fix)) add("applyFixes", [text, messages, true]);
    if (n % 5 === 0) add("applyFixes", [text, messages, false]);
    const count = (sev, fixable) => messages.filter((m) => (m.fatal || m.severity === 2) === (sev === 2) && (!fixable || m.fix)).length;
    const result = {
      filePath: name, messages, suppressedMessages: [],
      errorCount: count(2), fatalErrorCount: messages.filter((m) => m.fatal).length, warningCount: count(1),
      fixableErrorCount: count(2, true), fixableWarningCount: count(1, true), usedDeprecatedRules: [],
    };
    results.push(result);
    if (messages.length) {
      const data = n % 11 === 0 ? undefined : { color: n % 7 === 0, cwd: "/project", rulesMeta: {} };
      add("formatStylish", [[result], data === undefined ? { $undefined: true } : data]);
    }
  }
}
for (let i = 0; i + 4 <= results.length; i += 4) {
  add("formatStylish", [results.slice(i, i + 4), { color: i % 8 === 0 }]);
}

// Every core rule's message templates, with data for their placeholders.
const SAMPLES = ["x", "fooBar", 1, 0, "😀 emoji", "", "{{nested}}", "$&", "a b", null, true, 1e21, -0.5];
let s = 0;
for (const [ruleId, rule] of builtinRules) {
  for (const template of Object.values(rule.meta?.messages ?? {})) {
    const names = [...template.matchAll(/\{\{([^{}]+)\}\}/gu)].map((m) => m[1].trim());
    const data = {};
    for (const name of names) data[name] = SAMPLES[s++ % SAMPLES.length];
    add("interpolate", [template, data]);
    if (s % 9 === 0) add("interpolate", [template, {}]);
  }
}

// Edge cases.
const edges = [
  ["interpolate", ["{{ a }} and {{a}} and {{  a  }}", { a: "A" }]],
  ["interpolate", ["{{toString}} {{constructor}} {{hasOwnProperty}}", {}]],
  ["interpolate", ["{{__proto__}}", { b: 1 }]],
  ["interpolate", ["{{a}}", null]],
  ["interpolate", ["{{a}}", { $undefined: true }]],
  ["interpolate", ["{{a}}", 0]],
  ["interpolate", ["{{a}}", "str"]],
  ["interpolate", ["{{length}}", "str"]],
  ["interpolate", ["{{0}}", ["zero"]]],
  ["interpolate", ["{{length}} {{0}}", [1, 2]]],
  ["interpolate", ["{{}} {{ }} {{{a}}} {{a{b}} {{a}b}}", { a: 1, " ": 2, "a{b": 3 }]],
  ["interpolate", ["no placeholders", { a: 1 }]],
  ["interpolate", ["{{a}}", { a: { b: 1 } }]],
  ["interpolate", ["{{a}}", { a: [1, [2, 3], null] }]],
  ["interpolate", ["{{a}}", { a: { $num: "NaN" } }]],
  ["interpolate", ["{{a}}", { a: { $num: "-0" } }]],
  ["interpolate", ["{{a}}", { a: { $undefined: true } }]],
  ["interpolate", ["{{a}}", { a: 1e-7 }]],
  ["interpolate", ["{{a}}", { a: 123456789012345680000 }]],
  ["interpolate", ["{{  a﻿ }}", { a: "trimmed" }]],
  ["interpolate", ["{{\na\n}}", { a: "newlines" }]],
  ["interpolate", ["{{é}} {{日本}}", { "é": "e", "日本": "nihon" }]],
  ["applyFixes", ["﻿var a = 1;", [{ line: 1, column: 1, fix: { range: [0, 3], text: "let" } }], true]],
  ["applyFixes", ["﻿var a = 1;", [{ line: 1, column: 1, fix: { range: [-1, 3], text: "let" } }], true]],
  ["applyFixes", ["﻿var a = 1;", [{ line: 1, column: 1, fix: { range: [0, 0], text: "﻿// x\n" } }], true]],
  ["applyFixes", ["abcdef", [{ line: 1, column: 3, fix: { range: [2, 4], text: "X" } }, { line: 1, column: 2, fix: { range: [1, 3], text: "Y" } }, { line: 1, column: 1, message: "plain" }], true]],
  ["applyFixes", ["abcdef", [{ line: 1, column: 3, fix: { range: [4, 2], text: "X" } }], true]],
  ["applyFixes", ["abcdef", [{ line: 2, column: 1, fix: null }, { line: 1, column: 9 }, { line: 1, column: 2, fix: { range: [0, 1], text: "" } }], true]],
  ["applyFixes", ["abcdef", [], true]],
  ["applyFixes", ["abcdef", [{ line: 1, column: 1, fix: { range: [0, 6], text: "😀" } }], false]],
  ["applyFixes", ["😀😀", [{ line: 1, column: 2, fix: { range: [1, 3], text: "x" } }], true]],
  ["applyFixes", ["a\r\nb", [{ line: 2, column: 1, fix: { range: [3, 4], text: "c" } }, { line: 1, column: 1, fix: { range: [0, 1], text: "d" } }], true]],
  ["applyFixes", ["abc", [{ line: 1, column: 1, fix: { range: [10, 20], text: "z" } }], true]],
  ["applyFixes", ["abc", [{ line: 1, column: 1, fix: { range: [1, 1], text: "1" } }, { line: 1, column: 1, fix: { range: [1, 1], text: "2" } }], true]],
  ["formatStylish", [[], { color: false }]],
  ["formatStylish", [[{ filePath: "/a.js", messages: [], errorCount: 0, warningCount: 0, fixableErrorCount: 0, fixableWarningCount: 0 }], { color: false }]],
  ["formatStylish", [[{ filePath: "/a.js", messages: [{ fatal: true, message: "Parsing error: Unexpected token.", line: 3, column: 7, severity: 2, ruleId: null }], errorCount: 1, warningCount: 0, fixableErrorCount: 0, fixableWarningCount: 0 }], { color: true }]],
  ["formatStylish", [[{ filePath: "/日本/ä.js", messages: [{ message: "Ends with space .", line: 1, column: 1, severity: 1, ruleId: "x" }, { message: ".", line: 10, column: 100, severity: 1 }, { message: "Two dots..", severity: 2, ruleId: "plugin/rule-name" }, { message: "😀 wide message.", line: 0, column: 0, severity: 1, ruleId: "" }], errorCount: 1, warningCount: 3, fixableErrorCount: 1, fixableWarningCount: 2 }], { color: false }]],
  ["formatStylish", [[{ filePath: "\u001b[31mred\u001b[39m.js", messages: [{ message: "\u001b[1mbold\u001b[22m", line: 1, column: 1, severity: 2, ruleId: "\u009b4mx" }], errorCount: 1, warningCount: 0, fixableErrorCount: 0, fixableWarningCount: 1 }], { color: false }]],
  ["formatStylish", [[{ filePath: "/a.js", messages: [{ message: "m", line: 12, column: 3, severity: 2, ruleId: "r" }], errorCount: 1, warningCount: 1, fixableErrorCount: 0, fixableWarningCount: 1 }], { color: true }]],
];
for (const [fn, args] of edges) add(fn, args);

fs.writeFileSync(out, lines.join("\n") + "\n");
const byFn = {};
for (const l of lines) { const f = JSON.parse(l).fn; byFn[f] = (byFn[f] ?? 0) + 1; }
console.log({ lines: lines.length, byFn, counts, mb: (lines.join("\n").length / 1e6).toFixed(1) });

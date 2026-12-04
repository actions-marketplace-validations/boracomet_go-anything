// Writes a corpus for linter-go/jsval's tests: Number#toString, JSON.stringify of strings,
// JSON.parse results and V8's error messages, levn.parse("Object"/"[String]"/"Array").
// node linter-jsval-corpus.cjs <eslint clone> > corpus.jsonl
const path = require("path");
const levn = require(path.join(process.argv[2], "node_modules/levn"));
const out = [];
const nums = [0, -0, 1, -1, 0.1, 0.2 + 0.1, 1e21, 1e20, 123456789012345680000, 1e-7, 1.5e-7, 1e-6, 0.000001234, 5e-324,
	1.7976931348623157e308, 2 ** 53, 2 ** 53 + 2, 1 / 3, 100, 1e100, 12345.6789, -1e-10, 4.35, 0.5, 255, 1e15, 1e16, 1e17, 123e18, 1.25e21];
for (let i = 0; i < 300; i++) nums.push(Math.random() * 10 ** Math.floor(Math.random() * 40 - 20) * (i % 2 ? 1 : -1));
for (const n of nums) out.push({ kind: "num", num: n.toString(), bits: Buffer.from(new Float64Array([n]).buffer).toString("hex"), str: String(n) });
const strs = ["", "a", "\"", "\\", "\n\r\t\b\f", "\u0000\u001f\u007f", "é", "😀", "\ud800", "a\udc00b", "  ", "</script>"];
for (const s of strs) out.push({ kind: "quote", s, json: JSON.stringify(s) });
const jsons = ["{", "[", "[1", "{\"a\"", "{\"a\":", "{\"a\":1", "{\"a\":1,", "{\"a\":1,}", "[1,]", "[,1]", "{,}", "tru", "trux", "nul", "-", "-a", "1.", "1.e", "1e", "1e+", "01", "[01]", "\"abc", "\"a\\x\"", "\"a\\u12g4\"", "\"a\u0001\"",
	"{\"eqeqeq\": [error}", "{\"eqeqeq\": [\"error\"] \"no-alert\": 1}", "{\"a\": 1} x", "{a: 1}", "{\"a\" 1}", "[1 2]", "{\"rule\": [\"error\", {\"x\": tru}]}",
	"{\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\": bad}", "{\"aaaaaaaaaaaaaaaa\":1, \"b\": x}", "{\"a\": x, \"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\": 1}", "{\"a\":\n1,\nb}", "{\"a\":\r\n1,\r\nb}", "{\"é😀\": x}",
	"{\"a\": 1, \"a\": 2, \"0\": 3}", "{\"x\": [1, 2.5, -0, 1e3, \"s\", null, true, false, {}]}", "{ \"a\" : \"\\u00e9\\n\\\"\" }", "", " ", "{\"a\": 'b'}", "{\"a\": .5}", "{\"a\": +1}", "{\"a\": NaN}", "{\"a\": undefined}", "{\"a\": [}", "{\"a\": {}", "[[[[]]]"];
for (const j of jsons) {
	try { out.push({ kind: "json", text: j, ok: true, result: JSON.stringify(JSON.parse(j)) }); } catch (e) { out.push({ kind: "json", text: j, ok: false, message: e.message }); }
}
const levns = [["Object", "eqeqeq: error"], ["Object", "{\"eqeqeq\":[\"error\",\"always\"]}"], ["Object", "'eqeqeq': [2, 'smart']"], ["Object", "a: 1, b: [x, 'y z', \"q\"], c: {d: e}"],
	["Object", "no-alert: 2 no-console: 2"], ["Object", "a:"], ["Object", "a: null, b: undefined, c: NaN, d: true, e: 0x10, f: 1e3, g: -1"], ["Object", "a: 'it\\'s', b: \"\\u0041\\n\""],
	["Object", "curly: [error, multi-line]"], ["Object", "a b: c"], ["Object", "x"], ["Object", ""], ["Object", "{a: 1} b"], ["Object", "a: (1, 2)"], ["Object", "ecmaFeatures: {jsx: true}"],
	["[String]", "a,b:true"], ["[String]", "[a, b]"], ["[String]", "x"], ["Array", "problem,layout"], ["Array", "problem"], ["Object", "a: [1, [2, 3]]"], ["Object", "  eqeqeq  :  error  ,  semi : 0  "]];
for (const [t, s] of levns) {
	try { const v = levn.parse(t, s); out.push({ kind: "levn", type: t, text: s, ok: true, result: JSON.stringify(v, (k, x) => (x === undefined ? "$undefined" : (typeof x === "number" && !Number.isFinite(x) ? "$" + String(x) : x))) }); } catch (e) { out.push({ kind: "levn", type: t, text: s, ok: false }); }
}
for (const o of out) process.stdout.write(JSON.stringify(o) + "\n");

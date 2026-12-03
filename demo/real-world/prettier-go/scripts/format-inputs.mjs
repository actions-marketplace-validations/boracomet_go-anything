// Writes the format() calls `go-anything record --inputs` takes for the unit, from the CLI
// cases: one call per case whose name is in the claimed list (the cases the Go port formats),
// with the options the CLI flags give, as rust-anything's scripts/format-inputs.mjs.
//   node scripts/format-inputs.mjs <inputs.jsonl> <claimed.txt> <out.jsonl>
import fs from "node:fs";
const [inputs, claimed, out] = process.argv.slice(2);
const want = new Set(fs.readFileSync(claimed, "utf8").split("\n").filter(Boolean));
const flag = (args) => {
  const o = {};
  for (let i = 0; i < args.length; i++) {
    const a = args[i], v = () => args[++i];
    switch (a) {
      case "--stdin-filepath": o.filepath = v(); break;
      case "--no-semi": o.semi = false; break;
      case "--single-quote": o.singleQuote = true; break;
      case "--trailing-comma": o.trailingComma = v(); break;
      case "--print-width": o.printWidth = +v(); break;
      case "--use-tabs": o.useTabs = true; break;
      case "--tab-width": o.tabWidth = +v(); break;
      default: throw new Error(a);
    }
  }
  return o;
};
const lines = [];
for (const l of fs.readFileSync(inputs, "utf8").split("\n")) {
  if (!l) continue;
  const c = JSON.parse(l);
  if (want.has(c.name)) lines.push(JSON.stringify({ fn: "format", args: [c.stdin, flag(c.args)] }));
}
fs.writeFileSync(out, lines.join("\n") + "\n");
console.log(JSON.stringify({ claimed: want.size, written: lines.length }));

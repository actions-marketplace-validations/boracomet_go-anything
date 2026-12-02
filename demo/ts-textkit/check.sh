#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port three ways: every recorded case (diff),
# the definition of done (gate), and cli.ts, unchanged, printing the same bytes whether textkit
# is the original or the Go port.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

"$work/go-anything" build go/textkit-go
"$work/go-anything" diff go/textkit-go
"$work/go-anything" gate go/textkit-go

# cli.ts reads plain JSON, one call per line. JSON has no NaN or Infinity, so those calls cannot
# reach it and are left out; -0 is written as JSON writes it. cli.ts reads lines with
# node:readline, which also ends a line at U+2028 and U+2029, so those two are escaped.
cat >"$work/calls.mjs" <<'JS'
import { readFileSync, writeFileSync } from "node:fs";

const LS = String.fromCharCode(0x2028);
const PS = String.fromCharCode(0x2029);
const calls = [];
for (const line of readFileSync("inputs.jsonl", "utf8").split("\n")) {
  if (line === "" || /"\$num":"(NaN|Infinity|-Infinity)"/.test(line)) continue;
  calls.push(line.replaceAll('{"$num":"-0"}', "-0").replaceAll(LS, "\\u2028").replaceAll(PS, "\\u2029"));
}
writeFileSync(process.argv[2], calls.join("\n") + "\n");
JS
node "$work/calls.mjs" "$work/calls.jsonl"

node cli.ts <"$work/calls.jsonl" >"$work/original.out"
node run_switched.mjs <"$work/calls.jsonl" >"$work/go.out"
calls="$(wc -l <"$work/calls.jsonl" | tr -d ' ')"
answers="$(wc -l <"$work/go.out" | tr -d ' ')"
if [ "$calls" != "$answers" ]; then
  echo "cli.ts answered $answers of $calls calls" >&2
  exit 1
fi
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.ts prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.ts: $answers calls, the same output from the original and from the Go port"

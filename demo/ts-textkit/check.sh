#!/usr/bin/env bash
# Builds go-anything and the port, checks the port (every recorded case with diff, the definition
# of done with gate), then switches the unit on with `go-anything enable` and checks that
#   - cli.ts, unchanged, prints the same bytes with textkit answered by the Go port,
#   - GO_ANYTHING_UNIT_TEXTKIT=original sends the calls back to the original,
#   - gate still passes while the unit is on,
# and that `go-anything disable` leaves textkit.ts byte for byte what it was.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# The committed original is the disabled one, and the audit log keeps its committed lines: this
# script switches the unit on and off, and gate and enable append to the log.
cp textkit.ts "$work/textkit.orig"
cp go/audit.jsonl "$work/audit.orig"
restore() {
  # Whatever happened, leave the original as it was found.
  cp "$work/textkit.orig" textkit.ts
  cp "$work/audit.orig" go/audit.jsonl
  rm -rf "$work"
}
trap restore EXIT
if grep -q "go-anything:" textkit.ts; then
  echo "textkit.ts already holds a go-anything block: the committed original must be disabled" >&2
  exit 1
fi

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
calls="$(wc -l <"$work/calls.jsonl" | tr -d ' ')"

# Which side `import './textkit.ts'` gives its callers: the Go port's wrapper functions call into
# the library (`return call(...)`), the original's do not.
cat >"$work/bound.mjs" <<'JS'
const textkit = await import(process.argv[2]);
console.log(textkit.slugify.toString().includes("return call(") ? "go" : "original");
JS
bound() { node "$work/bound.mjs" "file://$here/textkit.ts"; }
if [ "$(bound)" != "original" ]; then
  echo "before enable, textkit.slugify is not the original" >&2
  exit 1
fi

"$work/go-anything" enable go/textkit-go
if [ "$(bound)" != "go" ]; then
  echo "enable did not bind textkit.slugify to the Go port" >&2
  exit 1
fi

# cli.ts, unchanged: every caller gets Go.
node cli.ts <"$work/calls.jsonl" >"$work/go.out"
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

# The unit's switch sends the calls back to the original, for that run only.
if [ "$(GO_ANYTHING_UNIT_TEXTKIT=original bound)" != "original" ]; then
  echo "GO_ANYTHING_UNIT_TEXTKIT=original did not send textkit.slugify back to the original" >&2
  exit 1
fi
if [ "$(GO_ANYTHING_MODE=old bound)" != "original" ]; then
  echo "GO_ANYTHING_MODE=old did not send textkit.slugify back to the original" >&2
  exit 1
fi
GO_ANYTHING_UNIT_TEXTKIT=original node cli.ts <"$work/calls.jsonl" >"$work/back.out"
cmp -s "$work/original.out" "$work/back.out"
echo "GO_ANYTHING_UNIT_TEXTKIT=original: the calls go back to the original"

# An enabled unit still passes gate: record, diff and gate measure the original, not the port.
"$work/go-anything" gate go/textkit-go

"$work/go-anything" disable go/textkit-go
if ! cmp -s textkit.ts "$work/textkit.orig"; then
  echo "disable did not give textkit.ts back byte for byte:" >&2
  diff "$work/textkit.orig" textkit.ts | head -20 >&2
  exit 1
fi
if [ "$(bound)" != "original" ]; then
  echo "after disable, textkit.slugify is not the original" >&2
  exit 1
fi
echo "disable: textkit.ts is byte for byte what it was"

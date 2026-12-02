#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port three ways: every recorded case (diff),
# the definition of done (gate), and cli.py, unchanged, printing the same bytes whether textkit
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

# cli.py reads plain JSON, where NaN and the infinities are written bare, so the markers of
# inputs.jsonl are turned back into the numbers they stand for.
python3 - "$work/calls.jsonl" <<'PY'
import json
import sys

NUMBERS = {"NaN": float("nan"), "Infinity": float("inf"), "-Infinity": float("-inf"), "-0": -0.0}


def plain(value):
    if isinstance(value, dict) and list(value) == ["$num"]:
        return NUMBERS[value["$num"]]
    if isinstance(value, list):
        return [plain(v) for v in value]
    if isinstance(value, dict):
        return {k: plain(v) for k, v in value.items()}
    return value


with open(sys.argv[1], "w") as out:
    for line in open("inputs.jsonl"):
        call = json.loads(line)
        call["args"] = [plain(a) for a in call["args"]]
        out.write(json.dumps(call, ensure_ascii=False) + "\n")
PY

python3 cli.py <"$work/calls.jsonl" >"$work/original.out"
python3 run_switched.py <"$work/calls.jsonl" >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.py prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.py: $(wc -l <"$work/go.out" | tr -d ' ') calls, the same output from the original and from the Go port"

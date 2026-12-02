#!/usr/bin/env bash
# Builds go-anything and the port, checks the port (every recorded case with diff, the definition
# of done with gate), then switches the unit on with `go-anything enable` and checks that
#   - cli.py, unchanged, prints the same bytes with textkit answered by the Go port,
#   - GO_ANYTHING_UNIT_TEXTKIT=original sends the calls back to the original,
#   - gate still passes while the unit is on,
# and that `go-anything disable` leaves textkit.py byte for byte what it was.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# The committed original is the disabled one, and the audit log keeps its committed lines: this
# script switches the unit on and off, and gate and enable append to the log.
cp textkit.py "$work/textkit.orig"
cp go/audit.jsonl "$work/audit.orig"
restore() {
  # Whatever happened, leave the original as it was found.
  cp "$work/textkit.orig" textkit.py
  cp "$work/audit.orig" go/audit.jsonl
  rm -rf "$work"
}
trap restore EXIT
if grep -q "go-anything:" textkit.py; then
  echo "textkit.py already holds a go-anything block: the committed original must be disabled" >&2
  exit 1
fi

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

# Which side `import textkit` gives its callers: the module a ported function was defined in.
bound() { python3 -c "import textkit; print(textkit.title_case.__module__)"; }
if [ "$(bound)" != "textkit" ]; then
  echo "before enable, textkit.title_case is not the original" >&2
  exit 1
fi

"$work/go-anything" enable go/textkit-go
if [ "$(bound)" != "textkit_go" ]; then
  echo "enable did not bind textkit.title_case to the Go port" >&2
  exit 1
fi

# cli.py, unchanged: every caller gets Go.
python3 cli.py <"$work/calls.jsonl" >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.py prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.py: $(wc -l <"$work/go.out" | tr -d ' ') calls, the same output from the original and from the Go port"

# The unit's switch sends the calls back to the original, for that run only.
if [ "$(GO_ANYTHING_UNIT_TEXTKIT=original bound)" != "textkit" ]; then
  echo "GO_ANYTHING_UNIT_TEXTKIT=original did not send textkit.title_case back to the original" >&2
  exit 1
fi
if [ "$(GO_ANYTHING_MODE=old bound)" != "textkit" ]; then
  echo "GO_ANYTHING_MODE=old did not send textkit.title_case back to the original" >&2
  exit 1
fi
GO_ANYTHING_UNIT_TEXTKIT=original python3 cli.py <"$work/calls.jsonl" >"$work/back.out"
cmp -s "$work/original.out" "$work/back.out"
echo "GO_ANYTHING_UNIT_TEXTKIT=original: the calls go back to the original"

# An enabled unit still passes gate: record, diff and gate measure the original, not the port.
"$work/go-anything" gate go/textkit-go

"$work/go-anything" disable go/textkit-go
if ! cmp -s textkit.py "$work/textkit.orig"; then
  echo "disable did not give textkit.py back byte for byte:" >&2
  diff "$work/textkit.orig" textkit.py | head -20 >&2
  exit 1
fi
if [ "$(bound)" != "textkit" ]; then
  echo "after disable, textkit.title_case is not the original" >&2
  exit 1
fi
echo "disable: textkit.py is byte for byte what it was"

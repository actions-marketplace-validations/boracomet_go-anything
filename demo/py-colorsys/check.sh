#!/usr/bin/env bash
# Builds go-anything and the port, checks the port (every recorded case with diff, the definition
# of done with gate), then switches the unit on with `go-anything enable` and checks that
#   - cli.py, unchanged, prints the same bytes with colorsys answered by the Go port,
#   - GO_ANYTHING_UNIT_COLORSYS=original sends the calls back to the original,
#   - gate still passes while the unit is on,
# and that `go-anything disable` leaves colorsys.py byte for byte what it was.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# The committed original is the disabled one, and the audit log keeps its committed lines: this
# script switches the unit on and off, and gate and enable append to the log.
cp colorsys.py "$work/colorsys.orig"
cp go/audit.jsonl "$work/audit.orig"
restore() {
  # Whatever happened, leave the original as it was found.
  cp "$work/colorsys.orig" colorsys.py
  cp "$work/audit.orig" go/audit.jsonl
  rm -rf "$work"
}
trap restore EXIT
if grep -q "go-anything:" colorsys.py; then
  echo "colorsys.py already holds a go-anything block: the committed original must be disabled" >&2
  exit 1
fi

"$work/go-anything" build go/colorsys-go
"$work/go-anything" diff go/colorsys-go
"$work/go-anything" gate go/colorsys-go

python3 cli.py <inputs.jsonl >"$work/original.out"
calls="$(wc -l <inputs.jsonl | tr -d ' ')"

# Which side `import colorsys` gives its callers: the module a ported function was defined in.
bound() { python3 -c "import colorsys; print(colorsys.rgb_to_yiq.__module__)"; }
if [ "$(bound)" != "colorsys" ]; then
  echo "before enable, colorsys.rgb_to_yiq is not the original" >&2
  exit 1
fi

"$work/go-anything" enable go/colorsys-go
if [ "$(bound)" != "colorsys_go" ]; then
  echo "enable did not bind colorsys.rgb_to_yiq to the Go port" >&2
  exit 1
fi

# cli.py, unchanged: every caller gets Go.
python3 cli.py <inputs.jsonl >"$work/go.out"
answers="$(wc -l <"$work/go.out" | tr -d ' ')"
if [ "$calls" != "$answers" ]; then
  echo "cli.py answered $answers of $calls calls" >&2
  exit 1
fi
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.py prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.py: $answers calls, the same output from the original and from the Go port"

# The unit's switch sends the calls back to the original, for that run only.
if [ "$(GO_ANYTHING_UNIT_COLORSYS=original bound)" != "colorsys" ]; then
  echo "GO_ANYTHING_UNIT_COLORSYS=original did not send colorsys.rgb_to_yiq back to the original" >&2
  exit 1
fi
if [ "$(GO_ANYTHING_MODE=old bound)" != "colorsys" ]; then
  echo "GO_ANYTHING_MODE=old did not send colorsys.rgb_to_yiq back to the original" >&2
  exit 1
fi
GO_ANYTHING_UNIT_COLORSYS=original python3 cli.py <inputs.jsonl >"$work/back.out"
cmp -s "$work/original.out" "$work/back.out"
echo "GO_ANYTHING_UNIT_COLORSYS=original: the calls go back to the original"

# An enabled unit still passes gate: record, diff and gate measure the original, not the port.
"$work/go-anything" gate go/colorsys-go

"$work/go-anything" disable go/colorsys-go
if ! cmp -s colorsys.py "$work/colorsys.orig"; then
  echo "disable did not give colorsys.py back byte for byte:" >&2
  diff "$work/colorsys.orig" colorsys.py | head -20 >&2
  exit 1
fi
if [ "$(bound)" != "colorsys" ]; then
  echo "after disable, colorsys.rgb_to_yiq is not the original" >&2
  exit 1
fi
echo "disable: colorsys.py is byte for byte what it was"

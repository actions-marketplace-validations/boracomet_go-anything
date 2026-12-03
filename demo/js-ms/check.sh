#!/usr/bin/env bash
# Builds go-anything and the port, checks the port (every recorded case with diff, the
# definition of done with gate), then runs a caller of ms unchanged:
#   - cli.js on the readme's calls and the edges of every branch, against the package's default
#     export and against the Go port's wrapper, must print the same bytes,
#   - the two sides must be the original and the wrapper, not the same function twice.
#
# `go-anything enable` cannot switch this unit on: the package's default export is not a plain
# function declaration (see README.md), and `enable` says so.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# gate appends to the audit log; running a check should not change what is committed.
cp go/audit.jsonl "$work/audit.orig"
restore() {
  cp "$work/audit.orig" go/audit.jsonl
  rm -rf "$work"
}
trap restore EXIT

"$work/go-anything" build go/ms-go
"$work/go-anything" diff go/ms-go
"$work/go-anything" gate go/ms-go

# The wrapper's ms calls the library (`return call(...)`); the original is a plain function.
bound() {
  node -e 'const w = process.argv[1] === "go" ? require("./go/ms-go/index.cjs").ms : require("./index.js"); console.log(w.toString().includes("return call(") ? "go" : "original")' "$1"
}
if [ "$(bound original)" != "original" ]; then
  echo "the package's default export is not the original" >&2
  exit 1
fi
if [ "$(bound go)" != "go" ]; then
  echo "go/ms-go/index.cjs does not hold the Go port" >&2
  exit 1
fi

node cli.js <inputs.jsonl >"$work/original.out"
MS_IMPL=go node cli.js <inputs.jsonl >"$work/go.out"
calls="$(wc -l <inputs.jsonl | tr -d ' ')"
answers="$(wc -l <"$work/go.out" | tr -d ' ')"
if [ "$calls" != "$answers" ]; then
  echo "cli.js answered $answers of $calls calls" >&2
  exit 1
fi
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.js prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.js: $answers calls, the same output from the original and from the Go port"

#!/usr/bin/env bash
# Builds go-anything and the port module of Prettier 3.10.1's printDocToString unit, and checks it: every
# recorded case with `diff`, the definition of done with `gate` (held-out inputs included).
#
# The Prettier files the unit runs are vendored here with the adapter, so this folder is the
# repository the module's go-anything.json (`"root": "../.."`) points at. gate appends to
# go/audit.jsonl; the committed log is put back afterwards.
#
# Needs network access the first time: `go-anything build` installs koffi into the module for
# the Node wrapper.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
work="$(mktemp -d)"
cp "$here/go/audit.jsonl" "$work/audit.orig"
restore() {
  cp "$work/audit.orig" "$here/go/audit.jsonl"
  rm -rf "$work"
}
trap restore EXIT

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

module=go/print-doc-go
"$work/go-anything" build "$module"
"$work/go-anything" diff "$module" | tee "$work/diff.out"
"$work/go-anything" gate "$module"
matched="$(grep -E '^[0-9]+/[0-9]+ cases match$' "$work/diff.out" | cut -d' ' -f1)"

echo
echo "Prettier 3.10.1:"
echo "  printDocToString: $matched recorded cases match, gate passed"

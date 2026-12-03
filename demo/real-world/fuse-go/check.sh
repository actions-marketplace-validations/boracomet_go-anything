#!/usr/bin/env bash
# Builds go-anything and the port module of Fuse.js's relevance unit, and checks it: every
# recorded case with `diff`, the definition of done with `gate` (batch and held-out inputs
# included).
#
# The Fuse.js files the unit runs are vendored in src/ (v7.5.0, Apache-2.0, LICENSE-fuse), with
# the adapter src/go/relevance.ts, so this folder is the repository the module's
# go-anything.json (`"root": "../.."`) points at. gate appends to go/audit.jsonl; the committed
# log is put back afterwards.
#
# With FUSE_SRC set to an unpacked Fuse.js v7.5.0 release (its dist/ and test/fixtures/), it also
# runs dropin.mjs: the Go batch must rank string lists exactly as Fuse's own build does.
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

module=go/relevance-go
"$work/go-anything" build "$module"
"$work/go-anything" diff "$module" | tee "$work/diff.out"
"$work/go-anything" gate "$module"
dropin=""
if [ -n "${FUSE_SRC:-}" ]; then
  dropin="$(node dropin.mjs "file://$FUSE_SRC/dist/fuse.mjs" "$FUSE_SRC/test/fixtures/books.json" "$here/$module/index.cjs")"
  echo "$dropin"
fi
matched="$(grep -E '^[0-9]+/[0-9]+ cases match$' "$work/diff.out" | cut -d' ' -f1)"

echo
echo "Fuse.js v7.5.0:"
echo "  relevance: $matched recorded cases match, gate passed"
if [ -n "$dropin" ]; then echo "  drop-in: $dropin"; fi

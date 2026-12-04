#!/usr/bin/env bash
# Builds go-anything and checks prettier-go end to end:
#   1. the doc printer unit (go/print-doc-go): build, diff, gate;
#   2. the format() unit (go/format-go, the whole port): build, diff, gate;
#   3. the front door (go/app): build and replay every recorded CLI case (app replay);
#   4. with --bench, the benchmark on the 59 JS/TS files (bench/cli.mjs, from an empty folder).
#
# The original is Prettier 3.10.1 from npm (package.json): `npm ci` installs it the first time.
# gate appends to go/audit.jsonl; the committed log is put back afterwards.
# Needs network access the first time (npm ci; koffi for the Node wrappers).
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
work="$(mktemp -d)"
cp "$here/go/audit.jsonl" "$work/audit.orig"
cp "$here/go/app-cases/replay-report.md" "$work/report.orig"
restore() {
  cp "$work/audit.orig" "$here/go/audit.jsonl"
  cp "$work/report.orig" "$here/go/app-cases/replay-report.md"
  rm -rf "$work"
}
trap restore EXIT

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"
[ -d node_modules/prettier ] || npm ci --no-audit --no-fund

summary=()
for module in go/print-doc-go go/format-go; do
  "$work/go-anything" build "$module"
  "$work/go-anything" diff "$module" | tee "$work/diff.out"
  "$work/go-anything" gate "$module"
  summary+=("$(basename "$module"): $(grep -E '^[0-9]+/[0-9]+ cases match$' "$work/diff.out" | cut -d' ' -f1) recorded cases match, gate passed")
done

(cd go/app && go build -o bin/prettier -ldflags "-X prettier/original.repo=$here" .)
"$work/go-anything" app replay . --build go/app/bin/prettier | tee "$work/replay.out"

echo
echo "Prettier 3.10.1:"
for line in "${summary[@]}"; do echo "  $line"; done
echo "  front door: $(grep -E 'cases passed' "$work/replay.out"), $(grep -E '^Fallback rate' "$work/replay.out")"

if [ "${1:-}" = "--bench" ]; then
  mkdir -p "$work/empty"
  (cd "$work/empty" && node "$here/bench/cli.mjs" "$here/node_modules/prettier/bin/prettier.cjs" "$here/go/app/bin/prettier" "$here/bench/inputs.jsonl" "$here/bench/js-names.txt" --runs 3)
fi

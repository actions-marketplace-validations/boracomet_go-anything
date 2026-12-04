#!/usr/bin/env bash
# Checks the ESLint port.
#
# Always: rebuilds go-anything, runs `build`, `diff` and `gate` on the first unit (report-go,
# whose ESLint files are vendored here), and vets and tests linter-go (its corpus tests skip
# when their dumps are not on this machine).
#
# With ESLINT_WORK=<work dir made by scripts/setup.sh and recorded as the README says>: runs
# every recorded CLI case through linter-go in process (cmd/check), builds the front door and
# replays the cases against it, and runs `gate` on the lintStdin unit.
#
# gate appends to go/audit.jsonl; the committed log is put back afterwards.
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

module=go/report-go
"$work/go-anything" build "$module"
"$work/go-anything" diff "$module" | tee "$work/diff.out"
"$work/go-anything" gate "$module"
matched="$(grep -E '^[0-9]+/[0-9]+ cases match$' "$work/diff.out" | cut -d' ' -f1)"

(cd linter-go && go vet ./... && go test -short ./...)

echo
echo "ESLint 10.15.0:"
echo "  report: $matched recorded cases match, gate passed"
echo "  linter-go: vet and tests pass"

if [ -n "${ESLINT_WORK:-}" ]; then
  app="$ESLINT_WORK/eslint-app"
  (cd linter-go && go run ./cmd/check "$app/go/app-cases") | tail -1
  (cd app && go build -o bin/eslint -ldflags "-X eslint/original.repo=$app" .)
  "$work/go-anything" app replay "$app" --build "$here/app/bin/eslint" | tail -3
  "$work/go-anything" gate go/eslint-stdin-go --held-out-cases 0
fi

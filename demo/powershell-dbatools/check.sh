#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port: every recorded case (diff), the
# definition of done (gate), and cli.ps1, unchanged, printing the same bytes from the original
# functions and, after `enable` dot-sources the Go port's wrapper into each function file, from Go.
# `disable` then gives every file back byte for byte.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# gate and enable append to the audit log: this script leaves the committed one as it found it.
if [ -f go/audit.jsonl ]; then cp go/audit.jsonl "$work/audit.orig"; fi
cp -R functions "$work/functions.orig"
restore() {
  "$work/go-anything" disable go/dbatools-strings-go >/dev/null 2>&1 || true
  if [ -f "$work/audit.orig" ]; then cp "$work/audit.orig" go/audit.jsonl; else rm -f go/audit.jsonl; fi
  rm -rf "$work"
}
trap restore EXIT

"$work/go-anything" build go/dbatools-strings-go
"$work/go-anything" diff go/dbatools-strings-go
"$work/go-anything" gate go/dbatools-strings-go

pwsh -NoProfile -NonInteractive -File cli.ps1 <inputs.jsonl >"$work/original.out"
"$work/go-anything" enable go/dbatools-strings-go
if pwsh -NoProfile -NonInteractive -File cli.ps1 -Which | grep -q False; then
  echo "after enable, cli.ps1 does not call the Go port:" >&2
  pwsh -NoProfile -NonInteractive -File cli.ps1 -Which >&2
  exit 1
fi
pwsh -NoProfile -NonInteractive -File cli.ps1 <inputs.jsonl >"$work/go.out"
if GO_ANYTHING_UNIT_DBATOOLS_STRINGS=original pwsh -NoProfile -NonInteractive -File cli.ps1 -Which | grep -q True; then
  echo "GO_ANYTHING_UNIT_DBATOOLS_STRINGS=original still calls the Go port" >&2
  exit 1
fi
"$work/go-anything" disable go/dbatools-strings-go
if ! diff -r "$work/functions.orig" functions >/dev/null; then
  echo "disable did not give the function files back as they were" >&2
  exit 1
fi

calls="$(grep -c . inputs.jsonl)"
answers="$(wc -l <"$work/go.out" | tr -d ' ')"
if [ "$calls" != "$answers" ]; then
  echo "cli.ps1 answered $answers of $calls calls" >&2
  exit 1
fi
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.ps1 prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.ps1: $answers calls, the same output from the original and from the Go port"

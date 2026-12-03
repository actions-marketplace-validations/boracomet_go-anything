#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port three ways: every recorded case (diff),
# the definition of done (gate), and cli.rb, unchanged, printing the same bytes whether
# Shellwords is the original or the Go port.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

"$work/go-anything" build go/shellwords-go
"$work/go-anything" diff go/shellwords-go
"$work/go-anything" gate go/shellwords-go

grep -v '"\$' inputs.jsonl >"$work/calls.jsonl"
ruby -E UTF-8:UTF-8 cli.rb <"$work/calls.jsonl" >"$work/original.out"
ruby -E UTF-8:UTF-8 run_switched.rb <"$work/calls.jsonl" >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.rb prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.rb: $(wc -l <"$work/go.out" | tr -d ' ') calls, the same output from the original and from the Go port"

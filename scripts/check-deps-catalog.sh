#!/usr/bin/env bash
# Verifies every third-party Go module path in internal/deps/catalog/*.toml resolves via
# `go list -m -versions <path>` run outside this repository so go.mod is never modified.
# Not run by `go test`; run manually or in scheduled CI when updating the catalog.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
catalog_dir="$repo_root/internal/deps/catalog"

modules="$(awk '
  function flush() {
    if (in_go && stdlib == "false") {
      m = (mod != "" ? mod : pkg)
      if (m != "") print m
    }
    pkg = ""; mod = ""; stdlib = ""
  }
  /^\[\[packages\.go\]\]/ { flush(); in_go = 1; next }
  /^\[/ { flush(); in_go = 0; next }
  in_go && /^pkg[[:space:]]*=/ {
    v = $0; sub(/^[^"]*"/, "", v); sub(/".*$/, "", v); pkg = v; next
  }
  in_go && /^module[[:space:]]*=/ {
    v = $0; sub(/^[^"]*"/, "", v); sub(/".*$/, "", v); mod = v; next
  }
  in_go && /^stdlib[[:space:]]*=/ {
    v = $0; sub(/^[^=]*=[[:space:]]*/, "", v); sub(/[[:space:]#].*$/, "", v); stdlib = v; next
  }
  END { flush() }
' "$catalog_dir"/*.toml | sort -u)"

if [ -z "$modules" ]; then
  echo "error: no third-party modules found in $catalog_dir" >&2
  exit 1
fi

scratch="$(mktemp -d "${TMPDIR:-/tmp}/go-anything-deps-check.XXXXXX")"
trap 'rm -rf "$scratch"' EXIT

checked=0
failed=0
while IFS= read -r mod; do
  [ -z "$mod" ] && continue
  checked=$((checked + 1))
  out="$(cd "$scratch" && GOFLAGS=-mod=mod go list -m -versions "$mod" 2>&1)" || {
    echo "FAIL $mod: $out" >&2
    failed=$((failed + 1))
    continue
  }
  # `go list -m -versions` prints "<module> v1 v2 ..." — require at least one published version.
  count="$(printf '%s\n' "$out" | wc -w)"
  if [ "$count" -lt 2 ]; then
    echo "FAIL $mod: no published versions returned ($out)" >&2
    failed=$((failed + 1))
    continue
  fi
  latest="$(printf '%s\n' "$out" | awk '{print $NF}')"
  echo "OK   $mod ($latest)"
done <<EOF
$modules
EOF

echo "Checked $checked module(s): $((checked - failed)) resolved, $failed failed."
if [ "$failed" -ne 0 ]; then
  exit 1
fi

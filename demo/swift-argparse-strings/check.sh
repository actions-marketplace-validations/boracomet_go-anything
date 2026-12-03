#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port three ways: every recorded case (diff),
# the definition of done (gate), and a caller of the library compiled with the original and with
# the generated wrapper, which must print the same bytes. Needs swiftc.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

"$work/go-anything" build go/argparse-strings-go
"$work/go-anything" diff go/argparse-strings-go
"$work/go-anything" gate go/argparse-strings-go

module=go/argparse-strings-go
# The caller compiled with the original library files...
swiftc -module-name Caller Sources/ArgumentParserStrings/*.swift caller/main.swift -o "$work/original"
# ...and with the generated wrapper in place of Functions.swift: the library's own
# StringExtensions.swift is not compiled at all.
swiftc -module-name Caller "$module/swift/ArgparseStringsGo.swift" caller/main.swift \
  -I "$module/swift" -L "$module/build" -Xlinker -rpath -Xlinker "$PWD/$module/build" -o "$work/go"
"$work/original" >"$work/original.out"
"$work/go" >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "the caller prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "caller: $(wc -l <"$work/go.out" | tr -d ' ') lines, the same output from the original and from the Go port"

#!/usr/bin/env bash
# Builds go-anything and the port, checks the port (every recorded case with diff, the definition
# of done with gate), then builds cli.c, unchanged, twice: once with musl's own sources and once
# against the Go port's C library (go/musl-go/build/libmusl), and checks that both print the same
# bytes for every line of calls.txt.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# gate appends to the audit log: keep its committed lines.
cp go/audit.jsonl "$work/audit.orig"
restore() {
  cp "$work/audit.orig" go/audit.jsonl
  rm -rf "$work"
}
trap restore EXIT

"$work/go-anything" build go/musl-go
"$work/go-anything" diff go/musl-go
"$work/go-anything" gate go/musl-go

lib=""
for candidate in go/musl-go/build/libmusl.dylib go/musl-go/build/libmusl.so; do
  if [ -f "$candidate" ]; then
    lib="$candidate"
    break
  fi
done
if [ -z "$lib" ]; then
  echo "build left no C library in go/musl-go/build" >&2
  exit 1
fi
cc -O1 -w -o "$work/cli-original" cli.c musl/*.c
cc -O1 -w -o "$work/cli-go" cli.c -L"$(dirname "$lib")" -lmusl -Wl,-rpath,"$(cd "$(dirname "$lib")" && pwd)"
"$work/cli-original" <calls.txt >"$work/original.out"
"$work/cli-go" <calls.txt >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.c prints something else against the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.c: $(wc -l <"$work/go.out" | tr -d ' ') calls, the same output from musl and from the Go port"

#!/usr/bin/env bash
# Builds go-anything, then for every port module in go/: builds the port, checks every recorded
# case (diff) and the definition of done (gate). gate compiles the original again for its
# held-out cases, so it gets the CFLAGS record had (scripts/record.sh). Then builds cli.c,
# unchanged, twice: with ffmpeg's own libavutil sources and against the Go port's C library of
# mathematics.c (go/mathematics-go/build), and checks that both print the same bytes for every
# line of calls.txt.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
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

base="-DHAVE_AV_CONFIG_H -I$here/ffmpeg"
sources="$(ls "$here"/ffmpeg/libavutil/*.c | tr '\n' ' ')"
for dir in go/*-go; do
  m="$(basename "$dir")"
  flags="$base"
  case "$m" in
    *-wrap-go) flags="$base $sources" ;;
  esac
  echo "== $m"
  "$work/go-anything" build "$dir"
  "$work/go-anything" diff "$dir"
  # known-diffs.jsonl lists the cases where ffmpeg's behavior is undefined (see the README).
  known=0
  if [ -f "$dir/known-diffs.jsonl" ]; then
    known="$(grep -cv '^//' "$dir/known-diffs.jsonl")"
  fi
  CFLAGS="$flags" "$work/go-anything" gate "$dir" --accept-known-diffs "$known"
done

lib=""
for candidate in go/mathematics-go/build/libmathematics.dylib go/mathematics-go/build/libmathematics.so; do
  if [ -f "$candidate" ]; then
    lib="$candidate"
    break
  fi
done
if [ -z "$lib" ]; then
  echo "build left no C library in go/mathematics-go/build" >&2
  exit 1
fi
libdir="$(cd "$(dirname "$lib")" && pwd)"
name="$(basename "$lib")"
name="${name#lib}"
name="${name%.*}"
cc -O1 -w $base -o "$work/cli-original" cli.c ffmpeg/libavutil/*.c -lm
cc -O1 -w $base -o "$work/cli-go" cli.c -L"$libdir" -l"$name" -Wl,-rpath,"$libdir"
"$work/cli-original" <calls.txt >"$work/original.out"
"$work/cli-go" <calls.txt >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.c prints something else against the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.c: $(wc -l <"$work/go.out" | tr -d ' ') calls, the same output from ffmpeg and from the Go port"

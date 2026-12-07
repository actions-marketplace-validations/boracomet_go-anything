#!/usr/bin/env bash
# Spring → Go with the CLI, end to end, on testdata/fixtures/frontdoor/spring-server: a Spring
# Boot app's source (read by analyze and obligations) and a stand-in for its jar on the JDK's
# own HTTP server (run in its place, so no Maven and no download are needed):
#   1. analyze --whole-app maps the Spring app to the standard library;
#   2. obligations lists its four routes;
#   3. the fresh `app front-door --spring` replays every case at 100% fallback;
#   4. with the routes ported (and routes.Unmatched set) it replays at 0% fallback;
#   5. app lift lifts it, and the lifted binary replays with the jar's stand-in hidden.
# Needs go and a JDK 17 or newer (java on PATH, or JAVA_HOME).
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
if [ -n "${JAVA_HOME:-}" ]; then
  PATH="$JAVA_HOME/bin:$PATH"
fi
G="$work/go-anything"
(cd "$root" && go build -o "$G" ./cmd/go-anything)
fixtures="$root/testdata/fixtures/frontdoor"
repo="$work/notes"
cp -R "$fixtures/spring-server" "$repo"
cd "$repo"
say() { printf '%s\n' "$*"; }

"$G" analyze . --whole-app > "$work/analyze.txt"
say "1. $(grep '^### Framework' "$work/analyze.txt" | sed 's/^### //')"
"$G" obligations . > "$work/obligations.txt"
say "2. obligations: $(grep -m1 '^route ' "$work/obligations.txt" | awk '{print $3 " routes, " $2}')"

"$G" app record --http --inputs inputs.jsonl --name notes -- java standin/Original.java --server.port={port} > "$work/record.txt"
"$G" app front-door . --spring > "$work/door.txt"
say "3. fresh front door: $(grep 'cases passed' "$work/door.txt"), $(grep 'Fallback rate' "$work/door.txt")"

cp "$fixtures/glue/spring-routes-all.go.txt" go/app/routes/routes.go
(cd go/app && go build -ldflags "-X notes/original.repo=$repo" -o bin/notes .)
"$G" app replay . --build go/app/bin/notes > "$work/port.txt"
say "4. ported front door: $(head -1 "$work/port.txt"), $(grep 'Fallback rate' "$work/port.txt")"

"$G" obligations waive 'export:*' --reason "the main methods start the jar; the Go main replaces them" --repo . > /dev/null
"$G" obligations attest export command flag route env error-path --reason "four routes and no environment; read by hand" --repo . > /dev/null
"$G" app lift . > "$work/lift.txt" || { cat "$work/lift.txt"; exit 1; }
say "5. lift: $(grep '^\[pass\] replay' "$work/lift.txt" | sed 's/^\[pass\] replay: //')"
if [ -d go/app/original ] || [ -f go/app/routes/original.go ]; then
  say "the lifted app still falls back to the original"
  exit 1
fi

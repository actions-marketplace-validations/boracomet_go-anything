#!/bin/sh
# The Spring Boot → Go demo, end to end, from a fresh clone of spring-guides/tut-rest (its
# `nonrest` app: Spring Boot 3, Spring MVC, Spring Data JPA on H2):
#   1. the jar replays its own recording (39 requests of inputs.jsonl and 125 traps);
#   2. `app front-door --spring` made from that recording answers them all at 100% fallback;
#   3. the port in go/app (net/http, an in-memory store) answers them all at 0% fallback;
#   4. `obligations --check` has nothing left blocking the lift;
#   5. `app lift` lifts it, and the lifted binary replays them all with the jar hidden.
# SPRING_PAYROLL_WORK=<folder> reuses a work folder (and its Maven build) between runs.
# Needs git, a JDK 17+, network access for Maven's first run, and go.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
commit=a8f1453f62c54e99c7b2dc51ff935d67bb8489c9
work=${SPRING_PAYROLL_WORK:-$(mktemp -d)}
mkdir -p "$work"
G=$work/go-anything
(cd "$root" && go build -o "$G" ./cmd/go-anything)
app=$work/app
[ -d "$app/.git" ] || git clone -q https://github.com/spring-guides/tut-rest "$app"
cd "$app"
git fetch -q origin "$commit" 2>/dev/null || true
git reset -q --hard "$commit"
git clean -qfdx -e target
./mvnw -q -B -pl nonrest -am package -DskipTests
cd nonrest
mkdir -p go
cp -R "$here/go/." go/

say() { printf '%s\n' "$*"; }
say "spring-payroll demo at $commit ($app/nonrest):"
"$G" app replay . > "$work/jar.txt" || { cat "$work/jar.txt"; exit 1; }
say "  1. Spring jar: $(head -1 "$work/jar.txt")"

mv go/app go/app.port
"$G" app front-door . --spring --check > "$work/door.txt" 2>&1 || { cat "$work/door.txt"; exit 1; }
say "  2. fresh Spring front door: $(grep 'cases passed' "$work/door.txt"), $(grep 'Fallback rate' "$work/door.txt")"
rm -rf go/app
mv go/app.port go/app

(cd go/app && go build -o bin/payroll .)
"$G" app replay . --build go/app/bin/payroll > "$work/port.txt" || { cat "$work/port.txt"; exit 1; }
say "  3. ported front door: $(head -1 "$work/port.txt"), $(grep 'Fallback rate' "$work/port.txt")"

"$G" obligations . --check > "$work/obligations.txt" || { cat "$work/obligations.txt"; exit 1; }
say "  4. obligations: $(head -1 "$work/obligations.txt")"

"$G" app lift . > "$work/lift.txt" || { cat "$work/lift.txt"; exit 1; }
grep -q '^Lifted:' "$work/lift.txt" || { cat "$work/lift.txt"; exit 1; }
say "  5. lift: $(grep '^\[pass\] replay' "$work/lift.txt" | sed 's/^\[pass\] replay: //')"
if [ -d go/app/original ] || [ -f go/app/routes/original.go ]; then
  say "the lifted app still falls back to the original"
  exit 1
fi

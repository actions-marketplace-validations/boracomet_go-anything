#!/usr/bin/env bash
# Runs one part of the test suite, so that CI and a developer can run the parts at the same time.
# Together the parts are `go test ./...`: `rest` is every package no other part names, so a new
# package is never left out. `go-anything selftest` runs whole in two tests; each is a part.
#
#   scripts/test-part.sh list            the parts, as a JSON array
#   scripts/test-part.sh <part> [flags]  one part, with extra flags for go test
#   scripts/test-part.sh <a>+<b> [flags] several, one after the other; a failure does not stop the rest
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

module="$(go list -m)"
harness_test='^TestEveryPlantedBugMeetsTheRealHarness$'
parity_test='^TestParitySelftestCatchesWhatItClaimsAndNamesWhatItDoesNot$'
# The packages of the named parts, but selftest.
harness="internal/harness internal/gate internal/fuzz"
commands="internal/cli internal/bridge internal/pack internal/enable internal/loop"
servers="internal/apphttp internal/app internal/appshadow internal/drift internal/effects internal/lift internal/frontdoor"

part="${1:-}"
[ $# -gt 0 ] && shift
run() { go test -count=1 -timeout 60m "$@"; }
packages() { for p in $1; do echo "$module/$p"; done; }

if [[ "$part" == *+* ]]; then
  status=0
  for one in ${part//+/ }; do
    scripts/test-part.sh "$one" "$@" || status=1
  done
  exit "$status"
fi

case "$part" in
  list) echo '["selftest-harness","selftest-parity","harness","commands","servers","rest"]' ;;
  selftest-harness) run -run "$harness_test" "$@" ./internal/selftest ;;
  selftest-parity) run -run "$parity_test" "$@" ./internal/selftest ;;
  harness) run "$@" $(packages "$harness") ;;
  commands) run "$@" $(packages "$commands") ;;
  servers) run "$@" $(packages "$servers") ;;
  rest)
    named="$(packages "internal/selftest $harness $commands $servers")"
    run -skip "$harness_test|$parity_test" "$@" ./internal/selftest $(go list ./... | grep -vxF "$named")
    ;;
  *) echo "usage: scripts/test-part.sh list|<part> [go test flags]" >&2; exit 2 ;;
esac

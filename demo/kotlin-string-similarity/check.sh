#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port three ways: every recorded case (diff),
# the definition of done (gate), and caller/Main.kt, unchanged, printing the same bytes whether
# it is compiled with the original Facade.kt or with the Go port's wrapper in its place.
# Needs kotlinc and Java 22 or newer on PATH.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"
module=go/string-similarity-go

"$work/go-anything" build "$module"
"$work/go-anything" diff "$module"
"$work/go-anything" gate "$module"

python3 -I - "$here/inputs.jsonl" >"$work/calls.tsv" <<'PY'
import json, sys
for line in open(sys.argv[1], encoding="utf-8"):
    c = json.loads(line)
    a = c["args"]
    if len(a) == 2 and all(isinstance(x, str) and "\t" not in x and "\n" not in x for x in a):
        print(c["fn"], a[0], a[1], sep="\t")
PY

lib="src/main/kotlin/com/aallam/similarity"
library=$(ls "$lib"/*.kt | grep -v '/Facade.kt$')
kotlinc -nowarn -include-runtime -d "$work/original.jar" $library "$lib/Facade.kt" caller/Main.kt 2>/dev/null
kotlinc -nowarn -include-runtime -d "$work/port.jar" $library "$module/kotlin/$lib/Facade.kt" \
  "$module"/kotlin/goanything/*/GoAnything.kt caller/Main.kt 2>/dev/null
case "$(uname)" in Darwin) ext=dylib ;; *) ext=so ;; esac
java -cp "$work/original.jar" MainKt <"$work/calls.tsv" >"$work/original.out"
java --enable-native-access=ALL-UNNAMED -Dgo-anything.lib.string_similarity_go="$here/$module/build/libstring_similarity_go.$ext" \
  -cp "$work/port.jar" MainKt <"$work/calls.tsv" >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "caller/Main.kt prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "caller/Main.kt: $(wc -l <"$work/go.out" | tr -d ' ') lines, the same output from the original and from the Go port"

#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port three ways: every recorded case (diff),
# the definition of done (gate), and Cli.java, unchanged, printing the same bytes whether it is
# compiled against the original classes or against the Go port's wrapper classes.
# Needs a JDK 22 or newer (javac and java on PATH, or JAVA_HOME): the wrapper uses the FFM API.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
java="java"
javac="javac"
if [ -n "${JAVA_HOME:-}" ]; then
  java="$JAVA_HOME/bin/java"
  javac="$JAVA_HOME/bin/javac"
fi

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

"$work/go-anything" build go/jdk-go
"$work/go-anything" diff go/jdk-go
"$work/go-anything" gate go/jdk-go

src="original/src/main/java/com/example/jdk"
mkdir -p "$work/original" "$work/port"
"$javac" -encoding UTF-8 -d "$work/original" "$src"/*.java Cli.java
# The port: the wrapper classes in place of the classes they port; the original's other classes
# (URLEncoder, URLDecoder) stay.
"$javac" -encoding UTF-8 -d "$work/port" "$src/URLEncoder.java" "$src/URLDecoder.java" \
  $(find go/jdk-go/java -name '*.java') Cli.java
lib="$(cd go/jdk-go/build && pwd)/$(ls go/jdk-go/build | grep -E '^libjdk_go\.(dylib|so)$|^jdk_go\.dll$')"
"$java" -Dfile.encoding=UTF-8 -Dstdout.encoding=UTF-8 -cp "$work/original" Cli >"$work/original.out"
"$java" -Dfile.encoding=UTF-8 -Dstdout.encoding=UTF-8 --enable-native-access=ALL-UNNAMED \
  -Dgo-anything.lib.jdk_go="$lib" -cp "$work/port" Cli >"$work/go.out"
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "Cli.java prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "Cli.java: $(wc -l <"$work/go.out" | tr -d ' ') calls, the same output from the original and from the Go port"

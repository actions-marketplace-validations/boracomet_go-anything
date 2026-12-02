#!/usr/bin/env bash
# Builds go-anything and the four port modules of json-server's pure units, and checks each one:
# every recorded case with `diff`, the definition of done with `gate`.
#
# json-server is not in this repository. The script clones it at commit 89a34a4 (1.0.0-beta.15),
# or takes a clone from JSON_SERVER_SRC, exports that commit's tree into a scratch folder, installs
# the one dependency the four units load at run time (dot-prop 10.1.0, the version json-server's
# lockfile pins), and puts this folder at `go/` of that tree, which is where each module's
# `go-anything.json` (`"root": "../.."`) expects the original. Nothing here is written to.
#
# Needs network access: the clone (without JSON_SERVER_SRC), dot-prop, and koffi, which
# `go-anything build` installs into each module for the Node wrapper.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
commit=89a34a4
units=(where-operators parse-where matches-where paginate)

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)

src="${JSON_SERVER_SRC:-}"
if [ -z "$src" ]; then
  src="$work/json-server.git"
  git clone --quiet https://github.com/typicode/json-server "$src"
fi
if ! git -C "$src" cat-file -e "$commit^{commit}" 2>/dev/null; then
  echo "$src has no commit $commit of json-server" >&2
  exit 1
fi

app="$work/json-server"
mkdir -p "$app"
git -C "$src" archive "$commit" | tar -x -C "$app"

# parse-where imports dot-prop; type-fest is imported as a type only and Node strips it. The
# package goes into its own folder so json-server's other dependencies are not installed.
mkdir -p "$work/deps"
(cd "$work/deps" && npm install --silent --no-save --no-package-lock --ignore-scripts --no-audit --no-fund dot-prop@10.1.0 >/dev/null)
ln -s "$work/deps/node_modules" "$app/node_modules"

mkdir -p "$app/go"
cp "$here/DECISIONS.md" "$here/obligations-decisions.toml" "$app/go/"
for unit in "${units[@]}"; do
  cp -R "$here/$unit-go" "$app/go/"
  rm -rf "$app/go/$unit-go/build" "$app/go/$unit-go/node_modules" "$app/go/$unit-go/.go-anything"
done

summary=()
for unit in "${units[@]}"; do
  module="$app/go/$unit-go"
  echo "== $unit"
  "$work/go-anything" build "$module"
  "$work/go-anything" diff "$module" | tee "$work/diff.out"
  "$work/go-anything" gate "$module"
  matched="$(grep -E '^[0-9]+/[0-9]+ cases match$' "$work/diff.out" | cut -d' ' -f1)"
  summary+=("$unit: $matched recorded cases match, gate passed")
done

echo
echo "json-server at $commit:"
printf '  %s\n' "${summary[@]}"

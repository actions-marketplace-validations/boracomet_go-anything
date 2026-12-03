#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port: every recorded case (diff), the
# definition of done (gate), and cli.php, unchanged, printing the same bytes whether it requires
# the facade over XML_Util or the Go port's wrapper in its place. PHP cannot rebind a function once
# the original is loaded, so there is no `enable` for PHP: the app requires the wrapper where it
# required the original (here cli.php takes the file from XML_UTIL_FACADE).
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# gate appends to the audit log: this script leaves the committed one as it found it.
if [ -f go/audit.jsonl ]; then cp go/audit.jsonl "$work/audit.orig"; fi
restore() {
  if [ -f "$work/audit.orig" ]; then cp "$work/audit.orig" go/audit.jsonl; else rm -f go/audit.jsonl; fi
  rm -rf "$work"
}
trap restore EXIT

"$work/go-anything" build go/xml-util-go
"$work/go-anything" diff go/xml-util-go
"$work/go-anything" gate go/xml-util-go

wrapper="$here/go/xml-util-go/php/xml_util_go.php"
which_file() {
  php -r 'require getenv("XML_UTIL_FACADE") ?: $argv[1]; echo basename((new ReflectionFunction("XmlUtilFacade\\replace_entities"))->getFileName());' "$here/xml_util_facade.php"
}
if [ "$(which_file)" != "xml_util_facade.php" ]; then
  echo "without XML_UTIL_FACADE, replace_entities is not the original's" >&2
  exit 1
fi
if [ "$(XML_UTIL_FACADE="$wrapper" which_file)" != "xml_util_go.php" ]; then
  echo "with XML_UTIL_FACADE, replace_entities is not the Go port's" >&2
  exit 1
fi

php cli.php <inputs.jsonl >"$work/original.out"
XML_UTIL_FACADE="$wrapper" php cli.php <inputs.jsonl >"$work/go.out"
calls="$(wc -l <inputs.jsonl | tr -d ' ')"
answers="$(wc -l <"$work/go.out" | tr -d ' ')"
if [ "$calls" != "$answers" ]; then
  echo "cli.php answered $answers of $calls calls" >&2
  exit 1
fi
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "cli.php prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
echo "cli.php: $answers calls, the same output from the original and from the Go port"

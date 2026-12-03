#!/usr/bin/env bash
# Builds go-anything and the port of strsim (vendored in strsim/, MIT, see strsim/LICENSE),
# checks it (every recorded case with diff, the definition of done with gate), then runs the
# caller in caller/ twice, unchanged: once on the original crate, once with its `strsim`
# dependency switched to the wrapper crate go/strsim-go/rust (the Go port), and requires the
# same bytes. Cargo's home and target folder are temporary: nothing is fetched or written
# outside this run.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
# gate appends to the audit log: put it back as it was found.
audit="$here/strsim/go/audit.jsonl"
if [ -f "$audit" ]; then cp "$audit" "$work/audit.orig"; fi
restore() {
  if [ -f "$work/audit.orig" ]; then cp "$work/audit.orig" "$audit"; else rm -f "$audit"; fi
  rm -rf "$work"
}
trap restore EXIT
export CARGO_HOME="$work/cargo-home" CARGO_TARGET_DIR="$work/cargo-target" CARGO_NET_OFFLINE=true

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here/strsim"
module=go/strsim-go

"$work/go-anything" build "$module"
"$work/go-anything" diff "$module"
"$work/go-anything" gate "$module"

# The caller, unchanged, on the original and on the port.
cp -R "$here/caller" "$work/caller"
(cd "$work/caller" && sed -i.bak "s|path = \"../strsim\"|path = \"$here/strsim\"|" Cargo.toml && cargo run -q > "$work/original.txt")
(cd "$work/caller" && sed -i.bak "s|strsim = { path = \"$here/strsim\" }|strsim = { package = \"strsim-go\", path = \"$here/strsim/$module/rust\" }|" Cargo.toml && cargo run -q > "$work/port.txt")
grep -q 'strsim-go' "$work/caller/Cargo.toml"
cmp "$work/original.txt" "$work/port.txt"
echo "caller: $(wc -l < "$work/port.txt" | tr -d ' ') lines, the same bytes from the original and from the Go port"

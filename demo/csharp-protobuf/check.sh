#!/usr/bin/env bash
# Builds go-anything and the port, then checks the port: every recorded case (diff), the
# definition of done (gate), and cli/Program.cs, unchanged, printing the same bytes whether it is
# compiled with protobuf's CodedOutputStream or with the Go port's wrapper in its place. C# binds
# calls when it compiles, so there is no `enable` or `shadow` for C#: the caller's `using` alias
# picks the side (cli/Cli.csproj defines GO_PORT for the port's build), and the Go library sits
# next to the app, where .NET looks for a [DllImport] library.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
export DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 MSBUILDDISABLENODEREUSE=1 DOTNET_CLI_USE_MSBUILD_SERVER=0

(cd "$root" && go build -o "$work/go-anything" ./cmd/go-anything)
cd "$here"

# gate appends to the audit log: this script leaves the committed one as it found it.
if [ -f go/audit.jsonl ]; then cp go/audit.jsonl "$work/audit.orig"; fi
restore() {
  if [ -f "$work/audit.orig" ]; then cp "$work/audit.orig" go/audit.jsonl; else rm -f go/audit.jsonl; fi
  rm -rf "$work"
}
trap restore EXIT

"$work/go-anything" build go/protobuf-go
"$work/go-anything" diff go/protobuf-go
"$work/go-anything" gate go/protobuf-go

cli() { # side (original or go), output folder
  local flag=""
  if [ "$1" = go ]; then flag="-p:GoPort=true"; fi
  dotnet build cli/Cli.csproj -c Release -nodeReuse:false -p:UseSharedCompilation=false -v q -clp:ErrorsOnly \
    -o "$2" -p:BaseIntermediateOutputPath="$work/obj-$1/" $flag >"$work/build-$1.log" 2>&1 \
    || { cat "$work/build-$1.log" >&2; exit 1; }
}
cli original "$work/original"
cli go "$work/go"

dotnet "$work/original/Cli.dll" <inputs.jsonl >"$work/original.out"
dotnet "$work/go/Cli.dll" <inputs.jsonl >"$work/go.out"
calls="$(wc -l <inputs.jsonl | tr -d ' ')"
answers="$(wc -l <"$work/go.out" | tr -d ' ')"
if [ "$calls" != "$answers" ]; then
  echo "the caller answered $answers of $calls calls" >&2
  exit 1
fi
if ! cmp -s "$work/original.out" "$work/go.out"; then
  echo "the caller prints something else with the Go port:" >&2
  diff "$work/original.out" "$work/go.out" | head -20 >&2
  exit 1
fi
# The port's build calls Go: without the library next to it, it cannot answer.
rm -f "$work"/go/libprotobuf_go.*
without="$(echo '{"fn": "ComputeInt32Size", "args": [1]}' | dotnet "$work/go/Cli.dll" 2>&1 || true)"
if [[ "$without" != *DllNotFoundException* ]]; then
  echo "the port's build answered without the Go library, so it is not calling Go: $without" >&2
  exit 1
fi
echo "cli: $answers calls, the same output from protobuf's C# and from the Go port"

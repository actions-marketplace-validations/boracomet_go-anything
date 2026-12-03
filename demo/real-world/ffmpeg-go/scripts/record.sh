#!/usr/bin/env bash
# Records the original for one port module, or for all of them: compiles the extracted libavutil
# with the demo's config.h (CFLAGS below, as ffmpeg's build passes -DHAVE_AV_CONFIG_H) and runs
# `go-anything record` with inputs/<module>.jsonl. A wrapper module (go/*-wrap-go) compiles its
# wrapper folder only, so the libavutil sources it calls are added to CFLAGS.
# Usage: scripts/record.sh <go-anything binary> [module ...]
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
bin="$1"
shift
cd "$here"
modules=("$@")
if [ ${#modules[@]} -eq 0 ]; then
  modules=($(cd go && ls -d *-go))
fi
for m in "${modules[@]}"; do
  flags="-DHAVE_AV_CONFIG_H -I$here/ffmpeg"
  case "$m" in
    *-wrap-go) flags="$flags $(ls "$here"/ffmpeg/libavutil/*.c | tr '\n' ' ')" ;;
  esac
  echo "== $m"
  CFLAGS="$flags" "$bin" record "go/$m" --inputs "inputs/$m.jsonl"
done

#!/bin/sh
# Prints go-anything.json for the Scoop bucket boracomet/scoop-bucket: the Windows x64 archive of
# the GitHub release of <version>, with the checksum SHA256SUMS of that release lists.
#
#   scripts/scoop-manifest.sh 0.2.0 SHA256SUMS > go-anything.json
#
# The workflow go-anything.yml of boracomet/scoop-bucket takes this script from the latest release's
# tag and runs it every hour; checkver and autoupdate also let Scoop's Excavator pick up a release on its own.
set -eu

[ $# -eq 2 ] || { echo "usage: $0 <version> <SHA256SUMS>" >&2; exit 2; }

version=${1#v}
sums=$2
file="go-anything-v$version-win32-x64.zip"
hash=$(awk -v f="$file" '$2 == f || $2 == "*" f { print $1 }' "$sums")
[ -n "$hash" ] || { echo "no sha256 for $file in $sums" >&2; exit 1; }

cat <<JSON
{
    "version": "$version",
    "description": "Migrate apps to Go one piece at a time, checked against recorded behavior",
    "homepage": "https://github.com/boracomet/go-anything",
    "license": "MIT",
    "architecture": {
        "64bit": {
            "url": "https://github.com/boracomet/go-anything/releases/download/v$version/$file",
            "hash": "$hash",
            "extract_dir": "go-anything-v$version-win32-x64"
        }
    },
    "bin": "go-anything.exe",
    "checkver": "github",
    "autoupdate": {
        "architecture": {
            "64bit": {
                "url": "https://github.com/boracomet/go-anything/releases/download/v\$version/go-anything-v\$version-win32-x64.zip",
                "hash": {
                    "url": "\$baseurl/SHA256SUMS"
                },
                "extract_dir": "go-anything-v\$version-win32-x64"
            }
        }
    }
}
JSON

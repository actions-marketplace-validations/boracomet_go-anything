#!/bin/sh
# Renders docs/assets/social-preview.png from docs/assets/social.html.
#
# The two fonts are not committed. Put them in docs/assets/fonts/ first:
#   mona-sans-latin-wdth-normal.woff2   from the npm package @fontsource-variable/mona-sans (files/)
#   ibm-plex-mono-latin-500-normal.woff2    from the npm package @fontsource/ibm-plex-mono (files/)
set -eu
cd "$(dirname "$0")/../docs/assets"
for font in mona-sans-latin-wdth-normal.woff2 ibm-plex-mono-latin-500-normal.woff2; do
  if [ ! -f "fonts/$font" ]; then
    echo "docs/assets/fonts/$font is missing: the preview would render in a fallback font" >&2
    exit 1
  fi
done
chrome="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
"$chrome" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=1 --allow-file-access-from-files --virtual-time-budget=3000 \
  --window-size=1280,640 --screenshot="$PWD/social-preview.png" "file://$PWD/social.html" 2>/dev/null
echo "social-preview.png rendered"

#!/usr/bin/env bash
# package-packs.sh zips the packs of the content-packs folder with the
# licence and the media notices into dist/open-nations-$TAG-content-packs.zip.
# Only what the game reads goes in: the art tools (tools/), the generator
# scripts (*.go) and the art sources (art/raw/) stay in the repository. The
# zip holds one folder, content-packs/: copy the packs from it into the
# game's Packs folder, or run the game with -packsdir pointing at it. TAG
# must be set.
set -euo pipefail

: "${TAG:?TAG must be set}"

name="open-nations-${TAG}-content-packs"
out="build/${name}"

rm -rf "$out"
mkdir -p "$out" dist
cp -R content-packs "$out/content-packs"
rm -rf "$out/content-packs/tools"
find "$out/content-packs" -type d -name raw -path '*/art/raw' -prune -exec rm -rf {} +
find "$out/content-packs" -type f -name '*.go' -delete
cp LICENSE THIRD_PARTY_NOTICES.md "$out/content-packs/"
rm -f "dist/${name}.zip"
(cd "$out" && zip -qrX "../../dist/${name}.zip" content-packs)
echo "dist/${name}.zip"

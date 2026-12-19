#!/usr/bin/env bash
# package.sh OS ARCH builds the game and the lobby server for one platform and
# packs them with the licence files into dist/open-nations-$TAG-OS-ARCH
# (.zip for Windows, .tar.gz otherwise). ARCH "universal" (macOS only) joins
# an amd64 and an arm64 build with lipo. TAG must be set.
set -euo pipefail

os=$1
arch=$2
: "${TAG:?TAG must be set}"

name="open-nations-${TAG}-${os}-${arch}"
out="build/${name}"
ext=""
[ "$os" = windows ] && ext=.exe
ldflags="-s -w -X github.com/Yeti47/open-nations/internal/version.Version=${TAG}"

rm -rf "$out"
mkdir -p "$out" dist

# build PKG BINARY ARCH writes one binary into $out.
build() {
	GOOS=$os GOARCH=$3 go build -trimpath -ldflags "$ldflags" -o "$out/$2" "$1"
}

for pair in ./cmd/game:open-nations ./cmd/lobby:open-nations-lobby; do
	pkg=${pair%%:*}
	bin=${pair##*:}$ext
	if [ "$arch" = universal ]; then
		build "$pkg" "$bin-amd64" amd64
		build "$pkg" "$bin-arm64" arm64
		lipo -create -output "$out/$bin" "$out/$bin-amd64" "$out/$bin-arm64"
		rm "$out/$bin-amd64" "$out/$bin-arm64"
	else
		build "$pkg" "$bin" "$arch"
	fi
done

cp README.md LICENSE LEGAL.md THIRD_PARTY_NOTICES.md "$out/"

if [ "$os" = windows ]; then
	(cd build && zip -qr "../dist/${name}.zip" "$name")
else
	tar -C build -czf "dist/${name}.tar.gz" "$name"
fi
echo "dist/${name}"

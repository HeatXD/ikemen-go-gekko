#!/usr/bin/env bash
set -euo pipefail

RELEASE="https://github.com/ikemen-engine/Ikemen-GO/releases/download/v1.0.0"

download() {
	curl -fsSL --retry 3 "$RELEASE/$1" -o "$2"
	echo "$3  $2" | sha256sum -c -
}

mkdir -p "$1"
cd "$1"
download Ikemen_GO-v1.0.0-linux.zip release.zip cc533c1a2ab84d63cbf9126d9dcb3f2dcc1a41c6206f2da419b0c91084f193e4
if command -v unzip >/dev/null; then
	unzip -qo release.zip -d release
else
	mkdir -p release
	"$SYSTEMROOT/System32/tar.exe" -xf release.zip -C release
fi
cp -r release/{chars,data,font,sound,stages,video} .
rm -r release release.zip

if [ "${2:-}" = "sources" ]; then
	download work.zip work.zip 23b6ec870a9fd80e4de7696aab9c3653b16a8cdef11cc7035f298d4674ffff30
fi

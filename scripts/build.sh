#!/bin/sh
# Builds every release file into dist/. Usage: scripts/build.sh [version]
set -eu
cd "$(dirname "$0")/.."
v=${1:-dev}
rm -rf dist && mkdir -p dist
export CGO_ENABLED=0
flags="-s -w -X main.version=$v"
for t in windows/amd64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
  os=${t%/*} arch=${t#*/} dir="dist/tmp"
  rm -rf "$dir" && mkdir -p "$dir"
  cp LICENSE README.md "$dir"
  if [ "$os" = windows ]; then
    GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$flags -H=windowsgui" -o "$dir/DetectAndDownload.exe" .
    GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$flags" -o "$dir/dnd.exe" .
    (cd "$dir" && zip -qr "../DetectAndDownload-$os-$arch.zip" .)
  else
    GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$flags" -o "$dir/dnd" .
    tar -C "$dir" -czf "dist/DetectAndDownload-$os-$arch.tar.gz" .
  fi
done
rm -rf dist/tmp
(cd extension && zip -qr ../dist/chrome-extension.zip .)
(cd dist && sha256sum -- *.zip *.tar.gz > SHA256SUMS)
ls -l dist
